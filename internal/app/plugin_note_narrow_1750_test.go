package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/hub"
	"douyin/internal/plugin"
)

// #1750: in a split pane too narrow for both, a note's picture or video goes
// above its text at the pane's whole width, and back beside it once there is
// room. Saves the frames to $NOTE_SHOT when set.
func TestNoteStacksInANarrowPane1750(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	t.Cleanup(func() { hub.UnregisterSource("narrownotes") })
	_, err := a.applyInstalledBundle(plugin.Bundle{
		ID: "narrownotes",
		ManifestJSON: []byte(`{"id":"narrownotes","version":"1.0.0","name":"MyXHS","label":"小红书","layout":"waterfall","group":"video_community","entry":"plugin.ts",
			"capabilities":["home","detail","interact"],"channels":[{"id":"home","title":"发现","kind":"grid"}]}`),
		Files: map[string][]byte{"plugin.ts": []byte(`
            const cards = [
                {id:"pics", title:"老楼装电梯", content_kind:"gallery"},
                {id:"film", title:"施工现场"}
            ];
            export function homeFeed() { return {sections:[{id:"feed", title:"发现", cards}]}; }
            export function browseCatalog() { return {cards, page:1, has_more:false}; }
            export function interact() {}
            export function resolveEpisode(id: string) { return {url:"https://example.org/" + id}; }
            export function detail(id: string) {
                const social = {author_id:"u", author_name:"电梯师傅", likes:109, collects:81, comments:316};
                const out: any = {card: cards.find(c => c.id === id), description: "行内人都懂：技术不难，难在签字。\n".repeat(30), social};
                if (id === "pics") out.images = [{url:"https://example.org/1"}, {url:"https://example.org/2"}];
                else out.episodes = [{id:"film", title:"正片"}];
                return out;
            }`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.switchMode(pluginMode("narrownotes"))
	env.wait(t, "the notes", func() bool { return tt.HasText("老楼装电梯") })
	p := a.activePlugin()
	p.img = newImages(func(string) ([]byte, error) { return pngBytes(600, 800), nil }, a.post)

	shot := func(name string) {
		dir := os.Getenv("NOTE_SHOT")
		if dir == "" {
			return
		}
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	split := func(on bool) {
		a.split.on, a.split.side, a.split.percent = on, modeHongguo, 50
		for range 3 {
			tt.Frame()
		}
	}
	for _, card := range []string{"老楼装电梯", "施工现场"} { // pictures, then a video
		tt.SetSize(1380, 820)
		split(false)
		if err := tt.Click(card); err != nil {
			t.Fatal(err)
		}
		env.wait(t, "the note", func() bool { return tt.HasText("电梯师傅") && tt.HasText("109") })
		if card == "老楼装电梯" {
			env.wait(t, "the picture", func() bool { return !tt.HasText("图片载入中…") })
		}
		tt.Advance(4 * time.Second)
		for _, at := range []struct {
			name    string
			split   bool
			w       int
			stacked bool
		}{{"wide", false, 1380, false}, {"split", true, 1380, true}, {"least", true, 960, true}, {"back", false, 960, false}} {
			tt.SetSize(at.w, 820)
			split(at.split)
			shot(fmt.Sprintf("%s-%s", card, at.name))
			closing, ok := tt.Find("关闭")
			follow, ok2 := tt.Find("关注")
			if _, ok3 := tt.Find("赞"); !ok || !ok2 || !ok3 {
				t.Fatalf("%s %s: a control is missing: %q", card, at.name, tt.Texts())
			}
			if stacked := follow.Y > closing.Y+pluginNoteStageMinH/2; stacked != at.stacked {
				t.Errorf("%s %s: the text under the picture is %v, want %v", card, at.name, stacked, at.stacked)
			}
			if picture, ok := tt.Find("查看原图"); ok && at.stacked && picture.X+picture.W < follow.X+follow.W {
				t.Errorf("%s: picture %+v is narrower than the pane, 关注 at %+v", at.name, picture, follow)
			}
		}
		split(false)
		if err := tt.Click("关闭"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
}
