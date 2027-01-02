package dy

import (
	"encoding/json"
	"testing"
)

// #1979: a profile's gender, age, region, school and verification are read,
// and what the account hides, or Douyin withholds, stays empty.
func TestProfilePersonalDetails1979(t *testing.T) {
	t.Parallel()
	type details struct {
		gender                   string
		age                      int
		region, school, verified string
	}
	for _, tc := range []struct {
		name, body string
		want       details
	}{
		{"shown", `{"gender":2,"user_age":20,"province":"河南","city":"郑州","school_name":"郑州大学","custom_verify":"舞蹈博主"}`,
			details{"女", 20, "河南·郑州", "郑州大学", "舞蹈博主"}},
		{"municipality", `{"gender":1,"user_age":30,"province":"北京","city":"北京","enterprise_verify_reason":"某节目官方账号"}`,
			details{"男", 30, "北京", "", "某节目官方账号"}},
		{"city alone", `{"city":"郑州"}`, details{region: "郑州"}},
		{"hidden, as signed out", `{"gender":0,"user_age":-1,"country":"","province":"","city":"","school_name":null,"custom_verify":"","enterprise_verify_reason":""}`, details{}},
		{"organisation", `{"gender":null,"user_age":null,"province":null,"city":null,"school_name":null}`, details{}},
		{"birthday never set", `{"gender":0,"user_age":127}`, details{}},
	} {
		var p profile
		if err := json.Unmarshal([]byte(tc.body), &p); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		u := p.user()
		if got := (details{u.Gender, u.Age, u.Region, u.School, u.Verified}); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
