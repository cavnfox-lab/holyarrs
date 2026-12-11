package sources

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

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

// trustedFillSlots adds to a show's looking Slots one Slot not out yet for each
// Version that has none looking and is not look-only, so the feed judges a
// trusted release for that copy too. fillOnly marks the Slots it added.
func trustedFillSlots(ctx context.Context, db *sql.DB, titleID int64, slots []mediafiles.Slot) ([]mediafiles.Slot, map[int64]bool, error) {
	fillOnly := map[int64]bool{}
	waiting, err := mediafiles.LookingSlotsOfTitle(ctx, db, titleID, [3]string{string(mediafiles.SlotNotOutYet), string(mediafiles.SlotNotOutYet), string(mediafiles.SlotNotOutYet)})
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
