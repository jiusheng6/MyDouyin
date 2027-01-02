package app

import (
	"context"
	"slices"
	"testing"
	"time"

	livepkg "douyin/internal/live"
)

func settlePandaAggregate(t *testing.T, env *myLiveTestEnv) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for env.a.ml.checking {
		select {
		case fn := <-env.a.posted:
			fn()
		case <-deadline:
			t.Fatal("aggregate poll did not complete")
		}
	}
	env.settle()
}

func TestMyLivePandaAggregateFollows(t *testing.T) {
	const p = livepkg.PlatformPandaLive
	env := newMyLiveTestEnv(t)
	a, b := env.a, env.backend
	b.pandaNick = "Viewer"
	b.pandaFollows = func(_ context.Context, page int) ([]livepkg.SearchRoom, bool, error) {
		if page == 1 {
			return []livepkg.SearchRoom{{Platform: p, RoomID: "offline", State: livepkg.StateOffline}}, true, nil
		}
		return []livepkg.SearchRoom{
			{Platform: p, RoomID: "stage", Anchor: "Stage", State: livepkg.StateLive},
			{Platform: p, RoomID: "encore", Anchor: "Encore", State: livepkg.StateLive, IsAdult: true, StartedAt: env.clock.Add(-135 * time.Minute)},
		}, false, nil
	}
	a.switchMode(modeLive)
	l := a.ml
	if !a.liveWantsStatusPoll(l) {
		t.Fatal("PandaLive alone should enable the aggregate poll")
	}
	settlePandaAggregate(t, env)
	if l.platformFilter != "" || l.discoverOpen || len(l.follows.List()) != 0 {
		t.Fatal("account poll changed current view or wrote local subscriptions")
	}
	local, account := liveChannelIDs(l.filteredChannels())
	if len(local) != 0 || !slices.Equal(account, []string{"pandalive:stage", "pandalive:encore"}) {
		t.Fatalf("initial aggregate: local=%v account=%v", local, account)
	}
	for _, text := range []string{"Stage", "Encore", "2h15m", "19+", "账号关注", "开播 2/2"} {
		if !env.tt.HasText(text) {
			t.Fatalf("aggregate sidebar lacks %q", text)
		}
	}

	// A manually added subscription wins even when the ID casing differs.
	if _, _, err := l.follows.Add(livepkg.Channel{Platform: p, RoomID: "STAGE", Name: "Local alias", RemarkLocked: true}); err != nil {
		t.Fatal(err)
	}
	a.liveRefreshStatuses()
	settlePandaAggregate(t, env)
	local, account = liveChannelIDs(l.filteredChannels())
	if !slices.Equal(local, []string{"pandalive:STAGE"}) || !slices.Equal(account, []string{"pandalive:encore"}) {
		t.Fatalf("after subscription: local=%v account=%v", local, account)
	}
	if n, total := l.liveCounts(); n != 2 || total != 2 {
		t.Fatalf("duplicate counted: %d/%d", n, total)
	}
	a.liveFilterPlatform(p)
	env.settle()
	l.leaveDiscover() // 本地订阅
	env.settle()
	if rooms := l.pandaLocalRooms(); len(rooms) != 1 || rooms[0].Anchor != "Local alias" || env.tt.HasText("Encore") {
		t.Fatalf("website follows leaked into local subscriptions: %+v", rooms)
	}
	a.liveFilterPlatform("")
	b.SignOutPandaLive()
	a.liveRefreshPandaRooms()
	settlePandaAggregate(t, env)
	local, account = liveChannelIDs(l.filteredChannels())
	if !slices.Equal(local, []string{"pandalive:STAGE"}) || len(account) != 0 || !env.tt.HasText("Local alias") {
		t.Fatalf("sign-out lost the local subscription or kept website follows: local=%v account=%v", local, account)
	}
}

func TestMyLivePandaAggregateRemoteAccountChange(t *testing.T) {
	const p = livepkg.PlatformPandaLive
	env := newMyLiveTestEnv(t)
	a, b := env.a, env.backend
	a.switchMode(modeLive)
	env.settle()
	l := a.ml
	if a.liveWantsStatusPoll(l) {
		t.Fatal("unexpected poll for a guest without subscriptions")
	}
	// The account and verification belong to the gateway. The desktop
	// backend stays signed out throughout this test.
	l.pandaRemote = remotePandaAccount{enabled: true, name: "First", verified: true}
	b.pandaFollows = func(context.Context, int) ([]livepkg.SearchRoom, bool, error) {
		return []livepkg.SearchRoom{{Platform: p, RoomID: "old", Anchor: "Previous", State: livepkg.StateLive, IsAdult: true}}, false, nil
	}
	a.liveRefreshPandaRooms()
	settlePandaAggregate(t, env)
	if !a.liveWantsStatusPoll(l) || !env.tt.HasText("Previous") || len(l.filteredChannels()) != 1 {
		t.Fatal("remote-only verified account was ignored")
	}
	old := l.filteredChannels()[0]
	l.pandaRemote.name, l.pandaRemote.verified = "Second", false
	b.pandaFollows = func(context.Context, int) ([]livepkg.SearchRoom, bool, error) {
		return []livepkg.SearchRoom{
			{Platform: p, RoomID: "new", Anchor: "Current", State: livepkg.StateLive},
			{Platform: p, RoomID: "adult", Anchor: "Restricted", State: livepkg.StateLive, IsAdult: true},
		}, false, nil
	}
	a.liveRefreshPandaRooms()
	if _, ok := l.roomStatus(old); ok || len(l.filteredChannels()) != 0 {
		t.Fatal("previous account still visible while loading its replacement")
	}
	settlePandaAggregate(t, env)
	if len(l.filteredChannels()) != 1 || !env.tt.HasText("Current") || env.tt.HasText("Previous") || env.tt.HasText("Restricted") {
		t.Fatalf("wrong account or permissions after switch: %+v", l.filteredChannels())
	}
	b.pandaFollows = func(context.Context, int) ([]livepkg.SearchRoom, bool, error) {
		return nil, false, nil
	}
	env.advance(liveStatusPollEvery)
	settlePandaAggregate(t, env)
	if len(l.filteredChannels()) != 0 || env.tt.HasText("Current") {
		t.Fatal("periodic refresh retained an offline room")
	}
	l.pandaRemote.name = ""
	a.liveRefreshPandaRooms()
	settlePandaAggregate(t, env)
	if a.liveWantsStatusPoll(l) || len(l.follows.List()) != 0 {
		t.Fatal("sign-out should stop polling without creating subscriptions")
	}
}
