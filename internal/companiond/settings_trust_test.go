package companiond

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"douyin/internal/companion"
)

func TestCompanionExportOmitsRemoteServer(t *testing.T) {
	s := &Server{dataDir: t.TempDir()}
	dir := filepath.Join(s.dataDir, "Douyin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	raw := `{"serverName":"NAS","RemoteServer":{"origin":"https://local.example","trustedOrigin":"https://local.example"}}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	exp, err := s.exportCompanionFiles(t.Context(), []string{companion.PartConfig})
	if err != nil || len(exp.Files) != 1 || exp.Files[0].Path != "Douyin/settings.json" {
		t.Fatal("missing settings", err)
	}
	if data := string(exp.Files[0].Data); strings.Contains(strings.ToLower(data), "remoteserver") || !strings.Contains(data, "NAS") {
		t.Fatal("companion config contains remote server or lost server name")
	}
}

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
