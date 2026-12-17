package aisub

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"douyin/internal/media"
)

const (
	lookAhead              = 20 * time.Second
	vodChunk               = 11 * time.Second
	liveChunk              = 4500 * time.Millisecond
	liveReadTimeout        = 12 * time.Second
	maxLiveReadRetries     = 1
	pcmFrame               = time.Second / media.SubtitleSampleRate
	defaultChunkRetryDelay = 250 * time.Millisecond
	maxChunkRetries        = 2
	maxStartupFailures     = 2
	maxMidPlaybackFailures = 4
)

type timeRange struct{ start, end time.Duration }

type translationJob struct {
	cues         []Cue
	preceding    []string
	detected     string
	resetContext bool
}

type subtitleSession struct {
	ctx         context.Context
	cancel      context.CancelFunc
	onUpdate    func()
	store       *CueStore
	live        bool
	wake        chan struct{}
	retryDelay  time.Duration
	koreanAudio koreanAudioHistory // owned by the ASR loop
	voice       liveSpeaker
	previews    chan livePreviewJob

	mu                sync.Mutex
	status            Status
	chunkWarn         string
	transWarn         string
	at                time.Duration
	ready             bool
	paused            bool
	window            timeRange
	stopWork          context.CancelFunc
	liveCueAt         time.Duration
	liveReady         time.Time
	liveMTReady       bool
	lastTranslatedEnd time.Duration
	catchup           liveCatchup
	preview           livePreview
}

func newSession(parent context.Context, cfg Config, src StreamSource, open func(context.Context, StreamSource) (subtitleAudio, error), freeHTTP *http.Client, retryDelay time.Duration, onUpdate func()) *subtitleSession {
	if retryDelay <= 0 {
		retryDelay = defaultChunkRetryDelay
	}
	ctx, cancel := context.WithCancel(parent)
	s := &subtitleSession{
		ctx: ctx, cancel: cancel, onUpdate: onUpdate, store: NewCueStore(), live: src.Live,
		status: Status{Kind: StatusPreparing}, wake: make(chan struct{}, 1), retryDelay: retryDelay,
	}
	if src.Live && cfg.UsesWhisperLive() && cfg.UsesHyMT() && languageCode(cfg.TargetLang) == "zh" &&
		(cfg.Language == "" || cfg.Language == "ko") {
		s.previews = make(chan livePreviewJob)
	}
	go s.run(cfg, src, open, freeHTTP)
	return s
}

