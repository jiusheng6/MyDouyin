package app

import (
	"bytes"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"douyin/internal/dy"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func newCommentPicTestApp(t *testing.T, imgBytes []byte, imgURL string) (*app, *ui.Tester) {
	t.Helper()
	p := stub("推荐", 1)
	a := withRoots(&app{
		pages:    []*page{p},
		posted:   make(chan func(), 64),
		signedIn: true,
	})
	a.img = newImages(func(rawURL string) ([]byte, error) {
		if rawURL == imgURL || rawURL == imgURL+"?thumb=1" {
			return imgBytes, nil
		}
		return nil, errors.New("not found")
	}, a.post)
	a.sheet = &sheet{
		tab:  sheetTabComments,
		done: true,
		items: []dy.Comment{{
			ID:     "cm98765",
			Author: "测试用户",
			Text:   "看这张图",
			Pics: []dy.CommentPic{{
				Thumb:  imgURL + "?thumb=1",
				Origin: imgURL,
			}},
		}},
	}
	tt := newTester(a)
	tt.Frame()
	waitFor(t, a, tt, func() bool {
		_, ok := tt.Find("查看评论图片")
		return ok
	})
	return a, tt
}

func TestCommentPicContextMenuCopySaveAndOpen1259(t *testing.T) {
	rawPNG := samplePNG(t, 24, 16)
	imgURL := "https://cdn.example.test/comment-pic-1259.png"
	a, tt := newCommentPicTestApp(t, rawPNG, imgURL)

	var copied transfer.Data
	origClip := writeCommentPicClipboard
	t.Cleanup(func() { writeCommentPicClipboard = origClip })
	writeCommentPicClipboard = func(d transfer.Data) error {
		copied = d
		return nil
	}

	var saveOpts mygo.SaveDialogOptions
	savePath := filepath.Join(t.TempDir(), "saved-comment.png")
	origSave := saveCommentPicDialog
	t.Cleanup(func() { saveCommentPicDialog = origSave })
	saveCommentPicDialog = func(opts mygo.SaveDialogOptions) (string, error) {
		saveOpts = opts
		return savePath, nil
	}

	var opened []string
	a.openExternalURL = func(raw string) error {
		opened = append(opened, raw)
		return nil
	}

	// 1. Right-click thumbnail opens menu with expected actions and closes cleanly.
	if err := tt.RightClick("查看评论图片"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu := tt.Menu()
	for _, item := range []string{"查看大图", "复制图片", "图片另存为…", "在浏览器中打开"} {
		found := false
		for _, got := range menu {
			if got == item {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("thumbnail context menu missing %q: %q", item, menu)
		}
	}

	// 2. Right-click -> 复制图片 writes actual decoded PNG bitmap (not URL) to clipboard.
	if err := tt.ChooseMenuItem("复制图片"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, a, tt, func() bool { return tt.HasText("图片已复制") })
	pngBytes, err := copied.Read(transfer.PNG)
	if err != nil || len(pngBytes) == 0 {
		t.Fatalf("clipboard missing PNG representation: err=%v formats=%v", err, copied.Formats())
	}
	decoded, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil || decoded.Bounds().Dx() != 24 || decoded.Bounds().Dy() != 16 {
		t.Fatalf("copied PNG decoded=%v err=%v, want 24x16", decoded, err)
	}
	if _, textErr := copied.Read(transfer.Text); textErr == nil {
		t.Fatal("copied image should not fall back to plain URL text")
	}

	// 3. Right-click -> 图片另存为… saves original bytes with sensible filename and shows Chinese toast.
	a.toast = ""
	if err := tt.RightClick("查看评论图片"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("图片另存为…"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, a, tt, func() bool { return tt.HasText("已保存图片") })
	if !strings.HasPrefix(saveOpts.DefaultPath, "comment-cm98765-1") || !strings.HasSuffix(saveOpts.DefaultPath, ".png") {
		t.Fatalf("DefaultPath = %q, want comment-cm98765-1.png", saveOpts.DefaultPath)
	}
	diskBytes, err := os.ReadFile(savePath)
	if err != nil || !bytes.Equal(diskBytes, rawPNG) {
		t.Fatalf("saved file mismatch: err=%v len=%d", err, len(diskBytes))
	}

	// 4. Right-click -> 在浏览器中打开 launches full URL.
	if err := tt.RightClick("查看评论图片"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("在浏览器中打开"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(opened) != 1 || opened[0] != imgURL {
		t.Fatalf("opened URLs = %v, want [%s]", opened, imgURL)
	}

	// 5. Right-click -> 查看大图 opens preview; preview right-click shows 查看原评论 and closes back to comments.
	if err := tt.RightClick("查看评论图片"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("查看大图"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.picViewer.open || !a.picViewer.fromComment {
		t.Fatalf("picViewer not opened from comment: open=%v fromComment=%v", a.picViewer.open, a.picViewer.fromComment)
	}
	if err := tt.RightClick("切换图片缩放"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	previewMenu := tt.Menu()
	for _, item := range []string{"复制图片", "图片另存为…", "在浏览器中打开", "查看原评论"} {
		found := false
		for _, got := range previewMenu {
			if got == item {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("preview context menu missing %q: %q", item, previewMenu)
		}
	}
	if err := tt.ChooseMenuItem("查看原评论"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.picViewer.open {
		t.Fatal("查看原评论 did not close image preview")
	}

	// 6. Save failure surfaces clear Chinese failure toast.
	a.toast = ""
	saveCommentPicDialog = func(mygo.SaveDialogOptions) (string, error) {
		return "", errors.New("disk full")
	}
	if err := tt.RightClick("查看评论图片"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("图片另存为…"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, a, tt, func() bool { return tt.HasText("保存失败：disk full") })
}

func TestCommentComposerPasteClipboardImage1259(t *testing.T) {
	rawPNG := samplePNG(t, 32, 20)
	a, tt := newCommentPicTestApp(t, rawPNG, "https://cdn.example.test/thumb.png")

	origImg := readClipboardImage
	origFiles := readClipboardFiles
	t.Cleanup(func() {
		readClipboardImage = origImg
		readClipboardFiles = origFiles
	})

	// Focus Douyin comment input.
	if err := tt.Click("评论内容"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// 1. Ctrl+V / Cmd+V with raw bitmap PNG on clipboard attaches pending image.
	readClipboardFiles = func() ([]string, error) { return nil, nil }
	readClipboardImage = func() []byte { return rawPNG }
	tt.SetClipboard("")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if a.sheet.draft.image == nil || a.sheet.draft.image.fileName != "clipboard.png" || !a.sheet.draft.image.pasted {
		t.Fatalf("raw clipboard image paste failed: %+v err=%q", a.sheet.draft.image, a.sheet.draft.err)
	}

	// 2. Ctrl+V / Cmd+V when clipboard has BOTH image bitmap AND image URL text still attaches image (Windows browser Copy Image).
	a.sheet.draft.image = nil
	tt.SetClipboard("https://example.test/copied-from-browser.png")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if a.sheet.draft.image == nil || a.sheet.draft.buf.String() != "" {
		t.Fatalf("image+URL paste: image=%v text=%q", a.sheet.draft.image, a.sheet.draft.buf.String())
	}

	// 3. Ctrl+V / Cmd+V when clipboard contains a copied local image file (Explorer CF_HDROP) attaches file with original name.
	a.sheet.draft.image = nil
	imgPath := filepath.Join(t.TempDir(), "meme.png")
	if err := os.WriteFile(imgPath, rawPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	readClipboardImage = func() []byte { return nil }
	readClipboardFiles = func() ([]string, error) { return []string{imgPath}, nil }
	tt.SetClipboard("")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if a.sheet.draft.image == nil || a.sheet.draft.image.fileName != "meme.png" {
		t.Fatalf("file-list clipboard image paste failed: %+v err=%q", a.sheet.draft.image, a.sheet.draft.err)
	}

	// 4. Plain text paste still inserts text normally when clipboard has no image file.
	a.sheet.draft.image = nil
	readClipboardFiles = func() ([]string, error) { return nil, nil }
	readClipboardImage = func() []byte { return nil }
	tt.SetClipboard("普通文字评论")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if a.sheet.draft.image != nil || a.sheet.draft.buf.String() != "普通文字评论" {
		t.Fatalf("plain text paste: image=%v text=%q", a.sheet.draft.image, a.sheet.draft.buf.String())
	}
}
