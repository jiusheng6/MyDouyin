// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package weread

import (
	"fmt"
	"crypto/rand"
	"encoding/binary"
	"strconv"
	"time"
)

// bkdrHashLong reimplements Devices.BKDRHashLong (Java long arithmetic, base 131).
func bkdrHashLong(s string) int64 {
	var h int64
	for i := 0; i < len(s); i++ {
		h = h*131 + int64(s[i])
	}
	if h < 0 {
		h = -h // Math.abs
	}
	return h
}

func fixLen(v int64, n int) string {
	s := strconv.FormatInt(v, 10)
	for len(s) < n {
		s = "0" + s
	}
	if len(s) > n {
		s = s[:n]
	}
	return s
}

// DeviceProfile holds the Android build fields folded into generateDeviceIdV3.
type DeviceProfile struct {
	Board     string // Build.BOARD
	CPUAbi    string // e.g. arm64-v8a
	Device    string // Build.DEVICE
	ID        string // Build.ID (e.g. TQ3A.230901.001)
	UserAgent string // Dalvik user agent
	FakeIMEI  string // ANDROID_ID / serial fallback
	TotalMem  int64
	SDSize    int64
}

// DefaultDeviceProfile fabricates a Pixel 6 fingerprint.
func DefaultDeviceProfile() DeviceProfile {
	return DeviceProfile{
		Board:     "oriole",
		CPUAbi:    "arm64-v8a",
		Device:    "oriole",
		ID:        "TQ3A.230901.001",
		UserAgent: "Dalvik/2.1.0 (Linux; U; Android 13; Pixel 6 Build/TQ3A.230901.001)",
		FakeIMEI:  randHex(16),
		TotalMem:  8 << 30,
		SDSize:    128 << 30,
	}
}

// DeviceID renders generateDeviceIdV3: "35" + 2-digit BKDR%100 fields
// (DEVICE, BOARD, CPU_ABI, ID) + 10-digit UA hash + 18-digit diffStr hash.
func (p DeviceProfile) DeviceID() string {
	diff := p.FakeIMEI + "\t" + strconv.FormatInt(p.TotalMem, 10) + "\t" + strconv.FormatInt(p.SDSize, 10)
	return "35" +
		fixLen(bkdrHashLong(p.Device)%100, 2) +
		fixLen(bkdrHashLong(p.Board)%100, 2) +
		fixLen(bkdrHashLong(p.CPUAbi)%100, 2) +
		fixLen(bkdrHashLong(p.ID)%100, 2) +
		fixLen(bkdrHashLong(p.UserAgent), 10) +
		fixLen(bkdrHashLong(diff), 18)
}

// InstallID renders generateInstallId: "31" + 7 single digits (field
// length%10) + 8-digit ms%1e8 + 19-digit random.
func (p DeviceProfile) InstallID() string {
	// field order: DEVICE, BOARD, CPU_ABI, DISPLAY, HOST, TAGS, ID — use known
	// lengths for Pixel 6 strings.
	lengths := []int{
		len(p.Device), len(p.Board), len(p.CPUAbi),
		len("TQ3A.230901.001.C1"), // DISPLAY approximation
		len("abfarm-02047"),     // HOST approximation
		len("release-keys"),     // TAGS
		len(p.ID),
	}
	s := "31"
	for _, l := range lengths {
		s += strconv.Itoa(l % 10)
	}
	s += fmt.Sprintf("%08d", time.Now().UnixMilli()%100000000)
	// 19 random digits, first nonzero.
	s += strconv.Itoa(int(randInt63()%9) + 1)
	for range 18 {
		s += strconv.Itoa(int(randInt63() % 10))
	}
	return s
}

func randHex(n int) string {
	b := make([]byte, n/2)
	_, _ = rand.Read(b)
	const hexd = "0123456789abcdef"
	out := make([]byte, n)
	for i, v := range b {
		out[2*i] = hexd[v>>4]
		out[2*i+1] = hexd[v&0xf]
	}
	return string(out)
}

func randInt63() int64 {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return int64(binary.BigEndian.Uint64(b[:]) >> 1)
}

// secureRandInt mimics SecureRandom.nextInt(max).
func secureRandInt(max int) int {
	return int(randInt63() % int64(max))
}
