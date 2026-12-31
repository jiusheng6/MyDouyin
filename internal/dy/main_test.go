package dy

import (
	"os"
	"testing"
)

// TestMain points the config directory at a temporary one: a client without
// one of its own reads the developer's own Douyin login (#1743).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "dy-test-")
	if err != nil {
		panic(err)
	}
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "APPDATA"} {
		os.Setenv(k, dir)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
