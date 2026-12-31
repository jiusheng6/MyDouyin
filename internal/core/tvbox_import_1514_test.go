package core

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// #1514: an import adds every subscription that loads and says what became
// of the rest.
func TestTVBoxImportSources(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"sites":[{"key":"k","name":"站","type":1,"api":"http://site.example/api.php/provide/vod"}]}`)
	}))
	t.Cleanup(srv.Close)
	base := strings.Replace(srv.URL, "127.0.0.1", "localhost.", 1)
	c := startCore(t, Config{})
	type result struct {
		TVImportResult
		Error Error
	}
	add := func(text string) (int, result) {
		t.Helper()
		var out result
		return call(t, c, "POST", "/api/v1/tvbox/sources/import", TVImportInput{Text: text}, &out), out
	}
	var src struct {
		Subscriptions []struct{ ID, Name, URL string }
		ActiveSubID   string
	}
	sources := func() {
		t.Helper()
		if st := call(t, c, "GET", "/api/v1/tvbox/sources", nil, &src); st != http.StatusOK {
			t.Fatalf("sources: HTTP %d", st)
		}
	}

	if st := call(t, c, "POST", "/api/v1/tvbox/sources", TVSourceInput{Kind: "sub", Name: "旧", URL: base + "/old"}, nil); st != http.StatusOK {
		t.Fatalf("add: HTTP %d", st)
	}
	st, got := add(fmt.Sprintf(`{"urls":[{"name":"旧仓","url":"%[1]s/old"},{"name":"坏","url":"%[1]s/gone?token=secret"},{"name":"甲","url":"%[1]s/a"},{"name":"乙","url":"%[1]s/b"},{"name":"甲2","url":"%[1]s/a"}]}`, base))
	if st != http.StatusOK || len(got.Added) != 2 || got.Added[0].Name != "甲" || got.Added[1].Name != "乙" || got.Duplicates != 2 {
		t.Fatalf("import: HTTP %d %+v", st, got)
	}
	if len(got.Failed) != 1 || got.Failed[0].Name != "坏" || !strings.Contains(got.Failed[0].Message, "404") || strings.Contains(got.Failed[0].Message, "secret") {
		t.Fatalf("failed = %+v", got.Failed)
	}
	sources()
	if len(src.Subscriptions) != 3 || src.Subscriptions[0].Name != "旧" || src.ActiveSubID != got.Added[0].ID {
		t.Fatalf("sources = %+v", src)
	}

	// A whole config is one subscription; the same again is a duplicate.
	const config = "\ufeff{\"sites\":[{\"key\":\"x\",\"name\":\"站\",\"type\":1,\"api\":\"http://site.example/api.php/provide/vod\"}]}"
	if st, got := add(config); st != http.StatusOK || len(got.Added) != 1 || got.Added[0].Name != "导入的配置 · 1 个站点" {
		t.Fatalf("config: HTTP %d %+v", st, got)
	}
	if st, got := add(config); st != http.StatusOK || len(got.Added) != 0 || got.Duplicates != 1 {
		t.Fatalf("config again: HTTP %d %+v", st, got)
	}
	for _, bad := range []string{" ", "没有地址", `{"urls":[`, `{"a":1}`} {
		if st, got := add(bad); st != http.StatusBadRequest || got.Error.Message == "" {
			t.Errorf("%q: HTTP %d %+v", bad, st, got)
		}
	}
	if sources(); len(src.Subscriptions) != 4 {
		t.Fatalf("%d subscriptions, want 4", len(src.Subscriptions))
	}
}

// #1849: a 影视仓 link lists 仓, some of them of several 线路: the first that
// loads is taken, all are listed, and each can be switched to.
func TestTVBoxStoreHouse(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/store":
			io.WriteString(w, `{"storeHouse":[{"sourceName":"坏仓","sourceUrl":"./gone"},{"sourceName":"甲仓","sourceUrl":"./lines"},{"sourceName":"乙仓","sourceUrl":"./b"}]}`)
		case "/lines":
			io.WriteString(w, `{"urls":[{"name":"线路1","url":"./l1"},{"name":"线路2","url":"./l2"}]}`)
		case "/l1", "/l2", "/b":
			fmt.Fprintf(w, `{"sites":[{"key":"k","name":"站%s","type":1,"api":"http://site.example/api.php/provide/vod"}]}`, r.URL.Path)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := startCore(t, Config{})
	type depot struct {
		ID, Name, URL string
		Active        bool
	}
	sources := func() (names, active, site string, depots []depot) {
		t.Helper()
		var src struct {
			Depots []depot
			Sites  []struct{ Name string }
		}
		if st := call(t, c, "GET", "/api/v1/tvbox/sources", nil, &src); st != http.StatusOK || len(src.Sites) != 1 {
			t.Fatalf("sources: HTTP %d %+v", st, src)
		}
		for _, d := range src.Depots {
			names += d.Name + "|"
			if d.Active {
				active = d.Name
			}
		}
		return names, active, src.Sites[0].Name, src.Depots
	}
	pick := func(id string) int {
		return call(t, c, "POST", "/api/v1/tvbox/depots/activate", map[string]string{"id": id}, nil)
	}

	base := strings.Replace(srv.URL, "127.0.0.1", "localhost.", 1)
	if st := call(t, c, "POST", "/api/v1/tvbox/sources", TVSourceInput{Kind: "sub", Name: "多仓", URL: base + "/store"}, nil); st != http.StatusOK {
		t.Fatalf("add: HTTP %d", st)
	}
	names, active, site, depots := sources()
	if names != "坏仓|甲仓 · 线路1|甲仓 · 线路2|乙仓|" || active != "甲仓 · 线路1" || site != "站/l1" {
		t.Fatalf("added: %s active %s site %s", names, active, site)
	}
	if st := pick(depots[2].ID); st != http.StatusOK {
		t.Fatalf("line 2: HTTP %d", st)
	}
	if _, active, site, _ = sources(); active != "甲仓 · 线路2" || site != "站/l2" {
		t.Fatalf("line 2: active %s site %s", active, site)
	}
	if st := pick(depots[0].ID); st == http.StatusOK {
		t.Fatal("a dead 仓 was switched to")
	}
	if _, active, _, _ = sources(); active != "甲仓 · 线路2" {
		t.Fatalf("after a dead 仓: active %s", active)
	}
	if st := pick(depots[3].ID); st != http.StatusOK {
		t.Fatalf("乙仓: HTTP %d", st)
	}
	if names, active, site, _ = sources(); names != "坏仓|甲仓|乙仓|" || active != "乙仓" || site != "站/b" {
		t.Fatalf("乙仓: %s active %s site %s", names, active, site)
	}
}
