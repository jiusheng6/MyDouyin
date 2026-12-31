package hg

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/beilunyang/openhongguo/sdk"
)

// A search answer names the 出品方 on its cards, and leads with its account
// only when the account is the 出品方's own.
func TestSearchProducers(t *testing.T) {
	raw := []byte(`{"search_tabs":[{"data":[
		{"show_type":519,"search_result_id":"2716233968128395","celebrity_user_list":[{"base_info":{"user_name":"麦芽短剧"}}],
		 "cell_data":[{"video_data":[{"series_id":"7714554245957045310"}]},{"video_data":[{"series_id":"7710872900122725401","copyright":"麦芽短剧"}]}]},
		{"show_type":369,"video_data":[{"series_id":"7631046819190934553","copyright":"花生短剧"}]}]}]}`)
	want := map[string]string{"7710872900122725401": "麦芽短剧", "7631046819190934553": "花生短剧"}
	if got := searchCopyrights(raw); !maps.Equal(got, want) {
		t.Errorf("copyrights = %v, want %v", got, want)
	}
	if got := producerAccount(raw, "麦芽短剧"); got != "2716233968128395" {
		t.Errorf("account = %q", got)
	}
	if got := producerAccount(raw, "花生短剧"); got != "" {
		t.Errorf("花生短剧 has no account of its own, got %q", got)
	}
}

// A detail answer names the 出品方 among the actors and writers, and the
// request for it, or for several, asks as the app's detail page does (#1707,
// #1853).
func TestDetailProducer(t *testing.T) {
	var asked map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&asked)
		video := `{"video_data":{"series_id_str":"7722558818290256921","series_title":"废土黑作坊","episode_cnt":1,
			"video_list":[{"vid":"7722558818290256922","vid_index":1}],"main_creator_users":[
			{"user_id":"3788279758730618","base_info":{"user_name":"陆轻舟"},"user_tag":{"creator_type":5}},
			{"user_id":"1611220061525083","base_info":{"user_name":"幻漫剧场","user_avatar":"https://p3.example/a.jpeg"},"user_tag":{"creator_type":2}}]}}`
		switch r.URL.Path {
		case seriesDetailPath:
			_, _ = io.WriteString(w, `{"code":0,"data":`+video+`}`)
		case seriesBatchPath:
			_, _ = io.WriteString(w, `{"code":0,"data":{"7722558818290256921":`+video+`}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c, err := New(Config{Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.profiles.Save(t.Context(), &sdk.DeviceProfile{DeviceID: "7100000000000001", InstallID: "7200000000000001", TTReq: "guest"}); err != nil {
		t.Fatal(err)
	}
	c.sdk, err = sdk.NewClient(sdk.Options{Transport: newSDKTransport(true), ProfileStore: c.profiles, APIOrigin: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	for name, get := range map[string]func() (Series, error){
		"detail": func() (Series, error) { return c.GetSeries(t.Context(), "7722558818290256921") },
		"batch": func() (Series, error) {
			got, err := c.GetSeriesBatch(t.Context(), []string{"7722558818290256921"})
			return append(got, Series{})[0], err
		},
	} {
		s, err := get()
		if err != nil || s.Producer != "幻漫剧场" || s.ProducerID != "1611220061525083" || s.ProducerAvatar != "https://p3.example/a.jpeg" {
			t.Fatalf("%s: series = %+v, %v", name, s, err)
		}
		if params, _ := asked["biz_param"].(map[string]any); params["detail_page_version"] != 1.0 || asked["series_id"] != "7722558818290256921" {
			t.Fatalf("%s: asked %v", name, asked)
		}
	}
}
