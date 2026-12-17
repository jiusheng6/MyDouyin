package app

import (
	"strings"
	"testing"
	"time"

	livepkg "douyin/internal/live"
)

func liveBulletTestCell() (*app, *liveCell, *time.Time) {
	now := time.Unix(1234, 0)
	a := &app{ml: &liveApp{danmakuOn: true}, now: func() time.Time { return now }}
	cell := newLiveCell(0)
	cell.platform = livepkg.PlatformPandaLive
	return a, cell, &now
}

func TestMyLiveBulletSingleLine(t *testing.T) {
	a, cell, now := liveBulletTestCell()
	const body = "欢迎\r\n안녕하세요\t👩‍💻\u2028直播"
	a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: body, Color: 0xff8800})
	*now = now.Add(time.Second)
	flying, _ := a.liveCellFly(cell, 640, 360, 0, dmPointer{})
	if len(flying) != 1 || flying[0].d.Text != "欢迎 안녕하세요 👩‍💻 直播" || flying[0].bullet.Color != 0xff8800 {
		t.Fatalf("multiline message must fit one scrolling lane: %+v", flying)
	}
	if cell.messages[0].Text != body {
		t.Fatalf("overlay changed chat body: %q", cell.messages[0].Text)
	}
}

func TestMyLiveBulletResize(t *testing.T) {
	a, cell, now := liveBulletTestCell()
	const text = "你好안녕하세요"
	a.dmMergeOff = true
	a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: text})
	tw := a.danmakuText(text).w
	gap := time.Duration(float64(flight)*float64(tw+dmGap)/float64(960+tw)) + 50*time.Millisecond
	*now = now.Add(gap)
	a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: text})
	*now = now.Add(time.Second)
	wide, _ := a.liveCellFly(cell, 960, 360, 0, dmPointer{})
	if len(wide) != 2 || wide[0].y != wide[1].y || wide[0].x+tw+dmGap > wide[1].x {
		t.Fatalf("expected both messages to fit the same wide lane: %+v", wide)
	}
	narrow, _ := a.liveCellFly(cell, 240, 360, 0, dmPointer{})
	if len(narrow) != 2 || narrow[0].y == narrow[1].y {
		t.Fatalf("opening chat should separate overlapping messages: %+v", narrow)
	}
}

func TestMyLiveBulletSharedRows(t *testing.T) {
	a, cell, now := liveBulletTestCell()
	a.dmStyle.Area = 1
	for _, msg := range []livepkg.DanmakuMsg{
		{Text: "滚动", Mode: dmModeScroll}, {Text: "上", Mode: dmModeTop},
		{Text: "下", Mode: dmModeBottom}, {Text: "拥挤", Mode: dmModeScroll},
	} {
		a.liveDeliverDanmakuForCell(cell, msg)
	}
	*now = now.Add(3 * time.Second)
	const height = 2*dmTop + 3*dmLaneH
	flying, _ := a.liveCellFly(cell, 480, height, 0, dmPointer{})
	if len(flying) != 3 {
		t.Fatalf("expected three distinct physical lanes: %+v", flying)
	}
	seen := map[float32]bool{}
	for _, fl := range flying {
		if seen[fl.y] || fl.y < dmTop || fl.y+dmLaneH > height-dmTop {
			t.Fatalf("pin and scrolling lanes collided: %+v", flying)
		}
		seen[fl.y] = true
	}
}

func TestMyLiveBulletWidePin(t *testing.T) {
	a, cell, now := liveBulletTestCell()
	text := strings.Repeat("안녕直播", 6)
	a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: text, Mode: dmModeTop})
	*now = now.Add(time.Second)
	narrow, _ := a.liveCellFly(cell, 180, 320, 0, dmPointer{})
	if len(narrow) != 1 || dmEffectiveMode(narrow[0].bullet.Mode) != 0 || narrow[0].d.Text != text {
		t.Fatalf("oversized pin should scroll intact: %+v", narrow)
	}
	wide, _ := a.liveCellFly(cell, 1280, 320, 0, dmPointer{})
	if len(wide) != 1 || wide[0].bullet.Mode != dmModeTop || wide[0].x <= 0 {
		t.Fatalf("original pin should fit after enlarging pane: %+v", wide)
	}
}

func TestMyLiveBulletSmallPane(t *testing.T) {
	a, cell, now := liveBulletTestCell()
	a.setDanmakuBlock([]string{"屏蔽"})
	a.dmStyle = danmakuStyle{Size: 32, Area: 0.25, Speed: 1.5}
	// A separate live window keeps its own clock when a VOD is playing fast.
	a.mode = modeDouyin
	a.speeds[modeDouyin] = 2
	for _, text := range []string{"屏蔽", "加油", "加油", "下一条"} {
		a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: text})
	}
	*now = now.Add(time.Second)
	flying, _ := a.liveCellFly(cell, 240, 110, 0, dmPointer{})
	if len(flying) != 1 || flying[0].n != 2 || flying[0].d.Text != "加油" || cell.dm.flight != a.dmRealFlight() {
		t.Fatalf("small pane should respect the display area, filtering, merging and speed: %+v", flying)
	}
}
