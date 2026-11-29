package shows

import (
	"fmt"
	"slices"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// How the old app's list placed a file in a move; AdoptEpisodeFile.Check
// carries it, the weakest of its episodes' for a file of several.
const (
	// checkListID: TheTVDB's episode id, on both sides.
	checkListID = "list_id"
	// checkListName: the exact episode name.
	checkListName = "list_name"
	// checkListNumberDate: its numbers and its air day, the same episode.
	checkListNumberDate = "list_number_date"
	// checkListNumberName: its numbers and a close episode name.
	checkListNumberName = "list_number_name"
	// checkListDateName: a special's air day and a close episode name.
	checkListDateName = "list_date_name"
)

// listRules are the list's ways to place a file, the surest first.
var listRules = []string{checkListID, checkListName, checkListNumberDate, checkListNumberName, checkListDateName}

// oldPlace is the episode here the old app's episode is (i, -1 for none),
// how it was found, and why none was. conflict says its numbers and its
// air day, or its numbers and its name, point at different episodes.
type oldPlace struct {
	i        int
	rule     string
	why      string
	conflict bool
}

// byNumbersAndDay is the last way to find the old app's episode o here,
// when neither TheTVDB's id nor its exact name finds it. Two signals that
// do not lean on each other must pick the same one episode:
//   - its numbers: the old app's season and episode are the episode's, or
//     its running number is the episode's, or the episode's number in a
//     show whose source numbers episodes on across seasons;
//   - and its air day (where it aired, or in UTC) is exactly the episode's,
//     when no other episode aired within a day of it: episodes a day apart
//     or on one day, which a source may date a day off, a day cannot tell
//     apart; or its name confirms the episode (episodeIndex.agree), close
//     though not the same.
//
// When its numbers and its air day, or its numbers and its name, point at
// different episodes, none is taken and the two are counted as a
// conflict, as when more than one episode has its numbers and air day. A
// special is taken only by its air day and a close name together, as the
// sources number specials each their own way.
func (x *episodeIndex) byNumbersAndDay(o library.OldEpisode, title nameForm, label string) oldPlace {
	fail := func(conflict bool, format string, a ...any) oldPlace {
		return oldPlace{i: -1, conflict: conflict, why: "the old app has it as " + label + ", and " + fmt.Sprintf(format, a...)}
	}
	onDay := func(i int) bool {
		d := x.eps[i].AirDay
		return d != "" && (d == o.AirDate || d == o.AirDateUTC)
	}
	var day, confirmed []int
	for i := range x.eps {
		if onDay(i) {
			day = append(day, i)
		}
		if title.plain != "" && x.agree(title, i) {
			confirmed = append(confirmed, i)
		}
	}
	if o.Season == 0 {
		both := slices.DeleteFunc(slices.Clone(day), func(i int) bool { return !slices.Contains(confirmed, i) })
		if len(both) == 1 && len(confirmed) == 1 {
			return oldPlace{i: both[0], rule: checkListDateName}
		}
		return fail(false, "a special is placed only by its exact name, or by its air day and a close name together, which pick no one episode here")
	}
	continuous := x.continuous()
	var number, both []int
	for i, e := range x.eps {
		if e.Season == 0 {
			continue
		}
		if e.Season == o.Season && e.Number == o.Number || o.Absolute > 0 && (e.Absolute == o.Absolute || continuous && e.Number == o.Absolute) {
			number = append(number, i)
			if onDay(i) {
				both = append(both, i)
			}
		}
	}
	named := slices.DeleteFunc(slices.Clone(number), func(i int) bool { return !slices.Contains(confirmed, i) })
	switch {
	case len(number) == 0:
		return fail(false, "no episode here has those numbers")
	case len(day) > 0 && len(both) == 0:
		return fail(true, "here its numbers give %s while its air day gives %s", x.refs[number[0]].Label(), x.refs[day[0]].Label())
	case len(both) > 1:
		return fail(false, "more than one episode here has its numbers and its air day")
	case len(confirmed) > 0 && len(named) == 0:
		return fail(true, "here its numbers give %s while its name is close to %s", x.refs[number[0]].Label(), x.refs[confirmed[0]].Label())
	case len(both) == 1 && x.alone(both[0]):
		if len(confirmed) > 0 && !slices.Contains(confirmed, both[0]) {
			return fail(true, "here its numbers and air day give %s while its name is close to another episode", x.refs[both[0]].Label())
		}
		return oldPlace{i: both[0], rule: checkListNumberDate}
	case len(named) == 1 && (len(both) == 0 || both[0] == named[0]):
		return oldPlace{i: named[0], rule: checkListNumberName}
	}
	return fail(false, "neither its air day, which other episodes aired within a day of, nor its name confirms the episode its numbers give")
}

// continuous says the source numbers episodes on across seasons (One
// Piece on TMDB: season 2 starts at 62), not from 1 again in each: there
// are two regular seasons or more, each starting past the end of the one
// before.
func (x *episodeIndex) continuous() bool {
	lo, hi := map[int]int{}, map[int]int{}
	for _, e := range x.eps {
		if e.Season <= 0 {
			continue
		}
		if n, ok := lo[e.Season]; !ok || e.Number < n {
			lo[e.Season] = e.Number
		}
		hi[e.Season] = max(hi[e.Season], e.Number)
	}
	seasons := make([]int, 0, len(lo))
	for s := range lo {
		seasons = append(seasons, s)
	}
	slices.Sort(seasons)
	for k := 1; k < len(seasons); k++ {
		if lo[seasons[k]] <= hi[seasons[k-1]] {
			return false
		}
	}
	return len(seasons) > 1
}

// alone says no other episode aired within a day of episode i.
func (x *episodeIndex) alone(i int) bool {
	at, err := time.Parse(time.DateOnly, x.eps[i].AirDay)
	if err != nil {
		return false
	}
	for j, e := range x.eps {
		if j == i || e.AirDay == "" {
			continue
		}
		if t, err := time.Parse(time.DateOnly, e.AirDay); err == nil && t.Sub(at).Abs() <= 24*time.Hour {
			return false
		}
	}
	return true
}
