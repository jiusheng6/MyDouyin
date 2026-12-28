package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"douyin/internal/netproxy"
)

func TestNewMarketHTTPClientHonorsSystemProxyAndOverride(t *testing.T) {
	t.Cleanup(func() { _ = netproxy.SetRuntimeSystemProxy("") })

	// Behavior test: spin up two fake HTTP proxies (one as system proxy, one as explicit override)
	// and a loopback target to prove real HTTP requests route through the right proxy.
	var sysHits, overrideHits int
	sysProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sysHits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"plugins":[]}`))
	}))
	defer sysProxy.Close()

	overrideProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		overrideHits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"plugins":[]}`))
	}))
	defer overrideProxy.Close()

	if err := netproxy.SetRuntimeSystemProxy(sysProxy.URL); err != nil {
		t.Fatalf("SetRuntimeSystemProxy: %v", err)
	}

	// 1. Empty proxyURL must pick up the OS/runtime system proxy (e.g. Windows Internet Settings).
	hcAuto := NewMarketHTTPClient("")
	if _, err := FetchMarketIndex(context.Background(), hcAuto, "http://market.example.invalid/index.json"); err != nil {
		t.Fatalf("FetchMarketIndex via system proxy: %v", err)
	}
	if sysHits != 1 {
		t.Fatalf("system proxy hits = %d, want 1", sysHits)
	}

	// 2. Explicit proxyURL must override system proxy (including bare host:port).
	overrideAddr := overrideProxy.Listener.Addr().String()
	hcOverride := NewMarketHTTPClient(overrideAddr)
	if _, err := FetchMarketIndex(context.Background(), hcOverride, "http://market.example.invalid/index.json"); err != nil {
		t.Fatalf("FetchMarketIndex via explicit proxy: %v", err)
	}
	if overrideHits != 1 {
		t.Fatalf("explicit override proxy hits = %d, want 1", overrideHits)
	}

	// 3. Loopback targets must still bypass proxies.
	var localHits int
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		localHits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"plugins":[]}`))
	}))
	defer localSrv.Close()
	if _, err := FetchMarketIndex(context.Background(), hcAuto, localSrv.URL+"/index.json"); err != nil {
		t.Fatalf("FetchMarketIndex loopback: %v", err)
	}
	if localHits != 1 || sysHits != 1 {
		t.Fatalf("loopback bypass failed: localHits=%d sysHits=%d", localHits, sysHits)
	}
}

func TestFetchMarketWithDefaultSurfacesErrorsAndMergesNewPlugins(t *testing.T) {
	// 1. When DefaultMarketURL fails, FetchMarket must still return SeedMarketItems AND report the error.
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream down", http.StatusBadGateway)
	}))
	defer badSrv.Close()

	items, err := fetchMarketWithDefault(context.Background(), badSrv.Client(), badSrv.URL+"/index.json", nil)
	if err == nil {
		t.Fatal("expected error when default market index returns 502, got nil")
	}
	if len(items) == 0 {
		t.Fatal("expected SeedMarketItems fallback even when default market index fails")
	}

	// 2. When DefaultMarketURL succeeds with a newly published external plugin, it is merged cleanly.
	goodSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(MarketIndex{
			Plugins: []MarketItem{
				{
					ID:          "brand_new_podcast",
					Label:       "新播客",
					Version:     "0.1.1",
					Group:       GroupReadListen,
					DownloadURL: "https://example.invalid/brand_new_podcast-0.1.1.mdp",
					Official:    true,
				},
			},
		})
	}))
	defer goodSrv.Close()

	items, err = fetchMarketWithDefault(context.Background(), goodSrv.Client(), goodSrv.URL+"/index.json", nil)
	if err != nil {
		t.Fatalf("fetchMarketWithDefault(good): %v", err)
	}
	if !slices.ContainsFunc(items, func(it MarketItem) bool { return it.ID == "brand_new_podcast" && it.Version == "0.1.1" }) {
		t.Fatalf("merged market missing newly published plugin: %+v", items)
	}
}
