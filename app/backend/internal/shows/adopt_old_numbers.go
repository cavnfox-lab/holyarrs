package shows

import (
	"fmt"
	"maps"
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
	// checkListDateName: its air day and its episode name: close for a
	// special, agreeing (the name written another way) against its numbers.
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
// how it was found and how many signals agree on it, and why none was: a
// short reason key and the steps tried, in plain words.
type oldPlace struct {
	i       int
	rule    string
	signals int
	reason  string
	why     string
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
//     when no other regular episode aired within a day of it and none next
//     to it has no air day (alone), or the old app's episodes of that day
//     are the ones here one for one by their numbers and a name confirms
//     one of them (dayGroup): episodes a day apart, which a source may date
//     a day off, a day cannot tell apart; or its name confirms the episode
//     (episodeIndex.confirms), close though not the same.
//
// Its air day and a name that only one episode has, and that aired that
// day, place it too, though its numbers give another (the seasons are laid
// out apart), when the name agrees, not only is close. Otherwise, when its
// numbers and its air day, or its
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
		if title.plain != "" && x.confirms(title, i) {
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
	// Its air day and a name that only that episode has place it though
	// its numbers say otherwise (the seasons are laid out apart): the name
	// must then agree, not only be close.
	dated := slices.DeleteFunc(slices.Clone(day), func(i int) bool { return !slices.Contains(confirmed, i) })
	if len(dated) == 1 && len(confirmed) == 1 && x.eps[dated[0]].Season > 0 && (len(both) == 0 || both[0] == dated[0]) {
		switch {
		case len(both) == 1 && x.alone(both[0]):
			return oldPlace{i: both[0], rule: checkListNumberDate}
		case slices.Contains(number, dated[0]):
			return oldPlace{i: dated[0], rule: checkListNumberName}
		case x.agreesHere(title, dated[0]):
			return oldPlace{i: dated[0], rule: checkListDateName}
		}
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
// that day: no regular episode aired the day before or after (or beside
// them with no air day); the old app's episodes of that day are the ones
// here one for one by their numbers (two episodes shown back to back,
// say); no name of them is, exactly or closely, another episode's here;
// and names confirm a third of them, at least one (see nameSays).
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
	if len(here) < 2 || len(old) != len(here) || slices.ContainsFunc(here, x.undatedBeside) {
		return false
	}
	taken, confirmed := map[int]bool{}, 0
	for _, l := range old {
		hits := slices.DeleteFunc(x.numberHits(l), func(i int) bool { return !slices.Contains(here, i) })
		if len(hits) != 1 || taken[hits[0]] {
			return false
		}
		taken[hits[0]] = true
		against, good := x.nameSays(l, hits[0])
		if against {
			return false
		}
		if good {
			confirmed++
		}
	}
	return confirmed >= (len(old)+2)/3
}

// nameSays is what the old app's names for its episode l, its list's and
// those of the files it keeps l in, say of episode h here: that one of
// them is, exactly or closely, another episode's and not h's (against);
// or that one confirms h (good): the same or close, or stand-ins numbered
// as h on both sides ("Episode 3" for episode 3 there and here).
func (x *episodeIndex) nameSays(l library.OldEpisode, h int) (against, good bool) {
	n := x.eps[h].Number
	for k, raw := range append([]string{l.Title}, x.titles[[2]int{l.Season, l.Number}]...) {
		f := formOf(raw)
		if k == 0 {
			f = sourceForm(raw)
		}
		if hits := x.namedBy(f); slices.Contains(hits, h) {
			good = true
		} else if len(hits) > 0 {
			against = true
		}
		good = good || l.Number == n && standInNumber(raw) == n && standInNumber(x.eps[h].Name) == n
	}
	return against, good
}

// undatedBeside says a regular episode next to i, in season and episode
// order, has no air day: it may have aired within a day of i.
func (x *episodeIndex) undatedBeside(i int) bool {
	k := x.at[i]
	return k > 0 && x.eps[x.regular[k-1]].AirDay == "" || k >= 0 && k+1 < len(x.regular) && x.eps[x.regular[k+1]].AirDay == ""
}

// seasonsMatch is the regular seasons the old app lists one for one with
// the episodes here, so that its season and episode numbers decide there:
//   - as many episodes, the same numbers, each aired on the old app's air
//     day (where it aired or in UTC); one that differs or is missing
//     leaves the season out;
//   - no name of one of them, the old app's or its file's, is exactly or
//     closely the name of another episode here: a season in another
//     order, or with two episodes merged and a later one split, keeps its
//     count and days;
//   - when its air days do not tell its episodes apart (two or more on one
//     day, a whole season at once), names confirm a third of them, and at
//     least two (see nameSays). A season shifted by one or more episodes
//     breaks the name at every shifted place, so a third confirmed with
//     none against rules a shift out, and two keep one chance name from
//     deciding a short season; a season of distinct days is told in order
//     by its days alone.
//
// listed is every episode the old app lists, with a file or not.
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
		ok, confirmed, days := true, 0, map[string]int{}
		for _, o := range eps {
			hits := slices.DeleteFunc(slices.Clone(here[s]), func(i int) bool { return x.eps[i].Number != o.Number })
			if len(hits) != 1 {
				ok = false
				break
			}
			h := hits[0]
			if d := x.eps[h].AirDay; d == "" || d != o.AirDate && d != o.AirDateUTC {
				ok = false
				break
			}
			days[x.eps[h].AirDay]++
			against, good := x.nameSays(o, h)
			if against {
				ok = false
				break
			}
			if good {
				confirmed++
			}
		}
		apart := !slices.ContainsFunc(slices.Collect(maps.Values(days)), func(n int) bool { return n > 1 })
		out[s] = ok && (apart || confirmed >= max(2, (len(eps)+2)/3))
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

// alone says no other regular episode aired within a day of episode i,
// and none next to it has no air day, which could have.
func (x *episodeIndex) alone(i int) bool {
	at, err := time.Parse(time.DateOnly, x.eps[i].AirDay)
	if err != nil || x.undatedBeside(i) {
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
