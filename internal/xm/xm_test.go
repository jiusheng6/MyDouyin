package xm_test

import (
	"crypto/aes"
	"crypto/md5"
	"crypto/rc4"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/testutil"
	"douyin/internal/xm"
)

func encryptTestAESECB(t *testing.T, key, plain []byte) []byte {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	bs := block.BlockSize()
	pad := bs - (len(plain) % bs)
	buf := make([]byte, len(plain)+pad)
	copy(buf, plain)
	for i := len(plain); i < len(buf); i++ {
		buf[i] = byte(pad)
	}
	out := make([]byte, len(buf))
	for i := 0; i < len(buf); i += bs {
		block.Encrypt(out[i:i+bs], buf[i:i+bs])
	}
	return out
}

func decryptTestAESECB(t *testing.T, key, ct []byte) []byte {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	bs := block.BlockSize()
	if len(ct) == 0 || len(ct)%bs != 0 {
		t.Fatalf("bad ciphertext len %d", len(ct))
	}
	out := make([]byte, len(ct))
	for i := 0; i < len(ct); i += bs {
		block.Decrypt(out[i:i+bs], ct[i:i+bs])
	}
	pad := int(out[len(out)-1])
	return out[:len(out)-pad]
}

func encryptTestRC4(t *testing.T, key, plain []byte) []byte {
	t.Helper()
	c, err := rc4.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	dst := make([]byte, len(plain))
	c.XORKeyStream(dst, plain)
	return dst
}

func allHostsMap(u string) map[string]string {
	return map[string]string{
		xm.HostMobile:    u,
		xm.HostMobwsa:    u,
		xm.HostMpaywsa:   u,
		xm.HostPassport:  u,
		xm.HostWWW:       u,
		xm.HostPC:        u,
		xm.HostSearch:    u,
		xm.HostM:         u,
		xm.HostCollector: u,
	}
}

func TestBaseInfoPlayAndTACTicketFormat(t *testing.T) {
	playKey, _ := hex.DecodeString("bf56792c145e706d1dd26c04feba6a8c")
	material, _ := hex.DecodeString("b0b1a8ac34e66efa95c7f4157cf8b6ba33dfc2075e41fb964f2e12dcaa")

	const (
		wantUID   = "778899"
		wantDevID = "11111111-2222-4333-8444-555555555555"
		wantTrack = "99001122"
	)

	var gotXTK, gotCookie string
	var gotDecryptedReq string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/revision/user/basic":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"uid":778899,"nickName":"测试听友","logoPic":"//imagev2.xmcdn.com/group1/avatar.jpg","isVip":true}}`)
		case "/fmobile-track/fmobile/track/v2/baseInfo":
			gotXTK = r.Header.Get("x-tk")
			gotCookie = r.Header.Get("Cookie")
			var reqBody struct {
				Data string `json:"data"`
			}
			if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
				t.Errorf("decode baseInfo body: %v", err)
			}
			clean := strings.ReplaceAll(reqBody.Data, "\n", "")
			ct, err := base64.URLEncoding.DecodeString(clean)
			if err != nil {
				t.Errorf("decode baseInfo base64: %v", err)
			} else {
				gotDecryptedReq = string(decryptTestAESECB(t, playKey, ct))
			}

			encURL := base64.StdEncoding.EncodeToString(encryptTestAESECB(t, playKey, []byte("http://audiopay.cos.tx.xmcdn.com/group9/M00/hq128.m4a")))
			trackInfoStr, _ := json.Marshal(`{"trackId":99001122,"duration":1845,"isPaid":false,"isFree":true,"isAuthorized":true}`)
			playListStr, _ := json.Marshal(`[{"type":"mp3_64","url":"http://aod.cos.tx.xmcdn.com/low.mp3"},{"type":"m4a_128","url":"` + encURL + `"}]`)
			innerJSON := fmt.Sprintf(`{"trackInfo":%s,"playUrlList":%s}`, trackInfoStr, playListStr)
			respCT := encryptTestAESECB(t, playKey, []byte(innerJSON))
			respB64 := base64.URLEncoding.EncodeToString(respCT)
			// Inject CRLF line breaks as mobile responses do.
			if len(respB64) > 40 {
				respB64 = respB64[:40] + "\r\n" + respB64[40:]
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0, "data": respB64})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	c := xm.New(xm.Config{
		ProfileDir: dir,
		Client:     srv.Client(),
		BaseURLs:   allHostsMap(srv.URL),
	})
	sess, err := c.ImportCookie(t.Context(), fmt.Sprintf("1&_token=%s%%26secret_xyz; 1&_device=android&%s&3.4.10", wantUID, wantDevID))
	if err != nil {
		t.Fatalf("ImportCookie: %v", err)
	}
	if sess.UID != wantUID || sess.DeviceID != wantDevID || !sess.IsVIP || sess.AvatarURL != "https://imagev2.xmcdn.com/group1/avatar.jpg" {
		t.Fatalf("unexpected imported session: %+v", sess)
	}

	src, err := c.ResolvePlay(t.Context(), wantTrack)
	if err != nil {
		t.Fatalf("ResolvePlay: %v", err)
	}
	if src.Quality != "m4a_128" || src.Format != "m4a" || src.DurationSec != 1845 {
		t.Fatalf("unexpected PlaySource metadata: %+v", src)
	}
	if src.URL != "https://audiopay.cos.tx.xmcdn.com/group9/M00/hq128.m4a" {
		t.Fatalf("PlaySource.URL = %q, want HTTPS-upgraded decrypted m4a_128 URL", src.URL)
	}
	if gotDecryptedReq != `{"device":"android","trackId":"99001122"}` {
		t.Fatalf("decrypted baseInfo request = %q", gotDecryptedReq)
	}
	if !strings.Contains(gotCookie, "1&_token=778899&secret_xyz") || !strings.Contains(gotCookie, "impl=com.ximalaya.ting.lite") {
		t.Fatalf("unexpected Lite Cookie: %q", gotCookie)
	}

	if !strings.HasPrefix(gotXTK, "TAC") {
		t.Fatalf("x-tk missing TAC prefix: %q", gotXTK)
	}
	rawTAC, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(gotXTK, "TAC"))
	if err != nil {
		t.Fatalf("decode TAC base64url: %v", err)
	}
	wantSuffix := "com.ximalaya.ting.lite!1.3.24!3.4.10.3!b=lite&s=lite_track_play_url&&u=" + wantUID
	if len(rawTAC) != 36+32+len(wantSuffix) {
		t.Fatalf("TAC byte length = %d, want %d", len(rawTAC), 36+32+len(wantSuffix))
	}
	payload := rawTAC[:36]
	digest := rawTAC[36:68]
	suffix := rawTAC[68:]
	if string(suffix) != wantSuffix {
		t.Fatalf("TAC suffix = %q, want %q", string(suffix), wantSuffix)
	}
	ts := int64(binary.BigEndian.Uint32(payload[0:4]))
	if diff := time.Now().Unix() - ts; diff < -30 || diff > 30 {
		t.Fatalf("TAC timestamp %d too far from now", ts)
	}
	wantIdentity := md5.Sum([]byte(wantUID + "|" + wantDevID))
	if string(payload[4:20]) != string(wantIdentity[:]) {
		t.Fatal("TAC identity MD5 mismatch")
	}
	var uuid [16]byte
	for i := 0; i < 16; i++ {
		uuid[i] = payload[20+i] ^ wantIdentity[i]
	}
	if (uuid[6]>>4) != 4 || (uuid[8]>>6) != 2 {
		t.Fatalf("TAC XOR-unmasked UUID is not RFC 4122 v4: %x", uuid)
	}
	h := sha256.New()
	h.Write(payload)
	h.Write([]byte("TAC"))
	h.Write(material)
	h.Write(suffix)
	if string(digest) != string(h.Sum(nil)) {
		t.Fatal("TAC SHA-256 digest mismatch")
	}
}

