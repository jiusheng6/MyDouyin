package app

import (
	"fmt"
	"image/png"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

const readme1786 = "<h1 align=\"center\">MyGitHub <b>插件</b></h1>\n" +
	"<p align=\"center\"><a href=\"https://github.com/x\"><img src=\"https://img.example/badge.png\" alt=\"build\" width=\"90\"></a></p>\n" +
	"<script>alert('坏')</script><!-- 注释 -->\n\n" +
	"支持 **粗体**、*斜体*、***粗斜***、~~删除~~ 和 `a <b> **c**`，见 [文档](https://docs.example/a_(b) \"t\")、[规范][gfm]、https://bare.example/x 。\n" +
	"snake_case_name 与 2 * 3 * 4 不变，[危险](javascript:alert(1)) 只剩文字。\n\n" +
	"[gfm]: https://github.github.com/gfm/\n\n" +
	"## 安装\n\n1. 下载\n2. 运行：\n   ```bash\n   go run .  # <script>留着</script>\n       --flag\n   ```\n3. 完成\n\n" +
	"- 一级\n  - 二级\n    - 三级\n- [x] 做完\n- [ ] 待办\n\n" +
	"> [!WARNING]\n> 小心 **这里**\n\n> 普通引用\n> 第二行\n\n---\n\n" +
	"| 名称 | 数量 | 备注 |\n|:---|---:|:-:|\n| 甲 `a\\|b` | 12 | 居中 |\n| 乙 | 3 | [链接](https://t.example) |\n\n" +
	"#### 小标题\n\n末段 &amp; 结束\n"

// mdDump is blocks in short, for a test to compare.
func mdDump(blocks []mdBlock) string {
	spans := func(text []mdSpan) string {
		var b strings.Builder
		for _, sp := range text {
			s := sp.text
			for _, m := range []struct {
				on   bool
				mark string
			}{{sp.code, "`"}, {sp.strike, "~"}, {sp.italic, "/"}, {sp.bold, "*"}} {
				if m.on {
					s = m.mark + s + m.mark
				}
			}
			if sp.img != "" {
				s = "!" + s + "(" + sp.img + ")"
			}
			if sp.href != "" {
				s = "[" + s + "](" + sp.href + ")"
			}
			b.WriteString(s)
		}
		return b.String()
	}
	var out []string
	for _, b := range blocks {
		switch b.kind {
		case mdParagraph:
			out = append(out, "p "+spans(b.text))
		case mdHeading:
			out = append(out, fmt.Sprintf("h%d %s", b.level, spans(b.text)))
		case mdCode:
			out = append(out, fmt.Sprintf("code %q", b.code))
		case mdRule:
			out = append(out, "rule")
		case mdQuote:
			out = append(out, "quote"+b.alert+" {"+mdDump(b.kids)+"}")
		case mdList:
			for _, it := range b.items {
				mark := it.marker
				if it.task {
					mark = fmt.Sprint(it.checked)
				}
				out = append(out, "li "+mark+" {"+mdDump(it.blocks)+"}")
			}
		case mdTable:
			for _, row := range b.rows {
				var cells []string
				for _, cell := range row {
					cells = append(cells, spans(cell))
				}
				out = append(out, "row "+strings.Join(cells, " | "))
			}
		}
	}
	return strings.Join(out, "\n")
}

func TestMarkdownBlocks1786(t *testing.T) {
	want := strings.Join([]string{
		"h1 *MyGitHub 插件*",
		"p [!build(https://img.example/badge.png)](https://github.com/x)",
		"p 支持 *粗体*、/斜体/、*/粗斜/*、~删除~ 和 `a <b> **c**`，见 [文档](https://docs.example/a_(b))、[规范](https://github.github.com/gfm/)、[https://bare.example/x](https://bare.example/x) 。 snake_case_name 与 2 * 3 * 4 不变，危险 只剩文字。",
		"h2 *安装*",
		"li 1. {p 下载}",
		`li 2. {p 运行：` + "\n" + `code "go run .  # <script>留着</script>\n    --flag"}`,
		"li 3. {p 完成}",
		"li • {p 一级\nli • {p 二级\nli • {p 三级}}}",
		"li true {p 做完}",
		"li false {p 待办}",
		"quoteWARNING {p 小心 *这里*}",
		"quote {p 普通引用 第二行}",
		"rule",
		"row *名称* | *数量* | *备注*",
		"row 甲 `a|b` | 12 | 居中",
		"row 乙 | 3 | [链接](https://t.example)",
		"h4 *小标题*",
		"p 末段 & 结束",
	}, "\n")
	if got := mdDump(parseMarkdown(readme1786)); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A chapter with format "markdown" shows it; one without shows its paragraphs
// as they are, marks and all.
func TestChapterMarkdown1786(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 64)})
	p := &pluginApp{id: "github"}
	raw := testPNGBytes(t, 90, 20)
	p.img = newImages(func(string) ([]byte, error) { return raw, nil }, a.post)
	ch := &plugin.ChapterContent{Paragraphs: []string{"**回退**"}, Markdown: readme1786}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(700).Height(1240).Padding(20).Background(pal.raised).Children(func() { a.pluginFeedChapterContent(c, p, "ch", ch, 660) })
	}, 700, 1240)
	tt.Frame()
	if !tt.HasText("**回退**") || tt.HasText("警告") {
		t.Fatalf("plain chapter: %q", tt.Texts())
	}
	ch.Format = "markdown"
	for range 20 {
		tt.Frame()
		select {
		case fn := <-a.posted:
			fn()
		default:
		}
	}
	if !tt.HasText("警告") || !tt.HasText("完成") || tt.HasText("**回退**") {
		t.Fatalf("markdown chapter: %q", tt.Texts())
	}
	if out := os.Getenv("MD_PNG"); out != "" {
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}
