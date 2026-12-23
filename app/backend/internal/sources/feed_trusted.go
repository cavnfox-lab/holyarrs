package sources

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// SettingTrustedSources lists the Source ids whose Releases skip the early-release refusal and, for a show, the air-date gate of a season that has started. Comma-separated.
const SettingTrustedSources = "trusted_sources"

// TrustedSources reads the Source ids a person trusts (see SettingTrustedSources).
func TrustedSources(ctx context.Context, db *sql.DB) map[int64]bool {
	out := map[int64]bool{}
	for _, f := range strings.Split(Setting(ctx, db, SettingTrustedSources), ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(f), 10, 64); err == nil && n > 0 {
			out[n] = true
		}
	}
	return out
}

// unairedShows lists the shows with Slots waiting for their air date, when a trusted Source is set (else none, so the feed costs no more).
func (s *Searcher) unairedShows(ctx context.Context) ([]mediafiles.Title, error) {
	if len(TrustedSources(ctx, s.Store.Read())) == 0 {
		return nil, nil
	}
	return mediafiles.TitlesWithUnaired(ctx, s.Store.Read())
}

// unairedShowIDs is unairedShows as a set of Title ids.
func (s *Searcher) unairedShowIDs(ctx context.Context) (map[int64]bool, error) {
	ts, err := s.unairedShows(ctx)
	out := make(map[int64]bool, len(ts))
	for _, t := range ts {
		out[t.ID] = true
	}
	return out, err
}

// withUnairedTitles adds the shows with Slots waiting for their air date to
// the feed's wanted titles, and their Slots' rule tags to ruleTags.
func (s *Searcher) withUnairedTitles(ctx context.Context, titles []mediafiles.Title, ruleTags map[int64][]string) ([]mediafiles.Title, error) {
	unaired, err := s.unairedShows(ctx)
	if err != nil || len(unaired) == 0 {
		return titles, err
	}
	for _, t := range unaired {
		if !slices.ContainsFunc(titles, func(o mediafiles.Title) bool { return o.ID == t.ID }) {
			titles = append(titles, t)
		}
	}
	more, err := mediafiles.LookingRuleTags(ctx, s.Store.Read(), [3]string{string(mediafiles.SlotNotOutYet), string(mediafiles.SlotNotOutYet), string(mediafiles.SlotNotOutYet)}, "")
	for id, tags := range more {
		ruleTags[id] = append(ruleTags[id], tags...)
	}
	return titles, err
}

// trustedFillSlots adds to a show's looking Slots one Slot not out yet for each
// Version that has none looking and is not look-only, so the feed judges a
// trusted release for that copy too. fillOnly marks the Slots it added. A show
// with no Slot waiting for its air date (unaired false) keeps its Slots.
func trustedFillSlots(ctx context.Context, db *sql.DB, titleID int64, slots []mediafiles.Slot, unaired bool) ([]mediafiles.Slot, map[int64]bool, error) {
	fillOnly := map[int64]bool{}
	if !unaired {
		return slots, fillOnly, nil
	}
	waiting, err := mediafiles.LookingSlotsOfTitle(ctx, db, titleID, [3]string{string(mediafiles.SlotNotOutYet), string(mediafiles.SlotNotOutYet), string(mediafiles.SlotNotOutYet)}, "")
	if err != nil {
		return nil, nil, err
	}
	seen := map[int64]bool{}
	for _, sl := range slots {
		seen[sl.VersionID] = true
	}
	for _, sl := range waiting {
		if !seen[sl.VersionID] && !mediafiles.VersionLookOnly(ctx, db, sl.VersionID) {
			seen[sl.VersionID] = true
			fillOnly[sl.ID] = true
			slots = append(slots, sl)
		}
	}
	return slots, fillOnly, nil
}
