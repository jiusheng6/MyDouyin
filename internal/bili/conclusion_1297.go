package bili

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// VideoSummarySource identifies whether a video summary came from Bilibili's
// official AI conclusion API or was synthesized from chapters / CC subtitles.
type VideoSummarySource uint8

const (
	VideoSummarySourceNone     VideoSummarySource = iota
	VideoSummarySourceAI                          // Bilibili official AI conclusion (/x/web-interface/view/conclusion/get)
	VideoSummarySourceChapters                    // Structured fallback built from chapters and/or CC subtitles
)

// VideoSummaryPoint is one timestamped takeaway inside a summary section.
type VideoSummaryPoint struct {
	At      time.Duration
	Content string
}

// VideoSummarySection is one chapter or outline group in a video summary.
type VideoSummarySection struct {
	Title  string
	At     time.Duration
	Points []VideoSummaryPoint
}

// VideoSummary holds a video's overview paragraph and timestamped outline.
type VideoSummary struct {
	BVID       string
	CID        int64
	Source     VideoSummarySource
	ResultType int
	Summary    string
	Outline    []VideoSummarySection
	Subtitle   []VideoSummarySection
}

// HasContent reports whether s contains a summary paragraph or any sections.
func (s *VideoSummary) HasContent() bool {
	if s == nil {
		return false
	}
	return strings.TrimSpace(s.Summary) != "" || len(s.Outline) > 0 || len(s.Subtitle) > 0
}

// ConclusionService extends Service with Bilibili's official WBI AI video
// summary endpoint (/x/web-interface/view/conclusion/get).
type ConclusionService interface {
	VideoConclusion(ctx context.Context, bvid string, cid, upMid int64) (*VideoSummary, error)
}

