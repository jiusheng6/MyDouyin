package app

// stageWheel is what the plain wheel does over 抖音's and TikTok's
// picture (#972): step to another video, turn the sound up or down, or
// one on each half of the picture. Held Alt does the other of the two
// where the pointer is. Ctrl/⌘ + wheel still zooms (#484, #965), and
// what lies outside the picture, as the comments, scrolls as it did.
type stageWheel string

type stageWheelAxis uint8

const (
	stageWheelHorizontal stageWheelAxis = iota
	stageWheelVertical
)

const (
	stageWheelVideo      stageWheel = "" // the default, as before #972
	stageWheelVolume     stageWheel = "volume"
	stageWheelLeftVideo  stageWheel = "leftVideo"  // left half steps, right half the sound
	stageWheelLeftVolume stageWheel = "leftVolume" // left half the sound, right half steps
	stageWheelTopVideo   stageWheel = "topVideo"   // top half steps, bottom half the sound (#1647)
	stageWheelTopVolume  stageWheel = "topVolume"  // top half the sound, bottom half steps (#1647)
)

// stageWheels are the choices in 设置. The first and second halves are
// left/right for horizontal choices and top/bottom for vertical choices.
var stageWheels = []struct {
	wheel               stageWheel
	label               string
	firstVol, secondVol bool
	axis                stageWheelAxis
}{
	{stageWheelVideo, "切换视频", false, false, stageWheelHorizontal},
	{stageWheelVolume, "调节音量", true, true, stageWheelHorizontal},
	{stageWheelLeftVideo, "左切视频 / 右调音量", false, true, stageWheelHorizontal},
	{stageWheelLeftVolume, "左调音量 / 右切视频", true, false, stageWheelHorizontal},
	{stageWheelTopVideo, "上切视频 / 下调音量", false, true, stageWheelVertical},
	{stageWheelTopVolume, "上调音量 / 下切视频", true, false, stageWheelVertical},
}

// parseStageWheel reads a saved choice; anything else is the default.
func parseStageWheel(s string) stageWheel {
	for _, w := range stageWheels {
		if string(w.wheel) == s {
			return w.wheel
		}
	}
	return stageWheelVideo
}

func (w stageWheel) label() string {
	for _, sw := range stageWheels {
		if sw.wheel == w {
			return sw.label
		}
	}
	return stageWheels[0].label
}

// volumeAt reports whether a horizontal wheel turn at x across a picture
// turns the sound rather than stepping videos, alt held or not. It remains a
// small helper for tests and callers that only deal with horizontal choices.
func (w stageWheel) volumeAt(x, width float32, alt bool) bool {
	for _, sw := range stageWheels {
		if sw.wheel == w {
			return (x < width/2 && sw.firstVol || x >= width/2 && sw.secondVol) != alt
		}
	}
	return alt
}

// volumeAtPoint reports whether a wheel turn at a point in the picture turns
// the sound. Vertical choices split at the picture's horizontal middle.
func (w stageWheel) volumeAtPoint(x, width, y, height float32, alt bool) bool {
	for _, sw := range stageWheels {
		if sw.wheel != w {
			continue
		}
		first := x < width/2
		if sw.axis == stageWheelVertical {
			first = y < height/2
		}
		return (first && sw.firstVol || !first && sw.secondVol) != alt
	}
	return alt
}
