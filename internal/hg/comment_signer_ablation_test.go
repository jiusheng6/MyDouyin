package hg

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/bits"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

type signerVariant struct {
	name         string
	stubBody     bool
	gorgonBody   bool
	argusBody    bool
	innerAid     string
	innerVer     string
	innerSDK     string
	innerSDKCode uint64
	ladonAid     string
}

func ablationGorgon(query string, bodyMD5 [16]byte, useBody bool, ts int64, nonce []byte) string {
	first := byte(((int(nonce[0])%7 + 1) << 5) & 0xff)
	second := byte(0xe0 | (nonce[1] & 0x0f))
	var input [20]byte
	qmd5 := md5.Sum([]byte(query))
	copy(input[0:4], qmd5[0:4])
	if useBody {
		copy(input[4:8], bodyMD5[0:4])
	}
	copy(input[12:16], fqGorgonConst)
	binary.BigEndian.PutUint32(input[16:20], uint32(ts))
	key := [8]byte{0x4a, 0, 0x16, second, 0x47, 0x6c, 0, first}
	var box [256]byte
	for i := range box {
		box[i] = byte(i)
	}
	var j byte
	for i := range box {
		j = byte(int(j) + int(box[i]) + int(key[i%8]))
		box[i] = box[j]
	}
	j = 0
	for n := range input {
		i := byte(n + 1)
		j = byte(int(j) + int(box[i]))
		box[i] = box[j]
		input[n] ^= box[byte(int(box[i])+int(box[j]))]
	}
	for i := range input {
		v := input[i]
		swapped := (v << 4) | (v >> 4)
		next := input[(i+1)%len(input)]
		input[i] = bits.Reverse8(swapped^next) ^ 0xeb
	}
	var out [26]byte
	out[0], out[1], out[2], out[3] = 0x84, 0x04, first, second
	copy(out[6:], input[:])
	return hex.EncodeToString(out[:])
}

func ablationLadon(ts int64, salt []byte, aid string) string {
	buf := append(append([]byte{}, salt...), "8662"...)
	sum := md5.Sum(buf)
	ascii := []byte(hex.EncodeToString(sum[:]))
	queue := [2]uint64{binary.LittleEndian.Uint64(ascii[16:24]), binary.LittleEndian.Uint64(ascii[24:32])}
	qHead := 0
	qBuf := append([]uint64{}, queue[0], queue[1])
	left := binary.LittleEndian.Uint64(ascii[0:8])
	right := binary.LittleEndian.Uint64(ascii[8:16])
	var keys [34]uint64
	for i := range keys {
		keys[i] = left
		next := (bits.RotateLeft64(right, -8) + left) ^ uint64(i)
		qBuf = append(qBuf, next)
		left = next ^ bits.RotateLeft64(left, 3)
		right = qBuf[qHead]
		qHead++
	}
	plain := pkcs7Pad([]byte(fmt.Sprintf("%d-1611921764-%s", ts, aid)), 16)
	out := append([]byte{}, salt...)
	for at := 0; at < len(plain); at += 16 {
		a := binary.LittleEndian.Uint64(plain[at : at+8])
		b := binary.LittleEndian.Uint64(plain[at+8 : at+16])
		for _, k := range keys {
			b = k ^ (a + bits.RotateLeft64(b, -8))
			a = b ^ bits.RotateLeft64(a, 3)
		}
		var blk [16]byte
		binary.LittleEndian.PutUint64(blk[0:8], a)
		binary.LittleEndian.PutUint64(blk[8:16], b)
		out = append(out, blk[:]...)
	}
	return base64.StdEncoding.EncodeToString(out)
}

