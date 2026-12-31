package dy

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// What the logged-in user changes of their own page, as Douyin's web page
// does in 编辑资料 and its settings (read from its scripts, 2026-12-30). The
// page sets nothing else: its help sends the user to the phone app for who sees
// the 关注, 粉丝, 喜欢 and 收藏 lists, comments, messages and 私密账号.

// Douyin's page takes a name of 20 characters and a 简介 of 242.
const (
	MaxName      = 20
	MaxSignature = 242
)

// ProfileEdit is what to change of the user's own page; nil leaves a part as it is.
type ProfileEdit struct {
	Name, Signature *string
	Avatar          []byte // a square JPEG
}

// PrivacySetting is one of the user's privacy settings: its value and those
// it can be given, as the platform numbers them.
type PrivacySetting struct {
	Key     string `json:"key"`
	Value   int    `json:"value"`
	Options []int  `json:"options"`
}

// EditProfile changes the user's own page. note is what Douyin says of a
// change it took, that it shows once reviewed.
func (c *Client) EditProfile(e ProfileEdit) (note string, err error) {
	body := url.Values{}
	if e.Name != nil {
		body.Set("nickname", *e.Name)
	}
	if e.Signature != nil {
		body.Set("signature", *e.Signature)
	}
	if e.Avatar != nil {
		uri, err := c.uploadAvatar(e.Avatar)
		if err != nil {
			return "", err
		}
		body.Set("avatar_uri", uri)
	}
	b, err := c.sendResult(writeHost+"/aweme/v1/web/commit/user/", "", body.Encode(), form, 1, true, true)
	if refused, ok := errors.AsType[*refusedError](err); ok {
		return "", refused.reason()
	}
	if err != nil {
		return "", err
	}
	var r struct {
		Toast struct {
			Status int    `json:"commit_status"` // 0: done, 1: under review
			Msg    string `json:"toast_msg"`
		} `json:"toast_back_info"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	if r.Toast.Status > 1 {
		return "", errors.New(firstNonEmpty(r.Toast.Msg, "抖音没有接受这次修改"))
	}
	return r.Toast.Msg, nil
}

// avatarService is where Douyin's page uploads avatars, its IMAGEX_AVATAR_SERVER_ID.
const avatarService = "c9aec8xkvj"

func (c *Client) uploadAvatar(jpeg []byte) (uri string, err error) {
	me, err := c.Self()
	if err != nil {
		return "", err
	}
	b, err := c.pageGet("/aweme/v1/web/image/upload/token", "")
	if err != nil {
		return "", err
	}
	var t struct {
		AccessKey    string `json:"access_key_id"`
		SecretKey    string `json:"secret_access_key"`
		SessionToken string `json:"session_token"`
	}
	if err := json.Unmarshal(b, &t); err != nil {
		return "", err
	}
	if t.AccessKey == "" {
		return "", errors.New("抖音未返回头像上传凭证")
	}
	img, err := uploadToImageX(&http.Client{Timeout: time.Minute}, imagexGatewayDefault,
		commentUploadAuth{AccessKey: t.AccessKey, SecretKey: t.SecretKey, SessionToken: t.SessionToken, ServiceID: avatarService},
		jpeg, "avatar.jpg", me.UID, CommentImage{}, c.now())
	return img.URI, err
}

const onlineStatus = "online_status"

// Privacy reads the settings Douyin's page lets the user change, leaving out
// those it does not answer for.
func (c *Client) Privacy() ([]PrivacySetting, error) {
	var out []PrivacySetting
	var online struct {
		status
		Switch int `json:"status_switch"`
	}
	err := c.getJSONOrPage("/aweme/v1/web/im/user/active/config/get", "", &online)
	if err == nil {
		out = append(out, PrivacySetting{onlineStatus, online.Switch, []int{1, 4}})
	}
	var set struct {
		status
		Recommend int  `json:"recommend_visibility"`
		Visited   flag `json:"freq_visit_perm"`
		Live      flag `json:"webcast_records"`
	}
	setErr := c.getJSONOrPage("/aweme/v1/web/user/settings/", "", &set)
	if setErr == nil {
		out = append(out, PrivacySetting{"recommend_visibility", set.Recommend, []int{0, 1}})
	}
	var me struct {
		status
		User struct {
			History flag `json:"view_history_permission"`
		}
	}
	meErr := c.getJSONOrPage("/aweme/v1/web/user/profile/self/", "", &me)
	if meErr == nil {
		out = append(out, PrivacySetting{viewHistory, b2i(bool(me.User.History)), []int{1, 0}})
	}
	if setErr == nil {
		out = append(out, PrivacySetting{"freq_visit_perm", b2i(bool(set.Visited)), []int{1, 0}},
			PrivacySetting{"webcast_records", b2i(bool(set.Live)), []int{1, 0}})
	}
	if out == nil {
		return nil, errors.Join(setErr, meErr, err)
	}
	return out, nil
}

// flag is a switch Douyin sends as a bool or a number.
type flag bool

func (f *flag) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	*f = s != "false" && s != "0" && s != "null" && s != ""
	return nil
}

const viewHistory = "view_history_permission"

// SetPrivacy gives a setting of Privacy one of its options.
func (c *Client) SetPrivacy(key string, value int) error {
	if key == onlineStatus {
		return c.write("/aweme/v1/web/im/user/active/config/set",
			url.Values{"status_switch": {strconv.Itoa(value)}, "user_list": {"[]"}, "force_set_type": {"0"}}.Encode())
	}
	on := strconv.FormatBool(value != 0)
	if key == viewHistory {
		value = 1 - value // the page writes 0 for on, though it reads true
	}
	return c.post("/aweme/v1/web/user/set/settings/", "on="+on, url.Values{"field": {key}, "value": {strconv.Itoa(value)}}.Encode(), form)
}

// refusedError is a write Douyin answered, and did not take.
type refusedError struct {
	HTTP int
	Text string // how its answer begins
}

func (e *refusedError) Error() string {
	return fmt.Sprintf("抖音没接受（HTTP %d）：%.200s", e.HTTP, e.Text)
}

var statusMsg = regexp.MustCompile(`"(?:toast_msg|status_msg)"\s*:\s*("(?:[^"\\]|\\.)+")`)

// reason is what Douyin says is wrong, else e itself.
func (e *refusedError) reason() error {
	var msg string
	if m := statusMsg.FindStringSubmatch(e.Text); m != nil && json.Unmarshal([]byte(m[1]), &msg) == nil {
		return errors.New(msg)
	}
	return e
}
