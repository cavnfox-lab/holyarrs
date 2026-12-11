package sources

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Settings in the what_to_pick group that hold the daily missing search
// back. Both are off at 0, the default, so the daily run searches as before.
const (
	// SettingUpgradeFloorMB is the free space, in MB, a Library disk must keep
	// for the daily missing search to look for better copies of what is on
	// it. Missing copies are still looked for, and a person's own searches
	// are never held back.
	SettingUpgradeFloorMB = "upgrade_search_min_free_mb"
	// SettingRetryDays is how many days the daily missing search waits before
	// it looks again for an Item it searched. An Item that came out since its
	// last search is looked for at once.
	SettingRetryDays = "missing_search_retry_days"

	// MaxUpgradeFloorMB matches the most the low-space warning takes.
	MaxUpgradeFloorMB = 1 << 24
	MaxRetryDays      = 365
)

// UpgradeFloor is the free space, in bytes, under which the daily missing
// search skips better copies on a Library disk; 0 is off.
func UpgradeFloor(ctx context.Context, db *sql.DB) int64 {
	n, err := strconv.Atoi(Setting(ctx, db, SettingUpgradeFloorMB))
	if err != nil || n <= 0 || n > MaxUpgradeFloorMB {
		return 0
	}
	return int64(n) << 20
}

// retryDays is the daily missing search's wait between two searches of one
// Item, in days; 0 is no wait.
func retryDays(ctx context.Context, db *sql.DB) int {
	n, err := strconv.Atoi(Setting(ctx, db, SettingRetryDays))
	if err != nil || n < 0 || n > MaxRetryDays {
		return 0
	}
	return n
}

// holdBack fills in what keeps the daily run from searching: the Library
// folders whose disk is under the upgrade floor, and the time before
// which an Item must have been searched to be searched again. Free space is
// read once a folder for the run. It returns the paused folders' paths.
func (s *Searcher) holdBack(ctx context.Context, db *sql.DB, f *missingFilter, now time.Time) ([]string, error) {
	if days := retryDays(ctx, db); days > 0 {
		f.SearchedBefore = database.FormatTime(now.AddDate(0, 0, -days))
		f.Now = database.FormatTime(now)
	}
	// No disk is read when the run looks for no better copies at all.
	floor := UpgradeFloor(ctx, db)
	if floor == 0 || !slices.Contains(f.States, string(mediafiles.SlotBetterWanted)) {
		return nil, nil
	}
	lfs, err := writtenFolders(ctx, db)
	if err != nil {
		return nil, err
	}
	free := s.FreeSpace
	if free == nil {
		free = importer.FreeSpace
	}
	read := map[string]int64{}
	var paused []string
	for _, lf := range lfs {
		n, ok := read[lf.path]
		if !ok {
			n = free(lf.path)
			read[lf.path] = n
		}
		// Unknown free space (-1) never pauses, as in the disk check.
		if n >= 0 && n < floor {
			f.NoUpgradeIn = append(f.NoUpgradeIn, lf.id)
			paused = append(paused, lf.path)
		}
	}
	return paused, nil
}

// dailyHoldBack is holdBack for the daily run (daily true): the filter it
// narrows, the upgrades it paused, and the Library folders whose seasons and
// albums are searched for missing copies only. Any other run is not held back.
func (s *Searcher) dailyHoldBack(ctx context.Context, db *sql.DB, f missingFilter, daily bool) (missingFilter, []string, map[int64]bool, error) {
	var paused []string
	if daily {
		var err error
		if paused, err = s.holdBack(ctx, db, &f, time.Now().UTC()); err != nil {
			return f, nil, nil, err
		}
	}
	noUpgrade := map[int64]bool{}
	for _, id := range f.NoUpgradeIn {
		noUpgrade[id] = true
	}
	return f, paused, noUpgrade, nil
}

// withPaused adds the upgrades the daily run paused to its result.
func withPaused(res map[string]any, paused []string) map[string]any {
	if len(paused) > 0 {
		res["upgrades_paused"] = paused
	}
	return res
}
