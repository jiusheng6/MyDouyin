package media

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestYSPCMGSourceClassification(t *testing.T) {
	t.Parallel()

	cases := []struct {
		raw  string
		want bool
	}{
		{"https://live-dtocnc-cdn.ysp.cctv.cn/ABC123/2024060903_web.m3u8?from=player&pid=600002485", true},
		{"https://bklive-dtocnc-cdn.ysp.cctv.cn/ABC/2024078203_web.m3u8", true},
		{"https://live-dtocnc-cdn.ysp.cctv.cn/ABC/2019927003.m3u8?pid=600152137", false},
		{"https://live-dtocnc-cdn.ysp.cctv.cn/ABC/2050898603.m3u8?pid=600152138", false},
		{"https://mobilelive-cnc-cdn.ysp.cctv.cn/ABC/2051219401_fhd.m3u8", false},
		{"https://mobileliveali-cdn.ysp.cctv.cn/ABC/2022823801_shd.m3u8", false},
		{"https://ldncctvwbcdtxy.liveplay.myqcloud.com/ldncctvwbcd/cdrmldcctv1_1/index.m3u8", false},
		{"https://tcdn.itouchtv.cn/live/gdws.m3u8?t_token=x", false},
		{"https://example.com/seg.ts", false},
	}
	for _, tc := range cases {
		if got := yspCMGSource(tc.raw); got != tc.want {
			t.Errorf("yspCMGSource(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

// buildCMGTestTSWithSPS builds a minimal 188-byte aligned MPEG-TS segment carrying one
// video PES with SPS (byte 2 = spsByte2) and two slices, one small (<128 bytes).
func buildCMGTestTSWithSPS(spsByte2 byte) (data []byte, slices [][]byte) {
	sps := []byte{0x67, 0x4D, spsByte2, 0x28, 0x20}
	smallSlice := append([]byte{0x41, 0x9A}, bytes.Repeat([]byte{0x12}, 40)...)
	bigSlice := append([]byte{0x65, 0x88}, bytes.Repeat([]byte{0x34}, 300)...)
	slices = [][]byte{smallSlice, bigSlice}

	var es []byte
	es = append(es, 0x00, 0x00, 0x00, 0x01)
	es = append(es, sps...)
	es = append(es, 0x00, 0x00, 0x01)
	es = append(es, smallSlice...)
	es = append(es, 0x00, 0x00, 0x01)
	es = append(es, bigSlice...)

	pes := []byte{0x00, 0x00, 0x01, 0xE0, byte(len(es) >> 8), byte(len(es)), 0x80, 0x00, 0x00}
	pes = append(pes, es...)

	const pid = 0x100
	cc := byte(0)
	for off := 0; off < len(pes); {
		rem := len(pes) - off
		pkt := make([]byte, 188)
		for i := 4; i < 188; i++ {
			pkt[i] = 0xFF
		}
		pkt[0] = 0x47
		pidHi := byte(pid >> 8)
		if off == 0 {
			pidHi |= 0x40 // PUSI
		}
		pkt[1] = pidHi
		pkt[2] = byte(pid & 0xFF)
		pkt[3] = 0x10 | (cc & 0x0F)
		cc++
		take := min(184, rem)
		if take < 184 {
			afLen := 183 - take
			pkt[3] |= 0x20 // adaptation field present
			pkt[4] = byte(afLen)
			copy(pkt[5+afLen:], pes[off:off+take])
		} else {
			copy(pkt[4:], pes[off:off+take])
		}
		data = append(data, pkt...)
		off += take
	}
	return data, slices
}

func buildCMGTestTS() ([]byte, [][]byte) {
	return buildCMGTestTSWithSPS(0x41)
}

func TestCMGDecryptLiveTSHandlesAllSlicesAndClearsSPS(t *testing.T) {
	origData, slices := buildCMGTestTS()

	var fedCount int
	SetCMGDecryptNals(func(nals [][]byte) ([][]byte, error) {
		fedCount = len(nals)
		out := make([][]byte, len(nals))
		for i, n := range nals {
			out[i] = append([]byte(nil), n...)
			// Keep exact length (module output never exceeds input capacity) and
			// flip a tail byte to prove slice payload replacement.
			out[i][len(out[i])-1] = 0x7E
		}
		return out, nil
	})
	defer SetCMGDecryptNals(nil)

	dec, ok := decryptCMGLiveTS(origData)
	if !ok {
		t.Fatal("decryptCMGLiveTS reported ok=false")
	}
	// Small slice (42 bytes < 128) must also be fed for CMG.
	if fedCount != len(slices) {
		t.Fatalf("fed NAL count = %d, want %d (all slices including small)", fedCount, len(slices))
	}

	// Verify decrypted PES contains SPS with byte2 == 0 and our decrypted slice prefix.
	// Walk PES start codes by reassembling video PID payload.
	vpid := h5eVideoPID(dec)
	if vpid != 0x100 {
		t.Fatalf("video PID = %x, want 0x100", vpid)
	}
	var pes []byte
	for off := 0; off+188 <= len(dec); off += 188 {
		if dec[off] != 0x47 {
			t.Fatalf("bad sync byte at %d", off)
		}
		pid := int(dec[off+1]&0x1f)<<8 | int(dec[off+2])
		if pid != vpid {
			continue
		}
		afc := (dec[off+3] & 0x30) >> 4
		pi := 4
		if afc != 1 {
			pi = 5 + int(dec[off+4])
		}
		if pi < 188 {
			pes = append(pes, dec[off+pi:off+188]...)
		}
	}
	baseSkip := 9 + int(pes[8])
	es := pes[baseSkip:]
	// SPS bytes: 00 00 00 01 67 4d 40 ... (reserved bit 0x01 cleared, constraint_set1 0x40 preserved)
	if !bytes.Contains(es, []byte{0x00, 0x00, 0x00, 0x01, 0x67, 0x4D, 0x40, 0x28, 0x20}) {
		t.Fatalf("SPS byte2 reserved bits not normalized cleanly in decrypted stream: %x", es[:min(24, len(es))])
	}
	if bytes.Count(es, []byte{0x7E}) < len(slices) {
		t.Fatalf("decrypted slice tail markers missing in ES")
	}
}

func TestCMGDecryptSkipsClearH264Segment(t *testing.T) {
	// Standard clear H.264 (SPS byte2 = 0x40, reserved_zero_2bits = 0) must never
	// be handed to the CMG decryptor.
	clearData, _ := buildCMGTestTSWithSPS(0x40)
	called := false
	SetCMGDecryptNals(func(nals [][]byte) ([][]byte, error) {
		called = true
		return nals, nil
	})
	defer SetCMGDecryptNals(nil)

	out, ok := decryptCMGLiveTS(clearData)
	if ok || called {
		t.Fatalf("decryptCMGLiveTS on clear H.264: ok=%v called=%v, want false/false", ok, called)
	}
	if !bytes.Equal(out, clearData) {
		t.Fatal("clear segment bytes were mutated")
	}
}

func TestServeCMGSegmentRoundTrip(t *testing.T) {
	origData, _ := buildCMGTestTS()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = w.Write(origData)
	}))
	defer srv.Close()

	SetCMGDecryptNals(func(nals [][]byte) ([][]byte, error) {
		out := make([][]byte, len(nals))
		for i, n := range nals {
			out[i] = append([]byte(nil), n...)
		}
		return out, nil
	})
	defer SetCMGDecryptNals(nil)

	route := &proxyRoute{
		client: srv.Client(),
		headers: map[string]string{
			"User-Agent": "test-agent",
		},
		source:     srv.URL + "/live.m3u8",
		sourceHost: "127.0.0.1",
		cmg:        true,
	}

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/seg.ts", nil)
	rec := httptest.NewRecorder()
	route.serveCMGSegment(context.Background(), rec, req, srv.URL+"/seg.ts")

	resp := rec.Result()
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", resp.StatusCode, string(body[:min(120, len(body))]))
	}
	if len(body) != len(origData) {
		t.Fatalf("served segment size = %d, want multiple of 188 from %d", len(body), len(origData))
	}
	if len(body)%188 != 0 {
		t.Fatal("segment is not TS-packet aligned")
	}
}
