package webclient_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// mediaHarness mounts the real static/media.js on a minimal DOM: the codec
// support the browser reports and what the <video> element decodes come
// from the scenario, and the script prints the error the viewer sees.
const mediaHarness = `
class Elem {
  constructor(tag) { Object.assign(this, { tag, attrs: {}, dataset: {}, listeners: {}, children: [], hidden: false, textContent: '' }) }
  addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn) }
  emit(type) { for (const fn of this.listeners[type] || []) fn({}) }
  setAttribute(k, v) { this.attrs[k] = v }
  removeAttribute(k) { delete this.attrs[k] }
  append(...c) { this.children.push(...c) }
  replaceChildren(...c) { this.children = c }
}
class Media extends Elem {
  paused = true; videoWidth = 0; played = { length: 0 }; src = ''
  canPlayType(type) { return scenario.canPlay(type) }
  play() { this.paused = false; return Promise.resolve() }
  pause() { this.paused = true }
  load() {}
}
globalThis.document = { createElement: tag => tag === 'video' || tag === 'audio' ? new Media(tag) : new Elem(tag) }
const scenario = JSON.parse(process.argv[2])
scenario.canPlay = type => scenario.hevc && type.includes('hvc1') ? 'maybe' : ''
const { mountMedia } = await import('./media.js')
const stage = new Elem('div'), video = new Media('video')
mountMedia(stage, video, { videoCodec: scenario.codec, streamUrl: '/media/ep.mp4', streamType: 'progressive' }, 0, new AbortController().signal)
await new Promise(r => setTimeout(r))
if (video.src) {
  video.videoWidth = scenario.width
  video.played = { length: 1, start: () => 0, end: () => 3 }
  video.emit('timeupdate')
}
const error = stage.children.find(c => c.attrs.class === 'media-error')
console.log(JSON.stringify({ loaded: !!video.src, playing: !video.paused, error: error.textContent }))
`

func TestHEVCWithoutDecoderSaysSo(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	for _, name := range []string{"media.js", "ui.js"} {
		b, err := os.ReadFile(filepath.Join("static", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, b := range map[string]string{"package.json": `{"type":"module"}`, "harness.js": mediaHarness} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const hevcHint = "当前浏览器无法解码 HEVC（H.265）视频，只能听到声音、看不到画面。Windows 请安装微软的「HEVC 视频扩展」后重启浏览器，或换用手机、电视端观看。"
	for _, tc := range []struct {
		name, scenario, want string
	}{
		{"Edge without the HEVC extension", `{"codec":"bytevc1","hevc":false,"width":0}`,
			`{"loaded":false,"playing":false,"error":"` + hevcHint + `"}`},
		{"browser claims HEVC but shows no picture", `{"codec":"bytevc1","hevc":true,"width":0}`,
			`{"loaded":true,"playing":false,"error":"` + hevcHint + `"}`},
		{"HEVC with a picture keeps playing", `{"codec":"bytevc1","hevc":true,"width":720}`,
			`{"loaded":true,"playing":true,"error":""}`},
		{"no declared codec keeps playing", `{"codec":"","hevc":false,"width":0}`,
			`{"loaded":true,"playing":true,"error":""}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), node, "harness.js", tc.scenario)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("node: %v\n%s", err, out)
			}
			if got := string(out); got != tc.want+"\n" {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}
