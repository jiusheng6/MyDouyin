package app

import (
	"context"
	"testing"
	"time"

	"douyin/internal/aisub"
	livepkg "douyin/internal/live"
)

// Keep the clock and replies under test control. A buffered jobs channel
// stands in for the worker so no model or local server is needed.
func translatedBulletCell(t *testing.T) (*app, *liveCell, *time.Time, *liveChatTranslation) {
	t.Helper()
	if !aisub.LocalSupported() {
		t.Skip("desktop local model unavailable")
	}
	a, cell, now := liveBulletTestCell()
	a.liveChatTranslate, a.aiSub.cfg.HyMTDir = true, "mock"
	m := &liveChatTranslation{
		cell: cell, dir: "mock", jobs: make(chan string, 4), results: make(map[string]string),
	}
	cell.chatTranslation = m
	return a, cell, now, m
}

func TestMyLiveBulletTranslationOff(t *testing.T) {
	a, cell, _ := liveBulletTestCell()
	a.aiSub.cfg.HyMTDir = "mock"
	for i, text := range []string{"와", "안녕하세요"} {
		a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: text})
		if len(cell.bullets) != i+1 || cell.bullets[i].Text != text || len(cell.heldBullets) != 0 {
			t.Fatalf("translation off changed or delayed %q", text)
		}
	}
}

func TestMyLiveBulletTranslationImmediate(t *testing.T) {
	a, cell, _, m := translatedBulletCell(t)
	m.remember("안녕", "你好")
	for i, tc := range []struct{ src, want string }{
		{"와", "哇"}, {"ㅋㅋㅋ", "哈哈哈"}, {"안녕", "你好"}, {"原文", "原文"}, {"🎉", "🎉"},
	} {
		a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: tc.src, Color: 0x123456, Mode: dmModeTop})
		if len(cell.bullets) != i+1 || len(cell.heldBullets) != 0 || len(m.jobs) != 0 {
			t.Fatalf("unnecessary delay for %q", tc.src)
		}
		if b := cell.bullets[i]; b.Text != tc.want || b.Color != 0x123456 || b.Mode != dmModeTop || cell.messages[i].Text != tc.src {
			t.Fatalf("unexpected overlay or drawer for %q: %+v, %+v", tc.src, b, cell.messages[i])
		}
	}
}

func TestMyLiveBulletTranslationTurnOffDuringWait(t *testing.T) {
	a, cell, now, m := translatedBulletCell(t)
	m.remember("hi", "你好")
	for _, text := range []string{"waiting", "와", "hi"} {
		a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: text})
		*now = now.Add(10 * time.Millisecond)
	}
	a.liveChatTranslate = false
	cell.stopChatTranslation()
	a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: "next"})
	if len(cell.bullets) != 4 || len(cell.heldBullets) != 0 {
		t.Fatalf("switching off left queued bullets: %+v", cell.heldBullets)
	}
	for i, b := range cell.bullets {
		if b.Text != cell.messages[i].Text || b.Seq != uint64(i+1) || i > 0 && b.At < cell.bullets[i-1].At {
			t.Fatalf("delayed originals changed or were released out of order: %+v", cell.bullets)
		}
	}
}

func TestMyLiveBulletTranslationNoModelDuringWait(t *testing.T) {
	a, cell, _, m := translatedBulletCell(t)
	a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: "안녕"})
	m.dir = ""
	if wait := a.liveReleaseBullets(cell, m, 0); wait > 0 || len(cell.bullets) != 1 || cell.bullets[0].Text != "안녕" || len(m.jobs) > 0 {
		t.Fatalf("clearing the model should release the original immediately, wait=%v", wait)
	}
}

func TestMyLiveBulletTranslationQueueBound(t *testing.T) {
	a, cell, _, _ := translatedBulletCell(t)
	for range liveMaxCellMessages + 1 {
		a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: "waiting"})
	}
	if len(cell.heldBullets) != liveMaxCellMessages || cell.heldBullets[0].bullet.Seq != 2 {
		t.Fatal("pending translations did not follow the room buffer limit")
	}
	cell.clearBullets()
	if len(cell.heldBullets) != 0 {
		t.Fatal("pending translations survived clearing the overlay")
	}
}

