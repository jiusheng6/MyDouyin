package yt

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWebPageStatusSplitConfig(t *testing.T) {
	const html = `<html><script nonce="n">
 window.ytcfg = window.ytcfg || {};
 ytcfg.set({"INNERTUBE_CLIENT_VERSION":"1","VISITOR_DATA":"visitor","FEATURES":{}});
 ytcfg.set({"LOGGED_IN":true});
 </script><SCRIPT type="text/javascript">
 // separate identity fields
 /* site configuration */ window.ytcfg.set ({"CHANNEL_ID":"UCviewer"})
 ytcfg.set({"IS_PREMIUM_SUBSCRIBER":true})
 </SCRIPT></html>`
	cfg, _ := extractYTCfg(html)
	for _, source := range []map[string]any{nil, cfg} {
		s := webPageStatus(html, source)
		if s.identity() != PlaybackPremium || s.channel != "UCviewer" || s.channelConflict {
			t.Fatalf("missed split website identity: %+v", s)
		}
	}
	if cfg["LOGGED_IN"] != nil || cfg["CHANNEL_ID"] != nil {
		t.Error("modified the playback signing configuration")
	}
}

func TestWebPageStatusInitialResponse(t *testing.T) {
	const data = `{"responseContext":{"mainAppWebResponseContext":{"loggedOut":false,"isPremiumSubscriber":true}},"videoDetails":{"channelId":"UCauthor"}}`
	for _, prefix := range []string{
		"var ytInitialData = ", "ytInitialData=", "const ytInitialData=\n", "let ytInitialPlayerResponse = ",
		"window.ytInitialData = ", "window [ 'ytInitialData' ] =", `window["ytInitialPlayerResponse"]=`,
	} {
		s := webPageStatus("<script>"+prefix+data+";</script>", nil)
		if s.identity() != PlaybackPremium || s.channel != "" {
			t.Errorf("%q: got %+v", prefix, s)
		}
	}
}

func TestWebPageStatusConflicts(t *testing.T) {
	const first = `<script>ytcfg.set({"LOGGED_IN":true,"CHANNEL_ID":"UCviewer","IS_PREMIUM_SUBSCRIBER":true});</script>`
	for _, tc := range []struct {
		extra         string
		want          PlaybackIdentity
		conflict, out bool
	}{
		{`ytcfg.set({"CHANNEL_ID":"UCviewer"});`, PlaybackPremium, false, false},
		{`ytcfg.set({"CHANNEL_ID":"UCother"});ytcfg.set({"CHANNEL_ID":"UCviewer"});`, PlaybackWebUnknown, true, false},
		{`ytcfg.set({"LOGGED_IN":false});`, PlaybackWebUnknown, false, true},
		{`ytcfg.set({"IS_PREMIUM_SUBSCRIBER":false});`, PlaybackWeb, false, false},
		{`ytcfg.set({"IS_PREMIUM_SUBSCRIBER":false,"IS_PREMIUM_SUBSCRIBER":true});`, PlaybackWeb, false, false},
		{`ytcfg.set({"CHANNEL_ID":"UCother","CHANNEL_ID":"UCviewer"});`, PlaybackWebUnknown, true, false},
		{`ytcfg.set({"LOGGED_IN":false,"IS_PREMIUM_SUBSCRIBER":"unexpected"});`, PlaybackWebUnknown, false, true},
		{`window.ytInitialData={"responseContext":{"mainAppWebResponseContext":{"loggedOut":true}}};`, PlaybackWebUnknown, false, true},
		{`ytInitialPlayerResponse={"responseContext":{"mainAppWebResponseContext":{"isPremiumSubscriber":false}}};`, PlaybackWeb, false, false},
	} {
		other := "<script>" + tc.extra + "</script>"
		for _, page := range []string{first + other, other + first} {
			s := webPageStatus(page, nil)
			if s.identity() != tc.want || s.loggedOut != tc.out || s.channelConflict != tc.conflict || s.channelConflict && s.channel != "" {
				t.Errorf("%s: got %+v", tc.extra, s)
			}
		}
	}
}

func TestWebPageStatusRejectsNonIdentity(t *testing.T) {
	const fake = `ytcfg.set({"INNERTUBE_CLIENT_VERSION":"1","LOGGED_IN":true,"IS_PREMIUM_SUBSCRIBER":true,"CHANNEL_ID":"UCwrong"});`
	const wrongData = `var ytInitialData = {"responseContext":{"mainAppWebResponseContext":{"loggedOut":false}}};`
	for _, page := range []string{
		"<!-- <script>" + fake + "</script> -->",
		"<p>" + fake + "</p>",
		"<script type='application/json'>" + fake + "</script>",
		"<template><script>" + fake + "</script></template>",
		"<script><!-- ;" + fake + " --></script>",
		"<script src='/a.js'>" + fake + "</script>",
		"<script>// " + fake + "\n/* " + wrongData + " */</script>",
		"<script>const title=';" + fake + wrongData + "';</script>",
		"<script>const title=`;" + fake + "`;</script>",
		"<script>const title=`${`;" + fake + "`}`;</script>",
		"<script>if (false) {" + fake + "}</script>",
		"<script>const re=/;" + fake + "/;</script>",
		`<script>ytcfg.set({"CHANNEL_ID":"UCname","SESSION_INDEX":"0","IS_PREMIUM_SUBSCRIBER":true});</script>`,
		`<script>ytcfg.set({"LOGGED_IN":"true"});</script>`,
		`<script>ytInitialData={"contents":{"responseContext":{"mainAppWebResponseContext":{"loggedOut":false}}}};</script>`,
		`<script>ytcfg.set(null); const a={"LOGGED_IN":true};</script>`,
	} {
		cfg, _ := extractYTCfg(page)
		var doc map[string]any
		_ = json.Unmarshal(extractJSONObject(page, "ytInitialData = "), &doc)
		if s := webPageStatus(page, cfg, doc); s.identity() != PlaybackWebUnknown || s.channel == "UCwrong" || s.loggedOut {
			t.Errorf("%s gave a viewer identity: %+v", page, s)
		}
	}
}

func TestWebPageStatusIndependentFields(t *testing.T) {
	cfg := map[string]any{"CHANNEL_ID": "UCviewer"}
	doc := map[string]any{"responseContext": map[string]any{"mainAppWebResponseContext": map[string]any{"loggedOut": false}}}
	s := webPageStatus(`<script>ytcfg.set({"IS_PREMIUM_SUBSCRIBER":true});</script>`, cfg, doc)
	if s.identity() != PlaybackPremium || s.channel != "UCviewer" {
		t.Fatalf("missed independent evidence: %+v", s)
	}
}

func BenchmarkWebPageStatus(b *testing.B) {
	page := `<script>var ytInitialData = {"responseContext":{"mainAppWebResponseContext":{"loggedOut":false}},"contents":[` + strings.Repeat(`{"text":"short video title"},`, 30000) + `{}]};</script>`
	b.ReportAllocs()
	b.SetBytes(int64(len(page)))
	for b.Loop() {
		if !webPageStatus(page, nil).loggedIn {
			b.Fatal("missed login status")
		}
	}
}
