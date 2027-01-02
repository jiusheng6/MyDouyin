package core

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"douyin/internal/plugin"
)

type authStub struct {
	plugin.BaseInstance
	mu        sync.Mutex
	calls     int
	answer    func(n int, ctx context.Context) (plugin.AuthInfo, error)
	imported  []string
	logouts   int
	onLogout  func()
	importErr error
}

func (s *authStub) AuthStatus(ctx context.Context) (plugin.AuthInfo, error) {
	s.mu.Lock()
	s.calls++
	n := s.calls
	s.mu.Unlock()
	return s.answer(n, ctx)
}

func (s *authStub) ImportCookie(raw string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.importErr != nil {
		return s.importErr
	}
	s.imported = append(s.imported, raw)
	return nil
}

func (s *authStub) Logout(context.Context) error {
	s.mu.Lock()
	s.logouts++
	s.mu.Unlock()
	if s.onLogout != nil {
		s.onLogout()
	}
	return nil
}

func (s *authStub) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func newAuthTestMode(s *authStub) *pluginMode {
	s.M = plugin.Manifest{ID: "demo", Capabilities: []string{plugin.CapCookieAuth}}
	return &pluginMode{
		mode:         "demo",
		inst:         s,
		bundles:      newAdaptCache[pluginWorkBundle](4),
		danmaku:      newAdaptCache[[]plugin.DanmakuItem](4),
		activePlays:  map[string]pluginPlayMeta{},
		playSessions: map[string]*pluginPlaySession{},
	}
}

// The grace survives a probe that failed (e.g. a challenge it could not
// answer), while an explicit signed_in:false answer signs out at once.
func TestPluginAuthGraceOnlyForErrorsAndClearedByExplicitFalse(t *testing.T) {
	s := &authStub{}
	s.answer = func(n int, _ context.Context) (plugin.AuthInfo, error) {
		switch n {
		case 1:
			return plugin.AuthInfo{SignedIn: true}, nil
		case 2:
			return plugin.AuthInfo{}, errors.New("probe could not be answered")
		case 3:
			return plugin.AuthInfo{SignedIn: false}, nil
		default:
			return plugin.AuthInfo{}, errors.New("still unavailable")
		}
	}
	p := newAuthTestMode(s)
	ctx := context.Background()
	if !p.Auth(ctx).SignedIn {
		t.Fatal("first confirmed sign-in must count")
	}
	if !p.Auth(ctx).SignedIn {
		t.Fatal("a probe that errored must keep the recent confirmed sign-in")
	}
	if p.Auth(ctx).SignedIn {
		t.Fatal("an explicit signed_in:false must sign out immediately")
	}
	if p.Auth(ctx).SignedIn {
		t.Fatal("after an explicit sign-out an unavailable probe must not sign back in")
	}
}

// A probe that started before Logout must not write its old successful answer
// back into the grace after the logout cleared it.
func TestPluginLogoutBlocksOlderProbeFromRestoringGrace(t *testing.T) {
	s := &authStub{}
	entered := make(chan struct{})
	release := make(chan struct{})
	s.answer = func(n int, _ context.Context) (plugin.AuthInfo, error) {
		switch n {
		case 1:
			return plugin.AuthInfo{SignedIn: true}, nil
		case 2:
			close(entered)
			<-release
			return plugin.AuthInfo{SignedIn: true}, nil
		default:
			return plugin.AuthInfo{}, errors.New("after logout")
		}
	}
	p := newAuthTestMode(s)
	ctx := context.Background()
	if !p.Auth(ctx).SignedIn {
		t.Fatal("first confirmed sign-in must count")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.Auth(ctx)
	}()
	<-entered
	if err := p.Logout(ctx); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	close(release)
	<-done
	if p.Auth(ctx).SignedIn {
		t.Fatal("a probe started before logout must not restore the grace")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.logouts != 1 {
		t.Fatalf("logout calls = %d, want 1", s.logouts)
	}
}

// ImportAuth probes once after importing; the HTTP layer already retries a
// challenge, so a signed-out plugin is not asked again and again.
func TestImportAuthProbesOnceAfterFreshCookies(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer plugin.AuthInfo
		wantIn bool
	}{
		{"signed in", plugin.AuthInfo{SignedIn: true}, true},
		{"explicitly signed out", plugin.AuthInfo{SignedIn: false}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &authStub{}
			s.answer = func(int, context.Context) (plugin.AuthInfo, error) { return tc.answer, nil }
			p := newAuthTestMode(s)
			st, err := p.ImportAuth(context.Background(), []byte(`[{"name":"sid","value":"1"}]`))
			if err != nil {
				t.Fatalf("ImportAuth: %v", err)
			}
			if st.SignedIn != tc.wantIn {
				t.Fatalf("SignedIn = %v, want %v", st.SignedIn, tc.wantIn)
			}
			if got := s.count(); got != 1 {
				t.Fatalf("AuthStatus calls = %d, want 1", got)
			}
			if len(s.imported) != 1 || s.imported[0] != "sid=1" {
				t.Fatalf("imported cookies = %v, want [sid=1]", s.imported)
			}
		})
	}
}

func TestPluginAuthGraceExpires(t *testing.T) {
	var g pluginAuthGrace
	now := time.Now()
	gen := g.snapshot()
	g.cache(gen, now)
	if !g.active(gen, now.Add(pluginAuthGraceWindow-time.Second)) {
		t.Fatal("grace should still be active within its window")
	}
	if g.active(gen, now.Add(pluginAuthGraceWindow+time.Second)) {
		t.Fatal("grace should expire after its window")
	}
}

// A probe that starts once Logout has begun, but before the plugin has dropped
// its cookies, still sees the old login: it must not bring the grace back.
func TestPluginLogoutBlocksProbeDuringLogout(t *testing.T) {
	s := &authStub{}
	s.answer = func(n int, _ context.Context) (plugin.AuthInfo, error) {
		if n == 1 {
			return plugin.AuthInfo{SignedIn: true}, nil
		}
		return plugin.AuthInfo{}, errors.New("after logout")
	}
	p := newAuthTestMode(s)
	ctx := context.Background()
	s.onLogout = func() { p.Auth(ctx) }
	if err := p.Logout(ctx); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if p.Auth(ctx).SignedIn {
		t.Fatal("a probe during logout must not restore the grace")
	}
}
