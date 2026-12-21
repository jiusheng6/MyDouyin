package plugin

import "strings"

func cloneNoteUsers(in []NoteUser) []NoteUser {
	if len(in) == 0 {
		return nil
	}
	out := make([]NoteUser, len(in))
	for i, u := range in {
		out[i] = NoteUser{ID: strings.Clone(u.ID), Name: strings.Clone(u.Name), Token: strings.Clone(u.Token)}
	}
	return out
}

func cloneStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.Clone(s)
	}
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[strings.Clone(k)] = strings.Clone(v)
	}
	return out
}

func cloneFilterOptions(in []FilterOption) []FilterOption {
	if len(in) == 0 {
		return nil
	}
	out := make([]FilterOption, len(in))
	for i, o := range in {
		out[i] = FilterOption{
			Value: strings.Clone(o.Value),
			Label: strings.Clone(o.Label),
		}
	}
	return out
}

func cloneFilterGroups(in []FilterGroup) []FilterGroup {
	if len(in) == 0 {
		return nil
	}
	out := make([]FilterGroup, len(in))
	for i, g := range in {
		out[i] = FilterGroup{
			Key:     strings.Clone(g.Key),
			Label:   strings.Clone(g.Label),
			Options: cloneFilterOptions(g.Options),
		}
	}
	return out
}

func cloneChannelSpecs(in []ChannelSpec) []ChannelSpec {
	if len(in) == 0 {
		return nil
	}
	out := make([]ChannelSpec, len(in))
	for i, ch := range in {
		out[i] = ChannelSpec{
			ID:      strings.Clone(ch.ID),
			Title:   strings.Clone(ch.Title),
			Kind:    strings.Clone(ch.Kind),
			Filters: cloneFilterGroups(ch.Filters),
		}
	}
	return out
}

func cloneGalleryImages(in []GalleryImage) []GalleryImage {
	if len(in) == 0 {
		return nil
	}
	var out []GalleryImage
	for _, img := range in {
		if url := strings.TrimSpace(img.URL); url != "" {
			img.URL = strings.Clone(url)
			out = append(out, img)
		}
	}
	return out
}

func clonePostTranslation(in *PostTranslation) *PostTranslation {
	if in == nil {
		return nil
	}
	return &PostTranslation{
		Text:       strings.Clone(in.Text),
		SourceLang: strings.Clone(in.SourceLang),
		Provider:   strings.Clone(in.Provider),
	}
}

func cloneLinkCard(in *LinkCard) *LinkCard {
	if in == nil {
		return nil
	}
	return &LinkCard{
		Kind:        strings.Clone(in.Kind),
		URL:         strings.Clone(in.URL),
		Domain:      strings.Clone(in.Domain),
		Title:       strings.Clone(in.Title),
		Description: strings.Clone(in.Description),
		ImageURL:    strings.Clone(in.ImageURL),
		ImageAspect: in.ImageAspect,
	}
}

func cloneQuotedPost(in *QuotedPost) *QuotedPost {
	if in == nil {
		return nil
	}
	out := *in
	for _, s := range []*string{
		&out.ID, &out.AuthorID, &out.AuthorToken, &out.AuthorName,
		&out.AuthorHandle, &out.AuthorAvatar, &out.AuthorVerified,
		&out.TimeText, &out.Text, &out.PosterURL,
	} {
		*s = strings.Clone(*s)
	}
	out.Translation = clonePostTranslation(in.Translation)
	return &out
}

func cloneUserProfile(in UserProfile) UserProfile {
	out := in
	for _, s := range []*string{
		&out.ID, &out.Name, &out.Avatar, &out.Banner,
		&out.RedID, &out.Verified, &out.Location, &out.Desc,
	} {
		*s = strings.Clone(*s)
	}
	out.BioTranslation = clonePostTranslation(in.BioTranslation)
	return out
}

