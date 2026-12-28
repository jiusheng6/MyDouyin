package comic

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"strings"

	"github.com/MoeForge/moejs"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxDecodedImagePixels = 32_000_000 // 32M pixels cap to prevent decompression bombs / OOM
	modifyImageMemLimit   = 32 << 20
	maxImageRetryAttempts = 2
)

type imageLoadConfig struct {
	CfgID           int               `json:"cfgId"`
	URL             string            `json:"url"`
	Method          string            `json:"method"`
	Headers         map[string]string `json:"headers"`
	Data            any               `json:"data"`
	ModifyImage     string            `json:"modifyImage"`
	HasOnResponse   bool              `json:"hasOnResponse"`
	HasOnLoadFailed bool              `json:"hasOnLoadFailed"`
}

// FetchImage executes the full Venera image loading pipeline for a single ticket:
// imageConfig -> SSRF-safe HTTP fetch (with up to 2 onLoadFailed retries) ->
// onResponse byte transform -> sandboxed modifyImage pixel descrambling.
func (s *VeneraSource) FetchImage(ctx context.Context, ticket ImageTicket) ([]byte, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(ticket.ImageKey) == "" {
		return nil, "", errors.New("comic: empty imageKey")
	}

	needsHook := (ticket.Thumb && s.hasThumbnailLoad) || (!ticket.Thumb && s.hasImageLoad)
	if !needsHook {
		rawURL := stripVeneraThumbCrop(ticket.ImageKey)
		resp, reqErr := s.net.doRequest(ctx, http.MethodGet, rawURL, nil, nil, defaultMaxImageBodyBytes)
		if reqErr != nil {
			return nil, "", reqErr
		}
		if resp.Status < 200 || resp.Status >= 300 {
			return nil, "", fmt.Errorf("comic: image fetch HTTP %d for %s", resp.Status, rawURL)
		}
		return resp.Body, detectImageContentType(resp.Body, resp.Headers["content-type"]), nil
	}

	w, err := s.acquireWorker()
	if err != nil {
		return nil, "", err
	}

	var cfgIDs []int
	poisoned := false
	defer func() {
		if w == nil {
			return
		}
		if !poisoned && len(cfgIDs) > 0 {
			for _, id := range cfgIDs {
				_, _ = s.callBridgeOnWorker(context.Background(), w, "clearImageCallback", []any{id})
			}
		}
		s.releaseWorker(w, poisoned)
	}()

	var cfg imageLoadConfig
	if err := s.callBridgeIntoOnWorker(ctx, w, "imageConfig", []any{
		ticket.ImageKey,
		ticket.ComicID,
		ticket.ChapterID,
		ticket.Thumb,
	}, &cfg); err != nil {
		if isPoisonErr(err) {
			poisoned = true
		}
		return nil, "", err
	}
	if cfg.CfgID > 0 {
		cfgIDs = append(cfgIDs, cfg.CfgID)
	}
	if cfg.URL == "" {
		cfg.URL = ticket.ImageKey
	}
	cfg.URL = stripVeneraThumbCrop(cfg.URL)

	// When the hook returned no JS callbacks (onResponse / onLoadFailed),
	// release the JS worker before the blocking HTTP download so concurrent
	// cover/page loads do not spawn extra workers and re-run source.init().
	if !cfg.HasOnResponse && !cfg.HasOnLoadFailed {
		s.releaseWorker(w, false)
		w = nil
	}

	var (
		imgBytes    []byte
		contentType string
		lastErr     error
	)

	for attempt := 0; attempt <= maxImageRetryAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		resp, reqErr := s.net.doRequest(ctx, cfg.Method, cfg.URL, cfg.Headers, cfg.Data, defaultMaxImageBodyBytes)
		if reqErr == nil && resp.Status >= 200 && resp.Status < 300 {
			rawBytes := resp.Body
			contentType = resp.Headers["content-type"]

			if cfg.HasOnResponse {
				b64 := base64.StdEncoding.EncodeToString(rawBytes)
				resVal, rerr := s.callBridgeOnWorker(ctx, w, "imageOnResponse", []any{
					ticket.ImageKey,
					ticket.ComicID,
					ticket.ChapterID,
					ticket.Thumb,
					b64,
					cfg.CfgID,
				})
				if rerr != nil {
					if isPoisonErr(rerr) {
						poisoned = true
						return nil, "", rerr
					}
					lastErr = rerr
				} else {
					transformed, berr := anyToBytes(resVal)
					if berr != nil {
						lastErr = berr
					} else {
						imgBytes = transformed
						lastErr = nil
						break
					}
				}
			} else {
				imgBytes = rawBytes
				lastErr = nil
				break
			}
		} else if reqErr != nil {
			lastErr = reqErr
		} else {
			lastErr = fmt.Errorf("comic: image fetch HTTP %d for %s", resp.Status, cfg.URL)
		}

		// Try onLoadFailed fallback if available and attempts remain.
		if attempt >= maxImageRetryAttempts || !cfg.HasOnLoadFailed {
			break
		}
		var nextCfg *imageLoadConfig
		ferr := s.callBridgeIntoOnWorker(ctx, w, "imageOnLoadFailed", []any{
			ticket.ImageKey,
			ticket.ComicID,
			ticket.ChapterID,
			ticket.Thumb,
			attempt + 1,
			cfg.CfgID,
		}, &nextCfg)
		if ferr != nil {
			if isPoisonErr(ferr) {
				poisoned = true
			}
			break
		}
		if nextCfg == nil || nextCfg.URL == "" {
			break
		}
		if nextCfg.CfgID > 0 {
			cfgIDs = append(cfgIDs, nextCfg.CfgID)
		}
		// Preserve previous modifyImage if fallback omitted it.
		if nextCfg.ModifyImage == "" && cfg.ModifyImage != "" {
			nextCfg.ModifyImage = cfg.ModifyImage
		}
		cfg = *nextCfg
	}

	if lastErr != nil {
		return nil, "", lastErr
	}

	if strings.TrimSpace(cfg.ModifyImage) != "" {
		outBytes, outCT, merr := runModifyImage(ctx, imgBytes, cfg.ModifyImage)
		if merr != nil {
			return nil, "", fmt.Errorf("comic: modifyImage failed: %w", merr)
		}
		return outBytes, outCT, nil
	}

	contentType = detectImageContentType(imgBytes, contentType)
	return imgBytes, contentType, nil
}

