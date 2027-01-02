package core

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/media"
)

// #1973: a room's guests sit where its picture shows them, the list is not
// asked for at every poll, and a guest's own room opens by what the list gave.
func TestLiveGuests1973(t *testing.T) {
	flv, err := os.ReadFile(filepath.Join("..", "..", "testdata", "flv", "avc_aac.flv"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "video/x-flv")
		_, _ = w.Write(flv)
	}))
	t.Cleanup(srv.Close)
	room := func(id, rid, author, sec string) dy.Video {
		return dy.Video{ID: "live:" + id, Author: author, AuthorID: sec, Live: &dy.Live{RoomID: id, WebRID: rid, HLS: srv.URL + "/a.m3u8", FetchedAt: time.Now(),
			Streams: []dy.LiveStream{{Name: "原画", URL: srv.URL + "/a.m3u8", FLV: srv.URL + "/a.flv", Level: 5}}}}
	}
	api := &fakeDYAPI{
		liveRooms: map[string]dy.Video{"id:556": room("556", "9556", "叶清清", "sec-b")},
		liveGuests: []dy.LiveGuest{
			{MicID: "1_a", SecUID: "sec-host", Nickname: "子龙"},
			{MicID: "1_b", SecUID: "sec-b", Nickname: "叶清清", RoomID: "556"},
			{MicID: "1_c", SecUID: "sec-c", Nickname: "观众"},
		},
	}
	m := newTestDYMode(t, api, true)
	host := room("555", "9555", "子龙", "sec-host")
	hostID := cardID(host)
	m.videos.put(hostID, host)

	got, err := m.LiveGuests(t.Context(), hostID, nil)
	if err != nil || len(got) != 2 || got[0].Name != "叶清清" || got[0].ID != "live:556" || got[0].Seat != nil || got[1].Name != "观众" || got[1].ID != "" {
		t.Fatalf("a stream without a layout: %+v, %v; want both guests, unseated, and not the host", got, err)
	}
	if _, err = m.LiveGuests(t.Context(), hostID, nil); err != nil || api.guestCalls != 1 {
		t.Fatalf("asked Douyin %d times for two polls, %v", api.guestCalls, err)
	}
	m.guests.at = m.guests.at.Add(-dyGuestsGap)
	seats := []media.LiveSeat{{ID: "1_a", W: 0.5, H: 0.4}, {ID: "1_b", X: 0.5, Y: 0.19, W: 0.5, H: 0.4}}
	got, err = m.LiveGuests(t.Context(), hostID, seats)
	if err != nil || len(got) != 1 || got[0].Seat == nil || *got[0].Seat != (LiveSeat{X: 0.5, Y: 0.19, W: 0.5, H: 0.4}) {
		t.Fatalf("with a layout: %+v, %v; want 叶清清 alone, in the right half", got, err)
	}
	if api.guestCalls != 2 {
		t.Fatalf("the picture shows others now, and Douyin was asked %d times", api.guestCalls)
	}

	scope := newScope(m.e)
	t.Cleanup(scope.release)
	s, err := m.Play(t.Context(), scope, PlayRequest{Source: ModeDouyin, ID: "live:556"})
	if err != nil || s.Author != "叶清清" || s.ID != "live:9556" || s.LiveGuestsEndpoint == "" {
		t.Fatalf("the guest's room: %+v, %v", s, err)
	}
	m.videos.put("live:557", dy.Video{ID: "live:557", Live: &dy.Live{RoomID: "557"}})
	if _, err := m.Play(t.Context(), scope, PlayRequest{Source: ModeDouyin, ID: "live:557"}); asError(err).Status != http.StatusNotFound {
		t.Fatalf("a room gone off the air since: %v", err)
	}

	// As the app goes about it: the endpoint the session names, until it closes.
	c := startCore(t, Config{})
	a, err := c.modeLocked(ModeDouyin)
	if err != nil {
		t.Fatal(err)
	}
	a.(*dyMode).testAPI = api
	a.(*dyMode).videos.put(hostID, host)
	var playing PlaySession
	if code := call(t, c, "POST", "/api/v1/play", PlayRequest{Source: ModeDouyin, ID: hostID}, &playing); code != http.StatusOK {
		t.Fatalf("play: HTTP %d", code)
	}
	var page struct{ Guests []LiveGuest }
	if code := call(t, c, "GET", playing.LiveGuestsEndpoint, nil, &page); code != http.StatusOK || len(page.Guests) != 2 {
		t.Fatalf("GET %s: HTTP %d, %+v", playing.LiveGuestsEndpoint, code, page)
	}
	call(t, c, "DELETE", "/api/v1/play/"+playing.SessionID, nil, nil)
	if code := call(t, c, "GET", playing.LiveGuestsEndpoint, nil, nil); code != http.StatusNotFound {
		t.Fatalf("after the session closed: HTTP %d", code)
	}
}
