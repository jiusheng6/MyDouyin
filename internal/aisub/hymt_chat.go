package aisub

import (
	"context"
	"strings"
	"sync"
)

// ChatTranslator holds a lease on the same offline Hy-MT3 process as subtitles.
// The owning chat worker closes it after its last Translate call.
type ChatTranslator struct {
	baseURL string
	release func()
}

func NewChatTranslator(ctx context.Context, dir string) (*ChatTranslator, error) {
	base, release, err := acquireHyMT(ctx, dir)
	if err != nil {
		return nil, err
	}
	return &ChatTranslator{baseURL: base, release: release}, nil
}

func (t *ChatTranslator) Close() {
	if t.release != nil {
		t.release()
		t.release, t.baseURL = nil, ""
	}
}

var chatLineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\u2028", " ", "\u2029", " ")

// Translate one comment in isolation. A nil history also keeps the
// speech-specific Korean adapter disabled, even in a shared process.
func (t *ChatTranslator) Translate(ctx context.Context, text string) (string, error) {
	text = chatLineBreaks.Replace(strings.TrimSpace(text))
	if text == "" || ctx.Err() != nil {
		return "", ctx.Err()
	}
	if t.baseURL != "" {
		if zh := koreanChatTranslation(text); zh != "" {
			return zh, nil
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		req, err := hyMTJobs.startChat(ctx)
		if err != nil {
			return "", err
		}
		lines, err := requestHyMT(req, t.baseURL, "zh-CN", nil, []string{text}, false)
		interrupted := req.Err() != nil
		hyMTJobs.finish(true)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err == nil {
			return chatLineBreaks.Replace(lines[0]), nil
		}
		if err == errHyMTIncomplete {
			// An empty or truncated completion affects this one comment only.
			return "", nil
		}
		if !interrupted {
			return "", err
		}
		// Retry a preempted comment just once, within its original deadline.
	}
	return "", context.Canceled
}

// llama-server has one inference slot. Subtitles never wait on chat. Cancel
// an in-flight chat request and keep chat out until all subtitle batches end.
var hyMTJobs hyMTQueue

type hyMTQueue struct {
	sync.Mutex
	subtitles  int
	idle       chan struct{}
	cancelChat context.CancelFunc
}

func (q *hyMTQueue) startSubtitles() {
	q.Lock()
	defer q.Unlock()
	if q.idle == nil {
		q.idle = make(chan struct{})
	}
	q.subtitles++
	if q.cancelChat != nil {
		q.cancelChat()
	}
}

func (q *hyMTQueue) startChat(ctx context.Context) (context.Context, error) {
	for ctx.Err() == nil {
		q.Lock()
		idle := q.idle
		if idle == nil {
			q.idle = make(chan struct{})
			req, cancel := context.WithCancel(ctx)
			q.cancelChat = cancel
			q.Unlock()
			return req, nil
		}
		q.Unlock()
		select {
		case <-idle:
		case <-ctx.Done():
		}
	}
	return nil, ctx.Err()
}

func (q *hyMTQueue) finish(chat bool) {
	q.Lock()
	defer q.Unlock()
	if chat {
		q.cancelChat()
		q.cancelChat = nil
	} else {
		q.subtitles--
	}
	if q.subtitles == 0 && q.cancelChat == nil {
		close(q.idle)
		q.idle = nil
	}
}
