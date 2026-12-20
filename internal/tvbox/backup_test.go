package tvbox

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBackupStateKeepsLibraryCredentialsLocal(t *testing.T) {
	lib := RemoteLibrary{ID: "drive", Kind: "openlist", BaseURL: "https://drive.example",
		Username: "private-user", Password: "private-password", Token: "private-token", RootPath: "/movies"}
	local := State{
		Libraries: []RemoteLibrary{lib, {BaseURL: "https://private-user@host.example"}},
		Subscriptions: []Subscription{{ID: "secret", URL: "https://example.org/feed?ToKeN=private-token"},
			{ID: "public", URL: "https://example.org/feed?lang=zh"}},
		ActiveSubID: "secret", ActiveDepotURL: "https://example.org/?key=private-key",
		DanmakuSource: "https://example.org/?signature=private-signature",
	}
	b, err := BackupState(local)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "private-") || local.Libraries[0] != lib || local.Subscriptions[0].ID != "secret" {
		t.Fatal("backup leaked credentials or changed the live store")
	}
	var cloud State
	if err := json.Unmarshal(b, &cloud); err != nil {
		t.Fatal(err)
	}
	if len(cloud.Libraries) != 1 || cloud.Libraries[0].BaseURL != lib.BaseURL || cloud.Libraries[0].RootPath != lib.RootPath ||
		len(cloud.Subscriptions) != 1 || cloud.Subscriptions[0].ID != "public" || cloud.ActiveSubID != "" {
		t.Fatalf("unexpected public metadata: %+v", cloud)
	}
	if got := MergeBackup(local, cloud); got.Libraries[0] != lib {
		t.Fatal("restoring a sanitized backup overwrote local credentials")
	}
}