func ablationArgus(query string, bodyMD5 [16]byte, useBody bool, ts int64, nonce []byte, aid, ver, sdk string, sdkCode uint64) string {
	randomVal := uint64(binary.LittleEndian.Uint32(nonce[6:10]))
	var nested protoBuf
	nested.varint(1, uint64(2+(int(nonce[10])%49)*2))
	nested.varint(2, 1388734)
	nested.varint(3, 1388734)
	nested.varint(4, 1388734)
	var bHash [32]byte
	if useBody {
		bHash = sm3Sum(bodyMD5[:])
	} else {
		bHash = sm3Sum(make([]byte, 16))
	}
	sm3Query := sm3Sum([]byte(query))
	var msg protoBuf
	msg.varint(1, 0x40401252)
	msg.varint(2, 2)
	msg.varint(3, randomVal)
	msg.bytes(4, []byte(aid))
	msg.bytes(6, []byte("1611921764"))
	msg.bytes(7, []byte(ver))
	msg.bytes(8, []byte(sdk))
	msg.varint(9, sdkCode)
	msg.bytes(10, make([]byte, 8))
	msg.varint(12, uint64(ts)*2)
	msg.bytes(13, bHash[:6])
	msg.bytes(14, sm3Query[:6])
	msg.bytes(15, nested.buf)
	msg.bytes(20, []byte("none"))
	msg.varint(21, 738)

	deriveInput := make([]byte, 0, len(fqArgusSecret)*2+len(fqArgusSalt))
	deriveInput = append(deriveInput, fqArgusSecret...)
	deriveInput = append(deriveInput, fqArgusSalt...)
	deriveInput = append(deriveInput, fqArgusSecret...)
	derived := sm3Sum(deriveInput)
	var keys [72]uint64
	for i := 0; i < 4; i++ {
		keys[i] = binary.LittleEndian.Uint64(derived[i*8 : i*8+8])
	}
	for i := 4; i < 72; i++ {
		x := bits.RotateLeft64(keys[i-1], -3) ^ keys[i-3]
		keys[i] = (^keys[i-4]) ^ x ^ bits.RotateLeft64(x, -1) ^ ((fqSimonSeed >> ((i - 4) % 62)) & 1) ^ 3
	}
	blocks := pkcs7Pad(msg.buf, 16)
	enc := make([]byte, 0, len(blocks))
	for at := 0; at < len(blocks); at += 16 {
		a := binary.LittleEndian.Uint64(blocks[at : at+8])
		b := binary.LittleEndian.Uint64(blocks[at+8 : at+16])
		for _, k := range keys {
			next := a ^ (bits.RotateLeft64(b, 1) & bits.RotateLeft64(b, 8)) ^ bits.RotateLeft64(b, 2) ^ k
			a = b
			b = next
		}
		var blk [16]byte
		binary.LittleEndian.PutUint64(blk[0:8], a)
		binary.LittleEndian.PutUint64(blk[8:16], b)
		enc = append(enc, blk[:]...)
	}
	joined := make([]byte, len(fqArgusMask)+len(enc))
	copy(joined, fqArgusMask)
	for i, b := range enc {
		joined[len(fqArgusMask)+i] = b ^ fqArgusMask[i%8]
	}
	for i, j := 0, len(joined)-1; i < j; i, j = i+1, j-1 {
		joined[i], joined[j] = joined[j], joined[i]
	}
	container := append(append(append([]byte{}, fqArgusHead...), joined...), fqArgusTail...)
	aesKey := md5.Sum(fqArgusSecret[0:16])
	aesIV := md5.Sum(fqArgusSecret[16:32])
	blkCipher, _ := aes.NewCipher(aesKey[:])
	padded := pkcs7Pad(container, aes.BlockSize)
	ciphertext := make([]byte, len(padded))
	cipher.NewCBCEncrypter(blkCipher, aesIV[:]).CryptBlocks(ciphertext, padded)
	final := append(append([]byte{}, fqArgusPrefix...), ciphertext...)
	return base64.StdEncoding.EncodeToString(final)
}

