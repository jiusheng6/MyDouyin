//go:build (darwin && !ios) || (linux && !android && !mydouyin_web)

package media

func MPVAvailable() bool              { return false }
func (l *Live) MPVPlayer() *MPVPlayer { return nil }
