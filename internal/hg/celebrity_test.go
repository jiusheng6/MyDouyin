package hg

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestSeriesCastListType3FiltersActorsAndPaginates(t *testing.T) {
	c := newOfficialMockClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != celebrityListPath {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if q.Get("list_type") != "3" || q.Get("series_id") != "7700000000000001" {
			t.Errorf("unexpected list query: %v", q)
		}
		fmt.Fprint(w, `{"code":0,"data":{"has_more":false,"main_creator_user_list":[
			{"group_type":"主演","ugc_creator_type":5,"ugc_user_infos":[
				{"user_id":"1000001","base_info":{"user_id":"1000001","user_name":"张三","user_avatar":"https://img/zs.heic","description":"演员"},"user_tag":{"creator_type":5,"sub_title_list":[{"text":"饰 男主"}]},"user_stat":{"celebrity_work_cnt":12}},
				{"user_id":"1000002","base_info":{"user_id":"1000002","user_name":"李四","user_avatar":"https://img/ls.heic"}}
			]},
			{"group_type":"配角","ugc_creator_type":6,"ugc_user_infos":[
				{"user_id":"1000003","base_info":{"user_id":"1000003","user_name":"王五","user_avatar":"https://img/ww.heic"}}
			]},
			{"group_type":"导演","ugc_creator_type":3,"ugc_user_infos":[
				{"user_id":"1000004","base_info":{"user_id":"1000004","user_name":"赵六"},"user_tag":{"sub_title_list":[{"text":"导演"}]}}
			]},
			{"group_type":"参演","ugc_creator_type":9,"ugc_user_infos":[
				{"user_id":"1000005","base_info":{"user_id":"1000005","user_name":"孙七"}}
			]},
			{"group_type":"出品方","ugc_creator_type":2,"ugc_user_infos":[
				{"user_id":"9999999","base_info":{"user_id":"9999999","user_name":"某出品公司"}}
			]}
		]}}`)
	}))

	people, err := c.SeriesCast(t.Context(), "7700000000000001", 0, 20)
	if err != nil {
		t.Fatalf("SeriesCast: %v", err)
	}
	if len(people) != 5 || people[0].Name != "张三" || people[1].Name != "李四" || people[2].Name != "王五" || people[3].Role != "导演" || people[4].Name != "孙七" {
		t.Fatalf("cast mismatch: %+v", people)
	}
	if people[0].Intro != "演员" || people[0].Role != "饰 男主" || people[0].WorksCount != 12 || people[0].AvatarURL != "https://img/zs.heic" {
		t.Fatalf("person fields mismatch: %+v", people[0])
	}

	page2, err := c.SeriesCast(t.Context(), "7700000000000001", 1, 1)
	if err != nil || len(page2) != 1 || page2[0].Name != "李四" {
		t.Fatalf("paginated cast mismatch: %+v err=%v", page2, err)
	}
	empty, err := c.SeriesCast(t.Context(), "7700000000000001", 10, 10)
	if err != nil || len(empty) != 0 {
		t.Fatalf("out-of-range cast should be empty: %+v err=%v", empty, err)
	}
}

