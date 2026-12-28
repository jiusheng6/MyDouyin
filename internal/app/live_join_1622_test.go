package app

import (
	"testing"

	"github.com/egoist/mygo"

	"douyin/internal/dy"
	"douyin/internal/hub"
	livepkg "douyin/internal/live"
	"douyin/internal/live/livehub"
)

// The signed-in account joins the Douyin room on show, and leaves it for a
// guest as 无痕模式 is switched on for Douyin (#1622).
func TestLiveRoomJoinsOutsideIncognito1622(t *testing.T) {
	t.Parallel()
	p := stub("直播", 1)
	p.list[0].v.Live = &dy.Live{WebRID: "123", RoomID: "456"}
	a := withRoots(&app{pages: []*page{p}, signedIn: true})
	a.hub, _ = hub.OpenLog("")
	t.Cleanup(a.closeLiveRoom)
	sync := func() *liveRoomView {
		a.win = &mygo.Window{}
		a.syncLiveRoom(p) // with no client, it starts no reader
		a.win = nil
		return a.liveChat
	}
	joined := sync()
	if !joined.signedIn || joined.private || sync() != joined {
		t.Fatalf("signedIn %v, private %v, want the account in the room, once", joined.signedIn, joined.private)
	}
	a.setIncognitoFor(hub.Douyin, true)
	if guest := sync(); guest == joined || !guest.private || !guest.signedIn {
		t.Fatalf("无痕模式: same room view %v, private %v, signedIn %v", guest == joined, guest.private, guest.signedIn)
	}
	a.setIncognitoFor(hub.Douyin, false)
	if sync().private {
		t.Fatal("the account did not come back")
	}
}

func TestMyLiveIncognitoReconnectsDouyin1622(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	a := env.a
	var cfg livehub.Config
	a.newLiveService = func(c livehub.Config, _ *livehub.Hub) liveService { cfg = c; return env.backend }
	a.switchMode(modeLive)
	env.settle()
	a.liveOpenRoomInSlot(0, livepkg.PlatformDouyin, "123", "", "", "", "")
	a.liveOpenRoomInSlot(1, livepkg.PlatformHuya, "456", "", "", "", "")
	env.settle()
	if !cfg.DouyinJoins() {
		t.Fatal("the account does not join rooms by default")
	}
	douyin, huya := a.ml.cells[0].wsGen, a.ml.cells[1].wsGen
	a.setIncognitoFor(hub.Live, true)
	env.settle()
	if cfg.DouyinJoins() || a.ml.cells[0].wsGen == douyin || !a.ml.cells[0].wsOnline {
		t.Fatalf("无痕模式: joins %v, reconnected %v, online %v", cfg.DouyinJoins(), a.ml.cells[0].wsGen != douyin, a.ml.cells[0].wsOnline)
	}
	if a.ml.cells[1].wsGen != huya {
		t.Fatal("虎牙 was reconnected too")
	}
}
