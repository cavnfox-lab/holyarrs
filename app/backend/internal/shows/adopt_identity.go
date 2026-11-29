package shows

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// A file in a show folder is tied to its episodes by the numbers in its
// name, then checked against the episode name Sonarr (and HolyArrs) write
// after them: "Show - S01E21 - 022 - Advance of the Fool [Bluray-1080p]".
// Two details sources can number one episode differently (specials, a
// double episode kept as one, a running number that counts a special), so
// numbers that fit an episode are not enough when the name in the file
// says it is another one.

// How a file's episodes were found; AdoptEpisodeFile.Check carries it.
const (
	// checkAgree: the episode name in the file name, or with no name its
	// running number, agrees with the episodes its numbers give.
	checkAgree = "agree"
	// checkNumber: by the numbers alone. The file name gives no episode
	// name, or one that no episode of the show has.
	checkNumber = "number"
	// checkByName: the numbers give another episode, or none, and the
	// episode name gives exactly one: the name placed the file.
	checkByName = "by_name"
	// checkDisagree: the numbers and the episode name give different
	// episodes and nothing settles which, so the file is left alone.
	checkDisagree = "disagree"
)

var (
	// reEpisodeToken is the episode part of one " - " piece of a file
	// name: S01E02, S01E01-E02, S01E01E02, S01E01-02, 1x02 or an air day.
	reEpisodeToken = regexp.MustCompile(`(?i)(?:^|[ ._])(?:s\d{1,4}(?:[ ._-]?e\d{1,4})+(?:[ ._-]*(?:s\d{1,4})?[ ._-]?e\d{1,4}|-\d{1,4})*|\d{1,2}x\d{1,4}(?:[-x]\d{1,4})*|\d{4}[-. ]\d{2}[-. ]\d{2})$`)
	// reRunningPiece is a piece that is only a running number or a range
	// of them ("022", "001-002").
	reRunningPiece = regexp.MustCompile(`^(\d{1,4})(?:-(\d{1,4}))?$`)
	// reTitleTags is where the release details start after an episode
	// name: a bracket, a parenthesis holding a resolution, source or codec,
	// or a quality written plainly ("Bluray-1080p", "1080p WEB", "SDTV").
	// With no name before it (Sonarr leaves an empty name out), it is all
	// there is.
	reTitleTags = regexp.MustCompile(`(?i)(?:\s*[\[{]|\s*\([^)]*\b(?:\d{3,4}p|4k|uhd|web|web-?dl|webrip|blu-?ray|bdrip|remux|hdtv|x26[45]|h\.?26[45]|hevc|avc)\b|(?:^|\s+)\d{3,4}p\b|(?:^|\s+)(?:hdtv|webdl|web-dl|webrip|bluray)-\d{3,4}p\b|(?:^|\s+)(?:sdtv|dvd|dvd-r|raw-hd|unknown)(?:\s+(?:proper|real|v\d))*\s*$).*$`)
	// rePartNumber is the part number Sonarr leaves off the names of a
	// two-part episode kept in one file: "Pilot (1)", "Pilot Part 1".
	rePartNumber = regexp.MustCompile(`(?i):?\s?(?:\(\d+\)|\b(?:part|pt\.?)\s?\d+)\s*$`)
	// rePlaceholder is an episode name that names no episode in letters
	// and digits: a stand-in a source uses before the real name is known.
	rePlaceholder = regexp.MustCompile(`^(?:tba|tbd|tbc|tobeannounced|untitled|episode\d*|ep\d+|folge\d+|\d+)$`)
)

// sonarrParts reads the running number and the episode name from a file
// name (no extension) laid out as Sonarr and HolyArrs name files:
// "<show> - <episode> - [<running number> - ]<name> <details>", or
// "<show> - <running number> - <name>". Scene names ("Show.S01E02.1080p")
// give neither: the words after their numbers are no name to trust.
func sonarrParts(base string) ([]int, string) {
	segs := strings.Split(base, " - ")
	token := func(s string) bool { return reEpisodeToken.MatchString(strings.TrimSpace(s)) }
	var abs []int
	i := slices.IndexFunc(segs, token)
	if i >= 0 {
		for i+1 < len(segs) && token(segs[i+1]) {
			i++
		}
		if i+1 < len(segs) {
			if a := runningPiece(segs[i+1]); a != nil {
				abs, i = a, i+1
			}
		}
	} else {
		for j := 1; j < len(segs) && i < 0; j++ {
			if a := runningPiece(segs[j]); a != nil {
				abs, i = a, j
			}
		}
		if i < 0 {
			return nil, ""
		}
	}
	rest := strings.Join(segs[i+1:], " - ")
	if loc := reTitleTags.FindStringIndex(rest); loc != nil {
		rest = rest[:loc[0]]
	}
	rest = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(rest), "-"))
	if rePlaceholder.MatchString(plainTitle(rest)) {
		rest = ""
	}
	return abs, rest
}

