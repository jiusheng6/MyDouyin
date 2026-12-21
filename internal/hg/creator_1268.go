package hg

import (
	"context"
	"strings"
)

const maxAuthorHydrateCandidates = 10

// sameAuthorName reports whether two Hongguo author strings refer to the same
// writer after stripping common prefixes and normalizing case/whitespace.
func sameAuthorName(a, b string) bool {
	na := strings.ToLower(parseAuthor(a))
	nb := strings.ToLower(parseAuthor(b))
	return na != "" && nb != "" && na == nb
}

// FetchAuthorWorks queries other dramas by series.Author (via PersonWorks when
// series.AuthorID is known, falling back to Search), deduplicates by ID, and
// filters out series.ID plus any IDs in excludeIDs. When Search returns hits
// without Author metadata, up to maxAuthorHydrateCandidates are batch-hydrated
// so non-matching search hits are excluded whenever upstream supplies Author.
func FetchAuthorWorks(ctx context.Context, svc Service, series Series, excludeIDs map[string]bool) ([]Series, error) {
	author := parseAuthor(series.Author)
	if svc == nil || author == "" {
		return nil, nil
	}

	var (
		raw        []Series
		fromPerson bool
		err        error
	)
	if uid := strings.TrimSpace(series.AuthorID); uid != "" {
		page, perr := svc.PersonWorks(ctx, uid, "")
		if perr == nil && len(page.Items) > 0 {
			raw = page.Items
			fromPerson = true
		} else {
			err = perr
		}
	}
	if len(raw) == 0 {
		page, serr := svc.Search(ctx, author, "", SearchAll)
		if serr != nil {
			if err != nil {
				return nil, err
			}
			return nil, serr
		}
		raw = page.Items
	}

	// Deduplicate and drop current series / excluded same-series entries.
	seen := make(map[string]bool, len(raw)+len(excludeIDs)+1)
	if series.ID != "" {
		seen[series.ID] = true
	}
	for id := range excludeIDs {
		if id != "" {
			seen[id] = true
		}
	}
	cands := make([]Series, 0, len(raw))
	for _, it := range raw {
		if it.ID == "" || seen[it.ID] {
			continue
		}
		seen[it.ID] = true
		cands = append(cands, it)
	}
	if len(cands) == 0 || fromPerson {
		return cands, nil
	}

	hasAuthorMeta := false
	for _, it := range cands {
		if parseAuthor(it.Author) != "" {
			hasAuthorMeta = true
			break
		}
	}
	if !hasAuthorMeta {
		limit := min(len(cands), maxAuthorHydrateCandidates)
		ids := make([]string, 0, limit)
		for i := range limit {
			ids = append(ids, cands[i].ID)
		}
		if details, derr := safeOptional(func() ([]Series, error) {
			return svc.GetSeriesBatch(ctx, ids)
		}); derr == nil && len(details) > 0 {
			byID := make(map[string]Series, len(details))
			for _, d := range details {
				if d.ID != "" {
					byID[d.ID] = d
				}
			}
			for i := range cands {
				if d, ok := byID[cands[i].ID]; ok {
					cands[i] = MergeRelatedSeries(cands[i], d)
					if parseAuthor(cands[i].Author) != "" {
						hasAuthorMeta = true
					}
				}
			}
		}
	}

	if !hasAuthorMeta {
		return cands, nil
	}
	matched := make([]Series, 0, len(cands))
	for _, it := range cands {
		if sameAuthorName(it.Author, author) {
			matched = append(matched, it)
		}
	}
	return matched, nil
}
