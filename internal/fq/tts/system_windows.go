// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package tts

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SystemProvider synthesizes speech offline with SAPI 5, called through COM
// in this process. It starts no program and writes no file: antivirus takes a
// hidden PowerShell reading a script from its command line for malware, and
// kills or hangs it (#1729).
type SystemProvider struct{}

// NewSystemProvider returns the Windows offline system TTS provider.
func NewSystemProvider() *SystemProvider {
	return &SystemProvider{}
}

func (p *SystemProvider) ID() string { return ProviderSystem }

// sapiTimeout bounds the synthesis of one paragraph, which takes a voice a
// second or so.
const sapiTimeout = time.Minute

// sapiTurn is held by the one synthesis running. Microsoft's Chinese voice
// crashes the process when two run at once, as the next paragraph's does
// beside this one's, or one after a cancel beside what it canceled.
var sapiTurn = make(chan struct{}, 1)

func (p *SystemProvider) ListVoices(ctx context.Context) ([]Voice, error) {
	voices, err := detached(ctx, func() (voices []Voice, err error) {
		err = withCOM(func() error {
			tokens, all, err := sapiVoices()
			releaseCOM(tokens...)
			voices = distinctVoices(all)
			return err
		})
		return voices, err
	})
	if err != nil {
		return nil, fmt.Errorf("tts: list Windows voices: %w", err)
	}
	return voices, nil
}

func (p *SystemProvider) Synthesize(ctx context.Context, text string, voice string) (AudioClip, error) {
	norm := NormalizeText(text)
	if norm == "" {
		return AudioClip{}, ErrEmptyText
	}
	words, err := syscall.UTF16PtrFromString(norm)
	if err != nil {
		return AudioClip{}, fmt.Errorf("tts: text for Windows speech: %w", err)
	}
	limited, cancel := context.WithTimeout(ctx, sapiTimeout)
	defer cancel()
	pcm, err := detached(limited, func() (pcm []byte, err error) {
		select {
		case sapiTurn <- struct{}{}:
			defer func() { <-sapiTurn }()
		case <-limited.Done():
			return nil, limited.Err()
		}
		err = withCOM(func() error {
			pcm, err = sapiSpeak(limited, words, strings.TrimSpace(voice))
			return err
		})
		return pcm, err
	})
	switch {
	case ctx.Err() != nil:
		return AudioClip{}, ctx.Err()
	case errors.Is(err, context.DeadlineExceeded):
		return AudioClip{}, fmt.Errorf("tts: Windows speech did not finish in %v", sapiTimeout)
	case err != nil:
		return AudioClip{}, err
	}
	// No sound is what an English voice makes of Chinese: the clip ends at
	// once, and the next paragraph plays.
	return AudioClip{Data: wavFile(pcm, sapiHz), Format: FormatWAV}, nil
}

