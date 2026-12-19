package live

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestDeleteBuiltInGroupsPreservesSubscriptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "follows.json")
	st, err := NewFollowStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ch, _, err := st.Add(Channel{Platform: PlatformHuya, RoomID: "660000", Name: "赛事", Group: "LOL",
		Pinned: true, GroupLocked: true, RemarkLocked: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteGroup(" LOL "); err != nil {
		t.Fatal(err)
	}
	ch.Group = "综合"
	if got := st.List(); !slices.Equal(got, []Channel{ch}) || slices.Contains(st.Groups(), "LOL") {
		t.Fatalf("after removal: %+v groups=%v", got, st.Groups())
	}
	for _, name := range DefaultGroups { // 全部 and an already deleted group are safe no-ops.
		if err := st.DeleteGroup(name); err != nil {
			t.Fatal(err)
		}
	}
	if got := FallbackGroup(st.Groups()); got != "" {
		t.Fatalf("fallback without groups = %q", got)
	}
	added, created, err := st.Add(Channel{Platform: PlatformDouyu, RoomID: "728", Group: "娱乐"})
	if err != nil || !created || added.Group != "" {
		t.Fatalf("stale selection: %+v, %v, %v", added, created, err)
	}
	imported, err := st.ImportBackup([]byte(`{"customGroups":["王者"],"channels":[{"platform":"douyin","roomId":"889900","group":"王者"}]}`))
	if err != nil || imported.Added != 1 || imported.ToAdd[0].Group != "" {
		t.Fatalf("legacy import: %+v err=%v", imported, err)
	}
	st, err = NewFollowStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ch.Group = ""
	if got := st.List(); !slices.Equal(got, []Channel{ch, added, imported.ToAdd[0]}) || !slices.Equal(st.Groups(), []string{"全部"}) {
		t.Fatalf("after restart: %+v groups=%v", got, st.Groups())
	}
	for _, name := range []string{"王者", " LOL ", "LOL"} {
		if err := st.AddGroup(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Load(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.Groups(), []string{"全部", "LOL", "王者"}) || len(st.CustomGroups()) > 0 {
		t.Fatalf("re-add must restore original order and no duplicates: %v, custom=%v", st.Groups(), st.CustomGroups())
	}
}

func TestRestoreCatchAllGroupMatchesReload(t *testing.T) {
	for _, method := range []string{"add", "rename"} {
		t.Run(method, func(t *testing.T) {
			st, err := NewFollowStore(filepath.Join(t.TempDir(), "follows.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := st.DeleteGroup("综合"); err != nil {
				t.Fatal(err)
			}
			for _, ch := range []Channel{
				{Platform: PlatformHuya, RoomID: "101", GroupLocked: true},
				{Platform: PlatformDouyu, RoomID: "102", Group: "户外"},
				{Platform: PlatformBili, RoomID: "103", Group: "LOL"},
			} {
				if _, _, err := st.Add(ch); err != nil {
					t.Fatal(err)
				}
			}
			want := st.List()
			want[0].Group = "综合"
			if method == "rename" {
				want[1].Group = "综合"
				err = st.RenameGroup("户外", "综合")
			} else {
				err = st.AddGroup("综合")
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := st.List(); !slices.Equal(got, want) {
				t.Fatalf("immediate = %+v, want %+v", got, want)
			}
			if err := st.Load(); err != nil {
				t.Fatal(err)
			}
			if got := st.List(); !slices.Equal(got, want) {
				t.Fatalf("reloaded = %+v, want %+v", got, want)
			}
		})
	}
}

func TestRenameFollowGroupsAndRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "follows.json")
	st, err := NewFollowStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ch, _, err := st.Add(Channel{Platform: PlatformBili, RoomID: "6", Group: "户外"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RenameGroup("户外", "王者"); err != ErrGroupExists {
		t.Fatalf("rename to existing group: %v", err)
	}
	// Force a write error without relying on filesystem permission semantics.
	if err := os.Mkdir(path+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{st.RenameGroup("户外", "旅行"), st.DeleteGroup("户外"), st.AddGroup("旅行")} {
		if err == nil || !slices.Equal(st.Groups(), DefaultGroups) || !slices.Equal(st.List(), []Channel{ch}) {
			t.Fatalf("failed edit changed state: %v groups=%v channels=%+v", err, st.Groups(), st.List())
		}
	}
	if err := os.Remove(path + ".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := st.RenameGroup("户外", "旅行"); err != nil {
		t.Fatal(err)
	}
	if err := st.Load(); err != nil {
		t.Fatal(err)
	}
	got, ok, err := st.Update(ch.ID, func(c *Channel) { c.Group = "户外" }) // late status result
	if err != nil || !ok || got.Group != "旅行" || !slices.Equal(st.CustomGroups(), []string{"旅行"}) || slices.Contains(st.Groups(), "户外") {
		t.Fatalf("renamed: %+v, err=%v groups=%v", got, err, st.Groups())
	}
	if err := st.RenameGroup("旅行", "户外"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.Groups(), DefaultGroups) || !slices.Equal(st.List(), []Channel{ch}) {
		t.Fatalf("rename back: groups=%v channels=%+v", st.Groups(), st.List())
	}
}

func TestMatchGroupTiersAndSynonyms(t *testing.T) {
	groups := append([]string(nil), DefaultGroups...)
	groups = append(groups, "CS2", "瓦", "二次元")

	cases := []struct {
		name     string
		category string
		title    string
		anchor   string
		want     string
	}{
		{
			name:     "tier 1 exact category match",
			category: "cs2",
			title:    "随便播播",
			want:     "CS2",
		},
		{
			name:     "tier 2 synonym lol via tft category",
			category: "云顶之弈",
			title:    "冲千分",
			want:     "LOL",
		},
		{
			name:     "tier 2 synonym honor of kings",
			category: "王者荣耀",
			title:    "巅峰赛2400",
			want:     "王者",
		},
		{
			name:     "tier 2 single-rune custom group via synonym only",
			category: "无畏契约",
			title:    "VCT观赛",
			want:     "瓦",
		},
		{
			name:     "single-rune group does not false-match unrelated food title",
			category: "未知分类",
			title:    "今日喝瓦罐汤",
			want:     "",
		},
		{
			name:     "category precision beats noisy title keywords",
			category: "户外",
			title:    "今天不打王者荣耀去钓鱼",
			want:     "户外",
		},
		{
			name:     "vtuber synonym matches 二次元",
			category: "",
			title:    "【鸣潮】新版本抽卡 VUP",
			want:     "二次元",
		},
		{
			name:     "no match returns empty string",
			category: "编程开发",
			title:    "写Go编译器",
			want:     "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := MatchGroup(tc.category, tc.title, tc.anchor, groups)
			if got != tc.want {
				t.Fatalf("MatchGroup(%q, %q, %q) = %q, want %q", tc.category, tc.title, tc.anchor, got, tc.want)
			}
		})
	}
}

func TestMergeImportedDedupAndUniqueIDs(t *testing.T) {
	existing := []Channel{
		{
			ID:       "ch-1",
			Platform: PlatformHuya,
			RoomID:   "DANK1NG",
			Name:     "DANK1NG",
			Group:    "CS2",
			URL:      "https://www.huya.com/dank1ng",
		},
		{
			ID:       "web-1",
			Platform: PlatformWeb,
			RoomID:   "bilibili.com/video/BV1xx",
			Name:     "B站视频",
			Group:    "综合",
			URL:      "https://www.bilibili.com/video/BV1xx/",
		},
	}

	imported := []Channel{
		{
			ID:       "dup-huya",
			Platform: PlatformHuya,
			RoomID:   "dank1ng",
			Name:     "Duplicate",
			URL:      "https://www.huya.com/dank1ng",
		},
		{
			ID:       "dup-web",
			Platform: PlatformWeb,
			RoomID:   "www.bilibili.com",
			Name:     "Dup Web",
			URL:      "HTTPS://WWW.BILIBILI.COM:443/video/BV1xx",
		},
		{
			ID:       "ch-1",
			Platform: PlatformDouyu,
			RoomID:   "288016",
			Name:     "LPL",
			Group:    "LOL",
			URL:      "https://www.douyu.com/288016",
		},
		{
			ID:       "ch-99",
			Platform: PlatformDouyu,
			RoomID:   "288016",
			Name:     "LPL dup",
			URL:      "https://www.douyu.com/288016",
		},
	}

	res := MergeImported(existing, imported, 1700000000000)
	if res.Added != 1 || res.Skipped != 3 || len(res.ToAdd) != 1 {
		t.Fatalf("unexpected MergeResult: %+v", res)
	}
	if res.ToAdd[0].ID == "ch-1" || res.ToAdd[0].ID != "douyu-288016-1700000000000" {
		t.Fatalf("expected collision-free ID, got %q", res.ToAdd[0].ID)
	}
}

func TestFollowStoreAtomicPersistenceAndBackupCompatibility(t *testing.T) {
	dir := t.TempDir()
	storePath := filepath.Join(dir, "live-follows.json")

	st, err := NewFollowStore(storePath)
	if err != nil {
		t.Fatalf("NewFollowStore: %v", err)
	}

	if !reflect.DeepEqual(DefaultGroups, []string{"全部", "LOL", "王者", "户外", "娱乐", "综合"}) {
		t.Fatalf("unexpected DefaultGroups: %v", DefaultGroups)
	}

	added, created, err := st.Add(Channel{
		Platform:     PlatformHuya,
		RoomID:       "660000",
		Name:         "虎牙LPL",
		Group:        "LOL",
		Pinned:       true,
		RemarkLocked: true,
	})
	if err != nil || !created {
		t.Fatalf("Add failed: created=%v err=%v", created, err)
	}
	if added.URL != "https://www.huya.com/660000" {
		t.Fatalf("URL = %q", added.URL)
	}

	if _, err := os.Stat(storePath + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("expected .tmp file to be renamed away, stat err=%v", err)
	}

	yourOwnArrayJSON := []byte(`[
		{
			"id": "sample-huya-lpl",
			"platform": "huya",
			"roomId": "660000",
			"name": "Duplicate Huya",
			"group": "LOL",
			"url": "https://www.huya.com/660000",
			"pinned": false,
			"createdAt": 1
		},
		{
			"id": "sample-bili-lpl",
			"platform": "bilibili",
			"roomId": "6",
			"name": "B站英雄联盟赛事",
			"group": "LOL",
			"url": "https://live.bilibili.com/6",
			"pinned": false,
			"groupLocked": true,
			"createdAt": 3
		}
	]`)
	res1, err := st.ImportBackup(yourOwnArrayJSON)
	if err != nil {
		t.Fatalf("ImportBackup array: %v", err)
	}
	if res1.Added != 1 || res1.Skipped != 1 {
		t.Fatalf("unexpected res1: %+v", res1)
	}

	myDouyinArrayJSON := []byte(`[
		{
			"platform": "douyin",
			"room_id": "889900",
			"name": "抖音主播",
			"group": "娱乐",
			"remark_locked": true,
			"created_at": 1700000100
		}
	]`)
	res2, err := st.ImportBackup(myDouyinArrayJSON)
	if err != nil {
		t.Fatalf("ImportBackup snake_case: %v", err)
	}
	if res2.Added != 1 || res2.Skipped != 0 {
		t.Fatalf("unexpected res2: %+v", res2)
	}

	if err := st.SetCustomGroups([]string{"CS2", "独立游戏"}); err != nil {
		t.Fatalf("SetCustomGroups: %v", err)
	}

	backupBytes, err := st.ExportBackup()
	if err != nil {
		t.Fatalf("ExportBackup: %v", err)
	}

	st2, err := NewFollowStore(filepath.Join(dir, "restored.json"))
	if err != nil {
		t.Fatalf("NewFollowStore 2: %v", err)
	}
	res3, err := st2.ImportBackup(backupBytes)
	if err != nil {
		t.Fatalf("ImportBackup exported: %v", err)
	}
	if res3.Added != 3 || res3.Skipped != 0 {
		t.Fatalf("unexpected res3: %+v", res3)
	}
	if !reflect.DeepEqual(st2.CustomGroups(), []string{"CS2", "独立游戏"}) {
		t.Fatalf("CustomGroups = %v", st2.CustomGroups())
	}

	reloaded, err := NewFollowStore(storePath)
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}
	list := reloaded.List()
	if len(list) != 3 {
		t.Fatalf("len(list) = %d, want 3", len(list))
	}
	if !list[0].Pinned || !list[0].RemarkLocked || !list[1].GroupLocked || list[2].URL != "https://live.douyin.com/889900" {
		t.Fatalf("reloaded channels lost metadata: %+v", list)
	}
}

func TestPandaLiveFollowBackup(t *testing.T) {
	st, err := NewFollowStore("")
	if err != nil {
		t.Fatal(err)
	}
	ch, added, err := st.Add(Channel{Platform: PlatformPandaLive, RoomID: "Panda_12"})
	if err != nil || !added || ch.URL != "https://www.pandalive.co.kr/play/Panda_12" {
		t.Fatalf("Add: %+v added=%v err=%v", ch, added, err)
	}
	if _, _, err := st.Add(Channel{Platform: PlatformPandaLive, RoomID: "../user", URL: ch.URL}); err == nil {
		t.Fatal("accepted invalid PandaLive room ID")
	}
	res, err := st.ImportBackup([]byte(`[
		{"platform":"pandalive","roomId":"Panda_12"},
		{"platform":"pandalive","roomId":"../user","url":"https://www.pandalive.co.kr/play/../user"},
		{"platform":"pandalive","room_id":"demo"}
	]`))
	if err != nil || res.Added != 1 || res.Skipped != 1 || res.ToAdd[0].URL != "https://www.pandalive.co.kr/play/demo" {
		t.Fatalf("ImportBackup: %+v err=%v", res, err)
	}
}

func TestYouTubeFollowRejectsBroadcastIDs(t *testing.T) {
	const video = "XyZ_12-aBcD"
	if SameRoomID(PlatformYouTube, video, "xyZ_12-aBcD") {
		t.Fatal("video IDs are case-sensitive")
	}
	st, err := NewFollowStore("")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.Add(Channel{Platform: PlatformYouTube, RoomID: video}); err == nil {
		t.Fatal("saved a broadcast as a channel")
	}
	ch, _, err := st.Add(Channel{Platform: PlatformYouTube, RoomID: "@channel"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.Update(ch.ID, func(c *Channel) { c.RoomID = video }); err == nil || st.List()[0].RoomID != ch.RoomID {
		t.Fatal("update replaced a channel with a broadcast")
	}
}

func TestYouTubeChannelIdentityAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "follows.json")
	st, err := NewFollowStore(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		platform    Platform
		id, variant string
		same        bool
	}{
		{PlatformYouTube, "UCabcdefghijklmnopqrstuv", "UCAbcdefghijklmnopqrstuv", false},
		{PlatformYouTube, "UC123456789012345678901a", "UC123456789012345678901A", false},
		{PlatformYouTube, "@MyChannel", "@mychannel", true},
	} {
		if SameRoomID(tc.platform, tc.id, tc.variant) != tc.same {
			t.Fatalf("unexpected room comparison for %s and %s", tc.id, tc.variant)
		}
		first, created, err := st.Add(Channel{Platform: tc.platform, RoomID: tc.id, URL: "https://www.youtube.com/watch?v=abcdefghijk", Pinned: true})
		if err != nil || !created || first.URL != CanonicalURL(tc.platform, tc.id) {
			t.Fatalf("Add(%q) = %+v, %v, %v", tc.id, first, created, err)
		}
		second, created, err := st.Add(Channel{Platform: tc.platform, RoomID: tc.variant})
		if err != nil || created == tc.same || (first.ID == second.ID) != tc.same {
			t.Fatalf("unexpected dedup for %q and %q: %+v, %v, %v", tc.id, tc.variant, second, created, err)
		}
	}
	reloaded, err := NewFollowStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.List(); len(got) != 5 || !reflect.DeepEqual(got, st.List()) {
		t.Fatalf("rooms changed after reload: %+v", got)
	}
	backup, err := st.ExportBackup()
	if err != nil {
		t.Fatal(err)
	}
	if res, err := reloaded.ImportBackup(backup); err != nil || res.Added != 0 || res.Skipped != 5 {
		t.Fatalf("duplicate import = %+v, %v", res, err)
	}
	res, err := reloaded.ImportBackup([]byte(`[
		{"platform":"youtube","room_id":"@OtherName"},
		{"platform":"youtube","roomId":"@othername"},
		{"platform":"youtube","roomId":"@mychannel"},
		{"platform":"youtube","roomId":"XyZ_12-aBcD"},
		{"platform":"youtube","roomId":"/shorts/123"}
	]`))
	if err != nil || res.Added != 1 || res.Skipped != 2 || res.ToAdd[0].RoomID != "@OtherName" || res.ToAdd[0].URL != "https://www.youtube.com/@OtherName/live" {
		t.Fatalf("unexpected imported rooms: %+v, %v", res, err)
	}
}
