package plugin

import (
	"testing"
)

func TestXHSCmpUpstream(t *testing.T) {
	inst := openXHSInstance(t)
	raw, err := callXHSHook(t, inst, "cmpUpstream")
	if err != nil {
		t.Fatalf("cmpUpstream: %v", err)
	}
	t.Logf("cmp=%s", raw)
}