// fileTitle is the episode name a file name gives, "" when none.
func fileTitle(base string) string {
	_, t := sonarrParts(base)
	return t
}

// fileAbsolute is the running number a file name gives beside its season
// and episode ("S01E21 - 022"), or as its only number; nil when none.
func fileAbsolute(base string) []int {
	a, _ := sonarrParts(base)
	return a
}

func runningPiece(s string) []int {
	m := reRunningPiece.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return nil
	}
	a, _ := strconv.Atoi(m[1])
	b := a
	if m[2] != "" {
		b, _ = strconv.Atoi(m[2])
	}
	if a < 1 || b < a || b-a > 50 {
		return nil
	}
	out := []int{}
	for n := a; n <= b; n++ {
		out = append(out, n)
	}
	return out
}

// plainTitle is a name in letters and digits alone, in lower case.
func plainTitle(s string) string { return strings.ReplaceAll(releasename.CleanName(s), " ", "") }

// nameForm is an episode name as names are compared: plain, plain with a
// part number left off, whether it had one, and whether it was cut short
// with "...".
type nameForm struct {
	plain, base string
	part, cut   bool
}

func formOf(s string) nameForm {
	s = strings.TrimSpace(s)
	var f nameForm
	if c, ok := strings.CutSuffix(s, "..."); ok {
		s, f.cut = c, true
	} else if c, ok := strings.CutSuffix(s, "…"); ok {
		s, f.cut = c, true
	}
	f.plain = plainTitle(s)
	if rePlaceholder.MatchString(f.plain) {
		return nameForm{}
	}
	f.part = rePartNumber.MatchString(s)
	f.base = f.plain
	if f.part {
		f.base = plainTitle(rePartNumber.ReplaceAllString(s, ""))
	}
	return f
}

// agrees says the name f read from a file is the episode name e. Sonarr
// leaves the part number off a two-part episode it keeps in one file
// ("Pilot" for "Pilot (1)"), and a source may name such an episode
// without one, so one side's part number may be missing; two different
// part numbers never agree. A name cut short agrees with the start.
func (f nameForm) agrees(e nameForm) bool {
	switch {
	case f.plain == "" || e.plain == "":
		return false
	case f.plain == e.plain:
		return true
	case f.cut:
		return len(f.plain) >= 4 && strings.HasPrefix(e.plain, f.plain)
	case f.part != e.part:
		return f.base != "" && f.base == e.base
	}
	return false
}

// titleAgrees says the episode name read from a file names the episode
// called ep.
func titleAgrees(file, ep string) bool { return formOf(file).agrees(formOf(ep)) }

// splitTitles is the episode names a file name gives: one, or one for
// each episode of a multi-episode file ("Pilot (1) + Pilot (2)").
func splitTitles(t string) []nameForm {
	if t == "" {
		return nil
	}
	var out []nameForm
	for _, p := range strings.Split(t, " + ") {
		if f := formOf(p); f.plain != "" {
			out = append(out, f)
		}
	}
	return out
}

// episodeIndex is a show's episode list as the file matcher reads it.
type episodeIndex struct {
	eps   []metadata.Episode
	refs  []mediafiles.EpisodeRef // ItemID is the place in eps plus one
	names []nameForm
	// tvdb says the details source is TheTVDB, whose numbers Sonarr names
	// files by. absolute says its running numbers came from that source:
	// the ones HolyArrs counts by place (TMDB, TVmaze) are off by one after
	// any special the old app counted, so they place no file.
	tvdb, absolute bool
}

