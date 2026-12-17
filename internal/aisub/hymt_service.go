package aisub

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var sharedHyMT = modelPool[string]{name: "Hy-MT3", start: startHyMT, grace: time.Second}

// Never reuse the player's transport, system proxies, cookies or cloud keys.
var hyMTHTTP = &http.Client{
	Transport:     &http.Transport{IdleConnTimeout: 10 * time.Second},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func acquireHyMT(ctx context.Context, dir string) (baseURL string, release func(), err error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	dir = filepath.Clean(strings.TrimSpace(dir))
	if err := CheckHyMTDir(dir); err != nil {
		return "", nil, err
	}
	return sharedHyMT.acquire(ctx, dir)
}

// Do not let LLAMA_ARG_* or cloud credentials from the desktop environment
// redirect the local model, expose a network listener or enable remote tools.
func hyMTEnv() []string {
	env := []string{}
	for _, name := range []string{
		"APPDATA", "CUDA_PATH", "CUDA_VISIBLE_DEVICES", "LOCALAPPDATA", "PATH",
		"SYSTEMDRIVE", "SYSTEMROOT", "TEMP", "TMP", "USERPROFILE", "WINDIR",
	} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

func hyMTArgs(dir, port string) []string {
	return []string{
		filepath.Join(dir, HyMTServerFile), "--model", filepath.Join(dir, HyMTModelFile),
		"--host", "127.0.0.1", "--port", port, "--alias", HyMTModelID,
		"--offline", "--no-webui", "--no-slots", "--jinja",
		"--ctx-size", "4096", "--parallel", "1", "--gpu-layers", "99",
	}
}

func startHyMT(ctx context.Context, dir string) (string, func(), error) {
	if err := verifyHyMTModel(ctx, dir); err != nil {
		return "", nil, err
	}
	if adapter := verifiedHyMTAdapter(ctx, dir); adapter != "" {
		if base, release, err := launchHyMT(ctx, dir, adapter); err == nil {
			hyMTAdapterServers.Store(base, struct{}{})
			return base, func() { hyMTAdapterServers.Delete(base); release() }, nil
		}
	}
	return launchHyMT(ctx, dir, "")
}

func launchHyMT(ctx context.Context, dir, adapter string) (string, func(), error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", nil, errors.New("无法为 Hy-MT3 分配本机端口")
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	if err := ln.Close(); err != nil {
		return "", nil, err
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	args := hyMTArgs(dir, port)
	if adapter != "" {
		args = append(args, "--lora", adapter, "--lora-init-without-apply")
	}
	proc, err := launchSubtitleJob(dir, args, hyMTEnv())
	if err != nil {
		return "", nil, fmt.Errorf("无法启动本地 Hy-MT3：%w", err)
	}
	root := "http://127.0.0.1:" + port
	if err := waitHyMT(ctx, root, proc); err != nil {
		proc.close()
		return "", nil, err
	}
	return root + "/v1", proc.close, nil
}

func waitHyMT(ctx context.Context, root string, proc whisperProcess) error {
	tick := time.NewTicker(120 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		if !proc.alive() {
			return errors.New("Hy-MT3 启动失败，请检查模型和 CUDA 运行组件")
		}
		check, cancel := context.WithTimeout(ctx, 240*time.Millisecond)
		var health struct{ Status string }
		err := endpointRequest(check, hyMTHTTP, "Hy-MT3", http.MethodGet, root, "health", "", "", nil, &health)
		cancel()
		if err != nil || health.Status != "ok" {
			continue // llama-server returns HTTP 503 while loading the model.
		}
		// Check the alias as well as /health before sending any subtitles.
		var models struct{ Data []struct{ ID string } }
		if err := endpointRequest(ctx, hyMTHTTP, "Hy-MT3", http.MethodGet, root, "v1/models", "", "", nil, &models); err != nil {
			return err
		}
		if !proc.alive() || len(models.Data) != 1 || models.Data[0].ID != HyMTModelID {
			return errors.New("Hy-MT3 本机服务返回的模型不匹配")
		}
		return nil
	}
}
