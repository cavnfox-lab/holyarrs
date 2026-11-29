package shows

import (
	"cmp"
	"fmt"
	"maps"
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
	// checkNumber: by the numbers alone, as the file name, or the episode,
	// gives no name to check.
	checkNumber = "number"
	// checkByName: the numbers give another episode, or none, and the
	// episode name is exactly that of one episode: the name placed the file.
	checkByName = "by_name"
	// checkDisagree: the numbers and the episode name do not fit together.
	// The file is left alone, except on TheTVDB, whose numbers Sonarr named
	// it by, when its name is no episode's name: the numbers then stand.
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

// fileNames is the episode name a file name gives: whole, and split into
// one name for each episode of a multi-episode file ("Pilot (1) + Pilot
// (2)"). One episode may itself be called "Fire + Ice", so the whole name
// is kept too.
type fileNames struct {
	text  string
	whole nameForm
	parts []nameForm
}

func namesOf(t string) fileNames {
	n := fileNames{text: t, whole: formOf(t)}
	if n.whole.plain == "" {
		return fileNames{}
	}
	for _, p := range strings.Split(t, " + ") {
		if f := formOf(p); f.plain != "" {
			n.parts = append(n.parts, f)
		}
	}
	return n
}

func (n fileNames) any() bool { return n.whole.plain != "" }

// forCount is the names to set against k episodes: the parts, when there
// are no more of them than episodes, else the whole name.
func (n fileNames) forCount(k int) []nameForm {
	if len(n.parts) > 0 && len(n.parts) <= k {
		return n.parts
	}
	return []nameForm{n.whole}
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
	// clean is how far TheTVDB's running numbers run 1, 2, 3, ... over the
	// regular episodes in aired order. Past the first gap they count a
	// special HolyArrs lists apart, while a fansub file counts broadcasts,
	// so a running number past it alone places no file.
	clean int
}

func newEpisodeIndex(sh metadata.Show) *episodeIndex {
	x := &episodeIndex{eps: sh.Episodes, refs: make([]mediafiles.EpisodeRef, len(sh.Episodes)), names: make([]nameForm, len(sh.Episodes)), tvdb: sh.Source == "tvdb"}
	var regular []int
	for i, e := range sh.Episodes {
		x.refs[i] = mediafiles.EpisodeRef{ItemID: int64(i + 1), Season: e.Season, Episode: e.Number, Absolute: e.Absolute, AirDay: e.AirDay, AltSeason: e.AltSeason, AltEpisode: e.AltEpisode}
		x.names[i] = formOf(e.Name)
		x.absolute = x.absolute || (x.tvdb && e.Season > 0 && e.Absolute > 0)
		if e.Season > 0 {
			regular = append(regular, i)
		}
	}
	regular = x.sorted(regular)
	for x.clean < len(regular) && x.eps[regular[x.clean]].Absolute == x.clean+1 {
		x.clean++
	}
	return x
}

// fileMatch is what the matcher makes of one file: its episodes (places
// in the list), how they were found, why there are none, and the season
// its numbers name (numbered false when they name none).
type fileMatch struct {
	idx      []int
	check    string
	why      string
	season   int
	numbered bool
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
	names := namesOf(title)
	switch {
	case n.Conf == releasename.Guess:
		return fileMatch{why: why}
	case p.Kind.Value == releasename.KindDaily:
		return x.byAirDay(found, n.AirDate, names, why)
	case p.Kind.Value == releasename.KindAbsolute:
		return x.byRunningNumber(n.Absolute, n.Special, names, why)
	case len(n.Seasons) == 1 && len(n.Episodes) > 0:
		m := x.bySeasonEpisode(n.Seasons[0], n.Episodes, abs, names, why)
		m.season, m.numbered = n.Seasons[0], true
		return m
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

func (x *episodeIndex) bySeasonEpisode(season int, nums, abs []int, names fileNames, why string) fileMatch {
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
	m := x.settle(sets, names, abs, len(nums), true, "number says "+label)
	if len(m.idx) == 0 && m.why == "" {
		m.why = why
		if names.any() {
			m.why = fmt.Sprintf("the show has no episode %s, and none is called %q", label, names.text)
		}
	}
	return x.specials(m, label)
}

func (x *episodeIndex) byRunningNumber(nums []int, special bool, names fileNames, why string) fileMatch {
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
	past := slices.Max(nums) > x.clean
	m := x.settle(sets, names, nil, len(nums), !past, "running number says "+label)
	switch {
	case len(m.idx) > 0 || m.why != "":
	case !x.absolute:
		m.why = "the details source gives no running numbers, so running number " + label + " names no episode; place it by hand"
	case past:
		m.why = fmt.Sprintf("TheTVDB's running numbers skip one at or below %s for a special, so a file named only by running number %s may be another episode; place it by hand", label, label)
	default:
		m.why = why
	}
	return m
}

// byAirDay takes the episodes that aired on the day a daily name gives,
// found by MatchEpisodes. The day places the file; its name only picks
// among the episodes of that day, and a name that is another episode's,
// or no episode's, leaves it alone (on TheTVDB the second only counts).
func (x *episodeIndex) byAirDay(found []mediafiles.EpisodeRef, day string, names fileNames, why string) fileMatch {
	set := make([]int, 0, len(found))
	for _, r := range found {
		set = append(set, int(r.ItemID-1))
	}
	says := "air day says " + day
	if len(set) == 0 {
		m := x.settle(nil, names, nil, 1, false, says)
		if len(m.idx) == 0 && m.why == "" {
			m.why = why
		}
		return m
	}
	if !names.any() || slices.ContainsFunc(set, func(i int) bool { return x.names[i].plain == "" }) {
		return fileMatch{idx: set, check: checkNumber}
	}
	if same := slices.DeleteFunc(slices.Clone(set), func(i int) bool { return x.verdict([]int{i}, names) != agrees }); len(same) > 0 {
		return fileMatch{idx: same, check: checkAgree}
	}
	switch other, many := x.byTitle(names, 1); {
	case other != nil:
		return fileMatch{check: checkDisagree, why: fmt.Sprintf("%s, name says %q, which is %s here; place it by hand", says, names.text, x.refs[other[0]].Label())}
	case many:
		return fileMatch{check: checkDisagree, why: fmt.Sprintf("%s, name says %q, and more than one episode has that name; place it by hand", says, names.text)}
	case x.tvdb:
		return fileMatch{idx: set, check: checkDisagree}
	}
	return fileMatch{check: checkDisagree, why: fmt.Sprintf("%s, name says %q, which no episode here is called; place it by hand", says, names.text)}
}

type verdict int

const (
	unchecked verdict = iota // no name in the file, or an episode with no name
	agrees
	disagrees
)

// verdict compares a file's episode name with the episodes set: one name
// for each, one name for them all, or the whole name for one episode.
func (x *episodeIndex) verdict(set []int, names fileNames) verdict {
	if !names.any() || slices.ContainsFunc(set, func(i int) bool { return x.names[i].plain == "" }) {
		return unchecked
	}
	v := x.compare(set, names.forCount(len(set)))
	if v != agrees && x.compare(set, []nameForm{names.whole}) == agrees {
		return agrees
	}
	return v
}

func (x *episodeIndex) compare(set []int, titles []nameForm) verdict {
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
// set has names and none agrees, the name and the numbers contradict each
// other: the episode whose name is exactly the file's takes the file;
// else it is left alone, except that TheTVDB's numbers stand (counted as
// a disagreement) when the name is no episode's. With no name to check,
// the numbers stand when trusted.
func (x *episodeIndex) settle(sets [][]int, names fileNames, abs []int, k int, trusted bool, says string) fileMatch {
	vs := make([]verdict, len(sets))
	for i, s := range sets {
		if vs[i] = x.verdict(s, names); vs[i] == agrees {
			return fileMatch{idx: s, check: checkAgree}
		}
	}
	if !names.any() && x.absolute && len(abs) > 0 {
		for _, s := range sets {
			if slices.EqualFunc(s, abs, func(i, a int) bool { return x.eps[i].Absolute == a }) {
				return fileMatch{idx: s, check: checkAgree}
			}
		}
	}
	if names.any() && !slices.Contains(vs, unchecked) {
		switch byName, many := x.byTitle(names, k); {
		case byName != nil && slices.ContainsFunc(sets, func(s []int) bool { return slices.Equal(x.sorted(s), byName) }):
			// The names, read in another order, give the numbers' episodes.
			return fileMatch{idx: byName, check: checkAgree}
		case byName != nil:
			return fileMatch{idx: byName, check: checkByName}
		case many:
			return fileMatch{check: checkDisagree, why: fmt.Sprintf("%s, name says %q, and more than one episode has that name; place it by hand", says, names.text)}
		case len(sets) > 0 && x.tvdb && trusted:
			return fileMatch{idx: sets[0], check: checkDisagree}
		case len(sets) > 0:
			return fileMatch{check: checkDisagree, why: fmt.Sprintf("%s, name says %q, which no episode here is called; place it by hand", says, names.text)}
		}
		return fileMatch{}
	}
	if !trusted {
		return fileMatch{}
	}
	for i, s := range sets {
		if vs[i] != disagrees {
			return fileMatch{idx: s, check: checkNumber}
		}
	}
	return fileMatch{}
}

// byTitle finds the episodes a file's episode name places it on when its
// numbers do not: each name must be exactly one episode's name, with no
// part number or cut-short name read leniently, and the file must not
// get more episodes than it holds. many says a name is several episodes'.
func (x *episodeIndex) byTitle(names fileNames, k int) ([]int, bool) {
	try := func(titles []nameForm) ([]int, bool) {
		var out []int
		for _, t := range titles {
			if t.cut {
				return nil, false
			}
			var hits []int
			for i := range x.names {
				if x.names[i].plain != "" && x.names[i].plain == t.plain {
					hits = append(hits, i)
				}
			}
			switch {
			case len(hits) > 1:
				return nil, true
			case len(hits) == 0:
				return nil, false
			case !slices.Contains(out, hits[0]):
				out = append(out, hits[0])
			}
		}
		if len(out) > k {
			return nil, false
		}
		return x.sorted(out), false
	}
	out, many := try(names.forCount(k))
	if out == nil && !many && len(names.parts) > 1 && len(names.parts) <= k {
		out, many = try([]nameForm{names.whole})
	}
	return out, many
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

// claim gives each episode to one file and fills the files in, the
// biggest file first. Two checks come before. A season where some file's
// episode name puts it on another episode than its numbers say numbers
// its episodes otherwise here, so no file of it is placed by its numbers
// alone. And when a file placed by its name and another file both claim
// an episode, which is which is unknown: both are left alone. ms are the
// files' matches, in the same order.
func (x *episodeIndex) claim(files []library.AdoptEpisodeFile, ms []fileMatch) {
	shaky := map[int]bool{}
	for _, m := range ms {
		if m.numbered && (m.check == checkByName || m.check == checkDisagree && len(m.idx) == 0) {
			shaky[m.season] = true
		}
	}
	for i, m := range ms {
		if m.numbered && shaky[m.season] && len(m.idx) > 0 && (m.check == checkNumber || m.check == checkDisagree) {
			ms[i] = fileMatch{check: m.check, why: fmt.Sprintf("in season %d other files' episode names put them on other episodes than their numbers, so this file's numbers alone place nothing; place it by hand", m.season)}
			if m.check == checkNumber {
				ms[i].check = ""
			}
		}
	}
	claims := map[[2]int][]int{}
	for i, m := range ms {
		for _, j := range m.idx {
			k := [2]int{x.refs[j].Season, x.refs[j].Episode}
			claims[k] = append(claims[k], i)
		}
	}
	keys := slices.SortedFunc(maps.Keys(claims), func(a, b [2]int) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
	blocked := map[int]string{}
	for _, k := range keys {
		by := claims[k]
		if len(by) < 2 || !slices.ContainsFunc(by, func(i int) bool { return ms[i].check == checkByName }) {
			continue
		}
		for _, i := range by {
			if _, ok := blocked[i]; !ok {
				blocked[i] = fmt.Sprintf("S%02dE%02d", k[0], k[1])
			}
		}
	}
	taken := map[[2]int]bool{}
	for i, m := range ms {
		f := &files[i]
		f.Why = m.why
		if ep, ok := blocked[i]; ok {
			f.Why = "more than one file in this folder claims " + ep + ", and one of them only by its episode name; place them by hand"
			if m.check == checkByName || m.check == checkDisagree {
				f.Check = checkDisagree
			}
			continue
		}
		if len(m.idx) == 0 {
			if m.check == checkDisagree {
				f.Check = m.check
			}
			continue
		}
		if slices.ContainsFunc(m.idx, func(j int) bool { return taken[[2]int{x.refs[j].Season, x.refs[j].Episode}] }) {
			f.Why = "a bigger file in this folder holds the same episode"
			continue
		}
		for _, j := range m.idx {
			r := x.refs[j]
			taken[[2]int{r.Season, r.Episode}] = true
			f.Keys = append(f.Keys, [2]int{r.Season, r.Episode})
			f.Episodes = append(f.Episodes, r.Label())
		}
		f.Check = m.check
	}
}