func TestMyLiveBulletTranslationInOrder(t *testing.T) {
	a, cell, now, m := translatedBulletCell(t)
	a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{
		Text: "[SC] hello", SuperChat: true, User: "viewer", PriceCNY: 30,
	})
	*now = now.Add(10 * time.Millisecond)
	a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: "加油"})
	a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: "hello"})
	if len(cell.messages) != 3 || cell.messages[0].Text != "hello" || len(cell.bullets) != 0 {
		t.Fatal("the drawer should be immediate while bullets wait in order")
	}
	for range 2 {
		if left := a.liveReleaseBullets(cell, m, now.Sub(cell.startedAt)); left != liveBulletWait-10*time.Millisecond {
			t.Fatalf("wrong remaining delay: %s", left)
		}
	}
	if !m.busy || len(m.jobs) != 1 || <-m.jobs != "hello" {
		t.Fatal("expected a single request without the Super Chat prefix")
	}
	m.finish("hello", "你\n好", false)
	*now = cell.startedAt.Add(liveBulletWait / 2)
	if left := a.liveReleaseBullets(cell, m, now.Sub(cell.startedAt)); left != 0 || len(cell.bullets) != 3 || len(m.jobs) != 0 {
		t.Fatalf("did not release all cached replies: %v", cell.bullets)
	}
	for i, want := range []string{"[SC ¥30] viewer：你 好", "加油", "你 好"} {
		if b := cell.bullets[i]; b.Text != want || b.Seq != uint64(i+1) || b.At != liveBulletWait/2 {
			t.Fatalf("bullet %d: %+v", i, b)
		}
	}
	if cell.bullets[0].Color != 0xffd43b || cell.messages[0].Text != "hello" {
		t.Fatal("translation lost the Super Chat color or changed the drawer")
	}
}

func TestMyLiveBulletTranslationDeadline(t *testing.T) {
	a, cell, now, m := translatedBulletCell(t)
	a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: "hello"})
	m.busy = true
	if left := a.liveReleaseBullets(cell, m, liveBulletWait-time.Millisecond); left != time.Millisecond || len(cell.bullets) != 0 {
		t.Fatal("released before the deadline")
	}
	*now = cell.startedAt.Add(liveBulletWait)
	if left := a.liveReleaseBullets(cell, m, liveBulletWait); left != 0 || len(cell.bullets) != 1 || cell.bullets[0].Text != "hello" {
		t.Fatal("busy worker delayed an expired bullet")
	}
	before, _ := a.liveCellFly(cell, 640, 360, 0, dmPointer{})
	m.finish("hello", "你好", false)
	*now = now.Add(100 * time.Millisecond)
	a.liveReleaseBullets(cell, m, now.Sub(cell.startedAt))
	after, _ := a.liveCellFly(cell, 640, 360, 0, dmPointer{})
	if len(before) != 1 || len(after) != 1 || before[0].bullet != after[0].bullet || after[0].d.Text != "hello" || after[0].x >= before[0].x {
		t.Fatalf("late reply changed the flying bullet: %+v -> %+v", before, after)
	}
	a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: "hello"})
	if len(cell.bullets) != 2 || cell.bullets[1].Text != "你好" {
		t.Fatal("the next occurrence did not reuse the late reply")
	}
}

func TestMyLiveBulletTranslationBlockWords(t *testing.T) {
	a, cell, now, m := translatedBulletCell(t)
	a.setDanmakuBlock([]string{"SPAM", "广告"})
	m.remember("spam", "别的内容")
	m.remember("promotion", "广告")
	for _, text := range []string{"spam", "promotion", "안녕"} {
		a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{Text: text})
	}
	a.setDanmakuBlock([]string{"spam", "广告", "안녕"})
	m.finish("안녕", "你好", false)
	a.liveReleaseBullets(cell, m, 0)
	*now = now.Add(time.Second)
	if flying, _ := a.liveCellFly(cell, 640, 360, 0, dmPointer{}); len(flying) != 0 || len(cell.messages) != 3 {
		t.Fatalf("overlay filter missed original or translated text, or hid drawer messages: %v", flying)
	}
}

func TestLiveChatTranslationRetryOrderAndLimit(t *testing.T) {
	m := liveChatTranslation{dir: "mock", jobs: make(chan string, 1), results: map[string]string{}}
	items := []liveChatItem{{Text: "older"}, {Text: "recent"}, {Text: "slow"}}
	run := func(want, reply string) {
		t.Helper()
		src := m.next(items, 0, len(items)-1)
		if !m.ready() || src != want {
			t.Fatalf("wanted %q, selected %q", want, src)
		}
		m.submit(nil, src)
		if !m.busy || len(m.jobs) != 1 || <-m.jobs != want {
			t.Fatalf("wrong dispatch for %q", src)
		}
		m.finish(src, reply, false)
	}
	run("slow", "")
	run("recent", "recent")
	items = append(items, liveChatItem{Text: "newest"})
	run("older", "旧的")
	run("newest", "最新")
	run("slow", "慢")
	run("recent", "")
	if src := m.next(items, 0, len(items)-1); src != "" || len(m.retry) != 0 || len(m.order) != len(items) || m.results["slow"] != "慢" {
		t.Fatalf("retry was unbounded or corrupted the cache: next %q, %+v", src, m)
	}
}

func TestLiveChatTranslationSharedViews(t *testing.T) {
	cell := newLiveCell(0)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m := &liveChatTranslation{cell: cell, views: 2, cancel: cancel}
	cell.chatTranslation = m
	drawer, picture := liveTranslationView{model: m}, liveTranslationView{model: m}
	drawer.Close()
	drawer.Close()
	if ctx.Err() != nil || m.views != 1 || cell.chatTranslation != m {
		t.Fatal("closing the drawer released the picture's worker")
	}
	picture.Close()
	if ctx.Err() == nil || cell.chatTranslation != nil {
		t.Fatal("last view kept the translation worker alive")
	}
}