// cloneCatalogCard starts from a copy of c, so a field added to CatalogCard
// is carried over even before it is listed here; the strings and slices are
// then detached from the script runtime's memory.
func cloneCatalogCard(c CatalogCard) CatalogCard {
	out := c
	for _, s := range []*string{&out.ID, &out.WorkID, &out.Title, &out.ContentKind, &out.Area, &out.Language,
		&out.PosterURL, &out.BackdropURL, &out.Remarks, &out.Description, &out.Score, &out.AvatarURL,
		&out.AuthorID, &out.AuthorToken, &out.AuthorHandle, &out.AuthorVerified, &out.RepostedBy, &out.TimeText} {
		*s = strings.Clone(*s)
	}
	out.Genres = cloneStringSlice(c.Genres)
	out.Actors = cloneStringSlice(c.Actors)
	out.Directors = cloneStringSlice(c.Directors)
	out.Media = cloneGalleryImages(c.Media)
	out.Social = cloneNoteSocial(c.Social)
	out.Quoted = cloneQuotedPost(c.Quoted)
	out.LinkCard = cloneLinkCard(c.LinkCard)
	out.Translation = clonePostTranslation(c.Translation)
	return out
}

func cloneCatalogCards(in []CatalogCard) []CatalogCard {
	if in == nil {
		return nil
	}
	out := make([]CatalogCard, len(in))
	for i, c := range in {
		out[i] = cloneCatalogCard(c)
	}
	return out
}

func cloneHomeFeed(hf HomeFeed) HomeFeed {
	var secs []FeedSection
	if hf.Sections != nil {
		secs = make([]FeedSection, len(hf.Sections))
		for i, s := range hf.Sections {
			secs[i] = FeedSection{
				ID:       strings.Clone(s.ID),
				Type:     strings.Clone(s.Type),
				Title:    strings.Clone(s.Title),
				Subtitle: strings.Clone(s.Subtitle),
				More:     strings.Clone(s.More),
				Cards:    cloneCatalogCards(s.Cards),
			}
		}
	}
	return HomeFeed{
		Sections:   secs,
		NextCursor: strings.Clone(hf.NextCursor),
		HasMore:    hf.HasMore,
	}
}

func cloneBrowsePage(bp BrowsePage) BrowsePage {
	return BrowsePage{
		Cards:   cloneCatalogCards(bp.Cards),
		Page:    bp.Page,
		HasMore: bp.HasMore,
	}
}

func cloneSuggestions(in []Suggestion) []Suggestion {
	if in == nil {
		return nil
	}
	out := make([]Suggestion, len(in))
	for i, s := range in {
		out[i] = Suggestion{
			Label:     strings.Clone(s.Label),
			Subtitle:  strings.Clone(s.Subtitle),
			VariantID: strings.Clone(s.VariantID),
			Playable:  s.Playable,
		}
	}
	return out
}

func clonePlaybackEntry(e PlaybackEntry) PlaybackEntry {
	return PlaybackEntry{
		EpisodeID:       strings.Clone(e.EpisodeID),
		Token:           strings.Clone(e.Token),
		DisplayName:     strings.Clone(e.DisplayName),
		EpisodeNumber:   e.EpisodeNumber,
		ProviderID:      strings.Clone(e.ProviderID),
		PlayFrom:        strings.Clone(e.PlayFrom),
		ResolveRequired: e.ResolveRequired,
	}
}

func cloneShortDramaFeed(sf ShortDramaFeed) ShortDramaFeed {
	var items []ShortDramaItem
	if sf.Items != nil {
		items = make([]ShortDramaItem, len(sf.Items))
		for i, it := range sf.Items {
			items[i] = ShortDramaItem{
				Card:  cloneCatalogCard(it.Card),
				Entry: clonePlaybackEntry(it.Entry),
			}
		}
	}
	return ShortDramaFeed{
		Items:      items,
		NextCursor: strings.Clone(sf.NextCursor),
		HasMore:    sf.HasMore,
	}
}

func cloneCalendarDays(in []CalendarDay) []CalendarDay {
	if in == nil {
		return nil
	}
	out := make([]CalendarDay, len(in))
	for i, d := range in {
		out[i] = CalendarDay{
			Day:   strings.Clone(d.Day),
			Label: strings.Clone(d.Label),
			Cards: cloneCatalogCards(d.Cards),
		}
	}
	return out
}

