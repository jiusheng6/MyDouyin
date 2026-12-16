//go:build !windows

package aisub

import "errors"

func launchSubtitleJob(string, []string, []string) (whisperProcess, error) {
	return nil, errors.New("本地字幕模型暂仅支持 Windows x64")
}