var (
	modOle32    = windows.NewLazySystemDLL("ole32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procCreateStreamOnHGlobal = modOle32.NewProc("CreateStreamOnHGlobal")
	procCoCreateInstance      = modOle32.NewProc("CoCreateInstance")
	procLCIDToLocaleName      = modKernel32.NewProc("LCIDToLocaleName")

	clsidSpVoice               = windows.GUID{Data1: 0x96749377, Data2: 0x3391, Data3: 0x11d2, Data4: [8]byte{0x9e, 0xe3, 0x00, 0xc0, 0x4f, 0x79, 0x73, 0x96}}
	iidISpVoice                = windows.GUID{Data1: 0x6c44df74, Data2: 0x72b9, Data3: 0x4992, Data4: [8]byte{0xa1, 0xec, 0xef, 0x99, 0x6e, 0x04, 0x22, 0xd4}}
	clsidSpStream              = windows.GUID{Data1: 0x715d9c59, Data2: 0x4442, Data3: 0x11d2, Data4: [8]byte{0x96, 0x05, 0x00, 0xc0, 0x4f, 0x8e, 0xe6, 0x28}}
	iidISpStream               = windows.GUID{Data1: 0x12e3cca9, Data2: 0x7518, Data3: 0x44c5, Data4: [8]byte{0xa5, 0xe7, 0xba, 0x5a, 0x79, 0xcb, 0x92, 0x9e}}
	clsidSpObjectTokenCategory = windows.GUID{Data1: 0xa910187f, Data2: 0x0c7a, Data3: 0x45ac, Data4: [8]byte{0x92, 0xcc, 0x59, 0xed, 0xaf, 0xb7, 0x7b, 0x53}}
	iidISpObjectTokenCategory  = windows.GUID{Data1: 0x2d3d3845, Data2: 0x39af, Data3: 0x4850, Data4: [8]byte{0xbb, 0xf9, 0x40, 0xb4, 0x97, 0x80, 0x01, 0x1d}}
	spdfidWaveFormatEx         = windows.GUID{Data1: 0xc31adbae, Data2: 0x527f, Data3: 0x4ff5, Data4: [8]byte{0xa2, 0x30, 0xf6, 0x2b, 0xb6, 0x1f, 0xf7, 0x0c}}
)

// Vtable slots of sapi53.h and objidl.h, each interface's after those it
// inherits.
const (
	vtRelease = 2
	// IStream
	vtStreamRead    = 3
	vtStreamSeek    = 5
	vtStreamSetSize = 6
	// ISpStream
	vtSetBaseStream = 15
	// ISpDataKey, which ISpObjectToken and ISpObjectTokenCategory begin with
	vtGetStringValue = 6
	vtOpenKey        = 9
	// ISpObjectTokenCategory
	vtCategorySetID = 15
	vtEnumTokens    = 18
	// IEnumSpObjectTokens
	vtNextToken = 3
	// ISpVoice
	vtSetOutput     = 13
	vtSetVoice      = 18
	vtSpeak         = 20
	vtGetStatus     = 22
	vtWaitUntilDone = 32
)

const (
	clsctxInprocServer = 1
	streamSeekSet      = 0
	streamSeekCur      = 1
	localeNameMax      = 85

	// sapiRoom is the memory a byte of text gets for its sound: a Chinese
	// character, three of them, lasts a third of a second, 15 KB.
	sapiRoom = 6 << 10

	spfAsync            = 0x01
	spfPurgeBeforeSpeak = 0x02
	spfIsNotXML         = 0x10

	// The desktop voices, those System.Speech lists.
	spcatVoices = `HKEY_LOCAL_MACHINE\SOFTWARE\Microsoft\Speech\Voices`
)

// waveFormatEx is WAVEFORMATEX, whose 18 bytes these fields begin with.
type waveFormatEx struct {
	tag, channels             uint16
	samplesPerSec             uint32
	avgBytesPerSec            uint32
	blockAlign, bitsPerSample uint16
	extra                     uint16
}

// spVoiceStatus is SPVOICESTATUS, of which only the last result is read.
type spVoiceStatus struct {
	currentStream, lastStreamQueued uint32
	lastResult                      int32
	_                               [10]uint32
}

func hresult(what string, hr uintptr) error {
	if int32(hr) >= 0 {
		return nil
	}
	return fmt.Errorf("tts: %s failed (%#x)", what, uint32(hr))
}

// comPtr reinterprets the address of memory owned by COM.
func comPtr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

//go:uintptrescapes
func comCall(obj uintptr, slot int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(comPtr(obj))
	fn := *(*uintptr)(unsafe.Add(comPtr(vtbl), uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func releaseCOM(objs ...uintptr) {
	for _, obj := range objs {
		if obj != 0 {
			comCall(obj, vtRelease)
		}
	}
}

// withCOM runs fn on a thread in COM.
func withCOM(fn func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
	switch err {
	case nil, syscall.Errno(windows.S_FALSE):
		defer windows.CoUninitialize()
	case syscall.Errno(windows.RPC_E_CHANGED_MODE): // in COM already, for another to leave
	default:
		return fmt.Errorf("tts: CoInitializeEx: %w", err)
	}
	return fn()
}

func createCOM(what string, clsid, iid *windows.GUID) (uintptr, error) {
	var obj uintptr
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(clsid)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&obj)))
	return obj, hresult(what, hr)
}

// sapiVoices are the tokens of the voices installed, for the caller to
// release, and what each is called, by index.
func sapiVoices() (tokens []uintptr, voices []Voice, err error) {
	category, err := createCOM("SpObjectTokenCategory", &clsidSpObjectTokenCategory, &iidISpObjectTokenCategory)
	if err != nil {
		return nil, nil, err
	}
	defer releaseCOM(category)
	id, err := syscall.UTF16PtrFromString(spcatVoices)
	if err != nil {
		return nil, nil, err
	}
	if err := hresult("voices category", comCall(category, vtCategorySetID, uintptr(unsafe.Pointer(id)), 0)); err != nil {
		return nil, nil, err
	}
	var enum uintptr
	if err := hresult("EnumTokens", comCall(category, vtEnumTokens, 0, 0, uintptr(unsafe.Pointer(&enum)))); err != nil {
		return nil, nil, err
	}
	defer releaseCOM(enum)
	for {
		var token uintptr
		if hr := comCall(enum, vtNextToken, 1, uintptr(unsafe.Pointer(&token)), 0); hr != 0 || token == 0 {
			return tokens, voices, hresult("voices", hr) // S_FALSE past the last one
		}
		tokens = append(tokens, token)
		voices = append(voices, tokenVoice(token))
	}
}

// tokenVoice is the voice of token, its ID the name System.Speech gave it,
// which the settings hold; one that says no name has no ID.
func tokenVoice(token uintptr) Voice {
	sub, _ := syscall.UTF16PtrFromString("Attributes")
	var attrs uintptr
	if hr := comCall(token, vtOpenKey, uintptr(unsafe.Pointer(sub)), uintptr(unsafe.Pointer(&attrs))); int32(hr) < 0 {
		return Voice{}
	}
	defer releaseCOM(attrs)
	read := func(key string) string {
		name, _ := syscall.UTF16PtrFromString(key)
		var s *uint16
		if hr := comCall(attrs, vtGetStringValue, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&s))); hr != 0 || s == nil {
			return ""
		}
		defer windows.CoTaskMemFree(unsafe.Pointer(s))
		return strings.TrimSpace(windows.UTF16PtrToString(s))
	}
	name := read("Name")
	return Voice{ID: name, Name: name, Lang: localeName(sapiLCID(read("Language")))}
}

