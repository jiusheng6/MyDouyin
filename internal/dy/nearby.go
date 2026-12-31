package dy

import (
	"cmp"
	"context"
	"slices"
)

// 同城 (#1710) is the App's: the web has neither an entry for it nor an
// endpoint (read 2026-12-28: no 同城 in its sidebar, none among the 291 paths
// its scripts name, and /aweme/v1/web/nearby/feed/ is 404 "Unsupported
// path(Janus)").

// City is a city 同城 can show; the zero City is the one of the IP address.
type City struct {
	Code string `json:"code,omitempty"` // its administrative code, as 310000
	Name string `json:"name,omitempty"`
	EN   string `json:"en,omitempty"`

	Initials string `json:"-"` // of its pinyin, as Aqs for 安庆市
}

// Cities are the cities to choose from.
type Cities struct {
	Here City   // the one of the IP address, zero if Douyin named none it lists
	Hot  []City // the popular ones, in Douyin's order
	All  []City // every one, by EN
}

// Nearby pages through the videos of city, the code of a City, "" for the one
// of the IP address. Like AppRecommend, it is asked as the login in use, and
// ends after appFeedEmptyPages with nothing to show.
func (c *Client) Nearby(city string) Pager[Video] {
	pull, more := 1, true
	return func() ([]Video, error) {
		f, err := c.appFeedSource()
		if err != nil {
			return nil, err
		}
		f.sessionFor(c.CurrentCookies())
		for n := 0; more && n < appFeedEmptyPages; n++ {
			p, err := f.client.NearbyFeed(context.Background(), city, 20, pull)
			if err != nil {
				return nil, appFeedError("同城", err)
			}
			pull, more = 2, p.HasMore
			if vs := appVideos(p.Items); len(vs) > 0 {
				return vs, nil
			}
		}
		return nil, nil
	}
}

// Cities asks Douyin for the cities Nearby takes.
func (c *Client) Cities() (Cities, error) {
	f, err := c.appFeedSource()
	if err != nil {
		return Cities{}, err
	}
	list, err := f.client.Cities(context.Background())
	if err != nil {
		return Cities{}, appFeedError("同城", err)
	}
	var out Cities
	for _, x := range list.All {
		city := City{x.Code, x.Name, x.EN, x.Pinyin}
		out.All = append(out.All, city)
		if x.Code == list.Current.Code {
			out.Here = city
		}
	}
	slices.SortFunc(out.All, func(a, b City) int { return cmp.Compare(a.EN, b.EN) })
	for _, x := range list.Hot {
		out.Hot = append(out.Hot, City{x.Code, x.Name, x.EN, x.Pinyin})
	}
	return out, nil
}
