package hgsign

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// medusaVariantMaxSteps bounds one time window's search for a supported
	// x-medusa field-13 variant. Only variants 5 and 12 are implemented (2/16
	// per hash), so a window normally hits within a few steps.
	medusaVariantMaxSteps = 1024
	// medusaTimeBumpStepMillis is how far _rticket (and with it ts) shifts
	// when an entire window of medusaVariantMaxSteps finds no variant.
	medusaTimeBumpStepMillis = 2048
	// medusaMaxTimeWindows bounds shifted time windows per signature so an
	// extreme or broken variant selector fails instead of signing zero state.
	medusaMaxTimeWindows = 32
)

// SignGET builds the query string and portable signature headers for one GET.
// pairs are encoded in the given order. ts and _rticket are appended.
// A nil entropy draws fresh random fields. Header values are not logged here.
// The path passed internally is not part of the signature hash input; it is
// kept only for call compatibility. Headers are nil only on extreme failure
// to select a supported x-medusa field-13 variant; see SignGETE for the error.
func SignGET(pairs [][2]string, nowMillis int64, deviceID, versionName string, entropy *Entropy) (string, map[string]string) {
	query, headers, _, _ := signRequestStrict("/reading/bookapi/search/tab/v", pairs, nowMillis, deviceID, versionName, nil, entropy, requestEnv)
	return query, headers
}

// SignGETE is SignGET with an explicit error when no supported x-medusa
// field-13 variant can be found. On success it is byte-for-byte identical to
// SignGET for the same inputs and entropy.
func SignGETE(pairs [][2]string, nowMillis int64, deviceID, versionName string, entropy *Entropy) (string, map[string]string, error) {
	query, headers, _, err := signRequestStrict("/reading/bookapi/search/tab/v", pairs, nowMillis, deviceID, versionName, nil, entropy, requestEnv)
	return query, headers, err
}

// SignPOST signs one JSON body. The returned headers include the body stub.
// The caller must send the same body bytes that were signed.
// path is not part of the signature hash input (only encoded query, body and
// khronos are); it is accepted for interface clarity. On extreme failure to
// find a supported x-medusa variant, headers is nil; see SignPOSTE.
func SignPOST(path string, pairs [][2]string, nowMillis int64, deviceID, versionName string, body []byte, entropy *Entropy) (string, map[string]string) {
	query, headers, _, _ := signRequestStrict(path, pairs, nowMillis, deviceID, versionName, body, entropy, requestEnv)
	return query, headers
}

// SignPOSTE is SignPOST with an explicit error when no supported x-medusa
// field-13 variant can be found.
func SignPOSTE(path string, pairs [][2]string, nowMillis int64, deviceID, versionName string, body []byte, entropy *Entropy) (string, map[string]string, error) {
	query, headers, _, err := signRequestStrict(path, pairs, nowMillis, deviceID, versionName, body, entropy, requestEnv)
	return query, headers, err
}

func requestEnv(query, deviceID string) (MedusaEnv, []byte) {
	env := requestMedusaEnv(query, deviceID)
	return env, env.flags()
}

// signRequestWithEnv keeps the legacy three-value shape for callers that do
// not handle errors. It never assembles x-medusa from a zero medusaV5Input:
// on extreme variant-selector failure it returns ("", nil, 0).
func signRequestWithEnv(path string, pairs [][2]string, nowMillis int64, deviceID, versionName string, body []byte, entropy *Entropy, envFn func(query, deviceID string) (MedusaEnv, []byte)) (string, map[string]string, uint32) {
	query, headers, khronos, err := signRequestStrict(path, pairs, nowMillis, deviceID, versionName, body, entropy, envFn)
	if err != nil {
		return "", nil, 0
	}
	return query, headers, khronos
}

type medusaV5InputFinder func(query string, body []byte, ts uint32) (medusaV5Input, bool)

func signRequestStrict(path string, pairs [][2]string, nowMillis int64, deviceID, versionName string, body []byte, entropy *Entropy, envFn func(query, deviceID string) (MedusaEnv, []byte)) (string, map[string]string, uint32, error) {
	return signRequestWithFinder(path, pairs, nowMillis, deviceID, versionName, body, entropy, envFn, newMedusaV5Input)
}

