package core

import (
	"slices"
	"testing"

	"douyin/internal/dy"
)

// #1979: an author's page gets a label for each thing the account shows, and
// none for what it hides.
func TestDouyinAuthorProfileTags1979(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		user dy.User
		want []string
	}{
		{dy.User{Gender: "女", Age: 20, Region: "河南·郑州", School: "郑州大学", Verified: "舞蹈博主"}, []string{"女·20岁", "河南·郑州", "郑州大学", "认证：舞蹈博主"}},
		{dy.User{Gender: "男"}, []string{"男"}},
		{dy.User{Age: 27}, []string{"27岁"}},
		{dy.User{Place: "河南"}, nil},
	} {
		tc.user.ID, tc.user.Name = "sec-u1", "林"
		api := &fakeDYAPI{
			profiles:  map[string]dy.User{"sec-u1": tc.user},
			postPages: map[string][][]dy.Video{"sec-u1": {makeDYVideos("p", 1, 2)}},
		}
		page, err := newTestDYMode(t, api, true).Feed(t.Context(), FeedQuery{Channel: "author:sec-u1"})
		if err != nil {
			t.Fatal(err)
		}
		tags, sent := page.Hero.Extra["profileTags"].([]string)
		if !slices.Equal(tags, tc.want) || sent != (tc.want != nil) {
			t.Errorf("tags = %q (sent %v), want %q", tags, sent, tc.want)
		}
	}
}
