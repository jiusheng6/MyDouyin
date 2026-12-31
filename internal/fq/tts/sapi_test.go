// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package tts

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
)

// #1729: a speech engine that hangs lets go of who asked as they cancel or
// time out.
func TestDetachedLeavesAHungEngine(t *testing.T) {
	t.Parallel()
	hang := make(chan struct{})
	defer close(hang)
	stuck := func() (int, error) { <-hang; return 1, nil }

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(10*time.Millisecond, cancel)
	if v, err := detached(ctx, stuck); v != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v, %v", v, err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if v, err := detached(ctx, stuck); v != 0 || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timed out: %v, %v", v, err)
	}
	if v, err := detached(context.Background(), func() (int, error) { return 7, ErrVoiceNotFound }); v != 7 || err != ErrVoiceNotFound {
		t.Fatalf("done: %v, %v", v, err)
	}
}

func TestSapiLCID(t *testing.T) {
	t.Parallel()
	for attr, want := range map[string]uint32{"804": 0x804, "409;9": 0x409, " c04 ;4": 0xc04, "": 0, "zh": 0} {
		if got := sapiLCID(attr); got != want {
			t.Errorf("%q: %#x, want %#x", attr, got, want)
		}
	}
}

func TestSapiVoiceChoice(t *testing.T) {
	t.Parallel()
	zira := Voice{ID: "Microsoft Zira Desktop", Name: "Microsoft Zira Desktop", Lang: "en-US"}
	huihui := Voice{ID: "Microsoft Huihui Desktop", Name: "Microsoft Huihui Desktop", Lang: "zh-CN"}
	all := []Voice{zira, {}, huihui, zira}
	if got := distinctVoices(all); !reflect.DeepEqual(got, []Voice{huihui, zira}) {
		t.Fatalf("listed %v", got)
	}
	// The index is of the tokens as SAPI gives them, nameless ones with them.
	if got := voiceIndex(all, "microsoft huihui desktop"); got != 2 {
		t.Fatalf("Huihui is %d, want 2", got)
	}
	if got := voiceIndex(all, "Microsoft Huihui"); got != -1 {
		t.Fatalf("a voice not installed is %d", got)
	}
}

// The player reads what wavFile writes, half a second of it.
func TestWavFilePlays(t *testing.T) {
	t.Parallel()
	p, err := audio.OpenStream(bytes.NewReader(wavFile(make([]byte, sapiHz), sapiHz)))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if got := p.Duration(); got != 500*time.Millisecond {
		t.Fatalf("plays %v, want 500ms", got)
	}
}
