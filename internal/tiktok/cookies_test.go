package tiktok

import "testing"

func TestImportedCookiesKeepDistinctScopes(t *testing.T) {
	const raw = `[
		{"name":"sessionid","value":"root","domain":".tiktok.com","path":"/"},
		{"name":"sessionid","value":"old","domain":"www.tiktok.com"},
		{"name":"sessionid","value":"api","domain":"www.tiktok.com","path":"/api/"},
		{"name":"sessionid","value":"new","domain":".WWW.TIKTOK.COM","path":"/"},
		{"name":"sessionid","value":"stale","domain":"tiktok.com","expires":1},
		{"name":"sessionid","value":"wrong","domain":"other.tiktok.com"},
		{"name":"sessionid","value":"wrong","domain":"www.tiktok.com.example"}
	]`
	cs, err := ParseImportedCookies(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ domain, path, value string }{
		{".tiktok.com", "/", "root"},
		{"www.tiktok.com", "/", "new"},
		{"www.tiktok.com", "/api/", "api"},
	}
	if len(cs) != len(want) {
		t.Fatalf("got %d cookies, want %d", len(cs), len(want))
	}
	for i, c := range cs {
		w := want[i]
		if c.Name != "sessionid" || c.Domain != w.domain || c.Path != w.path || c.Value != w.value {
			t.Errorf("cookie %d has wrong identity or value", i)
		}
		if !c.Secure || !c.HTTPOnly {
			t.Errorf("cookie %d lost session protections", i)
		}
	}
}

func TestImportedHeaderCookiesStillReplaceInSameScope(t *testing.T) {
	cs, err := ParseImportedCookies("Cookie: sid_tt=old; sid_tt=new")
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || cs[0].Value != "new" || cs[0].Domain != ".tiktok.com" || cs[0].Path != "/" {
		t.Fatal("expected only the last value for the shared scope")
	}
}
