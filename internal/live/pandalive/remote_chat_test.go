package pandalive

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"douyin/internal/live"
)

type remoteChatFixture struct {
	RemoteTransport
	dial func(func([]byte)) error
}

func (f remoteChatFixture) WebSocket(_ context.Context, _ string, onMessage func([]byte)) error {
	return f.dial(onMessage)
}

type chatNetworkError struct{ error }

func (e chatNetworkError) Retryable() bool { return true }
func (e chatNetworkError) Unwrap() error   { return e.error }

func TestRemoteChatReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var status []bool
		ctx := live.WithDanmakuStatus(t.Context(), func(up bool, _ error) { status = append(status, up) })
		var messages []string
		var attempts []int
		start := time.Now()
		lost := fmt.Errorf("relay: %w", chatNetworkError{errors.New("disconnected")})
		p := NewRemote(remoteChatFixture{dial: func(emit func([]byte)) error {
			attempts = append(attempts, int(time.Since(start)/time.Second))
			switch len(attempts) {
			case 1:
				emit(nil)
				emit([]byte(`{"text":"before"}`))
				return lost
			case 2:
				return lost // the next dial fails before the handshake
			case 3:
				emit(nil)
				emit([]byte(`{"text":"after"}`))
				time.Sleep(time.Minute)
				return lost
			default:
				emit(nil)
				return nil
			}
		}})
		defer p.Close()
		err := p.ConnectDanmaku(ctx, "host123", func(m live.DanmakuMsg) { messages = append(messages, m.Text) })
		if err != nil || !slices.Equal(attempts, []int{0, 1, 3, 64}) ||
			!slices.Equal(messages, []string{"before", "after"}) ||
			!slices.Equal(status, []bool{false, true, false, false, false, true, false, false, false}) {
			t.Fatalf("attempts=%v messages=%v status=%v err=%v", attempts, messages, status, err)
		}
	})
}

func TestRemoteChatStopsRetrying(t *testing.T) {
	lost := chatNetworkError{errors.New("disconnected")}
	login := errors.New("login required")
	for _, tc := range []struct {
		name        string
		handshake   bool
		first, next error
		calls       int
		elapsed     time.Duration
	}{
		{"initial dial failed", false, lost, lost, 1, 0},
		{"normal close", true, nil, nil, 1, 0},
		{"login expired", true, lost, login, 2, time.Second},
		{"canceled", true, chatNetworkError{context.Canceled}, nil, 1, 0},
		{"short connections", true, lost, lost, 7, 61 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start, calls := time.Now(), 0
				p := NewRemote(remoteChatFixture{dial: func(emit func([]byte)) error {
					calls++
					if calls > tc.calls {
						t.Fatal("unexpected reconnect")
					}
					if tc.handshake && (calls == 1 || tc.next == lost) {
						emit(nil)
					}
					if calls == 1 {
						return tc.first
					}
					return tc.next
				}})
				defer p.Close()
				want := tc.first
				if tc.calls > 1 {
					want = tc.next
				}
				if err := p.ConnectDanmaku(t.Context(), "host123", nil); !errors.Is(err, want) || calls != tc.calls || time.Since(start) != tc.elapsed {
					t.Fatalf("calls=%d elapsed=%v err=%v", calls, time.Since(start), err)
				}
			})
		})
	}
}

func TestRemoteChatCancelBackoff(t *testing.T) {
	for _, action := range []string{"room closed", "route changed"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				calls := 0
				p := NewRemote(remoteChatFixture{dial: func(emit func([]byte)) error {
					calls++
					emit(nil)
					return chatNetworkError{errors.New("disconnected")}
				}})
				defer p.Close()
				done := make(chan error, 1)
				go func() { done <- p.ConnectDanmaku(ctx, "host123", nil) }()
				time.Sleep(500 * time.Millisecond)
				now := time.Now()
				if action == "room closed" {
					cancel()
				} else {
					p.Close()
				}
				if err := <-done; !errors.Is(err, context.Canceled) || calls != 1 || time.Since(now) != 0 {
					t.Fatalf("calls=%d delay=%v err=%v", calls, time.Since(now), err)
				}
			})
		})
	}
}

type chatImageTransport struct {
	remoteChatFixture
	paths []string
	fail  bool
}

func (f *chatImageTransport) LocalURL(path string) (string, error) {
	f.paths = append(f.paths, path)
	if f.fail {
		return "", errors.New("unavailable")
	}
	return "http://127.0.0.1:2345/local" + path, nil
}

func TestRemoteChatImagesOnlyUseGateway(t *testing.T) {
	const face = "https://cdn.pandalive.co.kr/face.jpg?a=1&b=2"
	const icon = "https://cdn.pandalive.co.kr/level.png"
	gateway := func(raw string) string { return "/api/v1/image?source=live&url=" + url.QueryEscape(raw) }
	for _, tc := range []struct {
		name, avatar, badgeIcon string
		fail, valid             bool
	}{
		{"CDN", face, icon, false, true},
		{"relative", gateway(face), gateway(icon), false, true},
		{"bad source", strings.Replace(gateway(face), "source=live", "source=bili", 1), gateway("https://cdn.pandalive.co.kr.invalid/a"), false, false},
		{"unsafe", "http://127.0.0.1:8888/local", gateway("http://127.0.0.1/img"), false, false},
		{"wrong endpoint", "/media/face.jpg", "https://example.org" + gateway(icon), false, false},
		{"ambiguous", gateway(face) + "&url=other", gateway(icon) + "&source=other", false, false},
		{"transport unavailable", face, icon, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &chatImageTransport{fail: tc.fail}
			f.dial = func(emit func([]byte)) error {
				emit([]byte(fmt.Sprintf(`{"text":"hello","avatar":%q,"badge":"VIP","badgeIcon":%q}`, tc.avatar, tc.badgeIcon)))
				return nil
			}
			p := NewRemote(f)
			defer p.Close()
			var got live.DanmakuMsg
			err := p.ConnectDanmaku(t.Context(), "host123", func(msg live.DanmakuMsg) { got = msg })
			if err != nil || got.Text != "hello" || got.Author == nil || len(got.Author.Badges) != 1 || got.Author.Badges[0].Label != "VIP" {
				t.Fatalf("lost message or badge: %+v, %v", got, err)
			}
			var wantPaths []string
			if tc.valid {
				wantPaths = []string{gateway(face), gateway(icon)}
			}
			if !slices.Equal(f.paths, wantPaths) {
				t.Errorf("relay paths %q, want %q", f.paths, wantPaths)
			}
			var wantAvatar, wantIcon string
			if tc.valid && !tc.fail {
				wantAvatar = "http://127.0.0.1:2345/local" + gateway(face)
				wantIcon = "http://127.0.0.1:2345/local" + gateway(icon)
			}
			if got.Author.Avatar != wantAvatar || got.Author.Badges[0].Icon != wantIcon {
				t.Fatalf("images escaped the gateway or were omitted: %+v", got.Author)
			}
		})
	}
}
