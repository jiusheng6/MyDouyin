package sdk

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/margbug01/opendy/sdk/model"
)

const (
	nearbyFeedPath = "/aweme/v1/nearby/feed/"
	cityListPath   = "/aweme/v1/city/list/"
)

// NearbyFeed fetches a page of 同城 via GET /aweme/v1/nearby/feed/. city is the
// code of one of Cities, or "" for the city of the caller's IP address; no
// coordinates are needed. pullType is 1 for the first page and 2 for the next:
// the reply has no cursor, the server keeps the place by device.
func (c *Client) NearbyFeed(ctx context.Context, city string, count, pullType int) (*model.FeedPage, error) {
	if count <= 0 {
		count = defaultPageCount
	}
	query := [][2]string{{"count", strconv.Itoa(count)}, {"pull_type", strconv.Itoa(pullType)}}
	if city != "" {
		query = append(query, [2]string{"city", city})
	}
	body, err := c.signedRequest(ctx, http.MethodGet, c.apiOrigin, nearbyFeedPath, query, "", nil)
	if err != nil {
		return nil, err
	}
	if err := checkJSONStatus(body, nearbyFeedPath); err != nil {
		return nil, err
	}
	return model.DecodeAwemeListJSON(body)
}

// Cities fetches the cities 同城 can show via GET /aweme/v1/city/list/.
func (c *Client) Cities(ctx context.Context) (*model.CityList, error) {
	body, err := c.signedRequest(ctx, http.MethodGet, c.apiOrigin, cityListPath, nil, "", nil)
	if err != nil {
		return nil, err
	}
	if err := checkJSONStatus(body, cityListPath); err != nil {
		return nil, err
	}
	var list model.CityList
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, err
	}
	return &list, nil
}
