package dy

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// #1973: the other anchors of a PK come with what the picture's layout, their
// page and their own room go by; the room's host and who has not joined do not.
func TestLiveGuests(t *testing.T) {
	t.Parallel()
	var asked string
	body := `{"status_code":0,"data":{"user":[
		{"linkmic_id_str":"1_a","link_status":2,"user":{"id_str":"88","nickname":"子龙","sec_uid":"sec-host","own_room":{"room_ids_str":["555"]}}},
		{"linkmic_id_str":"1_b","link_status":2,"user":{"id_str":"89","nickname":"叶清清","sec_uid":"sec-b","avatar_thumb":{"url_list":["https://p.test/b.jpg"]},"own_room":{"room_ids_str":["556"]}}},
		{"linkmic_id_str":"1_c","link_status":2,"user":{"id_str":"90","nickname":"观众","sec_uid":"sec-c"}},
		{"linkmic_id_str":"1_d","link_status":1,"user":{"id_str":"91","nickname":"受邀","sec_uid":"sec-d","own_room":{"room_ids_str":["557"]}}}]}}`
	c := &Client{http: &http.Client{Transport: livePollTransport(func(r *http.Request) (*http.Response, error) {
		asked = r.URL.String()
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader([]byte(body)))}, nil
	})}}
	c.login.Store(&login{cookie: "ttwid=abc123"})
	room := Live{RoomID: "555", WebRID: "4242", OwnerID: "88"}
	got, err := c.LiveGuests(context.Background(), room)
	want := []LiveGuest{
		{MicID: "1_b", SecUID: "sec-b", Nickname: "叶清清", Avatar: "https://p.test/b.jpg", RoomID: "556"},
		{MicID: "1_c", SecUID: "sec-c", Nickname: "观众"},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("guests %+v, %v; want %+v", got, err, want)
	}
	if !strings.Contains(asked, "/webcast/linkmic/list/") || !strings.Contains(asked, "room_id=555") {
		t.Errorf("asked %s", asked)
	}

	body = `{"status_code":31001,"data":{"message":"linkmic has closed"}}`
	if got, err := c.LiveGuests(context.Background(), room); err == nil {
		t.Errorf("a refusal read as %+v", got)
	}
}
