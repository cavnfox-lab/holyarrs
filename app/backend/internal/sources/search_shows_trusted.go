package sources

import (
	"fmt"
	"slices"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Homelab fork: the episodes a trusted Source's release may fill before
// their air date, in a season that has started.

// unaired says the episode's Slot is kept up to date and waits for its air date.
func (e *epSlot) unaired() bool {
	return e != nil && e.sl != nil && e.kept && !e.soon && !e.placeholder && e.sl.State == mediafiles.SlotNotOutYet
}

// startedSeasons are the seasons with an episode whose air date has passed (not one airing within a day).
func (set showSet) startedSeasons() map[int]bool {
	now, started := time.Now(), map[int]bool{}
	for _, e := range set.eps {
		if e.it.AirDate != nil && !e.it.AirDate.After(now) {
			started[e.ref.Season] = true
		}
	}
	return started
}

// hasUnaired says some kept Slot waits for its air date in a regular season that has started: the
// Slots a trusted Source's release may fill.
func (set showSet) hasUnaired() bool {
	started := set.startedSeasons()
	for i := range set.eps {
		if e := &set.eps[i]; e.unaired() && e.ref.Season > 0 && started[e.ref.Season] {
			return true
		}
	}
	return false
}

// opensUnaired says a trusted release holds only episodes of seasons that have started (an episode
// aired, so not a premiere, a special or a season not begun), so its unaired episodes count as out.
func (set showSet) opensUnaired(rel mediafiles.ReleaseFacts, covered []*epSlot) bool {
	if !rel.Trusted || len(covered) == 0 {
		return false
	}
	started := set.startedSeasons()
	for _, e := range covered {
		if e == nil || e.ref.Season <= 0 || !started[e.ref.Season] {
			return false
		}
	}
	return true
}

// openDetail says which unaired episodes a trusted release brings in.
func openDetail(covered []*epSlot) string {
	var un []*epSlot
	for _, e := range covered {
		if e.unaired() {
			un = append(un, e)
		}
	}
	if len(un) == 0 {
		return "every episode it holds has aired"
	}
	slices.SortStableFunc(un, func(a, b *epSlot) int {
		if a.ref.Season != b.ref.Season {
			return a.ref.Season - b.ref.Season
		}
		return a.ref.Episode - b.ref.Episode
	})
	first, last := un[0], un[len(un)-1]
	span := first.ref.Label()
	if len(un) > 1 {
		span += "–" + last.ref.Label()
	}
	return fmt.Sprintf("season %d has started; a trusted Source has %s", first.ref.Season, span)
}
