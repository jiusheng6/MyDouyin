// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package tts

import (
	"context"
	"encoding/binary"
	"strconv"
	"strings"
)

// The parts of the Windows provider (system_windows.go) that call nothing of
// Windows, so that they are tested wherever the tests run.

// sapiHz is the rate of the 16-bit mono sound asked of SAPI, which converts
// what a voice makes to it.
const sapiHz = 22050

// detached runs fn on a goroutine of its own and returns what it does, or as
// ctx ends, fn left to finish by itself: a speech engine that hangs holds its
// own thread and not the caller (#1729).
func detached[T any](ctx context.Context, fn func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, err := fn()
		done <- result{v, err}
	}()
	select {
	case r := <-done:
		return r.v, r.err
	case <-ctx.Done():
		var none T
		return none, ctx.Err()
	}
}

// sapiLCID reads the Language attribute of a SAPI voice: locale ids in hex,
// the voice's own first, as "804" or "409;9". 0 is none.
func sapiLCID(attr string) uint32 {
	first, _, _ := strings.Cut(attr, ";")
	id, err := strconv.ParseUint(strings.TrimSpace(first), 16, 32)
	if err != nil {
		return 0
	}
	return uint32(id)
}

// voiceIndex is the voice called name, whatever its case, or -1.
func voiceIndex(voices []Voice, name string) int {
	for i, v := range voices {
		if strings.EqualFold(v.ID, name) {
			return i
		}
	}
	return -1
}

// distinctVoices are the voices with a name, the first of each, Chinese ones
// at the top.
func distinctVoices(voices []Voice) []Voice {
	out := make([]Voice, 0, len(voices))
	for _, v := range voices {
		if v.ID != "" && voiceIndex(out, v.ID) < 0 {
			out = append(out, v)
		}
	}
	SortVoices(out)
	return out
}

// wavFile is 16-bit mono PCM of hz as a WAV file.
func wavFile(pcm []byte, hz uint32) []byte {
	le := binary.LittleEndian
	b := make([]byte, 0, 44+len(pcm))
	b = le.AppendUint32(append(b, "RIFF"...), uint32(36+len(pcm)))
	b = le.AppendUint32(append(b, "WAVEfmt "...), 16)
	b = le.AppendUint16(b, 1) // PCM
	b = le.AppendUint16(b, 1) // mono
	b = le.AppendUint32(b, hz)
	b = le.AppendUint32(b, hz*2)
	b = le.AppendUint16(b, 2)
	b = le.AppendUint16(b, 16)
	b = le.AppendUint32(append(b, "data"...), uint32(len(pcm)))
	return append(b, pcm...)
}
