package hg

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/beilunyang/openhongguo/sdk"
)

// A drama's detail names its 出品方's account among its creators when asked as
// the app's detail page asks (#1707), for 32 of 36 dramas on 2026-12-28. For
// the others a search card says the company holding the copyright (#1651),
// whose works are the cards that say its name, unless a search by that name
// leads with an account of the same name.

const (
	seriesDetailPath = "/novel/player/video_detail/v1/"
	seriesBatchPath  = "/novel/player/multi_video_detail/player/v1"
	profilePath      = "/reading/user/profile/get/v1/"
	// creatorProducer is the creator_type of a 出品方, beside directors,
	// writers and actors.
	creatorProducer = 2
)

// askForCreators returns req, or for the detail of one drama or several a copy
// asking for the detail page: the SDK asks for page version 0, whose answer has no creators.
func askForCreators(req *sdk.Request) (*sdk.Request, error) {
	base, _, _ := strings.Cut(req.URL, "?")
	path := seriesDetailPath
	if strings.HasSuffix(base, seriesBatchPath) {
		path = seriesBatchPath
	} else if !strings.HasSuffix(base, path) {
		return req, nil
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(req.Body, &body); err != nil {
		return nil, fmt.Errorf("hg: series detail body: %w", err)
	}
	var params map[string]json.RawMessage
	if err := json.Unmarshal(body["biz_param"], &params); err != nil {
		return nil, fmt.Errorf("hg: series detail biz_param: %w", err)
	}
	params["detail_page_version"] = json.RawMessage("1")
	var err error
	if body["biz_param"], err = json.Marshal(params); err != nil {
		return nil, err
	}
	wire, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return resign(req, path, wire)
}

// detailCreators is the part of a detail that names who made the drama.
type detailCreators struct {
	Video struct {
		Creators []struct {
			ID   json.RawMessage `json:"user_id"`
			Base struct {
				Name   string `json:"user_name"`
				Avatar string `json:"user_avatar"`
			} `json:"base_info"`
			Tag struct {
				Creator int `json:"creator_type"`
			} `json:"user_tag"`
		} `json:"main_creator_users"`
	} `json:"video_data"`
}

// name puts the 出品方 of d, its account and avatar, on s.
func (d detailCreators) name(s *Series) {
	for _, u := range d.Video.Creators {
		if u.Tag.Creator == creatorProducer {
			s.Producer, s.ProducerID, s.ProducerAvatar = strings.TrimSpace(u.Base.Name), parseRawID(u.ID), strings.TrimSpace(u.Base.Avatar)
			return
		}
	}
}

func parseDetailCreators(raw []byte) detailCreators {
	var env struct {
		Data detailCreators `json:"data"`
	}
	_ = json.Unmarshal(raw, &env)
	return env.Data
}

// parseBatchCreators is parseDetailCreators of a batch's answer, by series.
func parseBatchCreators(raw []byte) map[string]detailCreators {
	var env struct {
		Data map[string]detailCreators `json:"data"`
	}
	_ = json.Unmarshal(raw, &env)
	return env.Data
}

func profileHongguoID(raw []byte) string {
	var env struct {
		Data struct {
			User struct {
				Base struct {
					ID json.RawMessage `json:"biz_user_id"`
				} `json:"base_info"`
			} `json:"ugc_user"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &env)
	return parseRawID(env.Data.User.Base.ID)
}

// showTypeAccount is the search cell of an account and its works.
const showTypeAccount = 519

type producerCell struct {
	ShowType int             `json:"show_type"`
	ID       json.RawMessage `json:"search_result_id"`
	Users    []struct {
		Base struct {
			Name string `json:"user_name"`
		} `json:"base_info"`
	} `json:"celebrity_user_list"`
	producerCards
	Cards []producerCards `json:"cell_data"`
}

type producerCards struct {
	Videos json.RawMessage `json:"video_data"`
}

func searchCells(raw []byte) []producerCell {
	var env struct {
		Tabs []struct {
			Data []producerCell `json:"data"`
		} `json:"search_tabs"`
	}
	_ = json.Unmarshal(raw, &env)
	var out []producerCell
	for _, tab := range env.Tabs {
		out = append(out, tab.Data...)
	}
	return out
}

// searchCopyrights is the 出品方 of each series in a search answer.
func searchCopyrights(raw []byte) map[string]string {
	out := map[string]string{}
	for _, cell := range searchCells(raw) {
		for _, cards := range append(cell.Cards, cell.producerCards) {
			var videos []struct {
				ID        json.RawMessage `json:"series_id"`
				Copyright string          `json:"copyright"`
			}
			if json.Unmarshal(cards.Videos, &videos) != nil {
				continue
			}
			for _, v := range videos {
				if name := strings.TrimSpace(v.Copyright); name != "" {
					out[parseRawID(v.ID)] = name
				}
			}
		}
	}
	return out
}

// producerAccount is the id of the account called name in a search answer.
func producerAccount(raw []byte, name string) string {
	for _, cell := range searchCells(raw) {
		if cell.ShowType == showTypeAccount && len(cell.Users) > 0 && cell.Users[0].Base.Name == name {
			return parseRawID(cell.ID)
		}
	}
	return ""
}

const (
	producerByAccount = "user:"
	producerByName    = "name:"
)

func (c *Client) ProducerWorks(ctx context.Context, userID, name, cursor string) (Person, Page[Series], error) {
	if rest, ok := strings.CutPrefix(cursor, producerByAccount); ok {
		userID, next, _ := strings.Cut(rest, ":")
		page, err := c.producerAccountWorks(ctx, userID, next)
		return Person{}, page, err
	}
	if userID != "" {
		return c.producerAccountPage(ctx, userID)
	}
	page, raw, err := c.searchRaw(ctx, name, strings.TrimPrefix(cursor, producerByName), SearchAll)
	if err != nil {
		return Person{}, page, err
	}
	if userID := producerAccount(raw, name); cursor == "" && userID != "" {
		return c.producerAccountPage(ctx, userID)
	}
	var own []Series
	for _, s := range page.Items {
		if s.Producer == name {
			own = append(own, s)
		}
	}
	// The hits that name it lead; a page without one is past them.
	page.Items, page.HasMore = own, page.HasMore && page.Cursor != "" && len(own) > 0
	page.Cursor = producerByName + page.Cursor
	return Person{Name: name}, page, nil
}

func (c *Client) producerAccountPage(ctx context.Context, userID string) (Person, Page[Series], error) {
	who, err := c.Person(ctx, userID)
	if err != nil {
		return who, Page[Series]{}, err
	}
	works, err := c.producerAccountWorks(ctx, userID, "")
	return who, works, err
}

func (c *Client) producerAccountWorks(ctx context.Context, userID, cursor string) (Page[Series], error) {
	page, err := c.PersonWorks(ctx, userID, cursor)
	page.HasMore = page.HasMore && page.Cursor != ""
	page.Cursor = producerByAccount + userID + ":" + page.Cursor
	return page, err
}