// localeName is the locale lcid as "zh-CN", or "" for none.
func localeName(lcid uint32) string {
	var buf [localeNameMax]uint16
	if n, _, _ := procLCIDToLocaleName.Call(uintptr(lcid), uintptr(unsafe.Pointer(&buf[0])), localeNameMax, 0); lcid == 0 || n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

// sapiSpeak is words as voice, or the system's own for "", reads them: 16-bit
// mono PCM of sapiHz. It stops as ctx ends.
func sapiSpeak(ctx context.Context, words *uint16, voice string) ([]byte, error) {
	var mem uintptr // IStream
	hr, _, _ := procCreateStreamOnHGlobal.Call(0, 1, uintptr(unsafe.Pointer(&mem)))
	if err := hresult("CreateStreamOnHGlobal", hr); err != nil {
		return nil, err
	}
	defer releaseCOM(mem)
	// Past its size each write copies the stream whole: 2000 characters took
	// 38 s from an empty one, and take 1.3 s.
	room := uintptr(len(windows.UTF16PtrToString(words))) * sapiRoom
	if err := hresult("IStream.SetSize", comCall(mem, vtStreamSetSize, room)); err != nil {
		return nil, err
	}
	out, err := createCOM("SpStream", &clsidSpStream, &iidISpStream)
	if err != nil {
		return nil, err
	}
	defer releaseCOM(out)
	format := waveFormatEx{tag: 1, channels: 1, samplesPerSec: sapiHz, avgBytesPerSec: sapiHz * 2, blockAlign: 2, bitsPerSample: 16}
	if err := hresult("SetBaseStream", comCall(out, vtSetBaseStream, mem,
		uintptr(unsafe.Pointer(&spdfidWaveFormatEx)), uintptr(unsafe.Pointer(&format)))); err != nil {
		return nil, err
	}
	speaker, err := createCOM("SpVoice", &clsidSpVoice, &iidISpVoice)
	if err != nil {
		return nil, err
	}
	defer releaseCOM(speaker)
	if err := hresult("SetOutput", comCall(speaker, vtSetOutput, out, 0)); err != nil {
		return nil, err
	}
	if voice != "" {
		tokens, voices, err := sapiVoices()
		defer releaseCOM(tokens...)
		if err != nil {
			return nil, err
		}
		i := voiceIndex(voices, voice)
		if i < 0 {
			return nil, fmt.Errorf("%w: %s", ErrVoiceNotFound, voice)
		}
		if err := hresult("SetVoice", comCall(speaker, vtSetVoice, tokens[i])); err != nil {
			return nil, err
		}
	}
	if err := hresult("Speak", comCall(speaker, vtSpeak, uintptr(unsafe.Pointer(words)), spfAsync|spfIsNotXML, 0)); err != nil {
		return nil, err
	}
	for {
		hr := comCall(speaker, vtWaitUntilDone, 50) // ms; S_FALSE while it speaks
		if err := hresult("WaitUntilDone", hr); err != nil {
			return nil, err
		}
		if hr == 0 {
			break
		}
		if ctx.Err() != nil {
			comCall(speaker, vtSpeak, 0, spfPurgeBeforeSpeak, 0)
			return nil, ctx.Err()
		}
	}
	var status spVoiceStatus
	if err := hresult("GetStatus", comCall(speaker, vtGetStatus, uintptr(unsafe.Pointer(&status)), 0)); err != nil {
		return nil, err
	}
	if err := hresult("speech", uintptr(uint32(status.lastResult))); err != nil {
		return nil, err
	}
	runtime.KeepAlive(words) // spoken from another thread since Speak
	return readStream(mem)
}

// readStream is what was written to stream, an IStream.
func readStream(stream uintptr) ([]byte, error) {
	var size uint64
	if err := hresult("IStream.Seek", comCall(stream, vtStreamSeek, 0, streamSeekCur, uintptr(unsafe.Pointer(&size)))); err != nil {
		return nil, err
	}
	if size == 0 {
		return nil, nil
	}
	if err := hresult("IStream.Seek", comCall(stream, vtStreamSeek, 0, streamSeekSet, 0)); err != nil {
		return nil, err
	}
	b := make([]byte, size)
	var n uint32
	if err := hresult("IStream.Read", comCall(stream, vtStreamRead, uintptr(unsafe.Pointer(&b[0])), uintptr(uint32(size)), uintptr(unsafe.Pointer(&n)))); err != nil {
		return nil, err
	}
	return b[:n], nil
}