// stripVeneraThumbCrop removes optional Venera thumbnail crop directives such as
// "https://example.com/sheet.jpg@x=0-100&y=0-200" before fetching.
func stripVeneraThumbCrop(raw string) string {
	if idx := strings.LastIndex(raw, "@x="); idx > 0 {
		return raw[:idx]
	}
	return raw
}

// detectImageContentType inspects magic bytes to fix CDNs that serve JPEG/WebP
// images as "binary/octet-stream" (e.g. copy_manga) or label WebP bytes as
// "image/jpeg" (e.g. komiic).
func detectImageContentType(data []byte, fallback string) string {
	switch {
	case len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return "image/webp"
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "image/jpeg"
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}):
		return "image/png"
	case len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))):
		return "image/gif"
	case len(data) >= 12 && bytes.Equal(data[4:8], []byte("ftyp")):
		brand := string(data[8:12])
		if brand == "avif" || brand == "avis" {
			return "image/avif"
		}
		if brand == "heic" || brand == "heix" || brand == "hevc" || brand == "mif1" {
			return "image/heic"
		}
	}
	fb := strings.ToLower(strings.TrimSpace(fallback))
	if semi := strings.IndexByte(fb, ';'); semi >= 0 {
		fb = strings.TrimSpace(fb[:semi])
	}
	if fb != "" && strings.HasPrefix(fb, "image/") {
		return fb
	}
	return http.DetectContentType(data)
}

