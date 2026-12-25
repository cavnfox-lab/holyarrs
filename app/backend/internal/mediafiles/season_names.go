package mediafiles

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// plainSeasonName matches the names a season gets when it has none of its own.
var plainSeasonName = regexp.MustCompile(`(?i)^\s*(season|series|s)\s*\d+\s*$|^\s*(specials?|extras?)\s*$`)

// RealSeasonName says a season's name is a name in its own right ("Rising"),
// not just its number ("Season 2"), "Specials" or nothing. Only a real name
// is searched for and read from a Release name.
func RealSeasonName(name string) bool {
	return strings.TrimSpace(name) != "" && !plainSeasonName.MatchString(name)
}

// SeasonNamesOf maps the numbers of a show's seasons to their real names.
func SeasonNamesOf(parts []Part) map[int]string {
	var out map[int]string
	for _, p := range parts {
		if p.Kind != "season" || p.Number == nil || *p.Number <= 0 || !RealSeasonName(p.Name) {
			continue
		}
		if out == nil {
			out = map[int]string{}
		}
		out[*p.Number] = strings.TrimSpace(p.Name)
	}
	return out
}

var (
	nameWords    = regexp.MustCompile(`[\p{L}\p{N}]+`)
	leadingGroup = regexp.MustCompile(`^\s*[\[(][^\])]*[\])]\s*`)
	// A season mark right after the season's name ("S01E01"): the name wins.
	seasonMark = regexp.MustCompile(`^([\s._\-–]*)[Ss]\d{1,2}([Ee]\d)`)
	// Episode numbers right after the name: "01", "01v2", "1-6", "01 ~ 06", "01   03".
	// Three digits at most, so a year or a size ("1080p") is never one.
	afterNumbers = regexp.MustCompile(`^[\s._\-–~]*(?:(?i:e|ep|episodes?)[\s._]*)?(\d{1,3})(?:\s*(?:[-–~]|to)\s*(?i:e|ep)?\s*(\d{1,3})|\s+(\d{1,3})\b)?([vV][0-4])?(?:\b|$)`)
	// A half number ("03.5", "03.5v2") is a recap between two episodes, not the
	// third; "03.4K" and "03.7th.Heaven" are the third.
	halfNumber = regexp.MustCompile(`^\.\d(?:[^\p{L}\d]|[vV]\d|$)`)
)

// namedSeason is a "<show name> <season name>" found in a Release name: where
// the season name starts and ends in it, and which show and season it is.
type namedSeason struct {
	start, end int
	title      *TitleRef
	season     int
}

// ParseForLibrary reads a Release name as releasename.Parse does, but when it
// is a show name ("<show> <season name>") and a show in lib has a season of
// that name, it reads it as that season of that show: episode numbers or
// ranges after the name are episodes of the season, and none means the whole
// season. Shows name seasons this way ("Show Rising 1-6") instead of "S02",
// and a stray "S01E01" after the name is the name's season. A name that
// already matches a show as it stands is left alone.
func ParseForLibrary(name string, h releasename.Hints, lib []TitleRef) releasename.Result {
	p := releasename.Parse(name, h)
	if !h.Show || h.Music || !slices.ContainsFunc(lib, func(t TitleRef) bool { return len(t.SeasonNames) > 0 }) {
		return p
	}
	if MatchTitle(p, lib).Title != nil {
		return p
	}
	if read, ok := readNamedSeason(name, h, lib); ok {
		return read
	}
	return p
}

// readNamedSeason reads a name that gives a show of lib and one of its season
// names as that season of that show.
func readNamedSeason(name string, h releasename.Hints, lib []TitleRef) (releasename.Result, bool) {
	ns, ok := findNamedSeason(name, lib)
	if !ok {
		return releasename.Result{}, false
	}
	read := releasename.Parse(seasonNameRewritten(name, ns), h)
	if m := MatchTitle(read, lib); !read.IsShow() || m.Title == nil || m.Title.ID != ns.title.ID {
		return releasename.Result{}, false
	}
	read.Original = name
	return read, true
}

// findNamedSeason looks for a show's name followed straight away by one of
// its season names, at the start of the Release name (a group tag before it is
// skipped). Other words between them, or a season name elsewhere in the name,
// do not count. The longest season name wins, then the first in the name; one
// that two seasons share says neither.
func findNamedSeason(name string, lib []TitleRef) (namedSeason, bool) {
	skip := 0
	for {
		g := leadingGroup.FindString(name[skip:])
		if g == "" {
			break
		}
		skip += len(g)
	}
	// Each run of words that may be a season's name, by its clean form: the
	// number of words before it and in it. Looking the season names up here
	// first keeps the costly show name check to the few shows with a hit.
	spans := nameWords.FindAllStringIndex(name[skip:], -1)
	runs := map[string][][2]int{}
	for k := 1; k < len(spans) && k <= 8; k++ { // a show name is a few words
		for m := 1; m <= 6 && k+m <= len(spans); m++ {
			c := releasename.CleanName(name[skip+spans[k][0] : skip+spans[k+m-1][1]])
			runs[c] = append(runs[c], [2]int{k, m})
		}
	}
	var best namedSeason
	bestWords, shared := 0, false
	for i := range lib {
		t := &lib[i]
		if t.Kind != "show" {
			continue
		}
		for n, sn := range t.SeasonNames {
			for _, r := range runs[releasename.CleanName(sn)] {
				k, m := r[0], r[1]
				start := skip + spans[k][0]
				if m < bestWords || m == bestWords && (best.title != t || start > best.start) || !nameMatch(t, releasename.CleanName(name[skip:start])) {
					continue
				}
				shared = m == bestWords && start == best.start
				best, bestWords = namedSeason{start, skip + spans[k+m-1][1], t, n}, m
			}
		}
	}
	return best, bestWords > 0 && !shared
}

// seasonNameRewritten spells the season name as the season number, with the
// episode numbers after it in the form the name reader knows: "Show Rising
// 1-6" is "Show S02E01-E06", "Show Rising" is "Show S02".
func seasonNameRewritten(name string, ns namedSeason) string {
	head, rest := name[:ns.start], name[ns.end:]
	if m := seasonMark.FindStringSubmatchIndex(rest); m != nil {
		return fmt.Sprintf("%sS%02d%s", head, ns.season, rest[m[4]:])
	}
	// "3v3" is a match, not version 3 of episode 3.
	if m := afterNumbers.FindStringSubmatch(rest); m != nil && (m[4] == "" || len(m[1]) > 1 || m[2] != "") {
		from, _ := strconv.Atoi(m[1])
		to := 0
		for _, s := range m[2:4] {
			if s != "" {
				to, _ = strconv.Atoi(s)
			}
		}
		tail := rest[len(m[0]):]
		if halfNumber.MatchString(tail) {
			return name
		}
		switch {
		case to == 0:
			return fmt.Sprintf("%sS%02dE%02d%s %s", head, ns.season, from, m[4], tail)
		case to < from:
			// A backwards range ("6-1") is not read as anything.
			return name
		case to > from:
			return fmt.Sprintf("%sS%02dE%02d-E%02d %s %s", head, ns.season, from, to, m[4], tail)
		}
	}
	return fmt.Sprintf("%sS%02d%s", head, ns.season, rest)
}
