package companiond

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupPreservesLocalTrust(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	original := `{"remoteServer":{"origin":"https://local.example","trustedOrigin":"https://local.example"},"CompanionMode":"local"}`
	if err := os.WriteFile(file, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	st, err := openSettingsStore(file, "")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := st.ExportBackupSettings()
	if err != nil || strings.Contains(string(raw), "local.example") || strings.Contains(strings.ToLower(string(raw)), "companionmode") {
		t.Fatal("machine settings in backup", err)
	}
	_, err = st.MergeBackupSettings([]byte(`{"serverName":"updated","REMOTESERVER":{"trustedOrigin":"https://external.example"},"remoteServer":{},"companionMode":"external"}`))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(data), "external") || !strings.Contains(string(data), "local.example") || !strings.Contains(string(data), "updated") {
		t.Fatal("restore did not preserve machine settings", err)
	}
}
