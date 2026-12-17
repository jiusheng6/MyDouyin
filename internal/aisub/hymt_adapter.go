package aisub

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Installing the pair under these exact names in the trusted local runtime
// opts in. Merely training an adapter or placing it in a subdirectory does not.
const hyMTKoreanAdapter = "ko-live"

var hyMTAdapterServers sync.Map // loopback base URL -> struct{}, lifetime of the process

func verifiedHyMTAdapter(ctx context.Context, dir string) string {
	name := filepath.Join(dir, hyMTKoreanAdapter)
	if strings.Contains(name, ",") {
		return ""
	} // llama-server interprets commas as more files
	meta, path := name+".json", name+".gguf"
	regular := func(name string, maxSize int64) int64 {
		st, err := os.Lstat(name)
		if err != nil || !st.Mode().IsRegular() || st.Size() > maxSize {
			return 0
		}
		return st.Size()
	}
	if regular(meta, 1<<20) == 0 {
		return ""
	}
	var info struct {
		Model   string `json:"model_sha256"`
		Adapter string `json:"adapter_sha256"`
		Bytes   int64  `json:"adapter_bytes"`
	}
	raw, err := os.ReadFile(meta)
	if err != nil || json.Unmarshal(raw, &info) != nil || info.Model != HyMTModel().digest ||
		info.Bytes < 4 || regular(path, 256<<20) != info.Bytes {
		return ""
	}
	digest, err := fileDigest(ctx, path)
	if err != nil || fmt.Sprintf("%x", digest) != info.Adapter {
		return ""
	}
	return path
}

// Use explicit scales even for non-Korean requests: llama-server may expose
// a default scale of one after loading a disabled adapter.
func setHyMTAdapter(body map[string]any, baseURL string, contextual bool, language string, temperature float64) {
	if _, ok := hyMTAdapterServers.Load(baseURL); !ok {
		return
	}
	scale := 0
	if contextual && language == "简体中文" && temperature == 0 {
		scale = 1
	}
	body["lora"] = []map[string]int{{"id": 0, "scale": scale}}
}