func newEpisodeIndex(sh metadata.Show) *episodeIndex {
	x := &episodeIndex{eps: sh.Episodes, refs: make([]mediafiles.EpisodeRef, len(sh.Episodes)), names: make([]nameForm, len(sh.Episodes)), tvdb: sh.Source == "tvdb"}
	for i, e := range sh.Episodes {
		x.refs[i] = mediafiles.EpisodeRef{ItemID: int64(i + 1), Season: e.Season, Episode: e.Number, Absolute: e.Absolute, AirDay: e.AirDay, AltSeason: e.AltSeason, AltEpisode: e.AltEpisode}
		x.names[i] = formOf(e.Name)
		x.absolute = x.absolute || (x.tvdb && e.Season > 0 && e.Absolute > 0)
	}
	return x
}

// fileMatch is what the matcher makes of one file: its episodes (places
// in the list), how they were found, and why there are none.
type fileMatch struct {
	idx   []int
	check string
	why   string
}

// matchFile finds the episodes of one file, in this order: its season and
// episode, in the source's numbers and in release-name numbers, keeping
// the one its episode name agrees with; its running number, only when the
// source gave running numbers; its air day; its episode name alone. Every
// episode of a multi-episode file must be found.
func (x *episodeIndex) matchFile(p releasename.Result, base, order string) fileMatch {
	n := p.Show
	found, why := mediafiles.MatchEpisodes(p, order, x.refs)
	abs, title := sonarrParts(strings.TrimSuffix(base, path.Ext(base)))
	titles := splitTitles(title)
	switch {
	case n.Conf == releasename.Guess:
		return fileMatch{why: why}
	case p.Kind.Value == releasename.KindDaily:
		return x.byAirDay(found, n.AirDate, titles, title, why)
	case p.Kind.Value == releasename.KindAbsolute:
		return x.byRunningNumber(n.Absolute, n.Special, titles, title, why)
	case len(n.Seasons) == 1 && len(n.Episodes) > 0:
		return x.bySeasonEpisode(n.Seasons[0], n.Episodes, abs, titles, title, why)
	}
	return fileMatch{why: why}
}

// every is, for each number, the first episode ok takes; nil when any
// number has none.
func (x *episodeIndex) every(nums []int, ok func(i, n int) bool) []int {
	out := make([]int, 0, len(nums))
	for _, n := range nums {
		i := 0
		for i < len(x.refs) && !ok(i, n) {
			i++
		}
		if i == len(x.refs) {
			return nil
		}
		out = append(out, i)
	}
	return out
}

func (x *episodeIndex) bySeasonEpisode(season int, nums, abs []int, titles []nameForm, title, why string) fileMatch {
	label := fmt.Sprintf("S%02dE%02d", season, nums[0])
	if len(nums) > 1 {
		label += fmt.Sprintf("-E%02d", nums[len(nums)-1])
	}
	stored := x.every(nums, func(i, n int) bool { return x.refs[i].Season == season && x.refs[i].Episode == n })
	named := x.every(nums, func(i, n int) bool { s, e := x.refs[i].Named(); return s == season && e == n })
	// With no name to go by, TheTVDB's own numbers come first: they are
	// the ones Sonarr named the files by. Otherwise release-name numbers
	// come first, as for a download.
	sets := [][]int{named, stored}
	if x.tvdb {
		sets = [][]int{stored, named}
	}
	sets = slices.CompactFunc(slices.DeleteFunc(sets, func(s []int) bool { return s == nil }), slices.Equal[[]int])
	m := x.settle(sets, titles, abs, season, len(nums), "number says "+label, title)
	if len(m.idx) == 0 && m.why == "" {
		m.why = why
		if title != "" {
			m.why = fmt.Sprintf("the show has no episode %s, and none is called %q", label, title)
		}
	}
	return x.specials(m, label)
}