// runModifyImage decodes raw image bytes, runs the Venera modifyImage script in
// a fresh network-disabled moejs runtime exposing the Image API, and re-encodes
// the resulting image as PNG (if input was PNG) or JPEG (quality 90).
func runModifyImage(ctx context.Context, raw []byte, scriptSrc string) ([]byte, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, "", fmt.Errorf("decode image config: %w", err)
	}
	if err := checkImageDimensions(cfg.Width, cfg.Height); err != nil {
		return nil, "", err
	}

	srcImg, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", fmt.Errorf("decode image: %w", err)
	}
	nrgba := toNRGBA(srcImg)

	store := &imageHandleStore{
		nextID: 1,
		images: make(map[int]*image.NRGBA),
	}
	inID := store.put(nrgba)

	rt := moejs.NewRuntime(moejs.Options{
		MemoryLimit: modifyImageMemLimit,
	})
	defer func() {
		rt.ClearInterrupt()
		rt.ReleaseCallData()
	}()

	stopInterrupt := context.AfterFunc(ctx, func() {
		cause := context.Cause(ctx)
		if cause == nil {
			cause = ctx.Err()
		}
		rt.Interrupt(cause)
	})
	defer stopInterrupt()

	if err := rt.SetGlobal("__imgOp", moejs.NativeFunc(store.nativeOp)); err != nil {
		return nil, "", err
	}

	preamble, err := moejs.CompileScript("venera_image_preamble.js", imageSandboxPreamble)
	if err != nil {
		return nil, "", err
	}
	if _, err := rt.RunScript(preamble); err != nil {
		return nil, "", err
	}

	// Wrap user modifyImage script so both `function modifyImage(image) {...}`
	// and expression forms `(image) => {...}` work cleanly.
	wrapped := "(function(__inputId){\n" + scriptSrc + "\n" +
		"const __in = new Image(__inputId);\n" +
		"if (typeof modifyImage === 'function') {\n" +
		"  const __out = modifyImage(__in);\n" +
		"  return (__out && typeof __out.__id === 'number') ? __out.__id : __in.__id;\n" +
		"}\n" +
		"throw new Error('modifyImage function not defined');\n" +
		"})"

	fnScript, err := moejs.CompileScript("venera_modify_image.js", wrapped)
	if err != nil {
		// Try expression form `(img) => ...` if declaration form had a syntax error.
		exprWrapped := "(function(__inputId){\nconst __fn = (" + scriptSrc + ");\n" +
			"const __in = new Image(__inputId);\n" +
			"const __out = __fn(__in);\n" +
			"return (__out && typeof __out.__id === 'number') ? __out.__id : __in.__id;\n" +
			"})"
		fnScript, err = moejs.CompileScript("venera_modify_image_expr.js", exprWrapped)
		if err != nil {
			return nil, "", fmt.Errorf("compile modifyImage: %w", err)
		}
	}

	fnVal, err := rt.RunScript(fnScript)
	if err != nil {
		return nil, "", err
	}
	idArg, err := rt.FromGo(inID)
	if err != nil {
		return nil, "", err
	}
	resVal, err := rt.CallFunction(fnVal, moejs.Undefined(), idArg)
	if err != nil {
		return nil, "", err
	}
	goRes, err := rt.ToGo(resVal)
	if err != nil {
		return nil, "", err
	}
	outID := asInt(goRes)
	outImg := store.get(outID)
	if outImg == nil {
		return nil, "", errors.New("modifyImage returned invalid image handle")
	}

	var buf bytes.Buffer
	if strings.EqualFold(format, "png") {
		if err := png.Encode(&buf, outImg); err != nil {
			return nil, "", fmt.Errorf("encode png: %w", err)
		}
		return buf.Bytes(), "image/png", nil
	}
	if err := jpeg.Encode(&buf, outImg, &jpeg.Options{Quality: 90}); err != nil {
		return nil, "", fmt.Errorf("encode jpeg: %w", err)
	}
	return buf.Bytes(), "image/jpeg", nil
}

func checkImageDimensions(w, h int) error {
	if w <= 0 || h <= 0 {
		return fmt.Errorf("invalid image dimensions %dx%d", w, h)
	}
	if int64(w)*int64(h) > maxDecodedImagePixels {
		return fmt.Errorf("image dimensions %dx%d exceed %d pixel limit", w, h, maxDecodedImagePixels)
	}
	return nil
}

func toNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok && n.Bounds().Min == (image.Point{}) {
		return n
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Copy(dst, image.Point{}, src, b, xdraw.Src, nil)
	return dst
}

type imageHandleStore struct {
	nextID int
	images map[int]*image.NRGBA
}

func (s *imageHandleStore) put(img *image.NRGBA) int {
	id := s.nextID
	s.nextID++
	s.images[id] = img
	return id
}

func (s *imageHandleStore) get(id int) *image.NRGBA {
	return s.images[id]
}

