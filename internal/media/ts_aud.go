package media

import (
	"bytes"
	"encoding/binary"
	"io"
)

// avcTSReader keeps the repair packet-aligned even if a read splits an AUD.
// Use the caller's buffer for whole packets and keep at most one short read.
type avcTSReader struct {
	src        io.Reader
	tail       []byte
	pendingErr error
}

func (r *avcTSReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(r.tail) > 0 {
		n := copy(p, r.tail)
		r.tail = r.tail[n:]
		if len(r.tail) == 0 {
			return n, r.pendingErr
		}
		return n, nil
	}
	buf := p
	if len(p) < tsPacketSize {
		buf = make([]byte, tsPacketSize)
	}
	// After the first read, wait only for the remainder of its last packet.
	limit := len(buf) / tsPacketSize * tsPacketSize
	n, err := r.src.Read(buf[:limit])
	if rem := n % tsPacketSize; rem != 0 {
		end := n + tsPacketSize - rem
		for n < end && err == nil {
			var more int
			more, err = r.src.Read(buf[n:end])
			n += more
		}
	}
	fixAVCDelimiters(buf[:n])
	if len(p) < tsPacketSize {
		copied := copy(p, buf[:n])
		if copied < n {
			r.tail = buf[copied:n]
			r.pendingErr = err
			return copied, nil
		}
	}
	return n, err
}

// Some IPTV feeds put two AVC access unit delimiters before each picture.
// AVPlayer can present the reference frame before its B frames (0,4,1,2,3).
// Replace just the redundant AUD with Annex B trailing zeros, leaving the
// TS packet size, PES length, timestamps and encoded picture untouched.
func fixAVCDelimiters(ts []byte) {
	for len(ts) >= tsPacketSize {
		pkt := ts[:tsPacketSize]
		ts = ts[tsPacketSize:]
		if pkt[0] != 0x47 || pkt[1]&0xc0 != 0x40 || pkt[3]&0xc0 != 0 {
			continue
		}
		pes, ok := tsPayload(pkt)
		if !ok || len(pes) < 9 || pes[3]&0xf0 != 0xe0 || pes[6]&0xf0 != 0x80 {
			continue
		}
		if length := int(binary.BigEndian.Uint16(pes[4:])); length != 0 {
			pes = pes[:min(len(pes), 6+length)]
		}
		_, _, data, ok := parsePES(pes)
		if !ok {
			continue
		}
		first := avcNALHeader(data)
		if first < 0 || len(data) < first+2 || data[first] != 9 || data[first+1]&31 != 16 {
			continue
		}
		// The keyframe's parameter sets may separate the two delimiters.
		for rest := data[first+2:]; ; {
			h := avcNALHeader(rest)
			if h < 0 {
				break
			}
			if rest[h] == 9 && len(rest) > h+1 && rest[h+1] == data[first+1] && avcNALHeader(rest[h+2:]) >= 0 {
				clear(rest[:h+2])
				break
			}
			if kind := rest[h] & 31; kind != 7 && kind != 8 {
				break
			}
			next := bytes.Index(rest[h+1:], annexBStartCode[1:])
			if next < 0 {
				break
			}
			rest = rest[h+1+next:]
		}
	}
}

// avcNALHeader returns the offset after a three- or four-byte start code.
func avcNALHeader(b []byte) int {
	if len(b) > 4 && bytes.HasPrefix(b, annexBStartCode) {
		return 4
	}
	if len(b) > 3 && bytes.HasPrefix(b, annexBStartCode[1:]) {
		return 3
	}
	return -1
}