func cloneWorkDetail(wd WorkDetail) WorkDetail {
	images := cloneGalleryImages(wd.Images)
	var vars []SeasonVariant
	if wd.Variants != nil {
		vars = make([]SeasonVariant, len(wd.Variants))
		for i, v := range wd.Variants {
			vars[i] = SeasonVariant{
				ID:      strings.Clone(v.ID),
				Title:   strings.Clone(v.Title),
				Season:  strings.Clone(v.Season),
				Remarks: strings.Clone(v.Remarks),
			}
		}
	}
	return WorkDetail{
		Card:                cloneCatalogCard(wd.Card),
		Images:              images,
		Description:         strings.Clone(wd.Description),
		Translation:         clonePostTranslation(wd.Translation),
		CurrentEpisodeCount: wd.CurrentEpisodeCount,
		TotalEpisodeCount:   wd.TotalEpisodeCount,
		EpisodeProgressText: strings.Clone(wd.EpisodeProgressText),
		Variants:            vars,
		Social:              cloneNoteSocial(wd.Social),
	}
}

func cloneNoteSocial(in *NoteSocial) *NoteSocial {
	if in == nil {
		return nil
	}
	out := *in
	for _, s := range []*string{&out.AuthorID, &out.AuthorName, &out.AuthorHandle, &out.AuthorAvatar, &out.AuthorVerified, &out.TimeText, &out.Location} {
		*s = strings.Clone(*s)
	}
	out.Tags = cloneStringSlice(in.Tags)
	out.AuthorToken = strings.Clone(in.AuthorToken)
	out.AtUsers = cloneNoteUsers(in.AtUsers)
	return &out
}

func cloneEpisodeItem(ep EpisodeItem) EpisodeItem {
	return EpisodeItem{
		ID:            strings.Clone(ep.ID),
		Number:        ep.Number,
		Track:         strings.Clone(ep.Track),
		Key:           strings.Clone(ep.Key),
		Title:         strings.Clone(ep.Title),
		Token:         strings.Clone(ep.Token),
		PlaybackCount: ep.PlaybackCount,
	}
}

func cloneEpisodeItems(in []EpisodeItem) []EpisodeItem {
	if in == nil {
		return nil
	}
	out := make([]EpisodeItem, len(in))
	for i, ep := range in {
		out[i] = cloneEpisodeItem(ep)
	}
	return out
}

func cloneEpisodePage(ep EpisodePage) EpisodePage {
	return EpisodePage{
		Episodes:   cloneEpisodeItems(ep.Episodes),
		Offset:     ep.Offset,
		Limit:      ep.Limit,
		TotalCount: ep.TotalCount,
		HasMore:    ep.HasMore,
	}
}

func cloneLineOption(lo LineOption) LineOption {
	return LineOption{
		ID:               strings.Clone(lo.ID),
		ProviderID:       strings.Clone(lo.ProviderID),
		Label:            strings.Clone(lo.Label),
		URL:              strings.Clone(lo.URL),
		URLKind:          strings.Clone(lo.URLKind),
		BackupURLs:       cloneStringSlice(lo.BackupURLs),
		ResolveRequired:  lo.ResolveRequired,
		PreferenceWeight: lo.PreferenceWeight,
		Quality:          strings.Clone(lo.Quality),
	}
}

func cloneLineOptions(in []LineOption) []LineOption {
	if in == nil {
		return nil
	}
	out := make([]LineOption, len(in))
	for i, lo := range in {
		out[i] = cloneLineOption(lo)
	}
	return out
}

func cloneEpisodeResolve(er EpisodeResolve) EpisodeResolve {
	return EpisodeResolve{
		EpisodeID:        strings.Clone(er.EpisodeID),
		EpisodeToken:     strings.Clone(er.EpisodeToken),
		DisplayName:      strings.Clone(er.DisplayName),
		EpisodeNumber:    er.EpisodeNumber,
		PrevEpisodeToken: strings.Clone(er.PrevEpisodeToken),
		NextEpisodeToken: strings.Clone(er.NextEpisodeToken),
		Lines:            cloneLineOptions(er.Lines),
	}
}

func cloneResolvedStream(rs ResolvedStream) ResolvedStream {
	return ResolvedStream{
		StreamURL:           strings.Clone(rs.StreamURL),
		URLKind:             strings.Clone(rs.URLKind),
		IsLive:              rs.IsLive,
		ProviderID:          strings.Clone(rs.ProviderID),
		Label:               strings.Clone(rs.Label),
		Headers:             cloneStringMap(rs.Headers),
		SniffContainerMagic: rs.SniffContainerMagic,
		EpisodeID:           strings.Clone(rs.EpisodeID),
		EpisodeToken:        strings.Clone(rs.EpisodeToken),
		DisplayName:         strings.Clone(rs.DisplayName),
		NextEpisodeToken:    strings.Clone(rs.NextEpisodeToken),
		Lines:               cloneLineOptions(rs.Lines),
	}
}