func TestMpaywsaVIPResolutionUsesListenerUIDAndRejectsTrials(t *testing.T) {
	fileKey := []byte("a0QnjTaA9YicRj7H")
	epKey := []byte("MZe3GV3txvMOKb1p")

	const (
		listenerUID = "55667788"
		uploaderUID = "10000001"
	)

	var mpayXTK string
	authorized := true

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/revision/user/basic":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"uid":55667788,"nickName":"VIP用户","isVip":true}}`)
		case r.URL.Path == "/fmobile-track/fmobile/track/v2/baseInfo":
			playKey, _ := hex.DecodeString("bf56792c145e706d1dd26c04feba6a8c")
			inner := `{"trackInfo":{"trackId":4455,"duration":600,"isPaid":true,"isFree":false,"isAuthorized":false,"isTrial":true},"playUrlList":[]}`
			b64 := base64.URLEncoding.EncodeToString(encryptTestAESECB(t, playKey, []byte(inner)))
			_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0, "data": b64})
		case r.URL.Path == "/lite-mobile/audi/func/v1/config":
			data := map[string]string{
				"newDevice":               encryptQuotaField(t, "false", time.Now()),
				"availableListenDuration": encryptQuotaField(t, "7200", time.Now()),
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0, "data": data})
		case strings.HasPrefix(r.URL.Path, "/mobile/track/pay/4455/"):
			mpayXTK = r.Header.Get("x-tk")
			fileID := base64.StdEncoding.EncodeToString(encryptTestAESECB(t, fileKey, []byte("group5/M01/paid/episode4455.m4a")))
			ep := base64.StdEncoding.EncodeToString(encryptTestRC4(t, epKey, []byte("bk99-sig88-tok77-1700001234")))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ret":          0,
				"uid":          uploaderUID, // uploader UID, MUST NOT be used in query
				"domain":       "http://audiopay.cos.tx.xmcdn.com",
				"apiVersion":   "1.0.0",
				"fileId":       fileID,
				"ep":           ep,
				"duration":     920,
				"isAuthorized": authorized,
				"isPreview":    false,
				"isTrial":      !authorized,
			})
		case r.URL.Path == "/mobile/track/4455":
			_, _ = io.WriteString(w, `{"ret":0,"trackId":4455,"isPaid":true,"isFree":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := xm.New(xm.Config{
		ProfileDir: t.TempDir(),
		Client:     srv.Client(),
		BaseURLs:   allHostsMap(srv.URL),
	})
	if _, err := c.ImportCookie(t.Context(), `[{"name":"1&_token","value":"55667788&vip_sec"}]`); err != nil {
		t.Fatal(err)
	}

	src, err := c.ResolvePlay(t.Context(), "4455")
	if err != nil {
		t.Fatalf("ResolvePlay VIP: %v", err)
	}
	if mpayXTK != "" {
		t.Fatalf("mpaywsa must not send x-tk header, got %q", mpayXTK)
	}
	wantURL := "https://audiopay.cos.tx.xmcdn.com/download/1.0.0/group5/M01/paid/episode4455.m4a?buy_key=bk99&duration=920&sign=sig88&timestamp=1700001234&token=tok77&uid=" + listenerUID + "&is_charge=true"
	if src.URL != wantURL {
		t.Fatalf("mpaywsa URL =\n  %s\nwant:\n  %s", src.URL, wantURL)
	}
	if strings.Contains(src.URL, uploaderUID) {
		t.Fatalf("mpaywsa URL leaked uploader UID %s instead of listener UID %s", uploaderUID, listenerUID)
	}

	authorized = false
	if _, err := c.ResolvePlay(t.Context(), "4455"); !errors.Is(err, xm.ErrVIPRequired) {
		t.Fatalf("expected ErrVIPRequired when unauthorized, got %v", err)
	}
}

func TestCookieDomainIsolationAndRedirectUpgrade(t *testing.T) {
	var mu sync.Mutex
	cookiesByRoute := map[string]string{}
	headersByRoute := map[string]http.Header{}
	var redirectRange string

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		mu.Lock()
		cookiesByRoute[key] = r.Header.Get("Cookie")
		headersByRoute[key] = r.Header.Clone()
		mu.Unlock()

		switch {
		case r.URL.Path == "/revision/user/basic":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"uid":12345,"nickName":"隔离测试"}}`)
		case r.URL.Path == "/revision/category/v2/allCategory":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"categories":[{"id":3,"name":"youshengshu","title":"有声书","parentId":0,"isDisplay":true},{"id":99,"name":"sub","title":"子分类","parentId":3}]}}`)
		case r.URL.Path == "/revision/search":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"result":{"response":{"numFound":1,"totalPage":1,"docs":[{"url":"/album/7701","title":"<em>三体</em>广播剧","cover_path":"group7/M00/cover.jpg","nickname":"729声工场","tracks":80,"play":500000,"is_finished":true}]}}}}`)
		case r.URL.Path == "/hotWordBillboard/list/2.0":
			_, _ = io.WriteString(w, `{"hotWordList":[{"word":"三体"},{"word":"凡人修仙传"}]}`)
		case r.URL.Path == "/mobile/v1/album/info":
			_, _ = io.WriteString(w, `{"ret":0,"data":{"albumId":7701,"title":"三体广播剧","isRecordDesc":false,"coverLarge":"storages/123/cover.png"}}`)
		case r.URL.Path == "/mobile/track/301":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ret":        0,
				"trackId":    301,
				"duration":   360,
				"playPathHq": "https://mobile.ximalaya.com/mobile/redirect/free/301",
			})
		case r.URL.Path == "/mobile/redirect/free/301":
			redirectRange = r.Header.Get("Range")
			w.Header().Set("Location", "http://aod.cos.tx.xmcdn.com/group2/M00/free301.m4a")
			w.WriteHeader(http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := xm.New(xm.Config{
		ProfileDir: t.TempDir(),
		Client:     srv.Client(),
		BaseURLs:   allHostsMap(srv.URL),
	})
	if _, err := c.ImportCookie(t.Context(), `{"token":"12345&iso_tok"}`); err != nil {
		t.Fatal(err)
	}

	cats, err := c.Categories(t.Context())
	if err != nil || len(cats) != 1 || cats[0].ID != 3 {
		t.Fatalf("Categories = %+v, err=%v", cats, err)
	}
	sr, err := c.SearchAlbums(t.Context(), "三体", 1, 20)
	if err != nil || len(sr.Items) != 1 || sr.Items[0].ID != "7701" || sr.Items[0].Title != "三体广播剧" ||
		sr.Items[0].CoverURL != "https://imagev2.xmcdn.com/group7/M00/cover.jpg" || !sr.Items[0].IsFinished {
		t.Fatalf("SearchAlbums = %+v, err=%v", sr, err)
	}
	hot, err := c.HotWords(t.Context())
	if err != nil || len(hot) != 2 || hot[0] != "三体" {
		t.Fatalf("HotWords = %v, err=%v", hot, err)
	}
	alb, err := c.AlbumDetail(t.Context(), "7701")
	if err != nil || alb.CoverURL != "https://imagev2.xmcdn.com/storages/123/cover.png" {
		t.Fatalf("AlbumDetail = %+v, err=%v", alb, err)
	}

	anon := xm.New(xm.Config{
		ProfileDir: t.TempDir(),
		Client:     srv.Client(),
		BaseURLs:   allHostsMap(srv.URL),
	})
	playSrc, err := anon.ResolvePlay(t.Context(), "301")
	if err != nil {
		t.Fatalf("anon ResolvePlay: %v", err)
	}
	if playSrc.URL != "https://aod.cos.tx.xmcdn.com/group2/M00/free301.m4a" {
		t.Fatalf("redirected URL = %q, want HTTPS xmcdn URL", playSrc.URL)
	}
	if redirectRange != "bytes=0-0" {
		t.Fatalf("redirect Range header = %q, want bytes=0-0", redirectRange)
	}

	mu.Lock()
	defer mu.Unlock()
	for _, mustBeClean := range []string{
		"GET /revision/category/v2/allCategory",
		"GET /revision/search",
		"GET /hotWordBillboard/list/2.0",
		"GET /mobile/v1/album/info",
		"GET /mobile/redirect/free/301",
	} {
		if ck := cookiesByRoute[mustBeClean]; ck != "" {
			t.Errorf("%s leaked Cookie: %q", mustBeClean, ck)
		}
	}
	if ck := cookiesByRoute["GET /revision/user/basic"]; !strings.Contains(ck, "1&_token=12345&iso_tok") {
		t.Errorf("GET /revision/user/basic missing Cookie: %q", ck)
	}
	basicHdr := headersByRoute["GET /revision/user/basic"]
	if basicHdr.Get("Origin") != "https://www.ximalaya.com" || basicHdr.Get("Referer") != "https://www.ximalaya.com/" {
		t.Errorf("GET /revision/user/basic missing Origin/Referer: %+v", basicHdr)
	}
}

