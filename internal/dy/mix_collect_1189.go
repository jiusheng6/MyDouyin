package dy

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// CollectMix saves a Douyin mix (合集) to the signed-in account's collection
// (action=1) or removes it (action=0) (#1189).
func (c *Client) CollectMix(mixID string, collect bool) error {
	if c == nil {
		return errNoWeb
	}
	mixID = strings.TrimSpace(mixID)
	if mixID == "" {
		return errors.New("缺少合集 ID")
	}
	body := url.Values{
		"mix_id": {mixID},
		"action": {strconv.Itoa(b2i(collect))},
	}
	return c.write("/aweme/v1/web/mix/collect/", body.Encode())
}