func (v signerVariant) headers(query string, body []byte, nowMs int64, nonce []byte) map[string]string {
	ts := nowMs / 1000
	bodyMD5 := md5.Sum(body)
	bstub := ""
	if v.stubBody {
		bstub = strings.ToUpper(hex.EncodeToString(bodyMD5[:]))
	}
	return map[string]string{
		"X-Gorgon":        ablationGorgon(query, bodyMD5, v.gorgonBody, ts, nonce),
		"X-Khronos":       strconv.FormatInt(ts, 10),
		"X-SS-Req-Ticket": strconv.FormatInt(nowMs, 10),
		"X-SS-STUB":       bstub,
		"X-Argus":         ablationArgus(query, bodyMD5, v.argusBody, ts, nonce, v.innerAid, v.innerVer, v.innerSDK, v.innerSDKCode),
		"X-Ladon":         ablationLadon(ts, nonce[2:6], v.ladonAid),
	}
}

func ablationPost(c *Client, v signerVariant, relPath string, payload map[string]any, source, channel int) ([]byte, int, error) {
	bodyBytes, _ := json.Marshal(payload)
	nowMs := time.Now().UnixMilli()
	deviceID, iid := c.commentIdentity()
	encodedQuery := buildCommentQuery(nowMs, deviceID, iid)
	var nonce [11]byte
	_, _ = rand.Read(nonce[:])
	hc, origin := c.commentHTTP()
	fullURL := fmt.Sprintf("%s/novel/commentapi/%s/v1/?%s", origin, relPath, encodedQuery)
	req, _ := http.NewRequest(http.MethodPost, fullURL, bytes.NewReader(bodyBytes))
	req.Header.Set("User-Agent", commentUserAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("X-XS-From-Web", "0")
	req.Header.Set("Sdk-Version", "2")
	req.Header.Set("Comment-Source", strconv.Itoa(source))
	req.Header.Set("Server-Channel", strconv.Itoa(channel))
	for k, val := range v.headers(encodedQuery, bodyBytes, nowMs, nonce[:]) {
		req.Header.Set(k, val)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return raw, resp.StatusCode, nil
}

func TestLiveCommentSignerAblation(t *testing.T) {
	if testing.Short() {
		t.Skip("live comment signer ablation; run without -short")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	c, err := New(Config{ProfileDir: t.TempDir(), Direct: true, PlaybackConfigURL: "-"})
	if err != nil {
		t.Fatal(err)
	}
	_ = url.PathEscape
	disc, err := c.Discover(ctx, "推荐", "")
	if err != nil || len(disc.Items) == 0 {
		t.Fatalf("Discover: %v", err)
	}
	var seriesID, epID, rootCommentID string
	for _, s := range disc.Items {
		eps, eerr := c.ListEpisodes(ctx, s.ID)
		if eerr != nil || len(eps) == 0 {
			continue
		}
		epPage, eerr := c.ListEpisodeComments(ctx, s.ID, eps[0].ID, "")
		if eerr != nil || len(epPage.Items) == 0 {
			continue
		}
		srPage, serr := c.ListSeriesComments(ctx, s.ID, "")
		if serr != nil || len(srPage.Items) == 0 {
			continue
		}
		var cid string
		for _, cm := range epPage.Items {
			if cm.ReplyCount > 0 {
				cid = cm.ID
				break
			}
		}
		if cid == "" {
			continue
		}
		repPage, rerr := c.ListEpisodeReplies(ctx, s.ID, eps[0].ID, cid, "")
		if rerr != nil || len(repPage.Items) == 0 {
			continue
		}
		seriesID, epID, rootCommentID = s.ID, eps[0].ID, cid
		break
	}
	if seriesID == "" {
		t.Fatal("no series with non-empty ep comments, reviews, replies")
	}
	t.Logf("target series=%s ep=%s rootComment=%s", seriesID, epID, rootCommentID)

	variants := []signerVariant{
		{name: "baseline", innerAid: "3019", innerVer: "6.8.1.32", innerSDK: "v04.07.01-ml-android", innerSDKCode: 135135744, ladonAid: "3019"},
		{name: "A_stub_md5", stubBody: true, innerAid: "3019", innerVer: "6.8.1.32", innerSDK: "v04.07.01-ml-android", innerSDKCode: 135135744, ladonAid: "3019"},
		{name: "B_inner_aid_ver", innerAid: "8662", innerVer: "7.3.5.32", innerSDK: "v04.07.01-ml-android", innerSDKCode: 135135744, ladonAid: "8662"},
		{name: "B2_inner_aid_ver_sdk10", innerAid: "8662", innerVer: "7.3.5.32", innerSDK: "v04.10.03-ml-android", innerSDKCode: 135135744, ladonAid: "8662"},
		{name: "C_A_plus_B", stubBody: true, innerAid: "8662", innerVer: "7.3.5.32", innerSDK: "v04.07.01-ml-android", innerSDKCode: 135135744, ladonAid: "8662"},
		{name: "D_A_plus_body_crypto_old_id", stubBody: true, gorgonBody: true, argusBody: true, innerAid: "3019", innerVer: "6.8.1.32", innerSDK: "v04.07.01-ml-android", innerSDKCode: 135135744, ladonAid: "3019"},
		{name: "E_full_body_crypto_inner_8662", stubBody: true, gorgonBody: true, argusBody: true, innerAid: "8662", innerVer: "7.3.5.32", innerSDK: "v04.07.01-ml-android", innerSDKCode: 135135744, ladonAid: "8662"},
		{name: "F_full_body_crypto_sdk10", stubBody: true, gorgonBody: true, argusBody: true, innerAid: "8662", innerVer: "7.3.5.32", innerSDK: "v04.10.03-ml-android", innerSDKCode: 135135744, ladonAid: "8662"},
	}

	for _, v := range variants {
		epPayload := map[string]any{
			"aid": 8662, "comment_source": 4, "server_channel": 18, "group_id": epID, "group_type": 30,
			"comment_type": 4, "sort": 1, "need_count": true, "count": 20, "cursor": "", "compliance_status": 0,
			"business_param": map[string]any{"book_id": seriesID, "req_type": 0},
		}
		raw1, st1, err1 := ablationPost(c, v, "comment/list/"+url.PathEscape(epID), epPayload, 4, 18)
		p1, pe1 := parseCommentListResponse(raw1, seriesID, epID, "", false)
		time.Sleep(150 * time.Millisecond)

		srPayload := map[string]any{
			"comment_source": 1, "server_channel": 34, "group_id": seriesID, "group_type": 1,
			"comment_type": 2, "sort": 1, "count": 10,
			"business_param": map[string]any{"book_id": seriesID, "need_count": true, "real_level": 2, "req_type": 0},
		}
		raw2, st2, err2 := ablationPost(c, v, "comment/list/"+url.PathEscape(seriesID), srPayload, 1, 34)
		p2, pe2 := parseCommentListResponse(raw2, seriesID, seriesID, "", true)
		time.Sleep(150 * time.Millisecond)

		repPayload := map[string]any{
			"aid": 8662, "comment_id": rootCommentID, "comment_source": 504, "comment_type": 4,
			"compliance_status": 0, "count": 10, "cursor": "", "group_id": epID, "group_type": 30,
			"server_channel": 18, "business_param": map[string]any{"book_id": seriesID, "need_count": false},
		}
		raw3, st3, err3 := ablationPost(c, v, "reply/list/"+url.PathEscape(rootCommentID), repPayload, 504, 18)
		p3, pe3 := parseReplyListResponse(raw3, seriesID, epID, "")
		time.Sleep(200 * time.Millisecond)

		codeOf := func(raw []byte) string {
			obj, _ := decodeJSONObject(raw)
			return stringField(obj, "code")
		}
		t.Logf("VARIANT %-34s | ep: http=%d code=%s err=%v parseErr=%v items=%d total=%d | sr: http=%d code=%s err=%v parseErr=%v items=%d score=%s | rep: http=%d code=%s err=%v parseErr=%v items=%d total=%d",
			v.name,
			st1, codeOf(raw1), err1, pe1, len(p1.Items), p1.Total,
			st2, codeOf(raw2), err2, pe2, len(p2.Items), p2.Score,
			st3, codeOf(raw3), err3, pe3, len(p3.Items), p3.Total)
	}
}
