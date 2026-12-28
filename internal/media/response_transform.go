package media

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

const maxResponseTransformBytes = 16 << 20

// ResponseTransform is a declaration, never a plugin callback on the media path.
type ResponseTransform struct {
	Manifest *ResponseBodyTransform `json:"manifest,omitempty"`
	Segment  *ResponseBodyTransform `json:"segment,omitempty"`
}

type ResponseBodyTransform struct {
	Encoding    string `json:"encoding,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	StripPrefix []byte `json:"strip_prefix,omitempty"`
	StripSuffix []byte `json:"strip_suffix,omitempty"`
}

func (t *ResponseBodyTransform) needsBody() bool {
	return t != nil && (t.Encoding != "" && t.Encoding != "identity" || len(t.StripPrefix)+len(t.StripSuffix) > 0)
}

func validateResponseTransform(t *ResponseTransform) error {
	if t == nil {
		return nil
	}
	for _, body := range []*ResponseBodyTransform{t.Manifest, t.Segment} {
		if body == nil {
			continue
		}
		switch body.Encoding {
		case "", "identity", "base64", "gzip":
		default:
			return fmt.Errorf("media: unsupported response transform encoding %q", body.Encoding)
		}
		if len(body.StripPrefix) > 64<<10 || len(body.StripSuffix) > 64<<10 {
			return errors.New("media: response transform prefix or suffix is too large")
		}
		switch strings.ToLower(body.ContentType) {
		case "", "application/vnd.apple.mpegurl", "application/x-mpegurl", "application/octet-stream", "video/mp2t", "video/mp4", "audio/mp4", "audio/aac", "audio/mpeg":
		default:
			return errors.New("media: invalid response transform content type")
		}
	}
	return nil
}

func (t *ResponseTransform) Clone() *ResponseTransform {
	if t == nil {
		return nil
	}
	clone := func(body *ResponseBodyTransform) *ResponseBodyTransform {
		if body == nil {
			return nil
		}
		return &ResponseBodyTransform{
			Encoding:    strings.Clone(body.Encoding),
			ContentType: strings.Clone(body.ContentType),
			StripPrefix: bytes.Clone(body.StripPrefix),
			StripSuffix: bytes.Clone(body.StripSuffix),
		}
	}
	return &ResponseTransform{Manifest: clone(t.Manifest), Segment: clone(t.Segment)}
}

func (t *ResponseBodyTransform) decode(src io.Reader, limit int64) ([]byte, error) {
	// Limit the input as well as the uncompressed output, including gzip headers.
	input := &io.LimitedReader{R: src, N: limit + 1}
	var reader io.Reader = input
	switch t.Encoding {
	case "base64":
		reader = base64.NewDecoder(base64.StdEncoding, input)
	case "gzip":
		zr, err := gzip.NewReader(input)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		reader = zr
	}
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if input.N == 0 || int64(len(data)) > limit {
		return nil, errors.New("media: transformed response is too large")
	}
	var ok bool
	if data, ok = bytes.CutPrefix(data, t.StripPrefix); !ok {
		return nil, errors.New("media: response transform prefix not found")
	}
	if data, ok = bytes.CutSuffix(data, t.StripSuffix); !ok {
		return nil, errors.New("media: response transform suffix not found")
	}
	return data, nil
}
