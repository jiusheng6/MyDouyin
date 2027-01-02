package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/dy"
)

// savedNames has the save dialog keep each picture under its default name, or
// cancel while *cancel, and returns the names offered.
func savedNames(t *testing.T, cancel *bool) *[]string {
	t.Helper()
	dir := t.TempDir()
	var names []string
	orig := saveCommentPicDialog
	t.Cleanup(func() { saveCommentPicDialog = orig })
	saveCommentPicDialog = func(opts mygo.SaveDialogOptions) (string, error) {
		names = append(names, opts.DefaultPath)
		if *cancel {
			return "", nil
		}
		return filepath.Join(dir, opts.DefaultPath), nil
	}
	return &names
}

// #2035: the pictures of B 站's comments are saved under the video's title,
// numbered on, each with its own extension.
func TestBiliCommentPicturesSaveUnderTheVideosTitle2035(t *testing.T) {
	var cancel bool
	names := savedNames(t, &cancel)
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 64)})
	b := &biliApp{img: newImages(func(string) ([]byte, error) { return samplePNG(t, 8, 8), nil }, a.post)}
	bp := &biliPlayer{video: bili.Video{Title: `猫/狗: "谁"更*可爱?`}, comments: newBiliCommentFeed(1)}
	comments := []bili.Comment{
		{RPID: 1, Pictures: []bili.CommentPicture{{URL: "https://i0.hdslb.com/bfs/a.jpg"}, {URL: "https://i0.hdslb.com/bfs/b.webp"}}},
		{RPID: 2, Pictures: []bili.CommentPicture{{URL: "https://i0.hdslb.com/bfs/c.png"}}},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		for _, cm := range comments {
			a.biliCommentPictures(c, b, bp.commentPanel(), cm)
		}
		a.picViewerDialogFor(c, &a.picViewer, nil, func(msg string) { a.toast = msg })
	}, 1100, 760)
	tt.Frame()
	save := func() {
		t.Helper()
		a.toast = ""
		if err := tt.RightClick("切换图片缩放"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.ChooseMenuItem("图片另存为…"); err != nil {
			t.Fatal(err)
		}
		waitFor(t, a, tt, func() bool { return !a.picViewer.saving })
	}
	if err := tt.Click("查看评论图片"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	save()
	a.picViewer.idx = 1
	tt.Frame()
	cancel = true // takes no number
	save()
	cancel = false
	save()
	a.picViewer.open = false
	tt.Frame()
	a.picViewer.show(b.img, []dy.CommentPic{{Origin: comments[1].Pictures[0].URL}}, 0)
	a.picViewer.title = bp.commentPanel().title
	tt.Frame()
	save()
	want := []string{"猫_狗_ _谁_更_可爱__评论图1.jpg", "猫_狗_ _谁_更_可爱__评论图2.webp", "猫_狗_ _谁_更_可爱__评论图2.webp", "猫_狗_ _谁_更_可爱__评论图3.png"}
	if got := strings.Join(*names, "\n"); got != strings.Join(want, "\n") {
		t.Fatalf("names offered:\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}

func TestDouyinCommentPictureTakesTheVideosTitle2035(t *testing.T) {
	var cancel bool
	names := savedNames(t, &cancel)
	a, tt := newCommentPicTestApp(t, samplePNG(t, 8, 8), "https://cdn.example.test/2035.png")
	a.sheet.v.Desc = "看海\n#旅行"
	tt.Frame()
	for range 2 {
		if err := tt.RightClick("查看评论图片"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.ChooseMenuItem("图片另存为…"); err != nil {
			t.Fatal(err)
		}
		waitFor(t, a, tt, func() bool { return !a.picViewer.saving })
	}
	if got := strings.Join(*names, " | "); got != "看海 #旅行_评论图1.png | 看海 #旅行_评论图2.png" {
		t.Fatalf("names offered: %s", got)
	}
}

func TestCommentPicNames2035(t *testing.T) {
	t.Parallel()
	a := &app{}
	if got := a.commentPicName("", "", 0).stem; !regexp.MustCompile(`^comment_\d{8}_\d{6}$`).MatchString(got) {
		t.Errorf("without a title or a comment: %q", got)
	}
	if got := a.commentPicName("", "77", 2).stem; got != "comment-77-3" {
		t.Errorf("without a title: %q", got)
	}
	if got := a.commentPicName("CON", "", 0).stem; got != "_CON_评论图1" {
		t.Errorf("a Windows device name: %q", got)
	}
	long := a.commentPicName(strings.Repeat("长", 300), "", 0).stem
	if n := utf8.RuneCountInString(long); n > 60 || len(long)+len(".webp") > 255 {
		t.Errorf("a long title gives %d runes, %d bytes", n, len(long))
	}
	if err := os.WriteFile(filepath.Join(t.TempDir(), long+".webp"), nil, 0o600); err != nil {
		t.Error(err)
	}
}
