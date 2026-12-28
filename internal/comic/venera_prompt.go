package comic

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

const maxPromptNotices = 64

// ErrPromptNotFound is returned when replying to an unknown or already closed prompt ID.
var ErrPromptNotFound = errors.New("comic: prompt not found")

// PromptRequest describes a blocking UI prompt requested by a Venera source script
// via UI.showInputDialog or UI.showSelectDialog.
type PromptRequest struct {
	ID           string    `json:"id"`
	SourceKey    string    `json:"sourceKey"`
	SourceName   string    `json:"sourceName,omitempty"`
	Kind         string    `json:"kind"` // "input" | "select"
	Title        string    `json:"title"`
	Message      string    `json:"message,omitempty"`
	ImageDataURL string    `json:"imageDataUrl,omitempty"`
	Options      []string  `json:"options,omitempty"`
	InitialIndex int       `json:"initialIndex,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

// PromptNotice describes a non-blocking message emitted by UI.showMessage or UI.showDialog.
type PromptNotice struct {
	ID        string    `json:"id"`
	SourceKey string    `json:"sourceKey,omitempty"`
	Title     string    `json:"title,omitempty"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"createdAt"`
}

// PromptReply carries the user's answer to a pending PromptRequest.
type PromptReply struct {
	Cancelled bool   `json:"cancelled,omitempty"`
	Value     string `json:"value,omitempty"`
	Index     int    `json:"index,omitempty"`
}

type pendingPrompt struct {
	req     PromptRequest
	replyCh chan PromptReply
}

// PromptBroker coordinates interactive JS UI prompts and non-blocking notices
// across all installed comic sources.
type PromptBroker struct {
	mu      sync.Mutex
	seq     uint64
	pending map[string]*pendingPrompt
	order   []string
	notices []PromptNotice
}

// NewPromptBroker creates an initialized PromptBroker.
func NewPromptBroker() *PromptBroker {
	return &PromptBroker{
		pending: make(map[string]*pendingPrompt),
	}
}

// Ask publishes req to Pending() and blocks until Respond, CancelForSource, or ctx.Done().
func (b *PromptBroker) Ask(ctx context.Context, req PromptRequest) (PromptReply, error) {
	if b == nil {
		return PromptReply{Cancelled: true}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return PromptReply{Cancelled: true}, err
	}

	b.mu.Lock()
	b.seq++
	id := fmt.Sprintf("prompt-%d", b.seq)
	req.ID = id
	if req.CreatedAt.IsZero() {
		req.CreatedAt = time.Now().UTC()
	}
	req.Options = slices.Clone(req.Options)
	entry := &pendingPrompt{
		req:     req,
		replyCh: make(chan PromptReply, 1),
	}
	if b.pending == nil {
		b.pending = make(map[string]*pendingPrompt)
	}
	b.pending[id] = entry
	b.order = append(b.order, id)
	b.mu.Unlock()

	select {
	case reply := <-entry.replyCh:
		b.removePending(id)
		return reply, nil
	case <-ctx.Done():
		b.removePending(id)
		return PromptReply{Cancelled: true}, ctx.Err()
	}
}

func (b *PromptBroker) removePending(id string) {
	b.mu.Lock()
	delete(b.pending, id)
	b.order = slices.DeleteFunc(b.order, func(k string) bool { return k == id })
	b.mu.Unlock()
}

// Pending returns a snapshot of all currently waiting PromptRequests in FIFO order.
func (b *PromptBroker) Pending() []PromptRequest {
	if b == nil {
		return []PromptRequest{}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]PromptRequest, 0, len(b.order))
	for _, id := range b.order {
		if entry := b.pending[id]; entry != nil {
			cp := entry.req
			cp.Options = slices.Clone(entry.req.Options)
			out = append(out, cp)
		}
	}
	return out
}

// Respond delivers a user reply to the pending prompt identified by id.
func (b *PromptBroker) Respond(id string, reply PromptReply) error {
	if b == nil {
		return ErrPromptNotFound
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrPromptNotFound
	}
	b.mu.Lock()
	entry, ok := b.pending[id]
	if ok {
		delete(b.pending, id)
		b.order = slices.DeleteFunc(b.order, func(k string) bool { return k == id })
	}
	b.mu.Unlock()
	if !ok {
		return fmt.Errorf("%w: %s", ErrPromptNotFound, id)
	}
	select {
	case entry.replyCh <- reply:
	default:
	}
	return nil
}

// CancelForSource cancels all pending prompts for sourceKey (or all sources if sourceKey == "").
func (b *PromptBroker) CancelForSource(sourceKey string) {
	if b == nil {
		return
	}
	sourceKey = strings.TrimSpace(sourceKey)
	b.mu.Lock()
	var cancelled []*pendingPrompt
	kept := b.order[:0]
	for _, id := range b.order {
		entry := b.pending[id]
		if entry == nil {
			continue
		}
		if sourceKey == "" || entry.req.SourceKey == sourceKey {
			delete(b.pending, id)
			cancelled = append(cancelled, entry)
		} else {
			kept = append(kept, id)
		}
	}
	b.order = kept
	b.mu.Unlock()

	for _, entry := range cancelled {
		select {
		case entry.replyCh <- PromptReply{Cancelled: true}:
		default:
		}
	}
}

// PushNotice records a non-blocking message or dialog notice.
func (b *PromptBroker) PushNotice(sourceKey, title, message string) PromptNotice {
	if b == nil {
		return PromptNotice{}
	}
	title = strings.TrimSpace(title)
	message = strings.TrimSpace(message)
	if title == "" && message == "" {
		return PromptNotice{}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seq++
	n := PromptNotice{
		ID:        fmt.Sprintf("notice-%d", b.seq),
		SourceKey: strings.TrimSpace(sourceKey),
		Title:     title,
		Message:   message,
		CreatedAt: time.Now().UTC(),
	}
	b.notices = append(b.notices, n)
	if len(b.notices) > maxPromptNotices {
		b.notices = b.notices[len(b.notices)-maxPromptNotices:]
	}
	return n
}

// PeekNotices returns a copy of all queued notices without removing them.
func (b *PromptBroker) PeekNotices() []PromptNotice {
	if b == nil {
		return []PromptNotice{}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]PromptNotice, len(b.notices))
	copy(out, b.notices)
	return out
}

// DrainNotices removes and returns queued notices for sourceKey (or all notices when sourceKey == "").
func (b *PromptBroker) DrainNotices(sourceKey string) []PromptNotice {
	if b == nil {
		return []PromptNotice{}
	}
	sourceKey = strings.TrimSpace(sourceKey)
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.notices) == 0 {
		return []PromptNotice{}
	}
	if sourceKey == "" {
		out := make([]PromptNotice, len(b.notices))
		copy(out, b.notices)
		b.notices = nil
		return out
	}
	out := make([]PromptNotice, 0)
	kept := b.notices[:0]
	for _, n := range b.notices {
		if n.SourceKey == sourceKey {
			out = append(out, n)
		} else {
			kept = append(kept, n)
		}
	}
	b.notices = kept
	return out
}
