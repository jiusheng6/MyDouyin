//go:build windows

package media

import (
	"runtime"
	"sync"
	"unsafe"
)

var (
	// mfapi.h and mftransform.h.
	mftCategoryAudioDecoder = mfGUID{0x9ea73fb4, 0xef7a, 0x4559, [8]byte{0x8d, 0x5d, 0x71, 0x9d, 0x8f, 0x04, 0x26, 0xc7}}
	mfAudioFormatDolbyAC3   = mfGUID{0xe06d802c, 0xdb46, 0x11cf, [8]byte{0xb4, 0xd1, 0x00, 0x80, 0x5f, 0x6c, 0xbb, 0xea}}
	mfAudioFormatDolbyDDP   = mfGUID{0xa7fb87af, 0x2d02, 0x42fb, [8]byte{0xa4, 0xd4, 0x05, 0xcd, 0x93, 0x84, 0x3b, 0xdd}}

	dolbyAC3 = sync.OnceValue(func() bool { return mfAudioDecodes(mfAudioFormatDolbyAC3) })
	dolbyDDP = sync.OnceValue(func() bool { return mfAudioDecodes(mfAudioFormatDolbyDDP) })
)

// Windows 11 comes without the Dolby decoder since 24H2, and Media Engine then
// turns down the whole video with 0xc00d5212 (#1703).
func init() {
	systemDecodes = func(codecID string) bool {
		switch codecID {
		case "A_AC3":
			return dolbyAC3()
		case "A_EAC3":
			return dolbyDDP()
		}
		return true
	}
}

// mfAudioDecodes reports whether an audio decoder for subtype starts: one
// registered without its DLL is no use.
func mfAudioDecodes(subtype mfGUID) (ok bool) {
	finish := playback.beginJob()
	if finish == nil {
		return false
	}
	defer finish()
	runInMTA(func() {
		if ensureMF() != nil || procMFTEnumEx.Find() != nil {
			return
		}
		const flags = 0x1 | 0x2 | 0x4 | 0x40 // SYNCMFT | ASYNCMFT | HARDWARE | SORTANDFILTER
		const activateObject = 33            // IMFActivate, after IMFAttributes
		input := struct{ major, sub mfGUID }{mfMediaTypeAudio, subtype}
		var activates uintptr
		var n uint32
		hr := callMFTEnumExForArch(runtime.GOARCH, procMFTEnumEx.Call, mftCategoryAudioDecoder, flags,
			unsafe.Pointer(&input), nil, &activates, &n)
		if mfFailed(hr) || activates == 0 {
			return
		}
		defer procCoTaskMemFree.Call(activates)
		for i := range uintptr(n) {
			activate := *(*uintptr)(unsafe.Add(mfCPtr(activates), i*unsafe.Sizeof(uintptr(0))))
			var mft uintptr
			if !ok && !mfFailed(mfCall(activate, activateObject, uintptr(unsafe.Pointer(&iidIMFTransform)), uintptr(unsafe.Pointer(&mft)))) && mft != 0 {
				ok = true
				mfRelease(&mft)
			}
			mfRelease(&activate)
		}
	})
	return ok
}
