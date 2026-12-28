package hg

import (
	"maps"
	"testing"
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
