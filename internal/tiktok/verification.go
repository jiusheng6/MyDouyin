package tiktok

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
)

// The verification channel has no arbitrary navigation, text, script, or
// keyboard commands. Screen coordinates are normalized to the challenge crop.
type VerifyPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Both coordinates must be supplied. Missing or null fields would otherwise
// turn into a valid pointer event on the top or left edge of the image.
func (p *VerifyPoint) UnmarshalJSON(data []byte) error {
	var point struct{ X, Y *float64 }
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&point) != nil || point.X == nil || point.Y == nil {
		return ErrVerificationInput
	}
	p.X, p.Y = *point.X, *point.Y
	return nil
}

type VerifyRequest struct {
	Action string        `json:"action"`
	Lease  string        `json:"lease,omitempty"`
	Frame  string        `json:"frame,omitempty"`
	Points []VerifyPoint `json:"points,omitempty"`
}

type VerifyView struct {
	State      string `json:"state"`
	Lease      string `json:"lease,omitempty"`
	Frame      string `json:"frame,omitempty"`
	Image      string `json:"image,omitempty"`
	Reason     string `json:"reason,omitempty"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
}

var (
	ErrVerificationBusy        = errors.New("服务器正在进行 TikTok 人工验证，请在原窗口完成或关闭后重试")
	ErrVerificationExpired     = errors.New("验证窗口已失效，请重新打开")
	ErrVerificationUnavailable = errors.New("服务器当前无法打开 TikTok 验证窗口，请检查浏览器配置")
	ErrVerificationInput       = errors.New("验证操作无效，请刷新画面")
)

func (req VerifyRequest) Valid() bool {
	if req.Action == "start" {
		return req.Lease == "" && req.Frame == "" && req.Points == nil
	}
	if len(req.Lease) != 64 {
		return false
	}
	if _, err := hex.DecodeString(req.Lease); err != nil {
		return false
	}
	switch req.Action {
	case "refresh", "cancel", "finish":
		return req.Frame == "" && req.Points == nil
	case "gesture":
		if len(req.Frame) != 32 || len(req.Points) == 0 || len(req.Points) > 64 {
			return false
		}
		if _, err := hex.DecodeString(req.Frame); err != nil {
			return false
		}
		for _, p := range req.Points {
			if math.IsNaN(p.X) || math.IsNaN(p.Y) || p.X < 0 || p.X > 1 || p.Y < 0 || p.Y > 1 {
				return false
			}
		}
		return true
	}
	return false
}
