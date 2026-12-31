package huya

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func followItem(room int64, nick string, live int64) []byte {
	b := TarsWriteInt(nil, 0, 1000+room)
	b = TarsWriteStr(b, 2, nick)
	b = TarsWriteStr(b, 4, "https://a/"+nick+".png")
	b = TarsWriteInt(b, 5, room)
	b = TarsWriteInt(b, 9, live)
	b = TarsWriteStr(b, 11, "英雄联盟")
	b = TarsWriteStr(b, 12, nick+"的直播")
	b = TarsWriteStr(b, 13, "https://c/"+nick+".jpg")
	b = TarsWriteInt(b, 15, 1798531251)
	return TarsWriteStr(b, 17, "简介")
}

// #1793: the follow list is read page by page, the rooms on air kept, and a
// login Huya does not take is an error, not an account following nobody.
func TestFollowedLive1793(t *testing.T) {
	pages := [][][]byte{
		{followItem(660000, "TheShy", 1), followItem(11, "下播的", 0)},
		{followItem(22, "第二页", 1)},
	}
	var asked []int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var pkt, wrap, req, user tarsFields
		tarsReadFields(raw[4:], &pkt)
		servant, _ := pkt.getStr(5)
		fn, _ := pkt.getStr(6)
		buf, _ := pkt.getBytes(7)
		tarsReadFields(tarsReadBytesMap(buf)["tReq"], &wrap)
		body, _ := wrap.getBytes(0)
		tarsReadFields(body, &req)
		id, _ := req.getBytes(0)
		tarsReadFields(id, &user)
		page, _ := req.getInt(1)
		cookie, _ := user.getStr(4)

		entries := [][2][]byte{{[]byte(""), TarsWriteInt(nil, 0, wupNotSignedIn)}}
		if servant == "huyauserui" && fn == "getUserSubscribeToInfoList" && strings.Contains(cookie, "udb_biztoken=ok") {
			asked = append(asked, page)
			rsp := tarsWriteStructList(nil, 1, pages[page]...)
			rsp = TarsWriteInt(rsp, 2, 3)
			rsp = TarsWriteInt(rsp, 3, 2)
			rsp = TarsWriteInt(rsp, 4, page)
			entries = [][2][]byte{{[]byte(""), TarsWriteInt(nil, 0, 0)}, {[]byte("tRsp"), tarsWriteStruct(nil, 0, rsp)}}
		}
		out := TarsWriteBytes(nil, 7, tarsWriteMapStrBytes(nil, 0, entries))
		_, _ = w.Write(append(binary.BigEndian.AppendUint32(nil, uint32(4+len(out))), out...))
	}))
	defer srv.Close()

	cookie := "udb_uid=9; udb_biztoken=ok"
	p := NewProvider(srv.Client(), func() string { return cookie })
	p.wupURL = srv.URL
	rooms, err := p.FollowedLive(context.Background())
	if err != nil || len(rooms) != 2 || !slices.Equal(asked, []int64{0, 1}) {
		t.Fatalf("rooms = %+v, %v; pages %v", rooms, err, asked)
	}
	if r := rooms[0]; r.RoomID != "660000" || r.Anchor != "TheShy" || r.Title != "TheShy的直播" || r.Category != "英雄联盟" ||
		r.Avatar != "https://a/TheShy.png" || r.Cover != "https://c/TheShy.jpg" || rooms[1].RoomID != "22" {
		t.Fatalf("rooms = %+v", rooms)
	}
	cookie = "udb_uid=9; udb_biztoken=old"
	if _, err := p.FollowedLive(context.Background()); err == nil || !strings.Contains(err.Error(), "过期") {
		t.Fatalf("refused login = %v", err)
	}
}