func (s *imageHandleStore) nativeOp(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	if len(args) == 0 {
		return moejs.Undefined(), errors.New("image op: missing op name")
	}
	opVal := r.ToGo(args[0])
	op, _ := opVal.(string)

	argInt := func(i int) int {
		if i >= len(args) {
			return 0
		}
		return asInt(r.ToGo(args[i]))
	}

	switch op {
	case "empty":
		w, h := argInt(1), argInt(2)
		if err := checkImageDimensions(w, h); err != nil {
			return moejs.Undefined(), err
		}
		id := s.put(image.NewNRGBA(image.Rect(0, 0, w, h)))
		return r.FromGo(id)

	case "width":
		img := s.get(argInt(1))
		if img == nil {
			return r.FromGo(0)
		}
		return r.FromGo(img.Bounds().Dx())

	case "height":
		img := s.get(argInt(1))
		if img == nil {
			return r.FromGo(0)
		}
		return r.FromGo(img.Bounds().Dy())

	case "copyRange":
		src := s.get(argInt(1))
		x, y, w, h := argInt(2), argInt(3), argInt(4), argInt(5)
		if src == nil {
			return moejs.Undefined(), errors.New("image copyRange: invalid handle")
		}
		if err := checkImageDimensions(w, h); err != nil {
			return moejs.Undefined(), err
		}
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		xdraw.Copy(dst, image.Point{}, src, image.Rect(x, y, x+w, y+h), xdraw.Src, nil)
		return r.FromGo(s.put(dst))

	case "copyAndRotate90":
		src := s.get(argInt(1))
		if src == nil {
			return moejs.Undefined(), errors.New("image copyAndRotate90: invalid handle")
		}
		sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
		dst := image.NewNRGBA(image.Rect(0, 0, sh, sw))
		for y := 0; y < sh; y++ {
			for x := 0; x < sw; x++ {
				srcOff := src.PixOffset(x, y)
				dstOff := dst.PixOffset(sh-1-y, x)
				copy(dst.Pix[dstOff:dstOff+4], src.Pix[srcOff:srcOff+4])
			}
		}
		return r.FromGo(s.put(dst))

	case "fillImageAt":
		dst := s.get(argInt(1))
		dx, dy := argInt(2), argInt(3)
		src := s.get(argInt(4))
		if dst == nil || src == nil {
			return moejs.Undefined(), errors.New("image fillImageAt: invalid handle")
		}
		xdraw.Copy(dst, image.Pt(dx, dy), src, src.Bounds(), xdraw.Src, nil)
		return moejs.Undefined(), nil

	case "fillImageRangeAt":
		dst := s.get(argInt(1))
		dx, dy := argInt(2), argInt(3)
		src := s.get(argInt(4))
		sx, sy, w, h := argInt(5), argInt(6), argInt(7), argInt(8)
		if dst == nil || src == nil {
			return moejs.Undefined(), errors.New("image fillImageRangeAt: invalid handle")
		}
		if w > 0 && h > 0 {
			xdraw.Copy(dst, image.Pt(dx, dy), src, image.Rect(sx, sy, sx+w, sy+h), xdraw.Src, nil)
		}
		return moejs.Undefined(), nil

	default:
		return moejs.Undefined(), fmt.Errorf("image op: unknown %q", op)
	}
}

const imageSandboxPreamble = `
class Image {
  constructor(id) {
    this.__id = id;
  }
  static empty(width, height) {
    return new Image(__imgOp("empty", Math.trunc(width), Math.trunc(height)));
  }
  get width() {
    return __imgOp("width", this.__id);
  }
  get height() {
    return __imgOp("height", this.__id);
  }
  copyRange(x, y, width, height) {
    return new Image(__imgOp("copyRange", this.__id, Math.trunc(x), Math.trunc(y), Math.trunc(width), Math.trunc(height)));
  }
  copyAndRotate90() {
    return new Image(__imgOp("copyAndRotate90", this.__id));
  }
  fillImageAt(x, y, image) {
    __imgOp("fillImageAt", this.__id, Math.trunc(x), Math.trunc(y), image.__id);
  }
  fillImageRangeAt(x, y, image, srcX, srcY, width, height) {
    __imgOp("fillImageRangeAt", this.__id, Math.trunc(x), Math.trunc(y), image.__id, Math.trunc(srcX), Math.trunc(srcY), Math.trunc(width), Math.trunc(height));
  }
}
`
