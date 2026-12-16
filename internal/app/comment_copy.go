package app

import "github.com/egoist/mygo/ui"

func init() {
	enText["复制评论"] = "Copy comment"
	enText["右键复制评论"] = "Right-click to copy"
	enText["带昵称复制"] = "Copy with name"
	enText["复制昵称"] = "Copy name"
	enText["送出 %s ×%d"] = "Sent %s ×%d"
}

// Copy the source text rather than the painted line. The latter includes
// badge levels and replaces inline emoji with object placeholders.
func commentCopyMenu(c *ui.Context, author, body string) func(*ui.Menu) {
	return func(m *ui.Menu) {
		if m.Item(tl("复制评论")).Chosen() {
			c.WriteClipboard(body)
		}
		if author != "" {
			if m.Item(tl("带昵称复制")).Chosen() {
				c.WriteClipboard(author + "：" + body)
			}
			if m.Item(tl("复制昵称")).Chosen() {
				c.WriteClipboard(author)
			}
		}
		m.Separator()
		m.EditItems()
	}
}