func (x *episodeIndex) byRunningNumber(nums []int, special bool, titles []nameForm, title, why string) fileMatch {
	label := strconv.Itoa(nums[0])
	if len(nums) > 1 {
		label += "-" + strconv.Itoa(nums[len(nums)-1])
	}
	var sets [][]int
	if x.absolute {
		// A special takes a running number only when the name says it is
		// one: Sonarr's running numbers count some specials, HolyArrs' none.
		if set := x.every(nums, func(i, n int) bool { return x.eps[i].Absolute == n && (x.eps[i].Season > 0 || special) }); set != nil {
			sets = [][]int{set}
		}
	}
	m := x.settle(sets, titles, nil, -1, len(nums), "running number says "+label, title)
	if len(m.idx) > 0 || m.why != "" {
		return m
	}
	if !x.absolute {
		m.why = "the details source gives no running numbers, so running number " + label + " names no episode; place it by hand"
		return m
	}
	m.why = why
	for _, n := range nums {
		if i := slices.IndexFunc(x.eps, func(e metadata.Episode) bool { return e.Season == 0 && e.Absolute == n }); i >= 0 && !special {
			m.why = fmt.Sprintf("running number %d is the special %s here, and the file name does not say it is a special", n, x.refs[i].Label())
		}
	}
	return m
}

// byAirDay takes the episodes that aired on the day a daily name gives,
// found by MatchEpisodes.
func (x *episodeIndex) byAirDay(found []mediafiles.EpisodeRef, day string, titles []nameForm, title, why string) fileMatch {
	set := make([]int, 0, len(found))
	for _, r := range found {
		set = append(set, int(r.ItemID-1))
	}
	if len(set) == 0 {
		m := x.settle(nil, titles, nil, -1, 1, "air day says "+day, title)
		if len(m.idx) == 0 && m.why == "" {
			m.why = why
		}
		return m
	}
	// The air day places the file; its name only picks among the episodes
	// of that day.
	if len(set) > 1 && len(titles) > 0 {
		if same := slices.DeleteFunc(slices.Clone(set), func(i int) bool { return x.verdict([]int{i}, titles[:1]) != agrees }); len(same) > 0 {
			set = same
		}
	}
	if x.verdict(set, titles) == agrees {
		return fileMatch{idx: set, check: checkAgree}
	}
	return fileMatch{idx: set, check: checkNumber}
}

type verdict int

const (
	unchecked verdict = iota // no name in the file, or an episode with no name
	agrees
	disagrees
)

// verdict compares a file's episode names with the episodes set: one
// name for each, or one name for them all.
func (x *episodeIndex) verdict(set []int, titles []nameForm) verdict {
	if len(titles) == 0 {
		return unchecked
	}
	for _, i := range set {
		if x.names[i].plain == "" {
			return unchecked
		}
	}
	for j, i := range set {
		ok := false
		switch {
		case len(titles) == len(set):
			ok = titles[j].agrees(x.names[i])
		case len(titles) == 1:
			ok = titles[0].agrees(x.names[i])
		default:
			ok = slices.ContainsFunc(titles, func(t nameForm) bool { return t.agrees(x.names[i]) })
		}
		if !ok {
			return disagrees
		}
	}
	return agrees
}

// settle picks among the episode sets a file's numbers give, in order of
// trust: the first whose names agree with the file's episode name (or,
// with no name, whose running numbers agree with the file's). When every
// set has names and none agrees, the file's episode name decides alone,
// and it must name exactly one episode for each name. Else the numbers
// stand: a name that names no episode here is no sign the numbers are
// wrong, since names change after a file is named.
func (x *episodeIndex) settle(sets [][]int, titles []nameForm, abs []int, season, k int, says, title string) fileMatch {
	vs := make([]verdict, len(sets))
	for i, s := range sets {
		if vs[i] = x.verdict(s, titles); vs[i] == agrees {
			return fileMatch{idx: s, check: checkAgree}
		}
	}
	if len(titles) == 0 && x.absolute && len(abs) > 0 {
		for _, s := range sets {
			if slices.EqualFunc(s, abs, func(i, a int) bool { return x.eps[i].Absolute == a }) {
				return fileMatch{idx: s, check: checkAgree}
			}
		}
	}
	if len(titles) > 0 && !slices.Contains(vs, unchecked) {
		switch byName, many := x.byTitle(titles, k, season); {
		case byName != nil && slices.ContainsFunc(sets, func(s []int) bool { return slices.Equal(x.sorted(s), byName) }):
			// The names, read in another order, give the numbers' episodes.
			return fileMatch{idx: byName, check: checkAgree}
		case byName != nil:
			return fileMatch{idx: byName, check: checkByName}
		case many:
			return fileMatch{check: checkDisagree, why: fmt.Sprintf("%s, name says %q, and more than one episode has that name; place it by hand", says, title)}
		}
	}
	for i, s := range sets {
		if vs[i] != disagrees {
			return fileMatch{idx: s, check: checkNumber}
		}
	}
	if len(sets) > 0 {
		return fileMatch{idx: sets[0], check: checkNumber}
	}
	return fileMatch{}
}

