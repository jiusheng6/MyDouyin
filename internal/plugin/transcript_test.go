package plugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestScriptTranscriptHook(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"id":"podcast-transcript","version":"0.1.0","name":"Podcast","entry":"plugin.ts","capabilities":["audio","transcript"]}`
	script := `
export async function transcript(episodeToken: string) {
	return {
		segments: [
			{ start_ms: 0, end_ms: 1250, text: "开场白" },
			{ start_ms: 1250, text: "正文第二段" }
		],
		vendor: "*文稿由小宇宙自动生成",
		tokenSeen: episodeToken
	};
}
`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.ts"), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	inst, err := LoadDir(dir, RuntimeConfig{Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	tr, ok := inst.(Transcriber)
	if !ok {
		t.Fatal("scriptInstance should implement Transcriber")
	}
	got, err := tr.Transcript(context.Background(), "ep:abc123")
	if err != nil {
		t.Fatal(err)
	}
	if got.VendorDeclaration != "*文稿由小宇宙自动生成" || len(got.Segments) != 2 {
		t.Fatalf("unexpected transcript: %+v", got)
	}
	if got.Segments[0].StartMs != 0 || got.Segments[0].EndMs != 1250 || got.Segments[1].Text != "正文第二段" {
		t.Fatalf("unexpected segments: %+v", got.Segments)
	}

	emptyDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(emptyDir, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(emptyDir, "plugin.ts"), []byte(`export async function detail() { return { card: { id: "x", title: "x" } }; }`), 0o600); err != nil {
		t.Fatal(err)
	}
	inst2, err := LoadDir(emptyDir, RuntimeConfig{Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	defer inst2.Close()
	if _, err := inst2.(Transcriber).Transcript(context.Background(), "ep:abc"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("missing transcript hook err = %v, want ErrUnsupported", err)
	}
}
