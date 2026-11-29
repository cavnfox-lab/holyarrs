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
	// checkListSeasonMatch: its season and episode, in a season the old app
	// lists one for one with the same air days (seasonsMatch).
	checkListSeasonMatch = "list_season_match"
	// checkListNumberDate: its numbers and its air day, the same episode.
	checkListNumberDate = "list_number_date"
	// checkListNumberName: its numbers and a close episode name.
	checkListNumberName = "list_number_name"
	// checkListDateName: a special's air day and a close episode name.
	checkListDateName = "list_date_name"
)

// listRules are the list's ways to place a file, the surest first.
var listRules = []string{checkListID, checkListName, checkListSeasonMatch, checkListNumberDate, checkListNumberName, checkListDateName}

// Why the old app's list placed no episode for a file, as counted in a
// dry run: not in the list, two files on one episode, a name several
// episodes have, no episode with its numbers, numbers and air day or name
// pointing at different episodes, more than one episode with its numbers
// and air day, nothing to confirm its numbers, a special.
const (
	unplacedUntracked   = "not_listed"
	unplacedShared      = "shared"
	unplacedSameName    = "same_name"
	unplacedNoNumbers   = "no_numbers"
	unplacedConflict    = "conflict"
	unplacedAmbiguous   = "ambiguous"
	unplacedUnconfirmed = "unconfirmed"
	unplacedSpecial     = "special"
)

// oldPlace is the episode here the old app's episode is (i, -1 for none),
// how it was found, and why none was: a short reason key and the steps
// tried, in plain words.
type oldPlace struct {
	i      int
	rule   string
	reason string
	why    string
}

// byNumbersAndDay is the last way to find the old app's episode o here,
// when neither TheTVDB's id, its exact name nor a season the old app lists
// one for one finds it. Two signals that do not lean on each other must
// pick the same one episode:
//   - its numbers: the old app's season and episode are the episode's, or
//     its running number is the episode's (the source's, or with none its
//     place among the regular episodes), or the episode's number in a
//     show whose source numbers episodes on across seasons;
//   - and its air day (where it aired, or in UTC) is exactly the episode's,
//     when no other regular episode aired within a day of it, or the old
//     app's episodes of that day are the ones here one for one by their
//     numbers (dayGroup): episodes a day apart, which a source may date a
//     day off, a day cannot tell apart; or its name confirms the episode
//     (episodeIndex.agree), close though not the same.
//
// Its air day and a close name that only one episode has, and that aired
// that day, place it too, though its numbers give another: the seasons
// are laid out apart. Otherwise, when its numbers and its air day, or its
// numbers and its name, point at different episodes, none is taken, as
// when more than one episode has its numbers and air day. A special is
// taken only by its air day and a close name together, as the sources
// number specials each their own way.
func (x *episodeIndex) byNumbersAndDay(o library.OldEpisode, title nameForm) oldPlace {
	fail := func(reason, format string, a ...any) oldPlace {
		return oldPlace{i: -1, reason: reason, why: fmt.Sprintf(format, a...)}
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
		return fail(unplacedSpecial, "a special goes only by its exact name, or by its air day and a close name together, and here these pick no one episode")
	}
	number := x.numberHits(o)
	both := slices.DeleteFunc(slices.Clone(number), func(i int) bool { return !onDay(i) })
	named := slices.DeleteFunc(slices.Clone(number), func(i int) bool { return !slices.Contains(confirmed, i) })
	// Its air day and a close name, which only that episode has, place it
	// though its numbers say otherwise: the seasons are laid out apart.
	dated := slices.DeleteFunc(slices.Clone(day), func(i int) bool { return !slices.Contains(confirmed, i) })
	if len(dated) == 1 && len(confirmed) == 1 && x.eps[dated[0]].Season > 0 && (len(both) == 0 || both[0] == dated[0]) {
		if len(both) == 1 && x.alone(both[0]) {
			return oldPlace{i: both[0], rule: checkListNumberDate}
		}
		if slices.Contains(number, dated[0]) {
			return oldPlace{i: dated[0], rule: checkListNumberName}
		}
		return oldPlace{i: dated[0], rule: checkListDateName}
	}
	labels := func(idx []int) string {
		out := ""
		for k, i := range idx {
			if k > 0 {
				out += " or "
			}
			out += x.refs[i].Label()
		}
		return out
	}
	switch {
	case len(number) == 0:
		return fail(unplacedNoNumbers, "no episode here has its numbers")
	case len(day) > 0 && len(both) == 0:
		return fail(unplacedConflict, "its numbers give %s but its air day gives %s", labels(number), labels(day))
	case len(both) > 1:
		return fail(unplacedAmbiguous, "%s all have its numbers and air day", labels(both))
	case len(confirmed) > 0 && len(named) == 0:
		return fail(unplacedConflict, "its numbers give %s but its name is close to %s", labels(number), labels(confirmed))
	case len(both) == 1 && (x.alone(both[0]) || x.dayGroup(o, both[0])):
		if len(confirmed) > 0 && !slices.Contains(confirmed, both[0]) {
			return fail(unplacedConflict, "its numbers and air day give %s but its name is close to %s", labels(both), labels(confirmed))
		}
		return oldPlace{i: both[0], rule: checkListNumberDate}
	case len(named) == 1 && (len(both) == 0 || both[0] == named[0]):
		return oldPlace{i: named[0], rule: checkListNumberName}
	case len(both) == 1:
		return fail(unplacedUnconfirmed, "its numbers and air day give %s, but other episodes aired within a day of it and no close name confirms it", labels(both))
	case o.AirDate == "" && o.AirDateUTC == "":
		return fail(unplacedUnconfirmed, "its numbers give %s, but it has no air day and no close name confirms it", labels(number))
	}
	return fail(unplacedUnconfirmed, "its numbers give %s, but no episode here aired on its air day and no close name confirms it", labels(number))
}

