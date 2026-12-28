package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"douyin/internal/plugin"
)

type fakeBoardNotePlugin struct {
	fakeNotePlugin
	boards     []plugin.CollectionBoard
	boardsErr  error
	boardSaves []string
}

func (f *fakeBoardNotePlugin) CollectionBoards(context.Context) ([]plugin.CollectionBoard, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.boardsErr != nil {
		return nil, f.boardsErr
	}
	return append([]plugin.CollectionBoard(nil), f.boards...), nil
}

func (f *fakeBoardNotePlugin) CollectToBoard(_ context.Context, workID, boardID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.boardSaves = append(f.boardSaves, fmt.Sprintf("%s->%s", workID, boardID))
	return nil
}

func setupXHSBoardTest(t *testing.T, fake *fakeBoardNotePlugin) (*pluginTestEnv, *pluginApp) {
	t.Helper()
	env := newPluginTestEnv(t)
	b, ok := plugin.BuiltinBundle("xhs")
	if !ok {
		t.Fatal("missing xhs bundle")
	}
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	env.a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	env.tt.SetSize(1600, 1000)
	env.a.switchMode(pluginMode("xhs"))
	p := env.a.activePlugin()
	env.wait(t, "notes", func() bool { return env.tt.HasText("home笔记0") })
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "n1", Title: "不敢细想", ContentKind: plugin.ContentKindGallery})
	env.wait(t, "note page", func() bool { return env.tt.HasText("作者小红") && env.tt.HasText("332") })
	return env, p
}

func TestXHSNoteCollectToCustomBoardAndUncollect(t *testing.T) {
	t.Parallel()
	fake := &fakeBoardNotePlugin{
		boards: []plugin.CollectionBoard{
			{ID: "b-travel", Name: "旅行攻略", Count: 18},
			{ID: "b-outfit", Name: "穿搭灵感", Count: 7},
		},
	}
	fake.signedIn = true
	env, p := setupXHSBoardTest(t, fake)

	env.wait(t, "boards loaded", func() bool { return p.wf.boardsLoaded && len(p.wf.boards) == 2 })

	// Click collect button -> board picker opens with default + custom boards.
	if err := env.tt.Click("收藏"); err != nil {
		t.Fatalf("click 收藏: %v", err)
	}
	env.tt.Frame()
	for _, want := range []string{"选择收藏夹", "默认收藏", "旅行攻略", "穿搭灵感"} {
		if !env.tt.HasText(want) {
			t.Fatalf("board picker missing %q: %q", want, env.tt.Texts())
		}
	}

	// Pick custom board "旅行攻略" -> saves to that board, marks collected, shows toast.
	if err := env.tt.Click("旅行攻略"); err != nil {
		t.Fatalf("click 旅行攻略: %v", err)
	}
	env.wait(t, "saved to board", func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return len(fake.boardSaves) == 1 && !p.noteState("n1", nil).busy[plugin.InteractCollect]
	})
	if got := fake.boardSaves[0]; got != "n1->b-travel" {
		t.Fatalf("boardSaves = %v, want [n1->b-travel]", fake.boardSaves)
	}
	st := p.noteState("n1", nil)
	if !st.social.Collected || st.social.Collects != 333 {
		t.Fatalf("social after board collect = %+v, want Collected=true Collects=333", st.social)
	}
	if p.wf.boardPickWork != "" {
		t.Fatalf("board picker should close after save, got %q", p.wf.boardPickWork)
	}
	if !env.tt.HasText("已收藏到「旅行攻略」") {
		t.Fatalf("missing toast 已收藏到「旅行攻略」: %q", env.tt.Texts())
	}

	// Clicking collect again while already collected uncollects cleanly.
	if err := env.tt.Click("收藏"); err != nil {
		t.Fatalf("click 收藏 to uncollect: %v", err)
	}
	env.wait(t, "uncollected", func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return len(fake.acts) == 1 && !st.busy[plugin.InteractCollect]
	})
	if fake.acts[0] != "n1/collect/false" || st.social.Collected || st.social.Collects != 332 {
		t.Fatalf("after uncollect acts=%v social=%+v", fake.acts, st.social)
	}
}

func TestXHSNoteCollectFallsBackToDefaultWhenBoardsFailOrEmpty(t *testing.T) {
	t.Parallel()
	fake := &fakeBoardNotePlugin{
		boardsErr: errors.New("board api failed"),
	}
	fake.signedIn = true
	env, p := setupXHSBoardTest(t, fake)

	env.wait(t, "boards load settled", func() bool { return p.wf.boardsLoaded && !p.wf.boardsBusy })

	// When board listing fails (or returns empty), clicking 收藏 falls back immediately to default collect.
	if err := env.tt.Click("收藏"); err != nil {
		t.Fatalf("click 收藏 fallback: %v", err)
	}
	env.wait(t, "fallback collect done", func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return len(fake.acts) == 1 && !p.noteState("n1", nil).busy[plugin.InteractCollect]
	})
	if fake.acts[0] != "n1/collect/true" {
		t.Fatalf("fallback acts = %v, want [n1/collect/true]", fake.acts)
	}
	if p.wf.boardPickWork != "" {
		t.Fatalf("picker should stay closed on fallback, got %q", p.wf.boardPickWork)
	}
}
