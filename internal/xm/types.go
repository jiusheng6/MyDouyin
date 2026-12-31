package xm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	HostMobile    = "mobile.ximalaya.com"
	HostMobwsa    = "mobwsa.ximalaya.com"
	HostMpaywsa   = "mpaywsa.ximalaya.com"
	HostPassport  = "passport.ximalaya.com"
	HostWWW       = "www.ximalaya.com"
	HostPC        = "pc.ximalaya.com"
	HostSearch    = "search.ximalaya.com"
	HostM         = "m.ximalaya.com"
	HostCollector = "xdcs-collector.ximalaya.com"

	DefaultWebUserAgent  = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	DefaultLiteUserAgent = "ting_3.4.10.3(Android,30)"
	DefaultWebOrigin     = "https://www.ximalaya.com"
	DefaultWebReferer    = "https://www.ximalaya.com/"
)

var (
	ErrNeedLogin         = errors.New("xm: login required")
	ErrVIPRequired       = errors.New("xm: paid or vip authorization required")
	ErrQRExpired         = errors.New("xm: qr code expired")
	ErrNoPlayURL         = errors.New("xm: no playable audio stream")
	ErrInsufficientQuota = errors.New("xm: insufficient listen time quota")
	ErrRewardRejected    = errors.New("xm: listen time reward rejected")
)

type Config struct {
	ProfileDir string
	Client     *http.Client
	BaseURLs   map[string]string
	Direct     bool
}

type Session struct {
	UID       string `json:"uid"`
	Token     string `json:"token"`
	DeviceID  string `json:"deviceId"`
	Nickname  string `json:"nickname"`
	AvatarURL string `json:"avatarUrl"`
	IsVIP     bool   `json:"isVip"`
}

func (s Session) LoggedIn() bool {
	return s.UID != "" && s.Token != ""
}

func (s Session) LiteCookie() string {
	if !s.LoggedIn() {
		return ""
	}
	dev := strings.TrimSpace(s.DeviceID)
	if dev == "" {
		dev = "00000000-0000-4000-8000-000000000000"
	}
	return fmt.Sprintf("1&_token=%s; 1&_device=android&%s&3.4.10; channel=and-f5; impl=com.ximalaya.ting.lite; appid=1463", s.Token, dev)
}

func NormalizeToken(raw string) (uid, token string, ok bool) {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, `"'`)
	if strings.Contains(s, "%") {
		if unescaped, err := url.QueryUnescape(s); err == nil {
			s = strings.TrimSpace(unescaped)
		}
	}
	s = strings.TrimPrefix(s, "1&_token=")
	s = strings.TrimSpace(s)
	u, secret, found := strings.Cut(s, "&")
	u = strings.TrimSpace(u)
	secret = strings.TrimSpace(secret)
	if !found || u == "" || secret == "" || !isDigits(u) {
		return "", "", false
	}
	return u, u + "&" + secret, true
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

type HomeChannel struct {
	PageID     int
	Title      string
	CategoryID int
}

type HomeTab struct {
	TabID int
	Title string
}

type Shelf struct {
	ID    string
	Title string
	Items []Album
}

type HomeFeed struct {
	TabID   int
	Tabs    []HomeTab
	Shelves []Shelf
	Items   []Album
}

type Category struct {
	ID    int
	Name  string
	Title string
}

type RankBoard struct {
	ID        string
	TypeID    int
	ClusterID int
	Title     string
}

type Album struct {
	ID               string  `json:"id"`
	Title            string  `json:"title"`
	Author           string  `json:"author,omitempty"`
	AuthorUID        string  `json:"authorUid,omitempty"`
	CoverURL         string  `json:"coverUrl,omitempty"`
	Intro            string  `json:"intro,omitempty"`
	Category         string  `json:"category,omitempty"`
	TrackCount       int     `json:"trackCount,omitempty"`
	PlayCount        int64   `json:"playCount,omitempty"`
	Score            float64 `json:"score,omitempty"`
	IsFinished       bool    `json:"isFinished,omitempty"`
	IsPaid           bool    `json:"isPaid,omitempty"`
	IsVIP            bool    `json:"isVip,omitempty"`
	IsRecordDesc     bool    `json:"isRecordDesc,omitempty"`
	HasRecordDesc    bool    `json:"hasRecordDesc,omitempty"`
	LastUptrackTitle string  `json:"lastUptrackTitle,omitempty"`
	UpdatedAt        string  `json:"updatedAt,omitempty"`
}

