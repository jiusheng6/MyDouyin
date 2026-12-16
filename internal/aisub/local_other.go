//go:build !windows

package aisub

import (
	"errors"
	"os/exec"
)

func hideLocalCommand(*exec.Cmd) {}

func whisperLiveLocalDrive(string) bool { return false }

func launchWhisperLive(string, whisperService) (whisperProcess, error) {
	return nil, errors.New("本地字幕模型暂仅支持 Windows x64")
}