// VideoConclusion fetches Bilibili's official AI video summary and timestamped
// outline via WBI-signed /x/web-interface/view/conclusion/get.
func (c *Client) VideoConclusion(ctx context.Context, bvid string, cid, upMid int64) (*VideoSummary, error) {
	bvid = strings.TrimSpace(bvid)
	if bvid == "" || cid <= 0 {
		return nil, nil
	}
	ref := "https://www.bilibili.com/video/" + bvid + "/"
	params := map[string]string{
		"bvid": bvid,
		"cid":  strconv.FormatInt(cid, 10),
	}
	if upMid > 0 {
		params["up_mid"] = strconv.FormatInt(upMid, 10)
	}
	data, _, err := c.getAPI(ctx, "/x/web-interface/view/conclusion/get", params, true, ref)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Code        flexInt64 `json:"code"`
		ModelResult struct {
			ResultType flexInt64 `json:"result_type"`
			Summary    string    `json:"summary"`
			Outline    []struct {
				Title       string    `json:"title"`
				Timestamp   flexInt64 `json:"timestamp"`
				PartOutline []struct {
					Timestamp flexInt64 `json:"timestamp"`
					Content   string    `json:"content"`
				} `json:"part_outline"`
			} `json:"outline"`
			Subtitle []struct {
				Title        string `json:"title"`
				PartSubtitle []struct {
					StartTimestamp flexInt64 `json:"start_timestamp"`
					EndTimestamp   flexInt64 `json:"end_timestamp"`
					Content        string    `json:"content"`
				} `json:"part_subtitle"`
			} `json:"subtitle"`
		} `json:"model_result"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}

	res := &VideoSummary{
		BVID:       bvid,
		CID:        cid,
		ResultType: int(payload.ModelResult.ResultType),
		Summary:    strings.TrimSpace(payload.ModelResult.Summary),
	}

	for _, sec := range payload.ModelResult.Outline {
		title := strings.TrimSpace(sec.Title)
		at := durationFromSec(int64(sec.Timestamp))
		var pts []VideoSummaryPoint
		for _, p := range sec.PartOutline {
			text := strings.TrimSpace(p.Content)
			if text == "" {
				continue
			}
			pts = append(pts, VideoSummaryPoint{
				At:      durationFromSec(int64(p.Timestamp)),
				Content: text,
			})
		}
		if title == "" && len(pts) == 0 {
			continue
		}
		if at == 0 && len(pts) > 0 {
			at = pts[0].At
		}
		res.Outline = append(res.Outline, VideoSummarySection{
			Title:  title,
			At:     at,
			Points: pts,
		})
	}

	for _, sub := range payload.ModelResult.Subtitle {
		title := strings.TrimSpace(sub.Title)
		var pts []VideoSummaryPoint
		for _, p := range sub.PartSubtitle {
			text := strings.TrimSpace(p.Content)
			if text == "" {
				continue
			}
			pts = append(pts, VideoSummaryPoint{
				At:      durationFromSec(int64(p.StartTimestamp)),
				Content: text,
			})
		}
		if title == "" && len(pts) == 0 {
			continue
		}
		var at time.Duration
		if len(pts) > 0 {
			at = pts[0].At
		}
		res.Subtitle = append(res.Subtitle, VideoSummarySection{
			Title:  title,
			At:     at,
			Points: pts,
		})
	}

	// If official outline is empty while model_result.subtitle carries structured
	// key moments, surface them as the primary outline so timestamps are clickable.
	if len(res.Outline) == 0 && len(res.Subtitle) > 0 {
		res.Outline = res.Subtitle
		res.Subtitle = nil
	}

	if res.HasContent() {
		res.Source = VideoSummarySourceAI
	} else {
		res.Source = VideoSummarySourceNone
	}
	return res, nil
}

func durationFromSec(sec int64) time.Duration {
	if sec <= 0 {
		return 0
	}
	return time.Duration(sec) * time.Second
}

// BuildFallbackVideoSummary constructs a structured, timestamped summary from
// Bilibili video chapters (view_points) and/or CC subtitle cues when official
// AI conclusions are unavailable.
func BuildFallbackVideoSummary(bvid string, cid int64, chapters []Chapter, cues []SubtitleCue) *VideoSummary {
	cleanChapters := make([]Chapter, 0, len(chapters))
	for _, ch := range chapters {
		title := strings.TrimSpace(ch.Title)
		if title == "" {
			continue
		}
		cleanChapters = append(cleanChapters, Chapter{
			From:  max(0, ch.From),
			To:    max(0, ch.To),
			Title: title,
			Image: ch.Image,
		})
	}
	sort.SliceStable(cleanChapters, func(i, j int) bool {
		return cleanChapters[i].From < cleanChapters[j].From
	})

	cleanCues := make([]SubtitleCue, 0, len(cues))
	for _, cue := range cues {
		text := sanitizeDanmakuText(cue.Text)
		if text == "" {
			continue
		}
		cleanCues = append(cleanCues, SubtitleCue{
			From: max(0, cue.From),
			To:   max(0, cue.To),
			Text: text,
		})
	}
	sort.SliceStable(cleanCues, func(i, j int) bool {
		return cleanCues[i].From < cleanCues[j].From
	})

	if len(cleanChapters) == 0 && len(cleanCues) == 0 {
		return nil
	}

	out := &VideoSummary{
		BVID:   strings.TrimSpace(bvid),
		CID:    cid,
		Source: VideoSummarySourceChapters,
	}

	if len(cleanChapters) > 0 {
		var titles []string
		for i, ch := range cleanChapters {
			if i < 4 {
				titles = append(titles, ch.Title)
			}
			end := ch.To
			if i+1 < len(cleanChapters) && (end <= ch.From || end > cleanChapters[i+1].From) {
				end = cleanChapters[i+1].From
			}
			var inChapter []SubtitleCue
			for _, cue := range cleanCues {
				if cue.From < ch.From {
					continue
				}
				if end > ch.From && cue.From >= end {
					break
				}
				inChapter = append(inChapter, cue)
			}
			out.Outline = append(out.Outline, VideoSummarySection{
				Title:  ch.Title,
				At:     ch.From,
				Points: compactSubtitlePoints(inChapter, 3),
			})
		}
		lead := strings.Join(titles, "、")
		if len(cleanChapters) > 4 {
			lead += "等"
		}
		out.Summary = fmt.Sprintf("共 %d 个章节：%s。点击下方时间戳可快速跳转。", len(cleanChapters), lead)
		return out
	}

	// Subtitles only: group into 60-90 second timestamped sections.
	const (
		minWindow  = 60 * time.Second
		maxWindow  = 90 * time.Second
		softGap    = 4 * time.Second
		softMinWin = 45 * time.Second
	)
	var groups [][]SubtitleCue
	var cur []SubtitleCue
	for _, cue := range cleanCues {
		if len(cur) == 0 {
			cur = append(cur, cue)
			continue
		}
		winStart := cur[0].From
		prevEnd := cur[len(cur)-1].To
		if prevEnd < cur[len(cur)-1].From {
			prevEnd = cur[len(cur)-1].From
		}
		elapsed := cue.From - winStart
		gap := cue.From - prevEnd
		if elapsed >= maxWindow || (elapsed >= minWindow && len(cur) >= 3) || (elapsed >= softMinWin && gap >= softGap) {
			groups = append(groups, cur)
			cur = []SubtitleCue{cue}
			continue
		}
		cur = append(cur, cue)
	}
	if len(cur) > 0 {
		groups = append(groups, cur)
	}

	for i, grp := range groups {
		start := grp[0].From
		end := grp[len(grp)-1].To
		if end < grp[len(grp)-1].From {
			end = grp[len(grp)-1].From
		}
		title := fmt.Sprintf("分段 %d（%s - %s）", i+1, formatSummaryClock(start), formatSummaryClock(end))
		out.Outline = append(out.Outline, VideoSummarySection{
			Title:  title,
			At:     start,
			Points: compactSubtitlePoints(grp, 4),
		})
	}
	out.Summary = buildSubtitleOverview(cleanCues, 120)
	return out
}

func compactSubtitlePoints(cues []SubtitleCue, maxPoints int) []VideoSummaryPoint {
	if len(cues) == 0 || maxPoints <= 0 {
		return nil
	}
	if len(cues) <= maxPoints {
		pts := make([]VideoSummaryPoint, 0, len(cues))
		for _, c := range cues {
			pts = append(pts, VideoSummaryPoint{At: c.From, Content: c.Text})
		}
		return pts
	}
	chunkSize := (len(cues) + maxPoints - 1) / maxPoints
	pts := make([]VideoSummaryPoint, 0, maxPoints)
	for i := 0; i < len(cues); i += chunkSize {
		end := min(len(cues), i+chunkSize)
		var b strings.Builder
		for j := i; j < end; j++ {
			if j > i {
				b.WriteString(" ")
			}
			b.WriteString(cues[j].Text)
			if len([]rune(b.String())) >= 90 {
				break
			}
		}
		pts = append(pts, VideoSummaryPoint{
			At:      cues[i].From,
			Content: truncateRunes(strings.TrimSpace(b.String()), 96),
		})
	}
	return pts
}

func buildSubtitleOverview(cues []SubtitleCue, maxRunes int) string {
	var b strings.Builder
	for i, cue := range cues {
		if i > 0 {
			b.WriteString(" ")
		}
		b.WriteString(cue.Text)
		if len([]rune(b.String())) >= maxRunes {
			break
		}
	}
	return truncateRunes(strings.TrimSpace(b.String()), maxRunes)
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return strings.TrimSpace(string(r[:maxRunes])) + "…"
}

func formatSummaryClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalSec := int64(d / time.Second)
	h := totalSec / 3600
	m := (totalSec % 3600) / 60
	s := totalSec % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

// FormatVideoSummaryMarkdown formats s as copyable Markdown with timestamps.
func FormatVideoSummaryMarkdown(title string, s *VideoSummary) string {
	if s == nil || !s.HasContent() {
		return ""
	}
	var b strings.Builder
	if t := strings.TrimSpace(title); t != "" {
		b.WriteString("# ")
		b.WriteString(t)
		b.WriteString("\n\n")
	}
	if s.Summary != "" {
		b.WriteString(strings.TrimSpace(s.Summary))
		b.WriteString("\n")
	}
	writeSections := func(secs []VideoSummarySection) {
		for _, sec := range secs {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString("## [")
			b.WriteString(formatSummaryClock(sec.At))
			b.WriteString("] ")
			if sec.Title != "" {
				b.WriteString(sec.Title)
			} else {
				b.WriteString("要点")
			}
			b.WriteString("\n")
			for _, pt := range sec.Points {
				b.WriteString("- [")
				b.WriteString(formatSummaryClock(pt.At))
				b.WriteString("] ")
				b.WriteString(pt.Content)
				b.WriteString("\n")
			}
		}
	}
	writeSections(s.Outline)
	writeSections(s.Subtitle)
	return strings.TrimSpace(b.String())
}
