package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"douyin/internal/hub"
	"douyin/internal/plugin"
)

func TestPluginGalleryImageDownloadAndSaveAs1271(t *testing.T) {
	dlDir := coverTestDir(t)
	env := newPluginTestEnv(t)
	t.Cleanup(func() { hub.UnregisterSource("xhsphoto") })

	img1 := pngBytes(12, 16)
	img2 := makeJPEG(16, 12)

	_, err := env.a.applyInstalledBundle(plugin.Bundle{
		ID:           "xhsphoto",
		ManifestJSON: []byte(`{"id":"xhsphoto","version":"1.0.0","name":"MyXHS","label":"小红书","layout":"waterfall","group":"video_community","entry":"plugin.ts","capabilities":["home","detail"],"channels":[{"id":"home","title":"发现","kind":"grid"}]}`),
		Files: map[string][]byte{"plugin.ts": []byte(`
            const card = {id:"note1", title:"海边日落", actors:["阿橘"], content_kind:"gallery"};
            export function homeFeed() {
                return {sections:[{id:"feed", title:"发现", cards:[card]}]};
            }
            export function browseCatalog() {
                return {cards:[card], page:1, has_more:false};
            }
            export function detail() {
                return {
                    card,
                    description:"夏天的晚风",
                    images:[
                        {url:"https://ci.xiaohongshu.com/img1", width:1080, height:1440},
                        {url:"https://ci.xiaohongshu.com/img2", width:1440, height:1080}
                    ]
                };
            }`)},
	})
	if err != nil {
		t.Fatal(err)
	}

	env.a.switchMode(pluginMode("xhsphoto"))
	t.Cleanup(env.a.pluginsClose)
	tt := env.tt
	env.wait(t, "card visible", func() bool { return tt.HasText("海边日落") })

	p := env.a.activePlugin()
	p.img = newImages(func(u string) ([]byte, error) {
		if strings.HasSuffix(u, "img2") {
			return img2, nil
		}
		return img1, nil
	}, env.a.post)

	if err := tt.Click("海边日落"); err != nil {
		t.Fatalf("open photo note: %v", err)
	}
	env.wait(t, "gallery actions visible", func() bool {
		return tt.HasText("下载图片") && tt.HasText("另存为…") && tt.HasText("下载全部")
	})

	// 1. Download current image directly to Downloads.
	if err := tt.Click("下载图片"); err != nil {
		t.Fatalf("click 下载图片: %v", err)
	}
	drainPostedUntil(t, env.a, 3*time.Second, func() bool {
		return strings.Contains(env.a.toast, "已保存图片")
	})
	singlePath := filepath.Join(dlDir, "小红书-阿橘-海边日落-01.png")
	got1, err := os.ReadFile(singlePath)
	if err != nil || !bytes.Equal(got1, img1) {
		t.Fatalf("single download %s: err=%v len=%d", singlePath, err, len(got1))
	}

	// 2. Save As current image to custom destination chosen by dialog.
	saveAsDst := filepath.Join(t.TempDir(), "custom-sunset.png")
	origDialog := pluginSaveImageDialogFn
	t.Cleanup(func() { pluginSaveImageDialogFn = origDialog })
	var dialogDefault string
	pluginSaveImageDialogFn = func(opts mygo.SaveDialogOptions) (string, error) {
		dialogDefault = opts.DefaultPath
		return saveAsDst, nil
	}
	env.a.toast = ""
	if err := tt.Click("另存为…"); err != nil {
		t.Fatalf("click 另存为…: %v", err)
	}
	drainPostedUntil(t, env.a, 3*time.Second, func() bool {
		return strings.Contains(env.a.toast, "已保存图片")
	})
	if !strings.HasSuffix(dialogDefault, "小红书-阿橘-海边日落-01.png") {
		t.Fatalf("dialog DefaultPath = %q", dialogDefault)
	}
	gotSaveAs, err := os.ReadFile(saveAsDst)
	if err != nil || !bytes.Equal(gotSaveAs, img1) {
		t.Fatalf("save-as file %s: err=%v len=%d", saveAsDst, err, len(gotSaveAs))
	}

	// 3. Download all images in the photo note into a folder.
	env.a.toast = ""
	if err := tt.Click("下载全部"); err != nil {
		t.Fatalf("click 下载全部: %v", err)
	}
	drainPostedUntil(t, env.a, 3*time.Second, func() bool {
		return strings.Contains(env.a.toast, "已保存 2 张图片")
	})
	albumDir := filepath.Join(dlDir, "小红书-阿橘-海边日落")
	for name, want := range map[string][]byte{"01.png": img1, "02.jpg": img2} {
		data, rerr := os.ReadFile(filepath.Join(albumDir, name))
		if rerr != nil || !bytes.Equal(data, want) {
			t.Fatalf("album %s: err=%v len=%d", name, rerr, len(data))
		}
	}
}