// byTitle finds the episodes a file's episode names give, each name
// naming exactly one episode: the one named exactly, or the one in the
// file's own season, when the name fits several. One name for a
// multi-episode file may name all of them ("Pilot" for "Pilot (1)" and
// "Pilot (2)"); two names may name one episode a source keeps whole.
// many says a name fits more than one episode.
func (x *episodeIndex) byTitle(titles []nameForm, k, season int) ([]int, bool) {
	named := func(t nameForm) []int {
		var out []int
		for i := range x.names {
			if t.agrees(x.names[i]) {
				out = append(out, i)
			}
		}
		return out
	}
	if len(titles) == 1 && k > 1 {
		if all := named(titles[0]); len(all) == k {
			return all, false
		}
	}
	var out []int
	for _, t := range titles {
		hits := named(t)
		if len(hits) > 1 {
			if exact := slices.DeleteFunc(slices.Clone(hits), func(i int) bool { return x.names[i].plain != t.plain }); len(exact) == 1 {
				hits = exact
			} else if in := slices.DeleteFunc(slices.Clone(hits), func(i int) bool { return x.eps[i].Season != season }); len(in) == 1 {
				hits = in
			}
		}
		switch len(hits) {
		case 0:
			return nil, false
		case 1:
			if !slices.Contains(out, hits[0]) {
				out = append(out, hits[0])
			}
		default:
			return nil, true
		}
	}
	return x.sorted(out), false
}

// sorted is a copy of the episode places in season and episode order.
func (x *episodeIndex) sorted(idx []int) []int {
	out := slices.Clone(idx)
	slices.SortFunc(out, func(a, b int) int {
		return cmp.Or(cmp.Compare(x.eps[a].Season, x.eps[b].Season), cmp.Compare(x.eps[a].Number, x.eps[b].Number))
	})
	return out
}

// specials leaves alone a special its numbers alone placed, on a details
// source other than TheTVDB: sources number specials each their own way,
// and Sonarr named the file by TheTVDB's.
func (x *episodeIndex) specials(m fileMatch, label string) fileMatch {
	if x.tvdb || m.check == checkAgree || m.check == checkByName {
		return m
	}
	if slices.ContainsFunc(m.idx, func(i int) bool { return x.eps[i].Season == 0 }) {
		return fileMatch{why: label + " is a special, and specials are numbered differently on each details source: it is linked only when the episode name in the file agrees"}
	}
	return m
}

// claim gives each episode to one file and fills the files in: the
// biggest file first, but a file its name placed against its numbers
// after the others, so it never takes an episode a file's own numbers
// give. ms are the files' matches, in the same order.
func (x *episodeIndex) claim(files []library.AdoptEpisodeFile, ms []fileMatch) {
	order := make([]int, len(files))
	for i := range order {
		order[i] = i
	}
	rank := func(i int) int {
		if ms[i].check == checkByName {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(rank(a), rank(b)) })
	taken := map[[2]int]int{}
	for _, i := range order {
		m, f := ms[i], &files[i]
		f.Why = m.why
		if len(m.idx) == 0 {
			if m.check == checkDisagree {
				f.Check = m.check
			}
			continue
		}
		holder := -1
		for _, j := range m.idx {
			if h, ok := taken[[2]int{x.refs[j].Season, x.refs[j].Episode}]; ok {
				holder = h
				break
			}
		}
		if holder >= 0 {
			f.Why = "a bigger file in this folder holds the same episode"
			if holder > i {
				f.Why = "another file in this folder holds the same episode by its numbers"
			}
			if m.check == checkByName {
				f.Check = checkDisagree
			}
			continue
		}
		for _, j := range m.idx {
			r := x.refs[j]
			taken[[2]int{r.Season, r.Episode}] = i
			f.Keys = append(f.Keys, [2]int{r.Season, r.Episode})
			f.Episodes = append(f.Episodes, r.Label())
		}
		f.Check = m.check
	}
}
