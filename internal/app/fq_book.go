// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"sync"

	"github.com/egoist/mygo/ui"
)

// 书页质感 (#1602): the reader's text on sheets of paper lying on a desk. In
// 双页 they are an open book, its pages piled left and right as far as it has
// been read; in the other modes, one sheet down the middle of the window.

const (
	fqBookMargin     = float32(40) // from a page's edge to its text, in 双页
	fqBookSheetPad   = float32(72) // the same beside 滚动 and 翻页 text, with room for the 段评 bubbles
	fqBookPadTop     = float32(36)
	fqBookPadBottom  = float32(38)
	fqBookLeaves     = 6 // the sheets piled under the open pages
	fqBookLeafStep   = float32(1.5)
	fqPaperGrainSize = 512
)

func init() {
	for zh, en := range map[string]string{
		"书页质感": "Book paper", "开关书页质感": "Toggle book paper", "雪白": "Bright", "新闻纸": "News",
	} {
		enText[zh] = en
	}
}

// onDesk is the palette with its paper lying on a desk.
func (rp fqReaderPalette) onDesk() fqReaderPalette {
	rp.book = true
	rp.desk = onOff(rp.dark, rp.bg.Mix(ui.RGB(0, 0, 0), 0.42), rp.bg.Mix(rp.strong, 0.13))
	return rp
}

// fqPaperGrain is a tile of paper's tooth: specks a little darker and lighter
// than the sheet. Its edges meet, so that tiles lie side by side unseen.
var fqPaperGrain = sync.OnceValue(func() *ui.Bitmap {
	const n = fqPaperGrainSize
	rng := rand.New(rand.NewPCG(16, 2))
	noise := make([]float64, n*n)
	for i := range noise {
		noise[i] = rng.NormFloat64()
	}
	// Averaged along a run it makes the fibres, the longer the softer.
	run := func(src []float64, dx, dy, length int) []float64 {
		out := make([]float64, n*n)
		for y := range n {
			for x := range n {
				sum := 0.0
				for k := range length {
					sum += src[(y+k*dy)%n*n+(x+k*dx)%n]
				}
				out[y*n+x] = sum / math.Sqrt(float64(length))
			}
		}
		return out
	}
	fine := run(run(noise, 1, 0, 2), 0, 1, 2)
	fibre := run(run(noise, 1, 0, 4), 0, 1, 3)
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	for i := range noise {
		v := 0.6*fine[i] + 0.5*fibre[i]
		ink := color.NRGBA{A: uint8(min(12, math.Abs(v)*2.6))}
		if v < 0 {
			ink.R, ink.G, ink.B = 255, 255, 255
		}
		img.SetNRGBA(i%n, i/n, ink)
	}
	return ui.NewBitmap(img)
})

// fqBookSheet is where the paper lies in the stage. spine is a book open at
// two pages; a sheet that is not a page of 双页 runs off the top and bottom.
type fqBookSheet struct {
	x, y, w, h float32
	spine      bool
}

func (rd *fqReaderState) bookSheet(dual bool, bodyW, stageH, sidePad float32) fqBookSheet {
	if !dual {
		x := max(0, sidePad-fqBookSheetPad)
		return fqBookSheet{x: x, y: -8, w: bodyW - 2*x, h: stageH + 16}
	}
	l := rd.bookLayout
	s := fqBookSheet{x: l.outerPadX - fqBookMargin, y: l.padTop - 18, spine: l.cols == 2}
	s.h = stageH - s.y - (l.padBottom - 18)
	if left := rd.pageIdx / 2 * 2; s.spine && left == len(l.pages)-1 && l.pages[left].isColophonOnly {
		s.spine = false // the end is one page in the middle
		s.x = (bodyW-l.colW)/2 - fqBookMargin
	}
	s.w = bodyW - 2*s.x
	return s
}

// fqReaderBook draws the paper s under the reader's text.
func (a *app) fqReaderBook(c *ui.Context, rd *fqReaderState, rp fqReaderPalette, nb fqNeighborInfo, s fqBookSheet) {
	left, right := 0, fqBookLeaves/2
	if s.spine {
		read := 0.5
		if nb.totalChapters > 0 {
			read = min(1, float64(rd.order)/float64(nb.totalChapters))
		}
		left = 1 + int(math.Round(read*(fqBookLeaves-2)))
		right = fqBookLeaves - left
	}
	shade := onOff(rp.dark, ui.RGB(0, 0, 0), rp.strong)
	ui.Box(c.Key("fq-book")).Absolute().Left(0).Right(0).Top(0).Bottom(0).ZIndex(-1).PassThrough().Clip().Children(func() {
		for i := max(left, right); i >= 0; i-- {
			l, r := float32(min(i, left))*fqBookLeafStep, float32(min(i, right))*fqBookLeafStep
			leaf := ui.Box(c.Key(i)).Absolute().Left(s.x - l).Top(s.y).Width(s.w + l + r).Height(s.h + float32(i)*fqBookLeafStep).
				Radius(3).Background(rp.bg.Mix(shade, onOff[float32](i%2 == 0, 0.05, 0.16)))
			if i == max(left, right) {
				leaf.Shadow(0, 10, 30, -4, onOff(rp.dark, ui.RGBA(0, 0, 0, 0.6), shade.Alpha(0.30)))
			}
		}
		ui.Box(c.Key("sheet")).Absolute().Left(s.x).Top(s.y).Width(s.w).Height(s.h).Radius(3).Clip().Background(rp.bg).Children(func() {
			for y := float32(0); y < s.h; y += fqPaperGrainSize {
				for x := float32(0); x < s.w; x += fqPaperGrainSize {
					ui.Image(c, fqPaperGrain()).Absolute().Left(x).Top(y).Size(fqPaperGrainSize, fqPaperGrainSize).
						Opacity(onOff[float32](rp.dark, 0.45, 1))
				}
			}
			if !s.spine {
				return
			}
			mid := s.w / 2
			switch a.fqSpineStyleValue() {
			case fqSpineLine:
				ui.Box(c).Absolute().Left(mid - 0.5).Top(0).Width(1).Height(s.h).Background(rp.hairline)
			case fqSpineCrease:
				// The pages bend down into the spine: a wide faint shade, and a
				// narrow deeper one.
				for _, b := range []struct{ w, alpha float32 }{{mid * 0.24, 0.07}, {26, 0.13}} {
					dark := shade.Alpha(b.alpha * onOff[float32](rp.dark, 2.4, 1))
					ui.Box(c).Absolute().Left(mid-b.w).Top(0).Width(b.w).Height(s.h).Gradient(shade.Alpha(0), dark, 90)
					ui.Box(c).Absolute().Left(mid).Top(0).Width(b.w).Height(s.h).Gradient(dark, shade.Alpha(0), 90)
				}
			}
		})
	})
}
