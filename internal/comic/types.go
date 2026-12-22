package comic

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Per-source network routing modes.
const (
	NetworkModeGlobal = "global"
	NetworkModeDirect = "direct"
	NetworkModeCustom = "custom"
)

// SourceMeta describes an installed comic source and its capabilities.
type SourceMeta struct {
	Key             string           `json:"key"`
	Name            string           `json:"name"`
	Version         string           `json:"version,omitempty"`
	MinAppVersion   string           `json:"minAppVersion,omitempty"`
	URL             string           `json:"url,omitempty"`
	SiteURL         string           `json:"siteUrl,omitempty"`
	Description     string           `json:"description,omitempty"`
	Enabled         bool             `json:"enabled"`
	AllowLocal      bool             `json:"allowLocal,omitempty"`
	NetworkMode     string           `json:"networkMode,omitempty"`
	ProxyURL        string           `json:"proxyUrl,omitempty"`
	RepoURL         string           `json:"repoUrl,omitempty"`
	SettingsSchema  []SettingField   `json:"settingsSchema,omitempty"`
	Settings        map[string]any   `json:"settings,omitempty"`
	HasAccount      bool             `json:"hasAccount,omitempty"`
	HasAccountLogin bool             `json:"hasAccountLogin,omitempty"`
	HasCookieLogin  bool             `json:"hasCookieLogin,omitempty"`
	HasWebLogin     bool             `json:"hasWebLogin,omitempty"`
	WebLoginURL     string           `json:"webLoginUrl,omitempty"`
	SignedIn        bool             `json:"signedIn,omitempty"`
	HasFavorites    bool             `json:"hasFavorites,omitempty"`
	HasExplore      bool             `json:"hasExplore,omitempty"`
	HasCategory     bool             `json:"hasCategory,omitempty"`
	HasSearch       bool             `json:"hasSearch,omitempty"`
	ExploreTabs     []ExploreTabMeta `json:"exploreTabs,omitempty"`
}

// SettingField defines a single configurable source setting.
type SettingField struct {
	Key     string          `json:"key"`
	Title   string          `json:"title"`
	Type    string          `json:"type"` // "select" | "switch" | "input" | "callback"
	Options []SettingOption `json:"options,omitempty"`
	Default any             `json:"default,omitempty"`
}

// SettingOption represents a value/display-label pair for select fields and filters.
type SettingOption struct {
	Value string `json:"value"`
	Text  string `json:"text"`
}

// ExploreTabMeta describes an explore tab exposed by a comic source.
type ExploreTabMeta struct {
	Index int    `json:"index"`
	Title string `json:"title"`
	Type  string `json:"type"`
}

// RepoSubscription stores a subscribed venera-configs repository index.
type RepoSubscription struct {
	URL       string            `json:"url"`
	Name      string            `json:"name"`
	UpdatedAt time.Time         `json:"updatedAt"`
	Sources   []RepoSourceEntry `json:"sources"`
}

// RepoSourceEntry describes one source listed in a repository's index.json.
type RepoSourceEntry struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	FileName    string `json:"fileName"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	URL         string `json:"url,omitempty"`
}

// ComicSummary is a card-level representation of a comic.
type ComicSummary struct {
	SourceKey   string   `json:"sourceKey"`
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Subtitle    string   `json:"subtitle,omitempty"`
	Cover       string   `json:"cover,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Description string   `json:"description,omitempty"`
	Language    string   `json:"language,omitempty"`
	Stars       float64  `json:"stars,omitempty"`
	MaxPage     int      `json:"maxPage,omitempty"`
	FavoriteID  string   `json:"favoriteId,omitempty"`
}

// TagLink captures an optional navigation target resolved from a source's
// comic.onClickTag(namespace, tag) hook.
type TagLink struct {
	Label     string `json:"label"`
	Namespace string `json:"namespace,omitempty"`
	Action    string `json:"action,omitempty"` // "search" | "category" | "list"
	Query     string `json:"query,omitempty"`
	Category  string `json:"category,omitempty"`
	Param     string `json:"param,omitempty"`
	URL       string `json:"url,omitempty"`
}

