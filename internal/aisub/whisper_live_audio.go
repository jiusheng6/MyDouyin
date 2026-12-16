package aisub

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"douyin/internal/media"
)

// Prefer the player's own decoder. A local file unsupported by Windows
// (notably Ogg/Opus) can still be decoded with Whisper Live's PyAV.
func wrapWhisperLiveAudio(audio subtitleAudio, cfg Config, src StreamSource) subtitleAudio {
	native, ok := audio.(*media.SubtitleAudio)
	if !ok || !LocalSupported() || !cfg.UsesWhisperLive() || src.Live || len(src.DecryptKey) != 0 || !filepath.IsAbs(cfg.WhisperLiveDir) {
		return audio
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &whisperLiveAudio{
		native: native, ctx: ctx, cancel: cancel,
		python: filepath.Join(cfg.WhisperLiveDir, ".venv", "Scripts", "python.exe"),
	}
}

type whisperLiveAudio struct {
	native               *media.SubtitleAudio
	ctx                  context.Context
	cancel               context.CancelFunc
	python, path, format string
}

func (a *whisperLiveAudio) Close() {
	a.cancel()
	a.native.Close()
}

// Only accept absolute disk paths, never device names, UNC shares, alternate
// streams or playlists. Pin the demuxer so renamed files cannot pick a URL reader.
func whisperLiveDemuxer(path string) string {
	if !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 || len(path) < 4 || !filepath.IsLocal(path[3:]) {
		return ""
	}
	if name, _, _ := strings.Cut(filepath.Base(path), "."); name != "" && !filepath.IsLocal(name) {
		return ""
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".ogg", ".oga", ".opus":
		return "ogg"
	case ".webm", ".mkv", ".mka":
		return "matroska"
	case ".mov", ".m4a", ".mp4":
		return "mov"
	case ".wav", ".mp3", ".flac", ".aac":
		return ext[1:]
	}
	return ""
}

func (a *whisperLiveAudio) Read(ctx context.Context, at, length time.Duration) (media.SubtitlePCM, error) {
	if err := ctx.Err(); err != nil {
		return media.SubtitlePCM{}, err
	}
	if err := a.ctx.Err(); err != nil {
		return media.SubtitlePCM{}, err
	}
	if a.path == "" {
		chunk, err := a.native.Read(ctx, at, length)
		path := a.native.LocalFileForCodecError(err)
		format := whisperLiveDemuxer(path)
		if format == "" || !whisperLiveLocalDrive(filepath.FromSlash(path[:3])) {
			return chunk, err
		}
		a.path, a.format = path, format
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	stop := context.AfterFunc(a.ctx, cancel)
	defer stop()
	return a.decode(ctx, at, length)
}

var errWhisperLiveAudio = errors.New("Whisper Live 无法解码本地音轨，请检查文件和 PyAV 组件")

func (a *whisperLiveAudio) decode(ctx context.Context, at, length time.Duration) (media.SubtitlePCM, error) {
	var chunk media.SubtitlePCM
	if err := ctx.Err(); err != nil {
		return chunk, err
	}
	count := int(min(length, 30*time.Second) / pcmFrame)
	if at < 0 || count <= 0 {
		return chunk, io.EOF
	}
	// Inherit a seekable file descriptor, never interpolate or pass a media path to Python.
	file, err := os.OpenInRoot(a.path[:3], a.path[3:])
	if err != nil {
		return chunk, errWhisperLiveAudio
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return chunk, errWhisperLiveAudio
	}
	cmd := exec.CommandContext(ctx, a.python, "-I", "-B", "-c", whisperLiveDecodeScript, a.format,
		strconv.FormatInt(int64(at/pcmFrame), 10), strconv.Itoa(count))
	hideLocalCommand(cmd)
	cmd.Dir = filepath.Dir(a.python)
	cmd.WaitDelay = time.Second
	raw := make(whisperLivePCM, 0, 2*count)
	cmd.Stdin, cmd.Stdout = file, &raw
	err = cmd.Run()
	if ctx.Err() != nil {
		return chunk, ctx.Err()
	}
	if err != nil || len(raw)%2 != 0 {
		return chunk, errWhisperLiveAudio
	}
	chunk.Start, chunk.End = at, at+time.Duration(len(raw)/2)*pcmFrame
	chunk.Samples = make([]int16, len(raw)/2)
	for i := range chunk.Samples {
		chunk.Samples[i] = int16(binary.LittleEndian.Uint16(raw[2*i:]))
	}
	if len(chunk.Samples) < count {
		return chunk, io.EOF
	}
	return chunk, nil
}

type whisperLivePCM []byte

func (b *whisperLivePCM) Write(p []byte) (int, error) {
	if len(p) > cap(*b)-len(*b) {
		return 0, io.ErrShortWrite
	}
	*b = append(*b, p...)
	return len(p), nil
}

// Seek with preroll. Place the resampled frames on their original timeline
// to trim preroll, preserve discontinuities and return a short final chunk.
const whisperLiveDecodeScript = `
import sys, av, faulthandler
# Bound a Windows venv child even if its launcher exits before the decoder.
faulthandler.dump_traceback_later(15, exit=True)
fmt, at, size = sys.argv[1:]
at, size = int(at), int(size)
rate = 16000
pcm = bytearray()
with av.open(sys.stdin.buffer, format=fmt, options={"protocol_whitelist": "pipe", "max_streams": "32"}) as src:
    base = src.start_time or 0
    start = max(0, at - rate)
    if start:
        src.seek(base + start * av.time_base // rate)
    mixer = av.AudioResampler(format="s16", layout="mono", rate=rate)
    def emit(frame):
        global start
        if frame.pts is not None:
            start = round((float(frame.pts * frame.time_base) - base / av.time_base) * rate)
        offset = start - at - len(pcm) // 2
        if offset > 0:
            pcm.extend(bytes(min(offset * 2, size * 2 - len(pcm))))
        skip = max(0, -offset)
        if skip < frame.samples:
            count = min(frame.samples - skip, size - len(pcm) // 2)
            pcm.extend(memoryview(frame.planes[0])[skip * 2:(skip + count) * 2])
        start += frame.samples
    for frame in src.decode(audio=0):
        for out in mixer.resample(frame):
            emit(out)
        if len(pcm) == 2 * size:
            break
    else:
        for out in mixer.resample(None):
            emit(out)
sys.stdout.buffer.write(pcm)
`
