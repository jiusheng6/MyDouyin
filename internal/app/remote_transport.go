package app

import (
	"sync"
	"time"

	"douyin/internal/live/pandalive"
	"douyin/internal/remotejp"
)

type nativeRemoteClient = remotejp.Client

// A settings change publishes an immutable set of clients to background
// tasks. Switching a single platform never tears down an unrelated player.
type nativeRemoteState struct {
	mu      sync.RWMutex
	origin  string
	clients map[remoteTarget]*nativeRemoteClient
}

func (a *app) configureNativeRemote() {
	if a.win == nil {
		return
	}
	n := &a.remote.native
	origin := a.remote.options.origin()
	clients := make(map[remoteTarget]*nativeRemoteClient)
	n.mu.RLock()
	old, prev := n.clients, n.origin
	n.mu.RUnlock()
	for _, t := range remoteTargets {
		if !a.remoteEnabled(t) {
			continue
		}
		if c := old[t]; c != nil && origin == prev {
			c.Forget()
			clients[t] = c
		} else if origin != "" {
			clients[t] = remotejp.New(origin, remotejp.SessionSource(origin, remoteSession(origin)))
		} else {
			clients[t] = remotejp.New("", func() (string, error) { return "", remotejp.ErrLogin })
		}
	}
	n.mu.Lock()
	n.origin, n.clients = origin, clients
	n.mu.Unlock()
	for t, c := range old {
		if c != clients[t] {
			// Let the outgoing player send DELETE for its server-side session.
			time.AfterFunc(5*time.Second, c.Close)
		}
	}
}

func (a *app) nativeTransport(t remoteTarget) *nativeRemoteClient {
	n := &a.remote.native
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.clients[t]
}

func (a *app) remotePandaTransport() pandalive.RemoteTransport {
	if c := a.nativeTransport(remotePanda); c != nil {
		return c
	}
	return nil
}
func (a *app) closeNativeRemote() {
	n := &a.remote.native
	n.mu.Lock()
	old := n.clients
	n.clients = nil
	n.mu.Unlock()
	for _, c := range old {
		c.Close()
	}
}
