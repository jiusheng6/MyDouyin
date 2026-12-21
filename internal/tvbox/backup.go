package tvbox

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
)

// BackupName is the TVBox state in a WebDAV backup folder, beside the
// settings and the sealed logins: what the desktop and the phone both write
// and read (#1143).
const BackupName = "mydouyin-tvbox-state.json"

// BackupMaxBytes caps a backed-up state read back from the folder.
const BackupMaxBytes = 8 << 20

// A signature can be vendor-prefixed (X-Amz-Signature, X-Goog-Signature)
// or abbreviated (Azure SAS). ParseQuery and URL.Path decode escaped names.
func credentialPart(part string) bool {
	part = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(part), "-", "_"))
	switch part {
	case "key", "apikey", "api_key", "auth", "auth_key", "authorization", "password", "cookie", "sig", "sign":
		return true
	}
	return strings.HasSuffix(part, "token") || strings.HasSuffix(part, "signature")
}

// Plaintext backups must not carry local paths, credentials or signed URLs.
func backupURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return false
	}
	// alist-tvbox puts the credential directly in /t4/{token}, including
	// when mounted under a reverse-proxy prefix.
	for part := range strings.SplitSeq(u.Path, "/") {
		if strings.EqualFold(part, "t4") || credentialPart(part) {
			return false
		}
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return false
	}
	for key := range query {
		if credentialPart(key) {
			return false
		}
	}
	return true
}

// BackupSubscriptions returns the subscriptions safe to send in the
// unencrypted part of a backup, without editing the live store.
func BackupSubscriptions(subs []Subscription) []Subscription {
	return slices.DeleteFunc(slices.Clone(subs), func(s Subscription) bool { return !backupURL(s.URL) })
}

// BackupState is st as a cloud backup keeps it: no machine-local paths,
// credentials or drive cookies. Nil when st has nothing worth keeping.
func BackupState(st State) ([]byte, error) {
	if !backupURL(st.DanmakuSource) {
		st.DanmakuSource = ""
	}
	if !backupURL(st.ActiveDepotURL) {
		st.ActiveDepotURL = ""
	}
	st.Subscriptions = BackupSubscriptions(st.Subscriptions)
	if !slices.ContainsFunc(st.Subscriptions, func(sub Subscription) bool { return sub.ID == st.ActiveSubID }) {
		st.ActiveSubID = ""
	}
	st.Libraries = slices.DeleteFunc(slices.Clone(st.Libraries), func(lib RemoteLibrary) bool {
		return !backupURL(lib.BaseURL)
	})
	for i := range st.Libraries {
		lib := &st.Libraries[i]
		lib.Username, lib.Password, lib.Token = "", "", ""
	}
	if len(st.Subscriptions) == 0 && len(st.Libraries) == 0 && len(st.SkipRules) == 0 && st.ActiveSubID == "" && st.DanmakuSource == "" {
		return nil, nil
	}
	st.CustomPlayerPath = ""
	st.CompanionDir = ""
	st.CompanionJavaPath = ""
	st.CompanionURL = ""
	st.TMDBKey = ""
	st.PanCookies = nil
	return json.MarshalIndent(st, "", "  ")
}

// MergeBackup adds a backup's state to the local one: subscriptions and
// drives by address, never dropping a local one; the backup's active
// subscription becomes the active one.
func MergeBackup(local, incoming State) State {
	out := local
	out.Subscriptions = append([]Subscription(nil), local.Subscriptions...)
	out.Libraries = append([]RemoteLibrary(nil), local.Libraries...)
	out.SearchHistory = append([]string(nil), local.SearchHistory...)
	if local.SkipRules != nil {
		out.SkipRules = make(map[string]SkipRule, len(local.SkipRules))
		for k, v := range local.SkipRules {
			out.SkipRules[k] = v
		}
	}
	idByURL := make(map[string]int, len(out.Subscriptions))
	for i, sub := range out.Subscriptions {
		if u := strings.TrimSpace(sub.URL); u != "" {
			idByURL[u] = i
		}
	}
	incomingActiveURL := ""
	for _, sub := range incoming.Subscriptions {
		u := strings.TrimSpace(sub.URL)
		if u == "" {
			continue
		}
		if sub.ID != "" && sub.ID == incoming.ActiveSubID {
			incomingActiveURL = u
		}
		if idx, ok := idByURL[u]; ok {
			if strings.TrimSpace(sub.Name) != "" {
				out.Subscriptions[idx].Name = strings.TrimSpace(sub.Name)
			}
			if strings.TrimSpace(sub.UserAgent) != "" {
				out.Subscriptions[idx].UserAgent = strings.TrimSpace(sub.UserAgent)
			}
			continue
		}
		sub.URL = u
		idByURL[u] = len(out.Subscriptions)
		out.Subscriptions = append(out.Subscriptions, sub)
	}
	if incomingActiveURL != "" {
		if idx, ok := idByURL[incomingActiveURL]; ok {
			out.ActiveSubID = out.Subscriptions[idx].ID
		}
	} else if out.ActiveSubID == "" && len(out.Subscriptions) > 0 {
		out.ActiveSubID = out.Subscriptions[0].ID
	}
	if strings.TrimSpace(incoming.ActiveDepotURL) != "" {
		out.ActiveDepotURL = strings.TrimSpace(incoming.ActiveDepotURL)
	}
	if strings.TrimSpace(incoming.ActiveSiteKey) != "" {
		out.ActiveSiteKey = strings.TrimSpace(incoming.ActiveSiteKey)
	}
	if strings.TrimSpace(incoming.ExternalPlayerID) != "" {
		out.ExternalPlayerID = strings.TrimSpace(incoming.ExternalPlayerID)
	}
	if ValidDanmakuSource(incoming.DanmakuSource) {
		out.DanmakuSource = incoming.DanmakuSource
	}
	if incoming.FilterAds != nil {
		v := *incoming.FilterAds
		out.FilterAds = &v
	}
	if incoming.DefaultExternalPlayer {
		out.DefaultExternalPlayer = true
	}
	libSeen := make(map[string]bool, len(out.Libraries))
	libKey := func(l RemoteLibrary) string {
		return string(l.Kind) + "\x00" + strings.TrimSpace(l.BaseURL) + "\x00" + strings.TrimSpace(l.RootPath)
	}
	for _, l := range out.Libraries {
		libSeen[libKey(l)] = true
	}
	for _, l := range incoming.Libraries {
		k := libKey(l)
		if strings.TrimSpace(l.BaseURL) == "" || libSeen[k] {
			continue
		}
		libSeen[k] = true
		out.Libraries = append(out.Libraries, l)
	}
	for k, rule := range incoming.SkipRules {
		if out.SkipRules == nil {
			out.SkipRules = map[string]SkipRule{}
		}
		if _, exists := out.SkipRules[k]; !exists {
			out.SkipRules[k] = rule
		}
	}
	for _, q := range incoming.SearchHistory {
		q = strings.TrimSpace(q)
		if q == "" || slices.ContainsFunc(out.SearchHistory, func(s string) bool { return strings.EqualFold(s, q) }) {
			continue
		}
		if len(out.SearchHistory) < 30 {
			out.SearchHistory = append(out.SearchHistory, q)
		}
	}
	return out
}
