package aisub

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"douyin/internal/media"
)

type transcription struct {
	Text        string                 `json:"text"`
	Language    string                 `json:"language"`
	Segments    []transcriptionSegment `json:"segments"`
	Korean      *koreanPass            `json:"mylive,omitempty"`
	clearKorean bool                   // only enabled for a verified local final, never by JSON
}

type transcriptionSegment struct {
	Start       float64 `json:"start"`
	End         float64 `json:"end"`
	Text        string  `json:"text"`
	AvgLogprob  float64 `json:"avg_logprob"`
	NoSpeech    float64 `json:"no_speech_prob"`
	Compression float64 `json:"compression_ratio"`
}

func transcribe(ctx context.Context, client *http.Client, cfg Config, pcm []int16) (transcription, error) {
	return transcribeWindow(ctx, client, cfg, pcm, false, nil)
}

func transcribeWindow(ctx context.Context, client *http.Client, cfg Config, pcm []int16, live bool, previous []int16) (transcription, error) {
	korean := false
	if cfg.UsesWhisperLive() {
		// Never reuse a playback proxy, custom transport, or saved cloud key for local audio.
		if cfg.workers == nil || cfg.workers.livePID == 0 {
			return transcription{}, errors.New("Whisper Live 尚未启动")
		}
		s := cfg.whisperService()
		health, err := s.probe(ctx)
		if err != nil || health.PID != cfg.workers.livePID {
			return transcription{}, errors.New("Whisper Live 服务已退出或发生变化，请重新开启 AI 字幕")
		}
		client = whisperLiveHTTP
		korean = live && cfg.Language == "ko" && health.KoreanWindow == 1
		cfg.BaseURL, cfg.APIKey, cfg.Model = s.url()+"/v1", "", s.model
	} else if cfg.LocalASR {
		return transcribeLocal(ctx, cfg, pcm)
	}
	request := func(verbose bool) (transcription, error) {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		file, err := form.CreateFormFile("file", "speech.wav")
		if err != nil {
			return transcription{}, err
		}
		// Older services and standard JSON fallbacks must receive only the
		// current slice. They would otherwise subtitle the previous line twice.
		if korean && verbose {
			writeWAV(file, slices.Concat(previous, pcm))
			_ = form.WriteField("mylive_ko_left", strconv.Itoa(len(previous)))
		} else {
			writeWAV(file, pcm)
		}
		for _, field := range []struct{ key, value string }{{"model", cfg.Model}, {"language", cfg.Language}} {
			if field.value != "" {
				_ = form.WriteField(field.key, field.value)
			}
		}
		if verbose {
			_ = form.WriteField("response_format", "verbose_json")
			_ = form.WriteField("timestamp_granularities[]", "segment")
		} else {
			_ = form.WriteField("response_format", "json")
		}
		_ = form.Close()
		var reply transcription
		err = endpointRequest(ctx, client, "语音识别", http.MethodPost, cfg.BaseURL, "audio/transcriptions", cfg.APIKey, form.FormDataContentType(), &body, &reply)
		if err == nil && korean && verbose && reply.Korean != nil && reply.Language == "ko" {
			reply.Korean.negotiated = true
		}
		return reply, err
	}
	reply, err := request(true)
	var status endpointStatus
	if errors.As(err, &status) && (status == 400 || status == 422) {
		return request(false)
	}
	return reply, err
}

func (r transcription) cues(chunk media.SubtitlePCM) []Cue {
	var cues []Cue
	if len(r.Segments) == 0 {
		if text := strings.TrimSpace(r.Text); text != "" {
			return []Cue{{Start: chunk.Start, End: chunk.End, Text: text}}
		}
		return nil
	}
	length := chunk.End - chunk.Start
	for _, seg := range r.Segments {
		text := strings.TrimSpace(seg.Text)
		if text == "" || r.noSpeech(seg) || seg.End <= seg.Start || seg.End <= 0 || seg.Start >= length.Seconds() {
			continue
		}
		start := chunk.Start + time.Duration(max(0, seg.Start)*float64(time.Second))
		end := chunk.Start + time.Duration(min(length.Seconds(), seg.End)*float64(time.Second))
		if end > start {
			cues = append(cues, Cue{Start: start, End: end, Text: text})
		}
	}
	return cues
}

func writeWAV(dst io.Writer, pcm []int16) {
	const rate = media.SubtitleSampleRate
	var head [44]byte
	copy(head[0:], "RIFF")
	binary.LittleEndian.PutUint32(head[4:], uint32(36+len(pcm)*2))
	copy(head[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(head[16:], 16)
	binary.LittleEndian.PutUint16(head[20:], 1)
	binary.LittleEndian.PutUint16(head[22:], 1)
	binary.LittleEndian.PutUint32(head[24:], rate)
	binary.LittleEndian.PutUint32(head[28:], rate*2)
	binary.LittleEndian.PutUint16(head[32:], 2)
	binary.LittleEndian.PutUint16(head[34:], 16)
	copy(head[36:], "data")
	binary.LittleEndian.PutUint32(head[40:], uint32(len(pcm)*2))
	_, _ = dst.Write(head[:])
	_ = binary.Write(dst, binary.LittleEndian, pcm)
}

func rms(pcm []int16) float64 {
	if len(pcm) == 0 {
		return 0
	}
	var sum, squares float64
	for _, sample := range pcm {
		v := float64(sample) / 32768
		sum += v
		squares += v * v
	}
	mean := sum / float64(len(pcm))
	return math.Sqrt(max(0, squares/float64(len(pcm))-mean*mean))
}

func hasSpeechEnergy(pcm []int16) bool {
	const frame = media.SubtitleSampleRate / 20
	var audible int
	for len(pcm) > 0 {
		n := min(frame, len(pcm))
		if rms(pcm[:n]) >= 0.004 {
			audible += n
		}
		pcm = pcm[n:]
	}
	return audible >= media.SubtitleSampleRate*120/1000
}

var errEndpointJSON = errors.New("接口返回无法读取的 JSON，请检查接口地址和服务协议")

type endpointStatus int

func (s endpointStatus) Error() string { return fmt.Sprintf("HTTP %d", s) }

func endpointRequest(ctx context.Context, client *http.Client, label, method, base, path, key, contentType string, body io.Reader, reply any) error {
	endpoint, err := endpointURL(base, path)
	if err != nil {
		return fmt.Errorf("%s接口地址无效", label)
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return fmt.Errorf("%s接口地址无效", label)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("%s请求已取消或超时（%w）", label, ctx.Err())
		}
		return fmt.Errorf("无法连接%s接口，请检查地址、服务和代理设置", label)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		hint := "请检查接口地址和模型名"
		switch resp.StatusCode {
		case 401, 403:
			hint = "请检查 API Key 和访问权限"
		case 429:
			hint = "请求受限，请检查额度或稍后重试"
		case 301, 302, 303, 307, 308:
			hint = "请填写服务最终地址"
		}
		return fmt.Errorf("%s接口返回 %w，%s", label, endpointStatus(resp.StatusCode), hint)
	}
	if reply != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(reply); err != nil {
			return fmt.Errorf("%s%w", label, errEndpointJSON)
		}
	}
	return nil
}
