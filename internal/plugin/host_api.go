package plugin

import (
	"fmt"
	"slices"
	"strings"
)

// APIVersion is the plugin interface this host speaks. Version 1 is every
// manifest without an apiVersion. Version 2 added Manifest.Player and
// WorkDetail.Related. An addition raises it, and a host goes on taking the
// manifests of every version before its own.
const APIVersion = 2

// PlayerSpec is what a plugin asks of the player its works open in. The host
// draws and runs the player: a plugin picks among these and no more, and what
// the user chose for the plugin wins.
type PlayerSpec struct {
	// Flow "vertical" plays works one after another as a short-video feed
	// does: the wheel, ↑/↓ or a swipe goes to the next of the list.
	Flow string `json:"flow,omitempty"`
	// Fit "cover" fills the stage and crops the picture, "contain" shows it whole.
	Fit string `json:"fit,omitempty"`
	// Title "wrap" shows a long title in full over the player, "hidden" none.
	Title string `json:"title,omitempty"`
}

const (
	PlayerFlowVertical = "vertical"
	PlayerFitCover     = "cover"
	PlayerFitContain   = "contain"
	PlayerTitleWrap    = "wrap"
	PlayerTitleHidden  = "hidden"
)

// CheckHost tells why this host cannot run the plugin, in words for its user.
func (m Manifest) CheckHost() error {
	name := strings.TrimSpace(m.Label)
	if name == "" {
		name = m.ID
	}
	if m.APIVersion > APIVersion {
		return fmt.Errorf("插件「%s」需要插件接口 v%d，当前版本的 MyDouyin 只支持到 v%d，请先升级 MyDouyin", name, m.APIVersion, APIVersion)
	}
	for _, f := range []struct {
		key, value string
		known      []string
	}{
		{"flow", m.Player.Flow, []string{PlayerFlowVertical}},
		{"fit", m.Player.Fit, []string{PlayerFitContain, PlayerFitCover}},
		{"title", m.Player.Title, []string{PlayerTitleWrap, PlayerTitleHidden}},
	} {
		if f.value != "" && !slices.Contains(f.known, f.value) {
			return fmt.Errorf("插件「%s」的 player.%s 写的是 %q，可用的值是 %s", name, f.key, f.value, strings.Join(f.known, "、"))
		}
	}
	return nil
}
