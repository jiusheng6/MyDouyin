package core

import (
	"fmt"
	"testing"

	"douyin/internal/media"
)

// An MKV whose only sound is DTS says so on iOS, and asks for no retry (#1703).
func TestAStreamTheDeviceCannotPlaySaysWhy(t *testing.T) {
	e := asError(errNotPlayable(fmt.Errorf("%w: MKV audio is A_DTS", media.ErrNeedsExternalPlayer)))
	want := "这台设备的播放器暂不支持此片源（声音格式是 A_DTS），请换一条线路，或到电脑端用外部播放器观看"
	if e.Code != "unsupported" || e.Action != ActionNone || e.Message != want {
		t.Errorf("%+v", e)
	}
}