func TestSeriesCastFallbackToDetailActors(t *testing.T) {
	c := newOfficialMockClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == celebrityListPath:
			fmt.Fprint(w, `{"code":0,"data":{"main_creator_user_list":[{"group_type":"出品方","ugc_creator_type":2,"ugc_user_infos":[{"user_id":"9","base_info":{"user_id":"9","user_name":"出品方"}}]}]}}`)
		case r.URL.Path == seriesDetailPath:
			fmt.Fprint(w, `{"code":0,"data":{"video_data":{"series_id_str":"7700000000000001","series_title":"测试剧","episode_cnt":10,"series_status":2,"secondary_infos":[{"data_type":33,"content":"主演：演员甲 演员乙"}]}}}`)
		case r.URL.Path == userInfoSearchPath:
			q := r.URL.Query().Get("query")
			if q == "演员甲" {
				fmt.Fprint(w, `{"code":0,"data":[{"show_type":519,"celebrity_user_list":[{"user_id":"2100000000000001","base_info":{"user_id":"2100000000000001","user_name":"演员甲","user_avatar":"https://img/a.heic","actor_id":7548334857047266601},"user_stat":{"celebrity_work_cnt":8}}]}]}`)
			} else {
				fmt.Fprint(w, `{"code":0,"data":[{"show_type":519,"celebrity_user_list":[{"user_id":"2100000000000002","base_info":{"user_id":"2100000000000002","user_name":"演员乙","user_avatar":"https://img/b.heic"}}]}]}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))

	people, err := c.SeriesCast(t.Context(), "7700000000000001", 0, 20)
	if err != nil {
		t.Fatalf("SeriesCast fallback: %v", err)
	}
	if len(people) != 2 || people[0].Name != "演员甲" || people[1].Name != "演员乙" || people[0].WorksCount != 8 {
		t.Fatalf("fallback cast mismatch: %+v", people)
	}
	// The actor_id alias cached for 演员甲 must let homepage query by an ID homepage accepts.
	c.mu.RLock()
	alias := c.celebrityIDs["2100000000000001"]
	c.mu.RUnlock()
	if alias != "7548334857047266601" {
		t.Fatalf("expected cached actor_id alias, got %q", alias)
	}
}

func TestCelebrityHomepageByEncryptedAndNumericID(t *testing.T) {
	var lastParam string
	c := newOfficialMockClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != celebrityHomepagePath {
			http.NotFound(w, r)
			return
		}
		lastParam = r.URL.Query().Get("encrypted_celebrity_id")
		fmt.Fprint(w, `{"code":0,"data":{"celebrity_info":{
			"celebrity_id":"7548334857047266622",
			"encrypted_celebrity_id":"#c8662_RETURNED",
			"nickname":"阿曼达",
			"avatar":"https://img/amanda.heic",
			"intro":"中俄混血演员",
			"schema":"sslocal://guest_profile?uid=4311649236557226"
		}}}`)
	}))

	p1, err := c.CelebrityHomepage(t.Context(), "#c8662_INPUT")
	if err != nil {
		t.Fatalf("homepage by enc: %v", err)
	}
	if lastParam != "#c8662_INPUT" {
		t.Fatalf("sent param = %q, want #c8662_INPUT", lastParam)
	}
	if p1.UserID != "7548334857047266622" || p1.EncryptedID != "#c8662_RETURNED" || p1.Name != "阿曼达" || p1.AvatarURL != "https://img/amanda.heic" || p1.Intro != "中俄混血演员" {
		t.Fatalf("homepage person mismatch: %+v", p1)
	}

	// After first call, numeric celebrity_id and UGC uid resolve via cache to the encrypted id.
	p2, err := c.CelebrityHomepage(t.Context(), "7548334857047266622")
	if err != nil || p2.Name != "阿曼达" {
		t.Fatalf("homepage by numeric: %+v %v", p2, err)
	}
	if lastParam != "#c8662_RETURNED" {
		t.Fatalf("cached numeric id did not resolve to encrypted id, sent %q", lastParam)
	}
	p3, err := c.CelebrityHomepage(t.Context(), "4311649236557226")
	if err != nil || p3.UserID != "7548334857047266622" {
		t.Fatalf("homepage by cached uid: %+v %v", p3, err)
	}
}

func TestCelebrityWorksPaginationAndMapping(t *testing.T) {
	// 25 distinct works; emulate real server: ignores offset, returns up to count+1
	// items from 0, with total_count = 25.
	all := make([]string, 25)
	ids := make([]string, 25)
	for i := 0; i < 25; i++ {
		id := "7300000000000" + fmt.Sprintf("%03d", i+1)
		ids[i] = id
		all[i] = fmt.Sprintf(`{"vid":"99%s","series_id":"%s","title":"作品%d","cover":"https://img/%d.heic","video_desc":"简介%d","score":"8.%d","content_type":1,"copyright":"公司A","sub_title":"都市·62集"}`, id, id, i+1, i+1, i+1, i%10)
	}

	var lastSentParam string
	c := newOfficialMockClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != celebrityWorksPath {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		key := q.Get("encrypted_celebrity_ids")
		lastSentParam = key
		n, _ := strconv.Atoi(q.Get("count"))
		limit := min(n+1, len(all))
		vl := "[" + strings.Join(all[:limit], ",") + "]"
		hasMore := len(all) > n
		fmt.Fprintf(w, `{"code":0,"data":{"works":{%s:{"has_more":%v,"total_count":25,"video_list":%s}}}}`, mustJSONString(key), hasMore, vl)
	}))

	// Pass numeric celebrity_id directly; works endpoint must receive it.
	p1, err := c.CelebrityWorks(t.Context(), "7548334857047266622", "")
	if err != nil {
		t.Fatalf("works page1: %v", err)
	}
	if lastSentParam != "7548334857047266622" {
		t.Fatalf("first works request sent param %q, want numeric id", lastSentParam)
	}
	if len(p1.Items) != 20 || !p1.HasMore || p1.Cursor != "20" {
		t.Fatalf("works page1 meta: len=%d hasMore=%v cursor=%q", len(p1.Items), p1.HasMore, p1.Cursor)
	}
	if p1.Items[0].ID != ids[0] || p1.Items[0].Title != "作品1" || p1.Items[0].Producer != "公司A" || p1.Items[0].ContentType != 1 {
		t.Fatalf("works card0 mismatch: %+v", p1.Items[0])
	}

	p2, err := c.CelebrityWorks(t.Context(), "7548334857047266622", p1.Cursor)
	if err != nil {
		t.Fatalf("works page2: %v", err)
	}
	if len(p2.Items) != 5 || p2.HasMore || p2.Cursor != "" {
		t.Fatalf("works page2 meta: len=%d hasMore=%v cursor=%q", len(p2.Items), p2.HasMore, p2.Cursor)
	}
	if p2.Items[0].ID != ids[20] || p2.Items[4].ID != ids[24] {
		t.Fatalf("works page2 items out of order/overlapping: %+v", p2.Items)
	}
	if c.contentType(ids[0]) != 1 {
		t.Fatalf("noteContentType not called for works card")
	}

	// Encrypted id input passes through as-is.
	_, err = c.CelebrityWorks(t.Context(), "#c8662_ABC", "")
	if err != nil {
		t.Fatalf("works by encrypted id: %v", err)
	}
	if lastSentParam != "#c8662_ABC" {
		t.Fatalf("encrypted id param changed to %q", lastSentParam)
	}
	if _, err := c.CelebrityWorks(t.Context(), "123", "bad-cursor"); err == nil {
		t.Fatal("expected error on invalid cursor")
	}
}

func TestCelebrityHomepageResolvesUGCUIDViaCachedName(t *testing.T) {
	c := newOfficialMockClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case celebrityListPath:
			fmt.Fprint(w, `{"code":0,"data":{"main_creator_user_list":[{"group_type":"主演","ugc_creator_type":5,"ugc_user_infos":[{"user_id":"4311649236557226","base_info":{"user_id":"4311649236557226","user_name":"阿曼达"}}]}]}}`)
		case celebrityHomepagePath:
			p := r.URL.Query().Get("encrypted_celebrity_id")
			if p == "7548334857047266622" {
				fmt.Fprint(w, `{"code":0,"data":{"celebrity_info":{"celebrity_id":"7548334857047266622","encrypted_celebrity_id":"#c8662_AMANDA","nickname":"阿曼达","avatar":"https://img/a.heic","intro":"演员"}}}`)
			} else {
				fmt.Fprint(w, `{"code":100103,"message":"PARAM_INVALID"}`)
			}
		case userInfoSearchPath:
			fmt.Fprint(w, `{"code":0,"data":[{"show_type":519,"celebrity_user_list":[{"user_id":"4311649236557226","base_info":{"user_id":"4311649236557226","user_name":"阿曼达","actor_id":7548334857047266622}}]}]}`)
		default:
			http.NotFound(w, r)
		}
	}))

	cast, err := c.SeriesCast(t.Context(), "7700000000000001", 0, 10)
	if err != nil || len(cast) != 1 {
		t.Fatalf("SeriesCast: %+v %v", cast, err)
	}
	// Pass the UGC user_id directly: homepage should resolve via name search to actor_id.
	hp, err := c.CelebrityHomepage(t.Context(), cast[0].UserID)
	if err != nil || hp.Name != "阿曼达" || hp.EncryptedID != "#c8662_AMANDA" {
		t.Fatalf("CelebrityHomepage UGC fallback: %+v err=%v", hp, err)
	}
}

func mustJSONString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