func cloneDanmakuItems(in []DanmakuItem) []DanmakuItem {
	if in == nil {
		return nil
	}
	out := make([]DanmakuItem, len(in))
	for i, d := range in {
		out[i] = DanmakuItem{
			TimeMs: d.TimeMs,
			Text:   strings.Clone(d.Text),
			Color:  d.Color,
			Mode:   d.Mode,
		}
	}
	return out
}

func cloneAISearchResult(res AISearchResult) AISearchResult {
	return AISearchResult{
		Answer: strings.Clone(res.Answer),
		Cards:  cloneCatalogCards(res.Cards),
	}
}

func cloneAuthInfo(ai AuthInfo) AuthInfo {
	return AuthInfo{
		SignedIn:  ai.SignedIn,
		IsGuest:   ai.IsGuest,
		UserID:    strings.Clone(ai.UserID),
		Nickname:  strings.Clone(ai.Nickname),
		Avatar:    strings.Clone(ai.Avatar),
		QuotaUsed: ai.QuotaUsed,
		QuotaMax:  ai.QuotaMax,
	}
}

func cloneCommentItem(in CommentItem) CommentItem {
	out := in
	for _, s := range []*string{
		&out.ID, &out.Author, &out.AuthorHandle, &out.AuthorVerified, &out.Avatar, &out.Text, &out.TimeText, &out.Location,
		&out.AuthorID, &out.AuthorToken, &out.ReplyCursor,
	} {
		*s = strings.Clone(*s)
	}
	out.Images = cloneStringSlice(in.Images)
	out.AtUsers = cloneNoteUsers(in.AtUsers)
	out.Translation = clonePostTranslation(in.Translation)
	out.Replies = cloneCommentReplyItems(in.Replies)
	return out
}

func cloneCommentReplyItems(in []CommentReplyItem) []CommentReplyItem {
	if in == nil {
		return nil
	}
	out := make([]CommentReplyItem, len(in))
	for i, r := range in {
		out[i] = CommentReplyItem{
			CommentItem: cloneCommentItem(r.CommentItem),
			ReplyTo:     strings.Clone(r.ReplyTo),
		}
	}
	return out
}

func cloneCommentsPage(in CommentsPage) CommentsPage {
	var comments []CommentItem
	if in.Comments != nil {
		comments = make([]CommentItem, len(in.Comments))
		for i, c := range in.Comments {
			comments[i] = cloneCommentItem(c)
		}
	}
	return CommentsPage{
		Comments:     comments,
		Cursor:       strings.Clone(in.Cursor),
		HasMore:      in.HasMore,
		RootID:       strings.Clone(in.RootID),
		Replies:      cloneCommentReplyItems(in.Replies),
		ReplyCursor:  strings.Clone(in.ReplyCursor),
		ReplyHasMore: in.ReplyHasMore,
	}
}

func cloneComicPage(in ComicPage) ComicPage {
	return ComicPage{
		Index:    in.Index,
		URL:      strings.Clone(in.URL),
		Width:    in.Width,
		Height:   in.Height,
		ImageKey: strings.Clone(in.ImageKey),
	}
}

func cloneComicPages(in []ComicPage) []ComicPage {
	if in == nil {
		return nil
	}
	out := make([]ComicPage, len(in))
	for i, p := range in {
		out[i] = cloneComicPage(p)
	}
	return out
}

func cloneComicChapter(in ComicChapter) ComicChapter {
	return ComicChapter{
		BookID:    strings.Clone(in.BookID),
		BookTitle: strings.Clone(in.BookTitle),
		ChapterID: strings.Clone(in.ChapterID),
		Title:     strings.Clone(in.Title),
		Index:     in.Index,
		Total:     in.Total,
		PrevID:    strings.Clone(in.PrevID),
		NextID:    strings.Clone(in.NextID),
		PageIndex: in.PageIndex,
		Pages:     cloneComicPages(in.Pages),
	}
}
