//go:build ignore

// Draws the mode icons the phone and TV apps offer as their home screen icon
// (设置 → 应用图标, #1650) from resources/*-icon.svg:
//
//   - ios/…/AppIcon-<mode>.appiconset: 1024 pixels, opaque and square, as iOS
//     rounds the corners itself;
//   - tv/android/…/drawable-nodpi/launcher_<mode>.webp: the same, for the
//     adaptive icons;
//   - tv/android/…/mipmap-xxxhdpi/ic_launcher_<mode>.png: 192 pixels, rounded,
//     for pre-API 26 launchers;
//   - tv/android/…/drawable-xhdpi/tv_banner_<mode>.webp: tv_banner.png with
//     the mode's tile over the app's.
//
// Usage: go run scripts/build-launcher-icons.go
// Needs Google Chrome (CHROME names another build) and cwebp.
package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
)

const (
	assets  = "ios/MyDouyin/Resources/Assets.xcassets"
	android = "tv/android/app/src/main/res"

	tileClip = `<rect x="64" y="64" width="896" height="896" rx="206" />`
	tileRim  = `<rect x="66.5" y="66.5" width="891" height="891" rx="203.5" fill="none" stroke="url(#sqRim)" stroke-width="5" />`

	launcherSize    = 320
	legacyIconSize  = 192
)

// bannerTile is where tv_banner.png shows the app's tile.
var bannerTile = image.Rect(57, 85, 247, 275)

// modes are the icons by the app's mode id.
var modes = []struct{ id, svg string }{
	{"hongguo", "hongguo"},
	{"tiktok", "tiktok"},
	{"bili", "bilibili"},
	{"youtube", "youtube"},
	{"renren", "renren"},
	{"tvbox", "tvbox"},
	{"fanqie", "fanqie"},
	{"ximalaya", "ximalaya"},
	{"live", "live"},
}

func main() {
	log.SetFlags(0)
	work, err := os.MkdirTemp("", "launcher-icons")
	check(err)
	defer os.RemoveAll(work)
	banner := decode(filepath.Join(android, "drawable-xhdpi/tv_banner.png"))
	for _, m := range modes {
		src, err := os.ReadFile("resources/" + m.svg + "-icon.svg")
		check(err)
		tile := string(src)
		if strings.Count(tile, tileClip) != 1 || strings.Count(tile, tileRim) != 1 {
			log.Fatalf("%s-icon.svg is not the common tile", m.svg)
		}
		square := strings.Replace(strings.Replace(tile, ` rx="206"`, "", 1), tileRim, "", 1)

		full := render(work, square)
		set := filepath.Join(assets, "AppIcon-"+m.id+".appiconset")
		check(os.MkdirAll(set, 0o755))
		opaque := image.NewRGBA(full.Bounds())
		draw.Draw(opaque, opaque.Bounds(), full, image.Point{}, draw.Src)
		encode(filepath.Join(set, "AppIcon.png"), opaque)
		contents, err := os.ReadFile(filepath.Join(assets, "AppIcon.appiconset/Contents.json"))
		check(err)
		check(os.WriteFile(filepath.Join(set, "Contents.json"), contents, 0o644))

		launcher := image.NewRGBA(image.Rect(0, 0, launcherSize, launcherSize))
		draw.CatmullRom.Scale(launcher, launcher.Bounds(), full, full.Bounds(), draw.Src, nil)
		webp(work, filepath.Join(android, "drawable-nodpi/launcher_"+m.id+".webp"), launcher)

		b := image.NewRGBA(banner.Bounds())
		draw.Draw(b, b.Bounds(), banner, image.Point{}, draw.Src)
		rounded := render(work, tile)
		draw.CatmullRom.Scale(b, bannerTile, rounded, rounded.Bounds(), draw.Over, nil)
		webp(work, filepath.Join(android, "drawable-xhdpi/tv_banner_"+m.id+".webp"), b)

		legacy := image.NewNRGBA(image.Rect(0, 0, legacyIconSize, legacyIconSize))
		draw.CatmullRom.Scale(legacy, legacy.Bounds(), rounded, rounded.Bounds(), draw.Src, nil)
		encode(filepath.Join(android, "mipmap-xxxhdpi/ic_launcher_"+m.id+".png"), legacy)
		fmt.Println(m.id)
	}
}

// render draws a 1024 pixel SVG on a transparent canvas.
func render(work, svg string) image.Image {
	page, shot := filepath.Join(work, "icon.html"), filepath.Join(work, "icon.png")
	check(os.WriteFile(page, []byte(`<!doctype html><style>*{margin:0}svg{display:block}</style>`+svg), 0o644))
	chrome := os.Getenv("CHROME")
	if chrome == "" {
		chrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	}
	run(chrome, "--headless", "--user-data-dir="+filepath.Join(work, "profile"), "--hide-scrollbars",
		"--force-device-scale-factor=1", "--window-size=1024,1024", "--default-background-color=00000000",
		"--screenshot="+shot, "file://"+page)
	return decode(shot)
}

func webp(work, out string, img image.Image) {
	tmp := filepath.Join(work, "out.png")
	encode(tmp, img)
	run("cwebp", "-quiet", "-q", "92", "-sharp_yuv", tmp, "-o", out)
}

func decode(file string) image.Image {
	data, err := os.ReadFile(file)
	check(err)
	img, err := png.Decode(bytes.NewReader(data))
	check(err)
	return img
}

func encode(file string, img image.Image) {
	var buf bytes.Buffer
	check((&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, img))
	check(os.WriteFile(file, buf.Bytes(), 0o644))
}

func run(name string, args ...string) {
	if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		log.Fatalf("%s: %v\n%s", name, err, out)
	}
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