// ComicDetail holds full metadata, chapter list, and recommendations for a comic.
type ComicDetail struct {
	ComicSummary
	TagGroups    map[string][]string `json:"tagGroups,omitempty"`
	TagLinks     []TagLink           `json:"tagLinks,omitempty"`
	Chapters     []ChapterGroup      `json:"chapters,omitempty"`
	UpdateTime   string              `json:"updateTime,omitempty"`
	UploadTime   string              `json:"uploadTime,omitempty"`
	Uploader     string              `json:"uploader,omitempty"`
	URL          string              `json:"url,omitempty"`
	Recommend    []ComicSummary      `json:"recommend,omitempty"`
	IsFavorite   bool                `json:"isFavorite,omitempty"`
	IsLiked      bool                `json:"isLiked,omitempty"`
	LikesCount   int                 `json:"likesCount,omitempty"`
	CommentCount int                 `json:"commentCount,omitempty"`
	SubID        string              `json:"subId,omitempty"`
}

// ChapterGroup groups chapters (e.g. volumes, tankobon, or a single unnamed group).
type ChapterGroup struct {
	Title    string        `json:"title"`
	Chapters []ChapterItem `json:"chapters"`
}

// ChapterItem identifies one chapter in a comic.
type ChapterItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Group string `json:"group,omitempty"`
	Index int    `json:"index"`
}

