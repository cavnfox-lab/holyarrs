package mediafiles

import (
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// Numbering is how a group of files counts episodes after a season's name.
type Numbering int

const (
	NumberingUnsure    Numbering = iota
	NumberingBySeason            // from 1 in each season
	NumberingByRunning           // by the show's running numbers
)

// ParseForShow reads the name of a file of one show whose episodes eps are
// known. It is releasename.Parse, except that a season given by its name
// ("Show Rising - 03") is read as that season when that gives episodes the
// season has. What the name says by itself comes first: an air day, a season
// number with that episode in it, or a name that is the show's own or another
// show's, one of others.
//
// The number after a season's name can also be a running number. by says which
// it is (see NumberingOf). When unsure, it is left as it stands if the season
// has an episode with that running number too.
func ParseForShow(name string, h releasename.Hints, show TitleRef, others []TitleRef, order string, eps []EpisodeRef, by Numbering) releasename.Result {
	r := readForShow(name, h, show, others, order, eps)
	if len(r.found) == 0 || by == NumberingByRunning || by == NumberingUnsure && slices.ContainsFunc(r.running, func(e EpisodeRef) bool { return e.Season == r.found[0].Season }) {
		return r.plain
	}
	return r.read
}

// NumberingOf works out how the files of one download or folder count, from
// all their names. A file that can only be a running number settles it. Else
// wanted, the episodes the download was grabbed for, decides. A running number
// from outside the season ("Show Rising - 01") speaks for running numbers when
// that episode is wanted, and for the season when only the season's is. Failing
// that, the reading that gives wanted episodes is the right one, and running
// numbers when files disagree. With wanted nil, or when it does not tell, it
// is unsure.
func NumberingOf(names []string, show TitleRef, others []TitleRef, order string, eps []EpisodeRef, wanted func(itemID int64) bool) Numbering {
	if len(show.SeasonNames) == 0 {
		return NumberingUnsure
	}
	all := func(es []EpisodeRef) bool {
		return len(es) > 0 && !slices.ContainsFunc(es, func(e EpisodeRef) bool { return !wanted(e.ItemID) })
	}
	by, outside := NumberingUnsure, false
	for _, name := range names {
		r := readForShow(name, releasename.Hints{}, show, others, order, eps)
		if len(r.found) == 0 {
			if r.running != nil {
				return NumberingByRunning
			}
			continue
		}
		if wanted == nil {
			continue
		}
		season, running := all(r.found), all(r.running)
		switch out := r.running != nil && r.running[0].Season != r.found[0].Season; {
		case out && running:
			return NumberingByRunning
		case out && season:
			outside = true
		case running && !season:
			by = NumberingByRunning
		case season && !running && by == NumberingUnsure:
			by = NumberingBySeason
		}
	}
	if outside {
		return NumberingBySeason
	}
	return by
}

// showReading is a file name read as it stands (plain) and with its season
// given by name (read). found is the season's episodes read gives, nil when
// that reading does not hold. running is the show's episodes with its numbers
// as running numbers, nil when they are not all such numbers, are the same
// episodes, or the name gives no season by name.
type showReading struct {
	plain, read    releasename.Result
	found, running []EpisodeRef
}

func readForShow(name string, h releasename.Hints, show TitleRef, others []TitleRef, order string, eps []EpisodeRef) showReading {
	h.Show, show.Kind = true, "show"
	r := showReading{plain: releasename.Parse(name, h)}
	if len(show.SeasonNames) == 0 || r.plain.Kind.Value == releasename.KindDaily || MatchTitle(r.plain, others).Title != nil {
		return r
	}
	sh := r.plain.Show
	if sh == nil && r.plain.Year.Value > 0 {
		return r // "Show Rising 2 (2021)" may well be a movie
	}
	// "Show Rising E05" gives no season: the plain reading only takes it for
	// the first.
	given := sh != nil && len(sh.Seasons) > 0
	if given && slices.Equal(sh.Seasons, []int{1}) {
		bare := h
		bare.Show = false
		given = releasename.Parse(name, bare).Show != nil
	}
	if !given && MatchTitle(r.plain, []TitleRef{{Name: show.Name, Kind: "show"}}).Title != nil {
		return r
	}
	if given {
		// Only S01 is ever a stand-in for the season named: groups start again
		// from it. Any other season is meant, also one the show does not have yet.
		if sh.Special || !slices.Equal(sh.Seasons, []int{1}) {
			return r
		}
		if found, _ := MatchEpisodes(r.plain, order, eps); len(found) > 0 {
			return r
		}
	}
	read, ok := readNamedSeason(name, h, []TitleRef{show})
	if !ok || isPack(read) || len(read.Show.Seasons) != 1 || len(read.Show.Episodes) == 0 {
		return r
	}
	// Both readings must agree on the numbers: "Show Rising 2 - 05" is not
	// episodes 2 to 5.
	if sh != nil && !slices.Equal(slices.Concat(sh.Episodes, sh.Absolute), read.Show.Episodes) {
		return r
	}
	r.read = read
	season := read.Show.Seasons[0]
	if found, _ := MatchEpisodes(read, order, eps); len(found) == len(read.Show.Episodes) && !slices.ContainsFunc(found, func(e EpisodeRef) bool {
		// Release names that count this season another way (AltEpisode) could
		// mean either count. Another number for the season alone changes nothing.
		// An episode found by its title alone says nothing about the number.
		_, n := e.Named()
		return e.Season != season || n != e.Episode || !slices.Contains(read.Show.Episodes, n)
	}) {
		r.found = found
	}
	if given {
		return r
	}
	if running := runningNumbers(read.Show.Episodes, eps); !slices.Equal(running, r.found) {
		r.running = running
	}
	return r
}

// runningNumbers is the regular episodes that have the running numbers nums,
// nil unless all do. Where the details source gives no running number, it is
// counted by place.
func runningNumbers(nums []int, eps []EpisodeRef) []EpisodeRef {
	inSeason := map[int]int{}
	for _, e := range eps {
		inSeason[e.Season]++
	}
	running := func(e EpisodeRef) int {
		if e.Absolute > 0 {
			return e.Absolute
		}
		n := e.Episode
		for season, count := range inSeason {
			if season > 0 && season < e.Season {
				n += count
			}
		}
		return n
	}
	var out []EpisodeRef
	for _, n := range nums {
		i := slices.IndexFunc(eps, func(e EpisodeRef) bool { return e.Season > 0 && running(e) == n })
		if i < 0 {
			return nil
		}
		out = append(out, eps[i])
	}
	return out
}
