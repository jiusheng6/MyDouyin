package app

import "github.com/egoist/mygo/ui"

func init() {
	enText["CPU 软解"] = "CPU decoding"
	enText["GPU 硬解"] = "GPU decoding"
}

// decoderLabel uses the active decoder reported by mpv. The user's preference
// may differ after a fallback, and an empty reading is not a software decode.
func decoderLabel(decoder string) string {
	switch decoder {
	case "":
		return "—"
	case "no":
		return tl("CPU 软解")
	default:
		return tl("GPU 硬解") + " · " + decoder
	}
}

// Read only the engine's last published status, even in a grid of live rooms.
func playerDecoder(vp videoPlayer) string {
	if s, ok := vp.(*streamPlayer); ok && s != nil && !s.closed {
		if engine, ok := s.engine.(interface{ Decoder() string }); ok {
			return engine.Decoder()
		}
	}
	return ""
}

// Keep the button's usual size and accessibility label, even on narrow bars.
func playbackButton(c *ui.Context, icon *ui.SVG, size float32, color ui.Color, label string, vp videoPlayer) ui.Element {
	b := iconButton(c, icon, size, color, label)
	if b.Hovered() {
		if decoder := playerDecoder(vp); decoder != "" {
			return b.Tooltip(rawStr(tl(label) + " · " + decoderLabel(decoder)))
		}
	}
	return b.Tooltip(tl(label))
}
