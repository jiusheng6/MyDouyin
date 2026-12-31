package model

// HotWord is one entry on Douyin's App hot-search board.
type HotWord struct {
	Word       string `json:"word"`
	SentenceID string `json:"sentence_id,omitempty"`
	GroupID    string `json:"group_id,omitempty"`
	HotValue   int64  `json:"hot_value"`
	Position   int    `json:"position"`
	Label      int    `json:"label,omitempty"`
	EventTime  int64  `json:"event_time,omitempty"`
	CoverURL   string `json:"cover_url,omitempty"`
}

// HotSearchPage is the App hot-search board (/aweme/v1/hot/search/list/).
type HotSearchPage struct {
	Words        []HotWord `json:"words"`
	Trending     []HotWord `json:"trending,omitempty"`
	ActiveTime   string    `json:"active_time,omitempty"`
	TrendingDesc string    `json:"trending_desc,omitempty"`
}

// SearchSuggestItem is one autocomplete suggestion from /aweme/v1/search/sug/.
type SearchSuggestItem struct {
	Content       string `json:"content"`
	GroupID       string `json:"group_id,omitempty"`
	WordsPosition int    `json:"words_position,omitempty"`
}

// DanmakuItem is one danmaku (bullet comment) on a video.
type DanmakuItem struct {
	ID       string `json:"id"`
	ItemID   string `json:"item_id,omitempty"`
	Text     string `json:"text"`
	UserID   string `json:"user_id,omitempty"`
	OffsetMS int64  `json:"offset_ms"`
	Likes    int64  `json:"likes,omitempty"`
	Type     int    `json:"type,omitempty"`
	Status   int    `json:"status,omitempty"`
}

// DanmakuPage is a time slice of danmaku for a video.
type DanmakuPage struct {
	Items     []DanmakuItem `json:"items"`
	StartTime int64         `json:"start_time"`
	EndTime   int64         `json:"end_time"`
	Total     int64         `json:"total"`
}