func (s *subtitleSession) UpdatePlayhead(at time.Duration, paused bool) {
	at = max(0, at.Truncate(pcmFrame))
	s.mu.Lock()
	wake := !s.ready || !s.live && (at != s.at || paused != s.paused)
	s.ready, s.at, s.paused = true, at, paused
	if !s.live && s.stopWork != nil && (at < s.window.start-time.Second || at >= s.window.end) {
		s.stopWork()
	}
	s.mu.Unlock()
	if wake {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

func (s *subtitleSession) Snapshot(at time.Duration) (Status, Cue, bool) {
	s.mu.Lock()
	st, liveAt, liveReady := s.status, s.liveCueAt, s.liveReady
	st.CueCount, st.AheadTo = s.store.Stats()
	s.mu.Unlock()
	cue, ok := s.store.Active(at)
	if !ok && s.live && !liveReady.IsZero() {
		// When recognition finishes after playback passed the line, show it on
		// a slightly delayed clock while preserving the original cue timestamps.
		cue, ok = s.store.Active(min(at, liveAt+time.Since(liveReady)))
		// The delayed clock can start several seconds back after cold startup.
		// Do not replay obsolete speech into a later silence.
		if ok && at-cue.End > liveCatchupLimit {
			cue, ok = Cue{}, false
		}
	}
	if s.live {
		s.mu.Lock()
		now := time.Now()
		cue, ok = s.catchup.active(at, cue, ok, now)
		if preview, show := s.preview.active(at, cue, ok, now); show {
			s.catchup = liveCatchup{}
			s.mu.Unlock()
			// A provisional line must not advance the final translation watermark.
			return st, preview, true
		}
		s.mu.Unlock()
	}
	if s.live && ok && cue.Translated != "" {
		s.mu.Lock()
		first := cue.End > s.lastTranslatedEnd
		if first {
			s.lastTranslatedEnd = cue.End
		}
		s.mu.Unlock()
		if first {
			log.Printf("aisub: live translation display_vs_start=%s display_vs_end=%s", (at - cue.Start).Round(time.Millisecond), (at - cue.End).Round(time.Millisecond))
		}
	}
	return st, cue, ok
}

func (s *subtitleSession) Cues() []Cue { return s.store.Cues() }
func (s *subtitleSession) Close()      { s.cancel() }

func (s *subtitleSession) notify() {
	if s.onUpdate != nil && s.ctx.Err() == nil {
		s.onUpdate()
	}
}

func (s *subtitleSession) preparing(detail string) {
	s.mu.Lock()
	changed := s.status.Kind == StatusPreparing && s.status.Detail != detail
	if changed {
		s.status.Detail = detail
	}
	s.mu.Unlock()
	if changed {
		s.notify()
	}
}

func (s *subtitleSession) syncDetailLocked() bool {
	if s.status.Kind == StatusError {
		return false
	}
	detail := s.chunkWarn
	if detail == "" {
		detail = s.transWarn
	}
	if s.status.Detail == detail {
		return false
	}
	s.status.Detail = detail
	return true
}

func (s *subtitleSession) fail(err error) {
	s.mu.Lock()
	s.status.Kind, s.status.Detail = StatusError, err.Error()
	s.mu.Unlock()
	s.notify()
}

func (s *subtitleSession) run(cfg Config, src StreamSource, open func(context.Context, StreamSource) (subtitleAudio, error), freeHTTP *http.Client) {
	if cfg.LocalASR || cfg.TranslateMode == TranslateLocal {
		cfg.workers = &localWorkers{}
		defer cfg.workers.speech.close()
	}
	s.notify()
	select {
	case <-s.ctx.Done():
		return
	case <-s.wake:
	}
	// Loading the translation model can overlap the Whisper CUDA warmup.
	client := configuredClient(src.Client)
	var jobs chan translationJob
	if cfg.TranslateMode != TranslateOff {
		jobs = make(chan translationJob, 8)
		defer close(jobs)
		t := translator{cfg: cfg, http: client, pandaLive: src.Live && strings.HasPrefix(src.Key, "mylive:pandalive:")}
		if cfg.TranslateMode == TranslateFree {
			if freeHTTP != nil {
				t.free = newFreeTranslator(freeHTTP, 20*time.Second)
			} else {
				t.free = freeTranslation
			}
		}
		trCtx, stopTranslation := context.WithCancel(s.ctx)
		defer stopTranslation()
		go s.translate(trCtx, t, jobs)
	}
	phraseMode := src.Live && cfg.UsesWhisperLive()
	if cfg.UsesWhisperLive() && !src.Live {
		s.preparing("正在准备本机 Whisper Live…")
		release, err := cfg.acquireWhisperLive(s.ctx)
		if err != nil {
			s.fail(err)
			return
		}
		defer release()
	}
	if phraseMode {
		s.preparing("正在加载本机模型并读取直播音频…")
	} else if src.Live {
		s.preparing("正在读取首段直播音频…")
	} else if cfg.UsesWhisperLive() {
		s.preparing("")
	}
	audio, err := open(s.ctx, src)
	if err != nil {
		s.fail(err)
		return
	}
	var korean liveKorean
	var terms koreanLexicon
	var lastKorean bool
	var contextStart time.Duration
	var reader *liveSpeechAudio
	liveLength := liveChunk
	if phraseMode {
		terms = loadKoreanLexicon(cfg.WhisperLiveDir)
		reader = newLiveSpeechAudio(prefetchLiveHLS(s.ctx, audio), cfg.LiveRecognition)
		reader.adaptive = cfg.LiveTranslation != "single" && strings.HasPrefix(src.Key, "mylive:pandalive:")
		audio, liveLength = reader, reader.limit
	} else if cfg.UsesWhisperLive() {
		audio = wrapWhisperLiveAudio(audio, cfg, src)
	}
	defer audio.Close()

	var coverage []timeRange
	var liveAt, endOfAudio time.Duration
	var audioEnded, everSucceeded bool
	var consecutiveFailures int
	s.mu.Lock()
	liveAt = s.at
	s.mu.Unlock()
	if phraseMode {
		var release func()
		audio, liveAt, release, err = s.startLiveSpeech(audio, liveLength, src, cfg.acquireWhisperLive)
		if err != nil {
			s.fail(err)
			return
		}
		defer release()
	}
	for s.ctx.Err() == nil {
		s.mu.Lock()
		at := s.at
		start, end := uncovered(coverage, at, at+lookAhead+2*time.Second)
		if src.Duration > 0 {
			end = min(end, src.Duration.Truncate(pcmFrame))
		}
		if audioEnded {
			end = min(end, endOfAudio)
		}
		if src.Live {
			// A late first PTS or a live reconnect can leave the decoder
			// stranded outside the current HLS playlist.
			if phraseMode && at > liveAt+liveLength+6*time.Second {
				if a, ok := audio.(liveTimeline); ok {
					a.ResetLiveTimeline()
				}
				liveAt = at
			}
			start, end = liveAt, liveAt+liveLength
		}
		if start >= end || !src.Live && start >= at+15*time.Second {
			s.mu.Unlock()
			select {
			case <-s.ctx.Done():
				return
			case <-s.wake:
				continue
			}
		}
		ctx, cancel := context.WithCancel(s.ctx)
		s.window, s.stopWork = timeRange{at, at + lookAhead + 2*time.Second}, cancel
		s.mu.Unlock()

		length := min(end-start, vodChunk)
		chunkCfg := korean.config(cfg, start)
		if s.previews != nil {
			reader.preview = nil
			if everSucceeded && chunkCfg.Language == "ko" {
				length = reader.koreanWindow(start-at, cfg.LiveTranslation == "single")
				reader.preview = func(ctx context.Context, pcm media.SubtitlePCM) {
					s.previewSpeech(ctx, chunkCfg, terms, pcm)
				}
			}
		}
		res := s.readAndTranscribeChunk(ctx, audio, client, chunkCfg, src, start, length, everSucceeded)
		s.mu.Lock()
		obsolete := ctx.Err() != nil
		s.stopWork = nil
		cancel()
		if obsolete {
			s.mu.Unlock()
			continue
		}
		if res.err != nil {
			s.preview = livePreview{}
			log.Printf("aisub: chunk %.2f..%.2f failed: %v", start.Seconds(), (start + length).Seconds(), res.err)
			consecutiveFailures++
			limit := maxMidPlaybackFailures
			if !everSucceeded {
				limit = maxStartupFailures
			}
			if res.permanent || (!everSucceeded && !res.audioOK) || consecutiveFailures >= limit {
				s.mu.Unlock()
				s.fail(res.err)
				return
			}
			skippedEnd := max(start+length, res.chunk.End)
			coverage = addCoverage(coverage, timeRange{start, skippedEnd})
			liveAt = skippedEnd
			changed := s.status.Kind != StatusRunning
			s.status.Kind = StatusRunning
			s.chunkWarn = "当前片段识别失败，后续将自动恢复：" + res.err.Error()
			changed = s.syncDetailLocked() || changed
			s.mu.Unlock()
			if changed {
				s.notify()
			}
			continue
		}
		if !src.Live && res.eof {
			// EOF after a seek past the media only bounds audio length from above.
			endOfAudio, audioEnded = max(start, res.chunk.End), true
		}
		processed := max(start, res.chunk.End)
		everSucceeded = true
		consecutiveFailures = 0
		coverage = addCoverage(coverage, timeRange{start, processed})
		liveAt = processed
		cues := res.reply.cues(res.chunk)
		if phraseMode && languageCode(res.reply.Language) == "ko" {
			for i := range cues {
				cues[i].Text = terms.correct(cues[i].Text)
			}
		}
		if phraseMode && chunkCfg.Language == "" {
			korean.observe(res.reply, cues, processed)
		}
		speakerChanged := res.reply.Korean != nil && res.reply.Korean.Changed
		if speakerChanged {
			contextStart = start
		}
		var preceding []string
		if cfg.TranslateMode == TranslateLLM && len(cues) > 0 && !speakerChanged {
			preceding = s.store.precedingSince(cues[0].Start, cfg.contextLimit(), contextStart)
		}
		var added int
		join := phraseMode && cfg.UsesHyMT() && cfg.LiveTranslation != "single" && cfg.LiveRecognition != "fast" &&
			languageCode(cfg.TargetLang) == "zh" && languageCode(res.reply.Language) == "ko" && len(cues) > 0
		if join {
			cues, added = s.store.appendKorean(cues, s.at, lastKorean && !speakerChanged)
		} else {
			added = s.store.Append(cues...)
		}
		lastKorean = join && added > 0
		s.store.SetAhead(processed)
		changed := s.status.Kind != StatusRunning
		s.status.Kind = StatusRunning
		s.chunkWarn = cfg.localASRWarning()
		changed = s.syncDetailLocked() || changed
		if res.reply.Language != "" && res.reply.Language != "und" && s.status.DetectedLang != res.reply.Language && (!phraseMode || len(cues) > 0) {
			s.status.DetectedLang = res.reply.Language
			changed = true
		}
		if s.live && added > 0 {
			s.liveCueAt, s.liveReady = cues[0].Start, time.Now()
		}
		s.preview.finish(start, cues, time.Now())
		detected := s.status.DetectedLang
		s.mu.Unlock()
		if changed || added > 0 || processed > start {
			s.notify()
		}
		if jobs != nil && added > 0 {
			// A cold or overloaded local translator must not stall live ASR.
			// Drop only a stale translation job, never the original captions.
			if src.Live && (cfg.UsesHyMT() || cfg.TranslateMode == TranslateLLM) && len(jobs) == cap(jobs) {
				select {
				case <-jobs:
				default:
				}
			}
			select {
			case jobs <- translationJob{cues: cues, preceding: preceding, detected: detected, resetContext: speakerChanged}:
			case <-s.ctx.Done():
				return
			}
		}
	}
}

type chunkResult struct {
	chunk     media.SubtitlePCM
	reply     transcription
	err       error
	permanent bool
	audioOK   bool
	eof       bool
}

func (s *subtitleSession) readAndTranscribeChunk(ctx context.Context, audio subtitleAudio, client *http.Client, cfg Config, src StreamSource, start, length time.Duration, everSucceeded bool) chunkResult {
	started := time.Now()
	live := src.Live
	timeout, retries := 35*time.Second, maxChunkRetries
	if live {
		// Retrying a stale live chunk for minutes only moves us farther
		// behind. Allow one retry and respect deliberate playback delay.
		retries = maxLiveReadRetries
		if !everSucceeded {
			timeout = liveReadTimeout
		}
	}
	var chunk media.SubtitlePCM
	var readErr error
	for attempt := 0; ; attempt++ {
		budget := timeout
		if live && !everSucceeded && attempt == 0 {
			if p, ok := src.Media.(interface{ DelayBuffering() bool }); ok && p.DelayBuffering() {
				budget += media.MaxLiveDelay
			}
		}
		readCtx, stopRead := context.WithTimeout(ctx, budget)
		chunk, readErr = audio.Read(readCtx, start, length)
		timedOut := errors.Is(readErr, context.DeadlineExceeded) || errors.Is(readCtx.Err(), context.DeadlineExceeded)
		stopRead()
		if ctx.Err() != nil {
			return chunkResult{err: ctx.Err()}
		}
		switch {
		case timedOut && live && readErr != nil:
			readErr = errors.New("读取直播音频超时，请切换直播线路后重新开启 AI 字幕")
		case errors.Is(readErr, context.DeadlineExceeded):
			readErr = errors.New("读取音频超时，请检查播放网络或切换音轨")
		case live && len(chunk.Samples) == 0 && (readErr == nil || errors.Is(readErr, io.EOF)):
			readErr = errors.New("直播音频已中断，请重新打开 AI 字幕")
		case !live && readErr == nil && max(start, chunk.End) == start:
			readErr = errors.New("音频解码器未返回可用的媒体时间")
		}
		if readErr == nil || errors.Is(readErr, io.EOF) {
			break
		}
		if attempt >= retries {
			return chunkResult{chunk: chunk, err: readErr}
		}
		if live && !everSucceeded {
			s.preparing("直播音频读取失败，正在重试…")
		}
		if !sleepContext(ctx, s.retryDelay*time.Duration(attempt+1)) {
			return chunkResult{chunk: chunk, err: readErr}
		}
	}

	readTime := time.Since(started)
	isEOF := errors.Is(readErr, io.EOF)
	var reply transcription
	speech := hasSpeechEnergy(chunk.Samples)
	if speech {
		if live && !everSucceeded {
			s.preparing("正在识别直播语音…")
		}
		if !live && !isEOF {
			cutAtPause(&chunk)
		}
		for attempt := 0; ; attempt++ {
			var asrErr error
			reply, asrErr = transcribeWindow(ctx, client, cfg, chunk.Samples, live, s.koreanAudio.before(chunk.Start))
			if asrErr == nil {
				break
			}
			if ctx.Err() != nil {
				return chunkResult{chunk: chunk, err: ctx.Err(), audioOK: true, eof: isEOF}
			}
			if cfg.LocalASR || isPermanentASRError(asrErr, everSucceeded) {
				return chunkResult{chunk: chunk, err: asrErr, permanent: true, audioOK: true, eof: isEOF}
			}
			if attempt >= maxChunkRetries || !sleepContext(ctx, s.retryDelay*time.Duration(attempt+1)) {
				return chunkResult{chunk: chunk, err: asrErr, audioOK: true, eof: isEOF}
			}
		}
	}
	if speech {
		s.mu.Lock()
		s.status.Metrics.ASR = time.Since(started) - readTime
		s.mu.Unlock()
	}
	if live && cfg.UsesWhisperLive() {
		reply = reply.cleanLiveSpeech()
		if languageCode(reply.Language) == "ko" {
			reply = reply.cleanKoreanFinal()
			s.voice.process(&reply, chunk.Start, chunk.End)
		}
		if reply.Korean != nil && reply.Korean.Changed {
			s.koreanAudio = koreanAudioHistory{}
		}
		s.koreanAudio.observe(chunk, reply.Korean != nil && reply.Text != "" && cfg.Language == "ko")
		if k := reply.Korean; k != nil {
			log.Printf("aisub: korean enhanced=%t overlap=%t retry=%t replaced=%t frames=%d filtered=%t classifier_failed=%t rolling=%t voice=%t changed=%t background=%t mdx_ready=%t mdx_used=%t mdx_failed=%t mdx_timeout=%t mdx_ms=%.1f",
				k.Enhanced, k.Overlap, k.Retry, k.Replaced, k.YamnetFrames, k.MusicFiltered, k.YamnetFailed, k.Rolling, k.Quality >= 0.65, k.Changed, k.Background,
				k.MDXReady, k.MDXUsed, k.MDXFailed, k.MDXTimeout, k.MDXMillis)
		}
	}
	if cfg.LocalASR {
		device := ""
		if cfg.workers != nil {
			device = cfg.workers.speech.device
		}
		log.Printf("aisub: %s chunk=%.2f..%.2f read=%s asr=%s speech=%t rms=%.5f cues=%d lang=%q device=%q",
			cfg.LocalModel(false).Name, chunk.Start.Seconds(), chunk.End.Seconds(), readTime.Round(time.Millisecond),
			(time.Since(started) - readTime).Round(time.Millisecond), speech, rms(chunk.Samples), len(reply.cues(chunk)), reply.Language, device)
	}
	return chunkResult{chunk: chunk, reply: reply, audioOK: true, eof: isEOF}
}

func isPermanentASRError(err error, everSucceeded bool) bool {
	if err == nil {
		return false
	}
	var status endpointStatus
	if errors.As(err, &status) {
		code := int(status)
		return code != http.StatusRequestTimeout && code != http.StatusTooManyRequests && code < 500
	}
	if !everSucceeded && errors.Is(err, errEndpointJSON) {
		return true
	}
	return strings.Contains(err.Error(), "接口地址无效")
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (s *subtitleSession) translationStatus(detail string) {
	s.mu.Lock()
	s.transWarn = detail
	changed := s.status.Kind == StatusRunning && s.syncDetailLocked()
	s.mu.Unlock()
	if changed {
		s.notify()
	}
}

// Only the immediately preceding turns in this live session are useful.
// A non-nil empty slice tells Hy-MT this is the first line of a conversation.
type liveTranslationHistory struct {
	start, end time.Duration
	lines      []string
}

func (h *liveTranslationHistory) preceding(cue Cue, single bool) []string {
	if single {
		*h = liveTranslationHistory{}
		return nil
	}
	prev := h.lines
	// A join replaces the last, still-unseen fragment. Rewind that one
	// entry, preserving both turns that preceded it. A real seek or a gap
	// still drops the entire conversation. Never mutate a preview's snapshot.
	if n := len(prev); n > 0 && cue.Start == h.start && cue.End > h.end &&
		strings.HasPrefix(cue.Text, prev[n-1]+" ") {
		prev = prev[:n-1]
	} else if prev == nil || cue.Start < h.end || cue.Start-h.end > 3*time.Second {
		prev = []string{}
	}
	prev = prev[max(0, len(prev)-2):]
	h.lines = append(slices.Clip(prev), cue.Text)
	h.start, h.end = cue.Start, cue.End
	return prev
}

func (s *subtitleSession) translate(ctx context.Context, t translator, jobs <-chan translationJob) {
	if t.cfg.workers != nil {
		defer t.cfg.workers.translation.close()
	}
	if t.cfg.UsesHyMT() {
		s.translationStatus("正在加载 Hy-MT3，先显示原文…")
		loading := time.Now()
		base, release, err := acquireHyMT(ctx, t.cfg.HyMTDir)
		if err != nil {
			if ctx.Err() == nil {
				s.translationStatus(err.Error())
			}
			// Continue serving the transcription-only session until it ends.
			for range jobs {
			}
			return
		}
		defer release()
		t.hyBaseURL = base
		if s.live {
			s.mu.Lock()
			s.liveMTReady = true
			s.mu.Unlock()
			log.Printf("aisub: live translation ready in %s", time.Since(loading).Round(time.Millisecond))
		}
		s.translationStatus("")
	}
	// Don't hold the first cloud request behind GPU model verification.
	// The warmup owns its lease and releases it even on early cancellation.
	var backup chan string
	if t.cfg.TranslateMode == TranslateLLM && t.cfg.LLMFallback {
		backup = make(chan string, 1)
		leaseCtx, stop := context.WithCancel(ctx)
		defer stop()
		go func(result chan<- string) {
			base, release, err := acquireHyMT(leaseCtx, t.cfg.HyMTDir)
			if err != nil {
				result <- ""
				return
			}
			defer release()
			result <- base
			<-leaseCtx.Done()
		}(backup)
	}
	var history liveTranslationHistory
	var retryAfter time.Time
	var pending *translationJob
	for {
		var job translationJob
		if pending != nil {
			job, pending = *pending, nil
		} else {
			var ok bool
			select {
			case job, ok = <-jobs:
				if !ok {
					return
				}
			case probe := <-s.previews:
				// Never queue a preview behind the final translation.
				if len(jobs) == 0 {
					s.translatePreview(t, history, probe)
				}
				continue
			case <-ctx.Done():
				return
			}
		}
		if ctx.Err() != nil {
			return
		}
		if s.live && t.cfg.TranslateMode == TranslateLLM && t.cfg.LLMStyle == "live" && t.cfg.contextLimit() > 0 &&
			t.cfg.LiveRecognition != "fast" && koreanFragment(job.cues) {
			// A buffered stream may already have the rest of the sentence.
			// Keep each cue's time range and translate the two halves together.
			select {
			case next, ok := <-jobs:
				if ok {
					end := job.cues[len(job.cues)-1].End
					if !next.resetContext && len(next.cues) > 0 && next.cues[0].Start >= end && next.cues[0].Start-end <= 600*time.Millisecond && job.detected == next.detected {
						job.cues = append(job.cues, next.cues...)
					} else {
						pending = &next
					}
				}
			case <-time.After(220 * time.Millisecond):
			case <-ctx.Done():
				return
			}
		}
		if backup != nil {
			select {
			case t.hyBaseURL = <-backup:
				backup = nil
				if t.hyBaseURL == "" {
					s.translationStatus("本地备用翻译未就绪，暂时仅使用 AI 翻译")
				}
			default:
			}
		}
		if s.live && t.cfg.UsesHyMT() {
			if job.resetContext {
				history = liveTranslationHistory{}
			}
			// Publish each line immediately. Background is local, source-only,
			// and must never cross a longer silence or an out-of-order seek.
			for _, cue := range job.cues {
				preceding := history.preceding(cue, t.cfg.LiveTranslation == "single")
				s.translateJob(ctx, t, translationJob{cues: []Cue{cue}, preceding: preceding, detected: job.detected}, &retryAfter)
				if ctx.Err() != nil {
					return
				}
			}
			continue
		}
		s.translateJob(ctx, t, job, &retryAfter)
	}
}

func (s *subtitleSession) translateJob(ctx context.Context, t translator, job translationJob, retryAfter *time.Time) {
	started := time.Now()
	var usage Metrics
	t.usage = &usage
	fallback := t.cfg.TranslateMode == TranslateLLM && t.cfg.LLMFallback && t.hyBaseURL != ""
	var values []string
	var err error
	if s.previews != nil && len(job.cues) == 1 && languageCode(job.detected) == "ko" {
		s.mu.Lock()
		text := s.preview.translation(job.cues[0], job.preceding, started)
		s.mu.Unlock()
		if text != "" {
			values = []string{text}
		}
	}
	reused := values != nil
	if !reused && (!fallback || !started.Before(*retryAfter)) {
		requestCtx := ctx
		if s.live && t.cfg.TranslateMode == TranslateLLM {
			timeout := 8 * time.Second
			if fallback {
				timeout = 3500 * time.Millisecond
			}
			var cancel context.CancelFunc
			requestCtx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
		values, err = t.translate(requestCtx, job.cues, job.preceding, job.detected)
		if fallback && err != nil {
			// A broken key or a busy relay should not cause a new failed
			// request on every cue. Probe it again after a short cooldown.
			*retryAfter = time.Now().Add(15 * time.Second)
		}
	}
	if fallback && ctx.Err() == nil && (err != nil || values == nil) {
		t.cfg.TranslateMode, t.cfg.TranslationModel = TranslateLocal, HyMTModelID
		if !s.live || t.cfg.LiveTranslation == "single" {
			job.preceding = nil
		}
		values, err = t.translate(ctx, job.cues, job.preceding, job.detected)
		if err == nil {
			usage.Fallbacks++
		}
	}
	if ctx.Err() != nil {
		return
	}
	var changed bool
	var latest Cue
	for i, value := range values {
		cue := job.cues[i]
		if s.store.SetTranslation(cue.Start, cue.Text, value) {
			changed = true
			cue.Translated = value
			latest = cue
		}
	}
	s.mu.Lock()
	at := s.at
	if s.live && t.cfg.UsesHyMT() && t.cfg.UsesWhisperLive() && at >= latest.End {
		s.catchup.offer(latest, at, s.lastTranslatedEnd, time.Now())
	}
	stats := &s.status.Metrics
	if !reused {
		stats.MT = time.Since(started)
	}
	stats.InputTokens += usage.InputTokens
	stats.OutputTokens += usage.OutputTokens
	stats.Requests += usage.Requests
	stats.Fallbacks += usage.Fallbacks
	if s.status.Kind == StatusRunning {
		s.transWarn = ""
		if usage.Fallbacks > 0 {
			s.transWarn = "AI 翻译暂不可用，已切换到本地 Hy-MT3"
		}
		if err != nil {
			s.transWarn = "字幕翻译暂不可用，请检查翻译服务设置"
			if t.cfg.TranslateMode == TranslateLocal {
				s.transWarn = err.Error()
			}
		}
		changed = s.syncDetailLocked() || changed
	}
	s.mu.Unlock()
	if s.live && t.cfg.UsesHyMT() && changed && len(job.cues) > 0 && len(values) > 0 && values[0] != "" {
		cue := job.cues[0]
		log.Printf("aisub: live Hy-MT3 mt=%s ready_vs_start=%s ready_vs_end=%s reused=%t", time.Since(started).Round(time.Millisecond), (at - cue.Start).Round(time.Millisecond), (at - cue.End).Round(time.Millisecond), reused)
	}
	if changed {
		s.notify()
	}
}

func uncovered(ranges []timeRange, start, end time.Duration) (time.Duration, time.Duration) {
	for _, r := range ranges {
		if r.start > start {
			return start, min(end, r.start)
		}
		start = max(start, r.end)
		if start >= end {
			break
		}
	}
	return start, end
}

func addCoverage(ranges []timeRange, next timeRange) []timeRange {
	if next.end <= next.start {
		return ranges
	}
	first := 0
	for first < len(ranges) && ranges[first].end < next.start {
		first++
	}
	last := first
	for last < len(ranges) && ranges[last].start <= next.end {
		next.start = min(next.start, ranges[last].start)
		next.end = max(next.end, ranges[last].end)
		last++
	}
	return slices.Replace(ranges, first, last, next)
}

func cutAtPause(chunk *media.SubtitlePCM) {
	const frame = media.SubtitleSampleRate / 10
	for end := (len(chunk.Samples) - frame) / frame * frame; end >= 8*media.SubtitleSampleRate; end -= frame {
		if rms(chunk.Samples[end-frame:end+frame]) < 0.006 {
			chunk.Samples = chunk.Samples[:end]
			chunk.End = chunk.Start + time.Duration(end)*time.Second/media.SubtitleSampleRate
			return
		}
	}
}