type Track struct {
	ID           string
	AlbumID      string
	AlbumTitle   string
	Title        string
	Author       string
	CoverURL     string
	Intro        string
	OrderNo      int
	DurationSec  int
	PlayCount    int64
	Likes        int64
	CreatedAt    int64
	IsPaid       bool
	IsAuthorized bool
	IsFree       bool
	PlayURL64    string
	PlayURL32    string
}

type AlbumPage struct {
	Items   []Album
	Page    int
	Total   int
	HasMore bool
}

type TrackPage struct {
	Items      []Track
	Page       int
	PageSize   int
	TotalCount int
	MaxPage    int
	Ascending  bool
	HasMore    bool
}

type PlaySource struct {
	TrackID     string
	URL         string
	Quality     string
	Format      string
	DurationSec int
	IsTrial     bool
	// RequiresQuota marks playback authorized by lite listen-time: the caller
	// debits the consumed seconds through ReportListen.
	RequiresQuota bool
}

type Comment struct {
	ID         string
	User       string
	AvatarURL  string
	Content    string
	Likes      int64
	CreatedAt  int64
	ReplyCount int
}

type CommentPage struct {
	Items   []Comment
	Page    int
	HasMore bool
}

type QRCode struct {
	ID        string
	ImagePNG  []byte
	DataURL   string
	ExpiresIn int
}

type QRStatus string

const (
	QRWaiting QRStatus = "waiting"
	QROK      QRStatus = "ok"
	QRExpired QRStatus = "expired"
)

type QRPollResult struct {
	Status  QRStatus
	Message string
	Session Session
}

type HistoryEntry struct {
	AlbumID     string    `json:"albumId"`
	AlbumTitle  string    `json:"albumTitle,omitempty"`
	CoverURL    string    `json:"coverUrl,omitempty"`
	Author      string    `json:"author,omitempty"`
	TrackID     string    `json:"trackId"`
	TrackTitle  string    `json:"trackTitle,omitempty"`
	OrderNo     int       `json:"orderNo,omitempty"`
	PositionSec int       `json:"positionSec"`
	DurationSec int       `json:"durationSec"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type Service interface {
	HomeChannels(ctx context.Context) ([]HomeChannel, error)
	HomeFeed(ctx context.Context, pageID, tabID int) (HomeFeed, error)
	Categories(ctx context.Context) ([]Category, error)
	CategoryAlbums(ctx context.Context, categoryID, sort, page, pageSize int) (AlbumPage, error)
	RankBoards(ctx context.Context) ([]RankBoard, error)
	RankAlbums(ctx context.Context, typeID, clusterID int) ([]Album, error)
	HotWords(ctx context.Context) ([]string, error)
	SearchAlbums(ctx context.Context, keyword string, page, pageSize int) (AlbumPage, error)
	SearchTracks(ctx context.Context, keyword string, page, pageSize int) (TrackPage, error)

	AlbumDetail(ctx context.Context, albumID string) (Album, error)
	AlbumTracks(ctx context.Context, albumID string, page, pageSize int, ascending bool) (TrackPage, error)
	TrackInfo(ctx context.Context, trackID string) (Track, error)
	ResolvePlay(ctx context.Context, trackID string) (PlaySource, error)
	TrackComments(ctx context.Context, trackID string, page int) (CommentPage, error)
	TrackManuscript(ctx context.Context, trackID string) (string, error)

	Quota(ctx context.Context) (Quota, error)
	ReportListen(ctx context.Context, seconds int) error
	// Maintain runs the once-per-day listen-time upkeep (see Maintain); it
	// is a cheap no-op once today's pass has completed for the account.
	Maintain(ctx context.Context) (MaintainReport, error)
	// MaintainDue reports whether today's pass is still owed.
	MaintainDue() bool

	QRStart(ctx context.Context) (QRCode, error)
	QRPoll(ctx context.Context, qrID string) (QRPollResult, error)
	ImportCookie(ctx context.Context, raw string) (Session, error)
	Logout(ctx context.Context) error
	LoggedIn() bool
	CurrentSession() Session

	Subscriptions(ctx context.Context) ([]Album, error)
	IsSubscribed(albumID string) bool
	SetSubscribed(ctx context.Context, album Album, subscribed bool) error

	History(ctx context.Context, page, pageSize int) ([]HistoryEntry, error)
	ReportHistory(ctx context.Context, entry HistoryEntry) error
	// HistoryEntryFor scans the cloud play history for one album's newest
	// entry; found is false when the album does not appear.
	HistoryEntryFor(ctx context.Context, albumID string) (entry HistoryEntry, found bool, err error)

	MediaClient() *http.Client
	Trim()
	Close() error
}
