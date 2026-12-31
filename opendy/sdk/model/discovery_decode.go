package model

import "encoding/json"

type rawHotWord struct {
	Word       flexString `json:"word"`
	SentenceID flexString `json:"sentence_id"`
	GroupID    flexString `json:"group_id"`
	HotValue   flexInt64  `json:"hot_value"`
	Position   flexInt64  `json:"position"`
	Label      flexInt64  `json:"label"`
	EventTime  flexInt64  `json:"event_time"`
	WordCover  struct {
		URLList []string `json:"url_list"`
	} `json:"word_cover"`
}

func (r rawHotWord) toModel() HotWord {
	w := HotWord{
		Word:       string(r.Word),
		SentenceID: string(r.SentenceID),
		GroupID:    string(r.GroupID),
		HotValue:   int64(r.HotValue),
		Position:   int(r.Position),
		Label:      int(r.Label),
		EventTime:  int64(r.EventTime),
	}
	for _, u := range r.WordCover.URLList {
		if u != "" {
			w.CoverURL = u
			break
		}
	}
	return w
}

func toHotWords(raw []rawHotWord) []HotWord {
	if len(raw) == 0 {
		return nil
	}
	out := make([]HotWord, 0, len(raw))
	for _, r := range raw {
		out = append(out, r.toModel())
	}
	return out
}

// DecodeHotSearchJSON decodes GET /aweme/v1/hot/search/list/.
func DecodeHotSearchJSON(data []byte) (*HotSearchPage, error) {
	var resp struct {
		Data struct {
			WordList     []rawHotWord `json:"word_list"`
			TrendingList []rawHotWord `json:"trending_list"`
			ActiveTime   flexString   `json:"active_time"`
			TrendingDesc string       `json:"trending_desc"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	return &HotSearchPage{
		Words:        toHotWords(resp.Data.WordList),
		Trending:     toHotWords(resp.Data.TrendingList),
		ActiveTime:   string(resp.Data.ActiveTime),
		TrendingDesc: resp.Data.TrendingDesc,
	}, nil
}

// DecodeSearchSuggestJSON decodes GET /aweme/v1/search/sug/.
func DecodeSearchSuggestJSON(data []byte) ([]SearchSuggestItem, error) {
	var resp struct {
		SugList []struct {
			Content    string `json:"content"`
			WordRecord struct {
				GroupID       flexString `json:"group_id"`
				WordsContent  string     `json:"words_content"`
				WordsPosition flexInt64  `json:"words_position"`
			} `json:"word_record"`
		} `json:"sug_list"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	if len(resp.SugList) == 0 {
		return nil, nil
	}
	out := make([]SearchSuggestItem, 0, len(resp.SugList))
	for _, s := range resp.SugList {
		content := s.Content
		if content == "" {
			content = s.WordRecord.WordsContent
		}
		if content == "" {
			continue
		}
		out = append(out, SearchSuggestItem{
			Content:       content,
			GroupID:       string(s.WordRecord.GroupID),
			WordsPosition: int(s.WordRecord.WordsPosition),
		})
	}
	return out, nil
}

// DecodeDanmakuJSON decodes GET /aweme/v1/danmaku/get_v2/.
func DecodeDanmakuJSON(data []byte) (*DanmakuPage, error) {
	var resp struct {
		DanmakuList []struct {
			DanmakuID  flexString `json:"danmaku_id"`
			ItemID     flexString `json:"item_id"`
			Text       string     `json:"text"`
			UserID     flexString `json:"user_id"`
			OffsetTime flexInt64  `json:"offset_time"`
			DiggCount  flexInt64  `json:"digg_count"`
			Type       flexInt64  `json:"danmaku_type"`
			Status     flexInt64  `json:"status"`
		} `json:"danmaku_list"`
		StartTime flexInt64 `json:"start_time"`
		EndTime   flexInt64 `json:"end_time"`
		Total     flexInt64 `json:"total"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	page := &DanmakuPage{
		StartTime: int64(resp.StartTime),
		EndTime:   int64(resp.EndTime),
		Total:     int64(resp.Total),
	}
	for _, d := range resp.DanmakuList {
		page.Items = append(page.Items, DanmakuItem{
			ID:       string(d.DanmakuID),
			ItemID:   string(d.ItemID),
			Text:     d.Text,
			UserID:   string(d.UserID),
			OffsetMS: int64(d.OffsetTime),
			Likes:    int64(d.DiggCount),
			Type:     int(d.Type),
			Status:   int(d.Status),
		})
	}
	return page, nil
}