// numberHits is the regular episodes the old app's numbers for o give: its
// season and episode, its running number as the episode's (the source's,
// or with none its place among the regular episodes), or as its number in
// a show whose source numbers episodes on across seasons.
func (x *episodeIndex) numberHits(o library.OldEpisode) []int {
	continuous := x.continuous()
	var out []int
	for i, e := range x.eps {
		if e.Season > 0 && (e.Season == o.Season && e.Number == o.Number || o.Absolute > 0 && (x.place[i] == o.Absolute || continuous && e.Number == o.Absolute)) {
			out = append(out, i)
		}
	}
	return out
}

// dayGroup says episode c, which the old app's numbers for o give and
// which aired on o's air day, is told apart from the other episodes of
// that day: no regular episode aired the day before or after, and the old
// app's episodes of that day are the ones here one for one by their
// numbers (two episodes shown back to back, say).
func (x *episodeIndex) dayGroup(o library.OldEpisode, c int) bool {
	d := x.eps[c].AirDay
	at, err := time.Parse(time.DateOnly, d)
	if err != nil {
		return false
	}
	var here []int
	for i, e := range x.eps {
		if e.Season == 0 || e.AirDay == "" {
			continue
		}
		t, err := time.Parse(time.DateOnly, e.AirDay)
		switch {
		case err != nil:
		case e.AirDay == d:
			here = append(here, i)
		case t.Sub(at).Abs() <= 24*time.Hour:
			return false
		}
	}
	local := o.AirDate == d
	var old []library.OldEpisode
	for _, l := range x.listed {
		if l.Season > 0 && (local && l.AirDate == d || !local && l.AirDateUTC == d) {
			old = append(old, l)
		}
	}
	if len(here) < 2 || len(old) != len(here) {
		return false
	}
	taken := map[int]bool{}
	for _, l := range old {
		hits := slices.DeleteFunc(x.numberHits(l), func(i int) bool { return !slices.Contains(here, i) })
		if len(hits) != 1 || taken[hits[0]] {
			return false
		}
		taken[hits[0]] = true
	}
	return true
}

// seasonsMatch is the regular seasons the old app lists one for one with
// the episodes here: as many episodes, the same numbers, and each aired on
// the old app's air day (where it aired or in UTC), even when a whole
// season came out on one day. One air day that differs, or is missing,
// leaves the season out. listed is every episode the old app lists, with a
// file or not.
func (x *episodeIndex) seasonsMatch(listed []library.OldEpisode) map[int]bool {
	old, here := map[int][]library.OldEpisode{}, map[int][]int{}
	for _, o := range listed {
		if o.Season > 0 {
			old[o.Season] = append(old[o.Season], o)
		}
	}
	for i, e := range x.eps {
		if e.Season > 0 {
			here[e.Season] = append(here[e.Season], i)
		}
	}
	out := map[int]bool{}
	for s, eps := range old {
		if len(here[s]) != len(eps) {
			continue
		}
		out[s] = !slices.ContainsFunc(eps, func(o library.OldEpisode) bool {
			hits := slices.DeleteFunc(slices.Clone(here[s]), func(i int) bool { return x.eps[i].Number != o.Number })
			if len(hits) != 1 {
				return true
			}
			d := x.eps[hits[0]].AirDay
			return d == "" || d != o.AirDate && d != o.AirDateUTC
		})
	}
	return out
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

// alone says no other regular episode aired within a day of episode i.
func (x *episodeIndex) alone(i int) bool {
	at, err := time.Parse(time.DateOnly, x.eps[i].AirDay)
	if err != nil {
		return false
	}
	for j, e := range x.eps {
		if j == i || e.Season == 0 || e.AirDay == "" {
			continue
		}
		if t, err := time.Parse(time.DateOnly, e.AirDay); err == nil && t.Sub(at).Abs() <= 24*time.Hour {
			return false
		}
	}
	return true
}