func TestAlbumTracksRecordDescSortInversionSparseHasMoreAnd401Retry(t *testing.T) {
	var trackCalls atomic.Int32
	var gotIsAsc string
	var retryHadCookie bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/revision/user/basic":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"uid":42,"nickName":"重试用户"}}`)
		case "/mobile/v1/album/info":
			_, _ = io.WriteString(w, `{"ret":0,"data":{"albumId":8800,"title":"倒序专辑","isRecordDesc":true}}`)
		case "/mobile/v1/album/track/v2":
			n := trackCalls.Add(1)
			if n == 1 && r.Header.Get("Cookie") != "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			retryHadCookie = r.Header.Get("Cookie") != ""
			gotIsAsc = r.URL.Query().Get("isAsc")
			// Return only 2 items on pageSize=20 (deleted tracks mid-page) with maxPageId=3!
			_, _ = io.WriteString(w, `{"ret":0,"data":{"pageId":1,"pageSize":20,"totalCount":55,"maxPageId":3,"list":[{"trackId":1001,"title":"第1集","orderNo":1,"duration":300},{"trackId":1003,"title":"第3集","orderNo":3,"duration":320}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := xm.New(xm.Config{
		ProfileDir: t.TempDir(),
		Client:     srv.Client(),
		BaseURLs:   allHostsMap(srv.URL),
	})
	if _, err := c.ImportCookie(t.Context(), "1&_token=42&tok42"); err != nil {
		t.Fatal(err)
	}

	pg, err := c.AlbumTracks(t.Context(), "8800", 1, 20, true)
	if err != nil {
		t.Fatalf("AlbumTracks: %v", err)
	}
	if trackCalls.Load() != 2 || retryHadCookie {
		t.Fatalf("expected 401 retry without Cookie: calls=%d retryHadCookie=%v", trackCalls.Load(), retryHadCookie)
	}
	if gotIsAsc != "false" {
		t.Fatalf("isAsc query = %q, want false for isRecordDesc=true & ascending=true", gotIsAsc)
	}
	if len(pg.Items) != 2 || !pg.HasMore || pg.MaxPage != 3 || pg.TotalCount != 55 {
		t.Fatalf("sparse page HasMore broken: %+v", pg)
	}
}

func TestQRLoginStateMachineAndSessionPersistence(t *testing.T) {
	const tinyPNGB64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	var pollStep atomic.Int32
	var sawGenCookieOnCheck bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/web/qrCode/gen":
			http.SetCookie(w, &http.Cookie{Name: "qr_sess", Value: "jar-ok", Path: "/"})
			_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0, "qrId": "qr-abc", "img": tinyPNGB64})
		case strings.HasPrefix(r.URL.Path, "/web/qrCode/check/qr-abc/"):
			if ck, err := r.Cookie("qr_sess"); err == nil && ck.Value == "jar-ok" {
				sawGenCookieOnCheck = true
			}
			switch pollStep.Add(1) {
			case 1:
				_, _ = io.WriteString(w, `{"ret":32000,"msg":"等待扫码"}`)
			case 2:
				_, _ = io.WriteString(w, `{"ret":32001,"msg":"二维码已失效"}`)
			default:
				w.Header().Add("Set-Cookie", "1&_token=909090%26qr_secret_token; Path=/; HttpOnly")
				_, _ = io.WriteString(w, `{"ret":0,"msg":"ok"}`)
			}
		case r.URL.Path == "/revision/user/basic":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"uid":909090,"nickName":"扫码听友","isVip":false}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	c := xm.New(xm.Config{
		ProfileDir: dir,
		Client:     srv.Client(),
		BaseURLs:   allHostsMap(srv.URL),
	})

	qr, err := c.QRStart(t.Context())
	if err != nil {
		t.Fatalf("QRStart: %v", err)
	}
	if qr.ID != "qr-abc" || qr.ExpiresIn != 120 || len(qr.ImagePNG) == 0 || !strings.HasPrefix(qr.DataURL, "data:image/png;base64,") {
		t.Fatalf("unexpected QRCode: %+v", qr)
	}

	res1, err := c.QRPoll(t.Context(), qr.ID)
	if err != nil || res1.Status != xm.QRWaiting || !sawGenCookieOnCheck {
		t.Fatalf("poll 1 = %+v, err=%v, sawGenCookieOnCheck=%v", res1, err, sawGenCookieOnCheck)
	}

	res2, err := c.QRPoll(t.Context(), qr.ID)
	if err != nil || res2.Status != xm.QRExpired {
		t.Fatalf("poll 2 = %+v, err=%v", res2, err)
	}

	qr2, err := c.QRStart(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	res3, err := c.QRPoll(t.Context(), qr2.ID)
	if err != nil || res3.Status != xm.QROK {
		t.Fatalf("poll 3 = %+v, err=%v", res3, err)
	}
	if res3.Session.UID != "909090" || res3.Session.Token != "909090&qr_secret_token" || res3.Session.Nickname != "扫码听友" {
		t.Fatalf("poll 3 session = %+v", res3.Session)
	}

	sessFile := filepath.Join(dir, "ximalaya-session.json")
	testutil.RequireMode(t, sessFile, 0o600)

	reloaded := xm.New(xm.Config{ProfileDir: dir, Client: srv.Client(), BaseURLs: allHostsMap(srv.URL)})
	if !reloaded.LoggedIn() || reloaded.CurrentSession().UID != "909090" {
		t.Fatalf("reloaded session = %+v", reloaded.CurrentSession())
	}
}

func TestRankBoardsV3(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/revision/rank/v3/cluster":
			io.WriteString(w, `{"ret":200,"data":{"clusterType":[
				{"rankClusterTypeId":0,"rankClusterTypeTitle":"推荐","rankClusterCategories":[]},
				{"rankClusterTypeId":14,"rankClusterTypeTitle":"新品榜","rankType":2,"rankClusterCategories":[
					{"rankClusterId":70,"rankClusterTitle":"有声书","rankId":71}
				]},
				{"rankClusterTypeId":17,"rankClusterTypeTitle":"实力主播","rankType":3,"rankClusterCategories":[
					{"rankClusterId":74,"rankClusterTitle":"有声书主播"}
				]}
			]}}`)
		case "/revision/rank/v3/element":
			if r.URL.Query().Get("typeId") != "14" || r.URL.Query().Get("clusterId") != "70" {
				t.Errorf("unexpected rank query %s", r.URL.RawQuery)
			}
			io.WriteString(w, `{"ret":200,"data":{"rankList":[{"albums":[
				{"id":123,"albumTitle":"测试专辑","cover":"storages/cover.jpg"}
			]}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := xm.New(xm.Config{Client: srv.Client(), BaseURLs: allHostsMap(srv.URL)})
	boards, err := c.RankBoards(t.Context())
	want := xm.RankBoard{ID: "14:70", TypeID: 14, ClusterID: 70, Title: "新品榜 · 有声书"}
	if err != nil || len(boards) != 1 || boards[0] != want {
		t.Fatalf("RankBoards = %+v, err=%v, want [%+v]", boards, err, want)
	}
	albums, err := c.RankAlbums(t.Context(), boards[0].TypeID, boards[0].ClusterID)
	if err != nil || len(albums) != 1 || albums[0].ID != "123" || albums[0].CoverURL != "https://imagev2.xmcdn.com/storages/cover.jpg" {
		t.Fatalf("RankAlbums = %+v, err=%v", albums, err)
	}
}

func TestLocalSubscriptionsHomeFallbackAndHistorySignature(t *testing.T) {
	var gotHistorySig, gotHistoryMerge, gotHistoryUA string
	var gotCloudSubPost string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/lite-mobile/index/v1/modules/"):
			_, _ = io.WriteString(w, `{"ret":0,"data":{"modules":{"list":[]}}}`)
		case r.URL.Path == "/revision/category/v2/albums":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"total":1,"albums":[{"albumId":501,"albumTitle":"兜底有声书","albumUserNickName":"主播A","albumCoverPath":"//imagev2.xmcdn.com/c501.jpg"}]}}`)
		case r.URL.Path == "/revision/user/basic":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"uid":6677,"nickName":"书架用户"}}`)
		case strings.HasPrefix(r.URL.Path, "/fsubscribe-web/subscribe/comprehensive/rank/"):
			_, _ = io.WriteString(w, `{"ret":0,"data":{"albumsInfo":[{"id":502,"title":"云端订阅书","anchorName":"主播B"}]}}`)
		case r.URL.Path == "/subscribe/album-subscribe/and/ask-anchor-info":
			_ = r.ParseForm()
			gotCloudSubPost = r.FormValue("albumId")
			// Return idempotent code 111 ("already subscribed") which must be treated as success.
			_, _ = io.WriteString(w, `{"ret":111,"msg":"already subscribed"}`)
		case r.URL.Path == "/nyx/v1/history/merge/android":
			gotHistoryUA = r.Header.Get("User-Agent")
			_ = r.ParseForm()
			gotHistoryMerge = r.FormValue("mergeRecords")
			gotHistorySig = r.FormValue("signature")
			_, _ = io.WriteString(w, `{"ret":0,"data":{"syncPoint":1700000500000}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	c := xm.New(xm.Config{
		ProfileDir: dir,
		Client:     srv.Client(),
		BaseURLs:   allHostsMap(srv.URL),
	})

	feed, err := c.HomeFeed(t.Context(), 0, 0)
	if err != nil || len(feed.Items) != 1 || feed.Items[0].ID != "501" {
		t.Fatalf("HomeFeed fallback = %+v, err=%v", feed, err)
	}

	if err := c.SetSubscribed(t.Context(), feed.Items[0], true); err != nil {
		t.Fatalf("SetSubscribed signed-out: %v", err)
	}
	if !c.IsSubscribed("501") {
		t.Fatal("expected IsSubscribed(501) == true")
	}
	if _, err := os.Stat(filepath.Join(dir, "ximalaya-subs.json")); err != nil {
		t.Fatalf("subs file not written: %v", err)
	}

	c2 := xm.New(xm.Config{ProfileDir: dir, Client: srv.Client(), BaseURLs: allHostsMap(srv.URL)})
	if !c2.IsSubscribed("501") {
		t.Fatal("reloaded client lost local subscription 501")
	}

	if _, err := c2.ImportCookie(t.Context(), `{"token":"6677&SecABC","deviceId":"Dev-UUID-Upper"}`); err != nil {
		t.Fatal(err)
	}
	subs, err := c2.Subscriptions(t.Context())
	if err != nil || len(subs) != 2 || subs[0].ID != "501" || subs[1].ID != "502" {
		t.Fatalf("merged Subscriptions = %+v, err=%v", subs, err)
	}
	if err := c2.SetSubscribed(t.Context(), xm.Album{ID: "503", Title: "新订阅"}, true); err != nil {
		t.Fatalf("SetSubscribed signed-in: %v", err)
	}
	if gotCloudSubPost != "503" {
		t.Fatalf("cloud subscribe post albumId = %q, want 503", gotCloudSubPost)
	}

	err = c2.ReportHistory(t.Context(), xm.HistoryEntry{
		AlbumID:     "501",
		AlbumTitle:  "兜底有声书",
		TrackID:     "9001",
		TrackTitle:  "第一章",
		OrderNo:     1,
		PositionSec: 125,
		DurationSec: 600,
		UpdatedAt:   time.Unix(1700000500, 0),
	})
	if err != nil {
		t.Fatalf("ReportHistory: %v", err)
	}
	if gotHistoryUA != xm.DefaultLiteUserAgent {
		t.Fatalf("history User-Agent = %q, want %q", gotHistoryUA, xm.DefaultLiteUserAgent)
	}
	// XMPlus strips the leading uid& from the token before signing; the
	// live collector 500s on the full token and accepts the bare secret.
	rawConcat := "channel=and-f5&device=android&deviceId=Dev-UUID-Upper&impl=com.ximalaya.ting.lite&mergeRecords=" +
		gotHistoryMerge + "&token=SecABC&uid=6677&version=3.4.10&23627d1451047b8d257a96af5db359538f081d651df75b4aa169508547208159"
	lowerBytes := []byte(rawConcat)
	for i, b := range lowerBytes {
		if b >= 'A' && b <= 'Z' {
			lowerBytes[i] = b + ('a' - 'A')
		}
	}
	wantSum := md5.Sum(lowerBytes)
	wantSig := hex.EncodeToString(wantSum[:])
	if gotHistorySig != wantSig {
		t.Fatalf("history signature = %q, want %q", gotHistorySig, wantSig)
	}

	// The merge record mirrors XMPlus xmly_history.sync: string IDs under
	// type/itemId/childId with direction, numeric fields as decimal strings.
	var mergeRows []map[string]any
	if err := json.Unmarshal([]byte(gotHistoryMerge), &mergeRows); err != nil || len(mergeRows) != 1 {
		t.Fatalf("mergeRecords not one JSON row: %v", err)
	}
	row := mergeRows[0]
	for key, want := range map[string]any{
		"type":        "1",
		"itemId":      "501",
		"childId":     "9001",
		"breakSecond": "125",
		"direction":   float64(0),
	} {
		if row[key] != want {
			t.Errorf("mergeRecords[0][%q] = %v, want %v", key, row[key], want)
		}
	}
	if _, isStr := row["endedAt"].(string); !isStr {
		t.Errorf("endedAt not a decimal string: %v", row["endedAt"])
	}
	if _, isStr := row["startedAt"].(string); !isStr {
		t.Errorf("startedAt not a decimal string: %v", row["startedAt"])
	}
}

func encryptQuotaField(t *testing.T, value string, stamp time.Time) string {
	t.Helper()
	plain := fmt.Sprintf("%s|%d", value, stamp.UnixMilli())
	ct := encryptTestAESECB(t, []byte("jkq1hsksjxg4mf2y"), []byte(plain))
	return base64.StdEncoding.EncodeToString(ct)
}

func TestQueryQuotaParsesEncryptedBalance(t *testing.T) {
	const wantUID = "778899"

	type configReply struct {
		newDevice     bool
		durationSec   int
		omitDuration  bool
		wantRemaining int
		wantNewDevice bool
	}
	scenarios := map[string]configReply{
		"normal":       {newDevice: false, durationSec: 5400, wantRemaining: 5400, wantNewDevice: false},
		"new-device":   {newDevice: true, durationSec: 7200, wantRemaining: 7200, wantNewDevice: true},
		"fresh-device": {newDevice: true, omitDuration: true, wantRemaining: 0, wantNewDevice: true},
	}

	for name, sc := range scenarios {
		t.Run(name, func(t *testing.T) {
			var gotBody map[string]string
			var gotPath string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/revision/user/basic":
					_, _ = io.WriteString(w, `{"ret":200,"data":{"uid":778899,"nickName":"听时用户"}}`)
				case r.URL.Path == "/lite-mobile/audi/func/v1/config":
					gotPath = r.URL.Path
					if ct := r.Header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
						t.Errorf("config Content-Type = %q, want JSON (XMPlus posts JSON here)", ct)
					}
					if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
						t.Errorf("decode config JSON body: %v", err)
					}
					data := map[string]string{
						"newDevice": encryptQuotaField(t, strconv.FormatBool(sc.newDevice), time.Now()),
					}
					if !sc.omitDuration {
						data["availableListenDuration"] = encryptQuotaField(t, strconv.Itoa(sc.durationSec), time.Now())
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0, "data": data})
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			c := xm.New(xm.Config{
				ProfileDir: t.TempDir(),
				Client:     srv.Client(),
				BaseURLs:   allHostsMap(srv.URL),
			})
			if _, err := c.ImportCookie(t.Context(), "1&_token="+wantUID+"&quota_sec"); err != nil {
				t.Fatal(err)
			}

			q, err := c.Quota(t.Context())
			if err != nil {
				t.Fatalf("Quota: %v", err)
			}
			if q.RemainingSeconds != sc.wantRemaining || q.NewDevice != sc.wantNewDevice {
				t.Fatalf("Quota = %+v, want remaining=%d newDevice=%v", q, sc.wantRemaining, sc.wantNewDevice)
			}

			if gotPath == "" {
				t.Fatal("config endpoint never called")
			}
			// uid is signed but never sent in the body, matching XMPlus.
			if _, leaked := gotBody["uid"]; leaked {
				t.Errorf("config body leaked uid: %v", gotBody)
			}
			if gotBody["deviceId"] == "" || gotBody["timestamp"] == "" {
				t.Errorf("config body missing deviceId/timestamp: %v", gotBody)
			}
			canon := "deviceId=" + gotBody["deviceId"] + "&timestamp=" + gotBody["timestamp"] +
				"&uid=" + wantUID + "&q35435432sadks2i3546p2ndkcaqiwurhqfebt4kn"
			lower := []byte(canon)
			for i, b := range lower {
				if b >= 'A' && b <= 'Z' {
					lower[i] = b + ('a' - 'A')
				}
			}
			sigSum := md5.Sum(lower)
			wantSig := hex.EncodeToString(sigSum[:])
			if gotBody["signature"] != wantSig {
				t.Errorf("config signature = %q, want %q", gotBody["signature"], wantSig)
			}
		})
	}
}

func TestResolvePlayQuotaFlowClaimsAndRetriesWithRewardParams(t *testing.T) {
	playKey, _ := hex.DecodeString("bf56792c145e706d1dd26c04feba6a8c")
	const wantUID = "665544"
	const trackID = "77881234"

	var mu sync.Mutex
	configCalls := 0
	var baseInfoPayloads []string
	var welfareBody []byte
	var welfareUA, welfareCookie string
	var welfarePath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/revision/user/basic":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"uid":665544,"nickName":"非会员听友","isVip":false}}`)
		case r.URL.Path == "/fmobile-track/fmobile/track/v2/baseInfo":
			var reqBody struct {
				Data string `json:"data"`
			}
			if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
				t.Errorf("decode baseInfo body: %v", err)
			}
			clean := strings.ReplaceAll(reqBody.Data, "\n", "")
			ct, err := base64.URLEncoding.DecodeString(clean)
			if err != nil {
				t.Errorf("decode baseInfo base64: %v", err)
				return
			}
			plain := string(decryptTestAESECB(t, playKey, ct))
			baseInfoPayloads = append(baseInfoPayloads, plain)

			var inner string
			if strings.Contains(plain, `"a1"`) {
				encURL := base64.StdEncoding.EncodeToString(encryptTestAESECB(t, playKey, []byte("http://aod.cos.tx.xmcdn.com/group8/M00/quota128.m4a")))
				// Mirrors the real server: the listen-time grant ships the
				// URL list while isAuthorized still reports false.
				inner = `{"trackInfo":{"trackId":77881234,"duration":1200,"isPaid":true,"isFree":false,"isAuthorized":false,"playUrlList":[{"type":"m4a_128","url":"` + encURL + `"}]}}`
			} else {
				inner = `{"trackInfo":{"trackId":77881234,"duration":1200,"isPaid":true,"isFree":false,"isAuthorized":false},"playUrlList":[]}`
			}
			b64 := base64.URLEncoding.EncodeToString(encryptTestAESECB(t, playKey, []byte(inner)))
			_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0, "data": b64})
		case r.URL.Path == "/lite-mobile/audi/func/v1/config":
			configCalls++
			balance := 0
			if configCalls >= 2 {
				balance = 7200
			}
			data := map[string]string{
				"newDevice":               encryptQuotaField(t, "false", time.Now()),
				"availableListenDuration": encryptQuotaField(t, strconv.Itoa(balance), time.Now()),
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0, "data": data})
		case strings.HasPrefix(r.URL.Path, "/lite-earn/ting/welfare/rewardDuration/ts-"):
			welfarePath = r.URL.Path
			welfareUA = r.Header.Get("User-Agent")
			welfareCookie = r.Header.Get("Cookie")
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read welfare body: %v", err)
			}
			welfareBody = body
			_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0, "data": map[string]any{"success": true}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := xm.New(xm.Config{
		ProfileDir: t.TempDir(),
		Client:     srv.Client(),
		BaseURLs:   allHostsMap(srv.URL),
	})
	if _, err := c.ImportCookie(t.Context(), "1&_token="+wantUID+"&novip_sec"); err != nil {
		t.Fatal(err)
	}

	src, err := c.ResolvePlay(t.Context(), trackID)
	if err != nil {
		t.Fatalf("ResolvePlay: %v", err)
	}
	if src.URL != "https://aod.cos.tx.xmcdn.com/group8/M00/quota128.m4a" {
		t.Fatalf("PlaySource.URL = %q", src.URL)
	}
	if !src.RequiresQuota {
		t.Fatal("RequiresQuota = false, want true for quota-authorized playback")
	}

	mu.Lock()
	defer mu.Unlock()

	if len(baseInfoPayloads) != 2 {
		t.Fatalf("baseInfo calls = %d, want 2 (plain then quota retry)", len(baseInfoPayloads))
	}
	if strings.Contains(baseInfoPayloads[0], `"a1"`) {
		t.Errorf("first baseInfo request must not carry reward params: %s", baseInfoPayloads[0])
	}
	var retry map[string]any
	if err := json.Unmarshal([]byte(baseInfoPayloads[1]), &retry); err != nil {
		t.Fatalf("decode retry payload: %v", err)
	}
	if retry["a1"] != "7200" {
		t.Errorf("a1 = %v, want \"7200\" (remaining seconds as string)", retry["a1"])
	}
	a2, _ := retry["a2"].(string)
	if a2 == "" {
		t.Errorf("a2 missing or not a string: %v", retry["a2"])
	} else if ms, err := strconv.ParseInt(a2, 10, 64); err != nil || ms < 1700000000000 {
		t.Errorf("a2 = %q, want millisecond timestamp string", a2)
	}
	if retry["a3"] != "0" {
		t.Errorf("a3 = %v, want \"0\"", retry["a3"])
	}

	if configCalls != 2 {
		t.Errorf("config calls = %d, want 2 (initial balance 0, post-claim 7200)", configCalls)
	}
	if welfarePath == "" {
		t.Fatal("welfare reward endpoint never called")
	}
	if welfareUA != "" {
		t.Errorf("welfare User-Agent = %q, want omitted (XMPlus sends no explicit UA)", welfareUA)
	}
	if !strings.Contains(welfareCookie, "1&_token="+wantUID+"&novip_sec") {
		t.Errorf("welfare missing Lite cookie: %q", welfareCookie)
	}

	var claim struct {
		RequestID string `json:"requestId"`
		UID       int64  `json:"uid"`
		Ts        int64  `json:"ts"`
		Signature string `json:"signature"`
		Ticket    string `json:"ticket"`
	}
	if err := json.Unmarshal(welfareBody, &claim); err != nil {
		t.Fatalf("decode welfare body: %v", err)
	}
	if claim.UID != 665544 {
		t.Errorf("claim uid = %d, want 665544 as a number", claim.UID)
	}
	if claim.RequestID == "" {
		t.Error("claim requestId empty")
	}
	sigInput := claim.RequestID + "&" + wantUID + "&" + strconv.FormatInt(claim.Ts, 10) + "&0ab3443b71834b33be675af744d76ef0aaa74cd2b60c4b67"
	sigSum := md5.Sum([]byte(sigInput))
	if claim.Signature != hex.EncodeToString(sigSum[:]) {
		t.Errorf("claim signature = %q, want md5 of %q", claim.Signature, sigInput)
	}
	if !strings.HasSuffix(welfarePath, strconv.FormatInt(claim.Ts, 10)) {
		t.Errorf("welfare path %q does not end with the body ts %d", welfarePath, claim.Ts)
	}
	if !strings.HasPrefix(claim.Ticket, "TAC") {
		t.Errorf("claim ticket missing TAC prefix: %q", claim.Ticket)
	}
	rawTAC, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(claim.Ticket, "TAC"))
	if err != nil {
		t.Fatalf("decode claim ticket: %v", err)
	}
	wantSuffix := "com.ximalaya.ting.lite!1.3.24!3.4.10.3!b=lite&s=lite_time_reward&u=" + wantUID
	if !strings.HasSuffix(string(rawTAC), wantSuffix) {
		t.Errorf("claim ticket does not end with reward attrs %q", wantSuffix)
	}
}