// ComicPage represents a single page image in a chapter.
type ComicPage struct {
	Index    int    `json:"index"`
	ImageKey string `json:"imageKey"`
	URL      string `json:"url,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
}

// ComicChapter holds the resolved pages and navigation context for reading a chapter.
type ComicChapter struct {
	SourceKey  string      `json:"sourceKey"`
	ComicID    string      `json:"comicId"`
	ComicTitle string      `json:"comicTitle,omitempty"`
	ChapterID  string      `json:"chapterId"`
	Title      string      `json:"title"`
	Index      int         `json:"index"`
	Total      int         `json:"total"`
	PrevID     string      `json:"prevId,omitempty"`
	NextID     string      `json:"nextId,omitempty"`
	PageIndex  int         `json:"pageIndex,omitempty"`
	Pages      []ComicPage `json:"pages"`
}

// ShelfEntry tracks a comic saved to the user's bookshelf.
type ShelfEntry struct {
	SourceKey        string    `json:"sourceKey"`
	ComicID          string    `json:"comicId"`
	Title            string    `json:"title"`
	Cover            string    `json:"cover,omitempty"`
	Author           string    `json:"author,omitempty"`
	Tags             []string  `json:"tags,omitempty"`
	LastChapterID    string    `json:"lastChapterId,omitempty"`
	LastChapterTitle string    `json:"lastChapterTitle,omitempty"`
	LastChapterIndex int       `json:"lastChapterIndex,omitempty"`
	LastPageIndex    int       `json:"lastPageIndex,omitempty"`
	TotalChapters    int       `json:"totalChapters,omitempty"`
	LatestUpdateTime string    `json:"latestUpdateTime,omitempty"`
	HasUpdate        bool      `json:"hasUpdate,omitempty"`
	UpdatedAt        time.Time `json:"updatedAt"`
	AddedAt          time.Time `json:"addedAt"`
}

// ReadProgress persists a user's reading position in a comic.
type ReadProgress struct {
	SourceKey      string    `json:"sourceKey"`
	ComicID        string    `json:"comicId"`
	ChapterID      string    `json:"chapterId"`
	ChapterTitle   string    `json:"chapterTitle,omitempty"`
	ChapterIndex   int       `json:"chapterIndex"`
	PageIndex      int       `json:"pageIndex"`
	TotalPages     int       `json:"totalPages"`
	ScrollFraction float64   `json:"scrollFraction,omitempty"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// ExplorePage represents one page of an explore tab.
type ExplorePage struct {
	Shelves    []ExploreShelf `json:"shelves,omitempty"`
	Items      []ComicSummary `json:"items,omitempty"`
	NextCursor string         `json:"nextCursor,omitempty"`
	HasMore    bool           `json:"hasMore,omitempty"`
	MaxPage    int            `json:"maxPage,omitempty"`
}

// ExploreShelf is a named horizontal/sectioned list of comics in an explore page.
type ExploreShelf struct {
	Title string         `json:"title"`
	Items []ComicSummary `json:"items"`
}

// CategoryPart groups category buttons in a source's category page.
type CategoryPart struct {
	Name       string         `json:"name"`
	Categories []CategoryItem `json:"categories"`
}

// CategoryItem is a single selectable category entry.
type CategoryItem struct {
	Label    string `json:"label"`
	Category string `json:"category"`
	Param    string `json:"param,omitempty"`
	Action   string `json:"action,omitempty"`
}

// CategoryFilter represents a selectable filter dimension for category comics.
type CategoryFilter struct {
	Label       string          `json:"label"`
	Options     []SettingOption `json:"options"`
	Default     string          `json:"default,omitempty"`
	ShowWhen    []string        `json:"showWhen,omitempty"`
	NotShowWhen []string        `json:"notShowWhen,omitempty"`
}

// CategoryPage holds the category structure and filters of a source.
type CategoryPage struct {
	Title   string           `json:"title,omitempty"`
	Parts   []CategoryPart   `json:"parts,omitempty"`
	Filters []CategoryFilter `json:"filters,omitempty"`
}

// SearchPage holds a page of search or category comic results.
type SearchPage struct {
	Items      []ComicSummary `json:"items"`
	NextCursor string         `json:"nextCursor,omitempty"`
	HasMore    bool           `json:"hasMore,omitempty"`
	MaxPage    int            `json:"maxPage,omitempty"`
}

// ImageTicket identifies an image to fetch through a source's image pipeline.
type ImageTicket struct {
	SourceKey string `json:"sourceKey"`
	ComicID   string `json:"comicId,omitempty"`
	ChapterID string `json:"chapterId,omitempty"`
	ImageKey  string `json:"imageKey"`
	Thumb     bool   `json:"thumb,omitempty"`
}

// EncodeComicID builds a composite comic identifier "<sourceKey>::<comicID>".
func EncodeComicID(sourceKey, comicID string) string {
	return sourceKey + "::" + comicID
}

// DecodeComicID splits a composite comic identifier "<sourceKey>::<comicID>".
func DecodeComicID(composite string) (sourceKey, comicID string, ok bool) {
	s, c, found := strings.Cut(composite, "::")
	if !found || s == "" || c == "" {
		return "", "", false
	}
	return s, c, true
}

// EncodeImageTicket encodes an ImageTicket as URL-safe base64 JSON.
func EncodeImageTicket(t ImageTicket) string {
	b, err := json.Marshal(t)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeImageTicket decodes a URL-safe base64 JSON ImageTicket.
func DecodeImageTicket(raw string) (ImageTicket, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ImageTicket{}, errors.New("comic: empty image ticket")
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		// Fall back to padded URL encoding if a caller padded it.
		b, err = base64.URLEncoding.DecodeString(raw)
		if err != nil {
			return ImageTicket{}, fmt.Errorf("comic: decode image ticket: %w", err)
		}
	}
	var t ImageTicket
	if err := json.Unmarshal(b, &t); err != nil {
		return ImageTicket{}, fmt.Errorf("comic: parse image ticket: %w", err)
	}
	if t.SourceKey == "" || t.ImageKey == "" {
		return ImageTicket{}, errors.New("comic: invalid image ticket: missing sourceKey or imageKey")
	}
	return t, nil
}
