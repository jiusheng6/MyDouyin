// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package tts

import (
	"context"
	"encoding/binary"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func sapiTestVoices(t *testing.T) (*SystemProvider, []Voice) {
	t.Helper()
	p := NewSystemProvider()
	voices, err := p.ListVoices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(voices) == 0 {
		t.Skip("no SAPI voice installed")
	}
	return p, voices
}

// #1729: Windows' own voices read through SAPI in this process.
func TestSystemSpeechWindows(t *testing.T) {
	p, voices := sapiTestVoices(t)
	for _, v := range append([]Voice{{}}, voices...) { // {} is the system's choice
		clip, err := p.Synthesize(context.Background(), "第一章 你好 <b>hello</b> & 1234567", v.ID)
		if err != nil {
			t.Fatalf("%q: %v", v.ID, err)
		}
		pcm := clip.Data[44:]
		loud := slices.ContainsFunc(slices.Collect(slices.Chunk(pcm, 2)), func(s []byte) bool {
			return int16(binary.LittleEndian.Uint16(s)) > 1000
		})
		t.Logf("%q %s: %.2fs of sound", v.ID, v.Lang, float64(len(pcm))/2/sapiHz)
		if clip.Format != FormatWAV || len(pcm) < sapiHz || !loud {
			t.Fatalf("%q: %d bytes, loud %v", v.ID, len(pcm), loud)
		}
	}
	if _, err := p.Synthesize(context.Background(), "你好", "No Such Voice"); !errors.Is(err, ErrVoiceNotFound) {
		t.Fatalf("a voice not installed: %v", err)
	}
}

func TestSystemSpeechWindowsStops(t *testing.T) {
	p, _ := sapiTestVoices(t)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	_, err := p.Synthesize(ctx, strings.Repeat("这是一段很长的正文，用来在合成到一半时取消。", 2000), "")
	if took := time.Since(start); !errors.Is(err, context.Canceled) || took > time.Second {
		t.Fatalf("canceled after %v: %v", took, err)
	}
	if _, err := p.Synthesize(context.Background(), "你好", ""); err != nil {
		t.Fatalf("after a cancel: %v", err)
	}
}

// Microsoft's Chinese voice crashes the process when two syntheses run at
// once, as a paragraph and the prefetch of the next one ask for.
func TestSystemSpeechWindowsTakesTurns(t *testing.T) {
	p, _ := sapiTestVoices(t)
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			for i := range 6 {
				ctx, cancel := context.WithCancel(context.Background())
				if i%2 == 0 {
					time.AfterFunc(time.Duration(i)*5*time.Millisecond, cancel)
				}
				if _, err := p.Synthesize(ctx, "你好，世界。", ""); err != nil && ctx.Err() == nil {
					t.Error(err)
				}
				cancel()
			}
		})
	}
	wg.Wait()
}

// A paragraph with nothing to say is a clip with no sound, not a failure,
// which would stop the book there.
func TestSystemSpeechWindowsSilentParagraph(t *testing.T) {
	p, _ := sapiTestVoices(t)
	clip, err := p.Synthesize(context.Background(), "……", "")
	if err != nil || len(clip.Data) != 44 {
		t.Fatalf("%d bytes, %v", len(clip.Data), err)
	}
}