func TestReportListenDebitsSecondsAndRejectsInvalidInput(t *testing.T) {
	const wantUID = "332211"
	var mu sync.Mutex
	var reportBody map[string]string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/revision/user/basic":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"uid":332211,"nickName":"扣时用户"}}`)
		case r.URL.Path == "/lite-mobile/audi/func/v1/report":
			if err := json.NewDecoder(r.Body).Decode(&reportBody); err != nil {
				t.Errorf("decode report JSON body: %v", err)
			}
			data := map[string]string{
				"newDevice":               encryptQuotaField(t, "false", time.Now()),
				"availableListenDuration": encryptQuotaField(t, "7140", time.Now()),
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0, "data": data})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := xm.New(xm.Config{
		ProfileDir: t.TempDir(),
		Client:     srv.Client(),
		BaseURLs:   allHostsMap(srv.URL),
	})
	if err := c.ReportListen(t.Context(), 60); err != nil {
		t.Fatalf("signed-out ReportListen must be a no-op, got %v", err)
	}
	if _, err := c.Quota(t.Context()); !errors.Is(err, xm.ErrNeedLogin) {
		t.Fatalf("signed-out Quota err = %v, want ErrNeedLogin", err)
	}

	if _, err := c.ImportCookie(t.Context(), "1&_token="+wantUID+"&debit_sec"); err != nil {
		t.Fatal(err)
	}
	if err := c.ReportListen(t.Context(), 0); err == nil {
		t.Fatal("ReportListen(0) accepted, want error without a request")
	}
	if err := c.ReportListen(t.Context(), 60); err != nil {
		t.Fatalf("ReportListen(60): %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if reportBody == nil {
		t.Fatal("report endpoint never called")
	}
	if got := reportBody["duration"]; got != "60" {
		t.Errorf("report duration = %q, want 60", got)
	}
	if _, leaked := reportBody["uid"]; leaked {
		t.Errorf("report body leaked uid: %v", reportBody)
	}
	if reportBody["signature"] == "" {
		t.Error("report body missing signature")
	}
}

