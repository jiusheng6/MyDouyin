package aisub

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	HyMTModelID    = "Hy-MT3-7B-Q8_0"
	HyMTModelFile  = HyMTModelID + ".gguf"
	HyMTServerFile = "llama-server.exe"
)

// Official tencent/Hy-MT3-7B-GGUF, revision 4447cb3fa166b0a9b7219fe942a7fa979ac46423.
func HyMTModel() LocalModel {
	return LocalModel{
		ID: HyMTModelID, Name: "Hy-MT3-7B Q8", Filename: HyMTModelFile,
		Size: 8725748608, digest: "f116ef733c802630375183ba5f6c8f92506f2d354ed708f5b2b9efb7cf621849",
	}
}

func (c Config) UsesHyMT() bool {
	return c.TranslateMode == TranslateLocal && c.TranslationModel == HyMTModelID
}

// Only probe file metadata when drawing settings or checking playback readiness.
// Executing code always requires a separate, locally selected service directory.
var hyMTProbe struct {
	sync.Mutex
	dir string
	at  time.Time
	err error
}

func (c Config) HyMTStatus() error {
	dir := strings.TrimSpace(c.HyMTDir)
	hyMTProbe.Lock()
	defer hyMTProbe.Unlock()
	if dir != hyMTProbe.dir || time.Since(hyMTProbe.at) >= 2*time.Second {
		hyMTProbe.dir, hyMTProbe.at = dir, time.Now()
		hyMTProbe.err = CheckHyMTDir(dir)
	}
	return hyMTProbe.err
}

func CheckHyMTDir(dir string) error {
	if !LocalSupported() {
		return errors.New("本地字幕模型暂仅支持 Windows x64")
	}
	if !filepath.IsAbs(dir) || len(filepath.VolumeName(dir)) != 2 || !whisperLiveLocalDrive(filepath.VolumeName(dir)+string(filepath.Separator)) {
		return errors.New("请选择本机可信的 Hy-MT3 服务目录")
	}
	info, err := os.Stat(filepath.Join(dir, HyMTServerFile))
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("Hy-MT3 服务目录中未找到 llama-server.exe")
	}
	m := HyMTModel()
	m.downloadDir = dir
	if m.existingPath() == "" {
		return errors.New("未找到完整的 Hy-MT3-7B-Q8_0.gguf 模型")
	}
	return nil
}

func verifyHyMTModel(ctx context.Context, dir string) error {
	m := HyMTModel()
	m.downloadDir = dir
	if m.verifiedPath(ctx) == "" {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("Hy-MT3 模型校验失败，请使用腾讯官方 Q8_0 文件")
	}
	return nil
}
