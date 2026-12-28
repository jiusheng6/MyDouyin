package hg

import (
	"context"
	"encoding/json"
	"strings"
)

// 红果's detail leaves out who made a drama; its search cards say (copyright).
// Searching a 出品方 by name leads with its account and works when it has an
// account, which about one in five has (seen 2026-12-27); the works of the
// others are the cards that say its name (#1651).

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

func (c *Client) ProducerWorks(ctx context.Context, name, cursor string) (Person, Page[Series], error) {
	if rest, ok := strings.CutPrefix(cursor, producerByAccount); ok {
		userID, next, _ := strings.Cut(rest, ":")
		page, err := c.producerAccountWorks(ctx, userID, next)
		return Person{}, page, err
	}
	page, raw, err := c.searchRaw(ctx, name, strings.TrimPrefix(cursor, producerByName), SearchAll)
	if err != nil {
		return Person{}, page, err
	}
	if userID := producerAccount(raw, name); cursor == "" && userID != "" {
		who, err := c.Person(ctx, userID)
		if err != nil {
			return who, Page[Series]{}, err
		}
		works, err := c.producerAccountWorks(ctx, userID, "")
		return who, works, err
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

func (c *Client) producerAccountWorks(ctx context.Context, userID, cursor string) (Page[Series], error) {
	page, err := c.PersonWorks(ctx, userID, cursor)
	page.HasMore = page.HasMore && page.Cursor != ""
	page.Cursor = producerByAccount + userID + ":" + page.Cursor
	return page, err
}