func TestResolvePlayInsufficientQuotaWithoutRewards(t *testing.T) {
	playKey, _ := hex.DecodeString("bf56792c145e706d1dd26c04feba6a8c")
	const trackID = "77889900"

	var mu sync.Mutex
	claims := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/revision/user/basic":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"uid":112233,"nickName":"零听时用户"}}`)
		case r.URL.Path == "/fmobile-track/fmobile/track/v2/baseInfo":
			inner := `{"trackInfo":{"trackId":77889900,"duration":900,"isPaid":true,"isFree":false,"isAuthorized":false},"playUrlList":[]}`
			b64 := base64.URLEncoding.EncodeToString(encryptTestAESECB(t, playKey, []byte(inner)))
			_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0, "data": b64})
		case r.URL.Path == "/lite-mobile/audi/func/v1/config":
			data := map[string]string{
				"newDevice":               encryptQuotaField(t, "false", time.Now()),
				"availableListenDuration": encryptQuotaField(t, "0", time.Now()),
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0, "data": data})
		case strings.HasPrefix(r.URL.Path, "/lite-earn/ting/welfare/rewardDuration/ts-"):
			claims++
			// The reward never increases the balance: success but no growth.
			_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0, "data": map[string]any{"success": true}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := xm.New(xm.Config{
		ProfileDir: t.TempDir(),
		Client:     srv.Client(),
		BaseURLs:   allHostsMap(srv.URL),
	})
	if _, err := c.ImportCookie(t.Context(), "1&_token=112233&zero_sec"); err != nil {
		t.Fatal(err)
	}

	_, err := c.ResolvePlay(t.Context(), trackID)
	if !errors.Is(err, xm.ErrInsufficientQuota) {
		t.Fatalf("ResolvePlay err = %v, want ErrInsufficientQuota", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if claims == 0 {
		t.Fatal("no reward claim attempted")
	}
	if claims > 1 {
		t.Errorf("claims = %d, want 1: a reward that does not grow the balance stops the loop", claims)
	}
}

func TestHistoryEntryForScansCloudPages(t *testing.T) {
	var pages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/nyx/v1/history/query/android" {
			page := r.URL.Query().Get("pageId")
			pages = append(pages, page)
			switch page {
			case "1":
				rows := make([]string, 100)
				for i := range rows {
					rows[i] = `{"type":1,"itemId":"111","childId":"222","breakSecond":10,"endedAt":1700000000000}`
				}
				_, _ = io.WriteString(w, `{"ret":0,"data":{"hasMore":true,"listenModels":[`+strings.Join(rows, ",")+`]}}`)
			case "2":
				_, _ = io.WriteString(w, `{"ret":0,"data":{"hasMore":false,"listenModels":[{"type":1,"itemId":"777","childId":"888","childTitle":"第88集","itemTitle":"云端专辑","breakSecond":321,"length":900,"endedAt":1700000600000},{"type":1,"itemId":"666","childId":"555","breakSecond":1,"endedAt":1700000500000,"deleteTime":1700000500001}]}}`)
			default:
				_, _ = io.WriteString(w, `{"ret":0,"data":{"hasMore":false,"listenModels":[]}}`)
			}
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := xm.New(xm.Config{
		ProfileDir: t.TempDir(),
		Client:     srv.Client(),
		BaseURLs:   allHostsMap(srv.URL),
	})
	if _, err := c.ImportCookie(t.Context(), `{"token":"6677&SecABC","deviceId":"Dev-UUID-Upper"}`); err != nil {
		t.Fatal(err)
	}

	entry, found, err := c.HistoryEntryFor(t.Context(), "777")
	if err != nil || !found {
		t.Fatalf("HistoryEntryFor found=%v err=%v, want a hit on page 2", found, err)
	}
	if entry.TrackID != "888" || entry.PositionSec != 321 || entry.DurationSec != 900 || entry.TrackTitle != "第88集" {
		t.Fatalf("entry = %+v, want track 888 at 321/900s", entry)
	}
	if entry.UpdatedAt.UnixMilli() != 1700000600000 {
		t.Fatalf("UpdatedAt = %v, want the row's endedAt clock", entry.UpdatedAt)
	}
	if len(pages) != 2 {
		t.Fatalf("queried pages = %v, want the scan to stop right after the hit page", pages)
	}

	// Tombstoned rows (positive deleteTime) must not count as a hit.
	pages = nil
	_, found, err = c.HistoryEntryFor(t.Context(), "666")
	if err != nil || found {
		t.Fatalf("tombstoned row: found=%v err=%v, want a clean miss", found, err)
	}
}

func TestHistoryReadsNyxCloudStoreAndMergesLocal(t *testing.T) {
	var nyxPages []string
	var legacyCalls int
	nyxFail := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/revision/user/basic":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"uid":6677,"nickName":"听书用户"}}`)
		case r.URL.Path == "/nyx/v1/history/query/android":
			if nyxFail {
				http.Error(w, "nyx down", http.StatusBadGateway)
				return
			}
			page := r.URL.Query().Get("pageId")
			nyxPages = append(nyxPages, page)
			switch page {
			case "1":
				_, _ = io.WriteString(w, `{"ret":0,"data":{"hasMore":true,"listenModels":[
					{"type":1,"itemId":"101","itemTitle":"手机常听剧","itemCoverUrl":"//imagev2.xmcdn.com/c101.jpg","childId":"901","childTitle":"第12集","breakSecond":245,"length":600,"endedAt":1700000900000},
					{"type":1,"itemId":"101","itemTitle":"手机常听剧","itemCoverUrl":"//imagev2.xmcdn.com/c101.jpg","childId":"900","childTitle":"第11集","breakSecond":100,"length":600,"endedAt":1700000800000},
					{"type":9,"itemId":"102","itemTitle":"广播电台专辑","itemCoverUrl":"group1/c102.jpg","childId":"902","childTitle":"夜话","breakSecond":950,"length":900,"endedAt":1700000700000},
					{"type":2,"itemId":"103","itemTitle":"非听书类型","childId":"903","endedAt":1700000950000},
					{"type":1,"itemId":"104","itemTitle":"已删除专辑","childId":"904","endedAt":1700000960000,"deleteTime":1700000960001}
				]}}`)
			case "2":
				_, _ = io.WriteString(w, `{"ret":0,"data":{"hasMore":false,"listenModels":[
					{"type":1,"itemId":"105","itemTitle":"第二页专辑","itemCoverUrl":"https://imagev2.xmcdn.com/c105.jpg","childId":"905","childTitle":"第3集","breakSecond":60,"length":300,"endedAt":1700000500000}
				]}}`)
			default:
				_, _ = io.WriteString(w, `{"ret":0,"data":{"hasMore":false,"listenModels":[]}}`)
			}
		case strings.HasPrefix(r.URL.Path, "/fmobile-playhistory/playhistory/queryByUid/"):
			legacyCalls++
			if !nyxFail {
				http.Error(w, "rate limited", http.StatusForbidden)
				return
			}
			_, _ = io.WriteString(w, `{"ret":0,"data":{"list":[{"albumId":201,"albumTitle":"旧接口兜底","trackId":9201,"trackTitle":"第1集","breakSecond":30,"length":180,"endedAt":1700000400000}]}}`)
		case r.URL.Path == "/nyx/v1/history/merge/android":
			_, _ = io.WriteString(w, `{"ret":0,"data":{"syncPoint":1700000950000}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := xm.New(xm.Config{
		ProfileDir: t.TempDir(),
		Client:     srv.Client(),
		BaseURLs:   allHostsMap(srv.URL),
	})
	if _, err := c.ImportCookie(t.Context(), `{"token":"6677&SecABC","deviceId":"Dev-UUID-Upper"}`); err != nil {
		t.Fatal(err)
	}

	// Newly logged-in desktop with empty local history sees mobile cloud records
	// via nyx even though /fmobile-playhistory would 403.
	list, err := c.History(t.Context(), 1, 10)
	if err != nil {
		t.Fatalf("History page 1: %v", err)
	}
	if legacyCalls != 0 {
		t.Fatalf("legacy /fmobile-playhistory called %d times when nyx succeeded, want 0", legacyCalls)
	}
	if len(list) != 3 {
		t.Fatalf("History len = %d (%+v), want 3 deduplicated active entries", len(list), list)
	}
	if list[0].AlbumID != "101" || list[0].AlbumTitle != "手机常听剧" || list[0].TrackID != "901" || list[0].TrackTitle != "第12集" || list[0].PositionSec != 245 || list[0].DurationSec != 600 || list[0].CoverURL != "https://imagev2.xmcdn.com/c101.jpg" {
		t.Fatalf("list[0] = %+v, want newest deduplicated album 101", list[0])
	}
	if list[1].AlbumID != "102" || list[1].PositionSec != 900 || list[1].DurationSec != 900 || list[1].CoverURL != "https://imagev2.xmcdn.com/group1/c102.jpg" {
		t.Fatalf("list[1] = %+v, want type-9 album 102 clamped to duration 900", list[1])
	}
	if list[2].AlbumID != "105" || list[2].AlbumTitle != "第二页专辑" {
		t.Fatalf("list[2] = %+v, want page-2 album 105", list[2])
	}
	if len(nyxPages) != 2 {
		t.Fatalf("nyxPages = %v, want [1 2]", nyxPages)
	}

	// Page 2 slicing returns only the second page of deduplicated cloud entries.
	p2, err := c.History(t.Context(), 2, 2)
	if err != nil || len(p2) != 1 || p2[0].AlbumID != "105" {
		t.Fatalf("History page 2 (size 2) = %+v, err=%v; want [105]", p2, err)
	}

	// Local history merges cleanly with cloud history, newest UpdatedAt winning.
	if err := c.ReportHistory(t.Context(), xm.HistoryEntry{
		AlbumID:     "102",
		AlbumTitle:  "广播电台专辑",
		TrackID:     "902-local",
		TrackTitle:  "夜话续集",
		PositionSec: 420,
		DurationSec: 900,
		UpdatedAt:   time.UnixMilli(1700000950000),
	}); err != nil {
		t.Fatalf("ReportHistory: %v", err)
	}
	merged, err := c.History(t.Context(), 1, 10)
	if err != nil || len(merged) != 3 {
		t.Fatalf("merged History = %+v, err=%v", merged, err)
	}
	if merged[0].AlbumID != "102" || merged[0].TrackID != "902-local" || merged[1].AlbumID != "101" {
		t.Fatalf("merged order/winner mismatch: %+v", merged)
	}

	// When nyx errors, fallback to legacy /fmobile-playhistory still works.
	nyxFail = true
	fallback, err := c.History(t.Context(), 1, 10)
	if err != nil || legacyCalls != 1 {
		t.Fatalf("legacy fallback: err=%v legacyCalls=%d", err, legacyCalls)
	}
	foundLegacy := false
	for _, h := range fallback {
		if h.AlbumID == "201" && h.AlbumTitle == "旧接口兜底" {
			foundLegacy = true
		}
	}
	if !foundLegacy {
		t.Fatalf("expected legacy fallback entry 201 in %+v", fallback)
	}
}