// signRequestWithFinder builds the request with an injectable field-13 input
// finder so tests can exercise exhausted windows deterministically. The
// path argument is not hashed; query encoding and header derivation match
// the historical implementation byte for byte once a variant is selected.
func signRequestWithFinder(path string, pairs [][2]string, nowMillis int64, deviceID, versionName string, body []byte, entropy *Entropy, envFn func(query, deviceID string) (MedusaEnv, []byte), find medusaV5InputFinder) (string, map[string]string, uint32, error) {
	_ = path // query pairs and body are the only request bytes hashed
	ent := Entropy{}
	if entropy != nil {
		ent = *entropy
	} else {
		ent = drawEntropy(nowMillis)
	}
	hasBody := body != nil
	base := uint64(nowMillis)
	var query string
	var ticket uint64
	var khronos uint32
	var medusaIn medusaV5Input
	var ok bool
	// x-medusa field 13 has 16 variants picked by a hash of the request; this
	// package implements some of them, so step _rticket by a millisecond
	// until the request picks one. If a whole window of medusaVariantMaxSteps
	// misses, shift the base time (updating both ts and _rticket together) and
	// retry rather than ever sealing a zero medusaV5Input.
	for window := 0; window < medusaMaxTimeWindows && !ok; window++ {
		windowBase := base + uint64(window*medusaTimeBumpStepMillis)
		for offset := uint64(0); offset < medusaVariantMaxSteps; offset++ {
			ticket = windowBase + offset
			khronos = uint32(ticket / 1000)
			withTicket := append([][2]string{}, pairs...)
			withTicket = append(withTicket,
				[2]string{"ts", strconv.FormatUint(uint64(khronos), 10)},
				[2]string{"_rticket", strconv.FormatUint(ticket, 10)},
			)
			query = encodeQuery(withTicket)
			if medusaIn, ok = find(query, body, khronos); ok {
				break
			}
		}
	}
	if !ok {
		return "", nil, 0, fmt.Errorf("hgsign: no supported x-medusa field-13 variant after %d attempts across %d time windows", medusaMaxTimeWindows*medusaVariantMaxSteps, medusaMaxTimeWindows)
	}
	if ent.NowSecs == 0 {
		ent.NowSecs = int64(khronos)
	}
	env, flags := envFn(query, deviceID)
	headers := map[string]string{
		"Accept":                    "application/json; charset=utf-8,application/x-protobuf",
		"x-xs-from-web":             "0",
		"x-ss-req-ticket":           strconv.FormatUint(ticket, 10),
		"x-tt-request-tag":          "t=0;n=0",
		"sdk-version":               "2",
		"passport-sdk-version":      "50561",
		"x-vc-bdturing-sdk-version": "3.7.2.cn",
		"x-khronos":                 strconv.FormatUint(uint64(khronos), 10),
		"x-ladon":                   base64.StdEncoding.EncodeToString(be32(khronos)),
		"x-argus":                   base64.StdEncoding.EncodeToString(le32(khronos)),
		"x-gorgon":                  xGorgonFlags(query, body, hasBody, khronos, ent.GorgonRandom, flags),
		"x-helios":                  heliosV5(khronos, ent.HeliosRandom),
		"x-medusa":                  assembleMedusaV5WithFlags(medusaIn, deviceID, env, ent.medusaRandom(), flags),
		"x-tt-dt":                   "",
	}
	if hasBody {
		headers["Content-Type"] = "application/json; charset=UTF-8"
		sum := md5Raw(body)
		headers["x-ss-stub"] = strings.ToUpper(hex.EncodeToString(sum[:]))
	}
	return query, headers, khronos, nil
}

func encodeQuery(pairs [][2]string) string {
	parts := make([]string, len(pairs))
	for i, pair := range pairs {
		parts[i] = encodeComponent(pair[0]) + "=" + encodeComponent(pair[1])
	}
	return strings.Join(parts, "&")
}

func encodeComponent(s string) string {
	const unreserved = "-_.!~*'()"
	var b strings.Builder
	for _, c := range []byte(s) {
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || strings.ContainsRune(unreserved, rune(c)) {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// medusaRandom maps the drawn entropy onto the three rand() values the SDK
// uses. rand() returns 31-bit values.
func (e Entropy) medusaRandom() MedusaRandom {
	return MedusaRandom{Message: e.MessageRandom & 0x7fffffff, Key: e.Random & 0x7fffffff, Packed: e.PackedRandom & 0x7fffffff}
}

var (
	medusaEnvOnce sync.Once
	medusaEnv     MedusaEnv
)

// processMedusaEnv is the environment this process reports, fixed at first use.
func processMedusaEnv() MedusaEnv {
	medusaEnvOnce.Do(func() {
		now := time.Now()
		medusaEnv = DefaultMedusaEnv(now.UnixMilli())
		// An app process and the zygote that forked it, not the emulator's
		// fixed pair.
		medusaEnv.PID = 3000 + now.UnixNano()%25000
		medusaEnv.PPID = 500 + (now.UnixNano()/25000)%700
	})
	return medusaEnv
}

// requestMedusaEnv is the process environment shaped as the device the
// signed query describes.
func requestMedusaEnv(query, deviceID string) MedusaEnv {
	env := processMedusaEnv()
	env.Device = medusaDeviceOf(query, deviceID)
	return env
}

func drawEntropy(nowMillis int64) Entropy {
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	n := binary.LittleEndian.Uint64(buf[:8])
	return Entropy{
		EnvLaunch:     100 + int64(n%21),
		EnvPID:        10001 + int64(binary.LittleEndian.Uint16(buf[8:10])%2000),
		NowSecs:       nowMillis / 1000,
		MessageRandom: binary.LittleEndian.Uint32(buf[0:4]),
		Random:        binary.LittleEndian.Uint32(buf[4:8]),
		PackedRandom:  binary.LittleEndian.Uint32(buf[8:12]),
		GorgonRandom:  uint32(binary.LittleEndian.Uint16(buf[12:14])),
		HeliosRandom:  binary.LittleEndian.Uint32(buf[12:16]),
	}
}
