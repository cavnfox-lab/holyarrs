package shows

import (
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// seasonsDiffer is the leftover reason of a file the old app numbered by
// other seasons than the show here; oldListUnplaced of a file the old
// app's list has on episodes that are not each exactly one episode here.
const (
	seasonsDiffer   = "seasons_differ"
	oldListUnplaced = "old_list_unplaced"
)

// leftoverReason is the short key the app translates for why a found file
// fills no episode; slots is how many of its episodes have a Slot.
func leftoverReason(af library.AdoptEpisodeFile, slots int) string {
	switch {
	case len(af.Keys) > 0 && slots == len(af.Keys):
		return "episode_has_file"
	case len(af.Keys) > 0:
		return "episode_not_listed"
	case strings.Contains(af.Why, whyOtherLayout) || strings.Contains(af.Why, whyNumbersAlone):
		// Other files of its season are numbered another way (outvoted, shaky).
		return mediafiles.ReasonNumberedOtherwise
	case strings.Contains(af.Why, "no episode numbers"):
		return "no_episode_numbers"
	case strings.Contains(af.Why, "whole seasons"):
		return "whole_season"
	case strings.Contains(af.Why, "holds the same episode"):
		return "bigger_file_same_episode"
	case af.Check == checkDisagree && !strings.Contains(af.Why, "claims"):
		// Its episode name is another episode's, or close to one.
		return "name_disagrees"
	}
	return "episode_not_listed"
}
