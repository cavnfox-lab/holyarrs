package shows

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// OldListCounts is what the old app's list did to a show folder's files:
// the listed files it placed, by the rule that placed each (see listRules),
// the files it left alone, by why (the unplaced keys), and of those the
// files whose numbers and air day, or numbers and name, point at
// different episodes here.
type OldListCounts struct {
	By       map[string]int
	Unplaced int
	Conflict int
	Reasons  map[string]int
}

// oldAppWins sets every mapped file of a show folder by what the old app
// knew of it (nil outside a move): its list of the episodes in each file,
// by base name, and every episode it lists. The old app organised the
// folder and tracked its files, so its list decides each file: each of a
// listed file's old episodes must be exactly one episode here (see
// oldEpisode), or the file is left alone with the steps tried, whatever
// its name gives. A file the list does not hold is left alone too, even
// when the list holds none (or the old app's episodes could not be read):
// the old app did not track it, or which it tracked is not known. When two listed
// files land on one episode, the one more signals agree on keeps it (see
// signals); with a tie both are left alone. A file placed by the list has
// the rule that placed it as its check. It returns one note per file the
// list placed otherwise than its name, and the counts.
func oldAppWins(files []library.AdoptEpisodeFile, sh metadata.Show, old *library.OldShow) ([]string, OldListCounts) {
	c := OldListCounts{By: map[string]int{}, Reasons: map[string]int{}}
	if old == nil {
		return nil, c
	}
	x := newEpisodeIndex(sh)
	x.listed, x.titles = old.Seasons, fileTitles(files, old.Episodes)
	x.matched = x.seasonsMatch(old.Seasons)
	untracked := "not in the old app's list, which tracked the files of this folder"
	if len(old.Episodes) == 0 && len(old.Seasons) == 0 {
		untracked = "the old app lists no episode of this show, or its list could not be read, so no file here is known to it"
	}
	want, lost, rule, sig := map[int][][2]int{}, map[int]oldPlace{}, map[int]string{}, map[int]int{}
	for i, f := range files {
		eps := old.Episodes[path.Base(f.Path)]
		if len(eps) == 0 {
			lost[i] = oldPlace{reason: unplacedUntracked, why: untracked}
			continue
		}
		keys := make([][2]int, 0, len(eps))
		for _, o := range eps {
			p := x.oldEpisode(o)
			if p.i < 0 {
				lost[i], keys = p, nil
				break
			}
			keys = append(keys, x.key(p.i))
			if slices.Index(listRules, p.rule) > slices.Index(listRules, rule[i]) {
				rule[i] = p.rule
			}
			if n, ok := sig[i]; !ok || p.signals < n {
				sig[i] = p.signals
			}
		}
		if len(keys) > 0 {
			want[i] = slices.Compact(sortedEpisodeKeys(keys))
		}
	}
	shared := map[[2]int][]int{}
	for i, keys := range want {
		for _, k := range keys {
			shared[k] = append(shared[k], i)
		}
	}
	for _, k := range sortedEpisodeKeys(slices.Collect(maps.Keys(shared))) {
		by := slices.DeleteFunc(slices.Clone(shared[k]), func(i int) bool { _, ok := want[i]; return !ok })
		if len(by) < 2 {
			continue
		}
		best := 0
		for _, i := range by {
			best = max(best, sig[i])
		}
		top := slices.DeleteFunc(slices.Clone(by), func(i int) bool { return sig[i] < best })
		for _, i := range by {
			if len(top) == 1 && top[0] == i {
				continue
			}
			delete(want, i)
			lost[i] = oldPlace{reason: unplacedShared, why: fmt.Sprintf("the old app's list puts this file and another in this folder on S%02dE%02d here, and as many signals or more agree on the other", k[0], k[1])}
		}
	}
	var notes []string
	for i := range files {
		f := &files[i]
		if p, ok := lost[i]; ok {
			f.Keys, f.Episodes, f.Check, f.Why, f.OldList = nil, []string{}, "", p.why+"; place it by hand", true
			c.Unplaced++
			c.Reasons[p.reason]++
			if p.reason == unplacedConflict {
				c.Conflict++
			}
			continue
		}
		keys := want[i]
		c.By[rule[i]]++
		if slices.Equal(keys, sortedEpisodeKeys(f.Keys)) {
			f.Check = rule[i]
			continue
		}
		was := "none"
		if len(f.Episodes) > 0 {
			was = strings.Join(f.Episodes, ", ")
		}
		f.Keys, f.Episodes, f.Why, f.Check = keys, make([]string, 0, len(keys)), "", rule[i]
		for _, k := range keys {
			f.Episodes = append(f.Episodes, fmt.Sprintf("S%02dE%02d", k[0], k[1]))
		}
		notes = append(notes, fmt.Sprintf("%s: the old app has it as %s, its name gives %s", f.Path, strings.Join(f.Episodes, ", "), was))
	}
	return notes, c
}

// fileTitles is the episode names the old app's files give (Sonarr wrote
// them), by the old app's episode each file holds: for a file of several,
// one name each when it gives as many.
func fileTitles(files []library.AdoptEpisodeFile, old map[string][]library.OldEpisode) map[[2]int][]string {
	out := map[[2]int][]string{}
	for _, f := range files {
		eps := old[path.Base(f.Path)]
		t := fileTitle(strings.TrimSuffix(path.Base(f.Path), path.Ext(f.Path)))
		parts := strings.Split(t, " + ")
		if t == "" || len(eps) == 0 || len(eps) > 1 && len(parts) != len(eps) {
			continue
		}
		if len(eps) == 1 {
			parts = []string{t}
		}
		for k, o := range eps {
			out[[2]int{o.Season, o.Number}] = append(out[[2]int{o.Season, o.Number}], parts[k])
		}
	}
	return out
}

// OldListChanges is what adopting a show folder with what the old app knew
// of it would do, for a dry run: how many files its list places where
// their names disagree with it, the counts of oldAppWins, and how many
// files' episode names disagree with their numbers.
func OldListChanges(libPath, folder string, sh metadata.Show, order string, old *library.OldShow) (placed int, c OldListCounts, disagree int) {
	files := mapEpisodeFiles(library.ListVideosN(libPath, folder, maxShowVideos), sh, order)
	for _, f := range files {
		if f.Check == checkByName || f.Check == checkDisagree {
			disagree++
		}
	}
	notes, c := oldAppWins(files, sh, old)
	return len(notes), c, disagree
}

func sortedEpisodeKeys(keys [][2]int) [][2]int {
	out := slices.Clone(keys)
	slices.SortFunc(out, func(a, b [2]int) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
	return out
}

// oldEpisode is where the old app's episode o is here. Both sides'
// TheTVDB episode id decides when both have one. Else the old app's
// episode name must be exactly one episode's name here, its numbers (in
// TheTVDB's numbering) or its air day picking among several of that name;
// a name in another season than the old app's also needs its numbers or
// air day (an unaired pilot among the specials). Else, in a season the old
// app lists one for one, its season and episode decide. Else its numbers
// and its air day or a close name must agree on one episode
// (byNumbersAndDay). From the season onward, a name the old app gives that
// is, exactly or closely, another episode's here takes nothing. With none,
// why says each step tried.
func (x *episodeIndex) oldEpisode(o library.OldEpisode) oldPlace {
	one := func(ok func(i int) bool, from []int) int {
		var hits []int
		for _, i := range from {
			if ok(i) {
				hits = append(hits, i)
			}
		}
		if len(hits) == 1 {
			return hits[0]
		}
		return -1
	}
	every := make([]int, len(x.eps))
	for i := range every {
		every[i] = i
	}
	label := fmt.Sprintf("S%02dE%02d", o.Season, o.Number)
	name := sourceForm(o.Title)
	if name.Plain != "" {
		label += fmt.Sprintf(" %q", o.Title)
	}
	place := func(i int, rule string) oldPlace { return oldPlace{i: i, rule: rule, signals: x.signals(o, name, i)} }
	var tried []string
	if o.TVDB != "" && x.tvdb {
		if i := one(func(i int) bool { return x.eps[i].ID == o.TVDB }, every); i >= 0 {
			return place(i, checkListID)
		}
		tried = append(tried, "its TheTVDB id is no one episode's here")
	}
	var same []int
	for i := range x.names {
		if name.Same(x.names[i]) {
			same = append(same, i)
		}
	}
	numbers := func(i int) bool {
		s, e := x.refs[i].Named()
		if x.tvdb {
			s, e = x.refs[i].Season, x.refs[i].Episode
		}
		return s == o.Season && e == o.Number
	}
	day := func(i int) bool { return o.AirDate != "" && x.eps[i].AirDay == o.AirDate }
	agreed := func(i int) bool {
		d := x.eps[i].AirDay
		return numbers(i) || slices.Contains(x.numberHits(o), i) || d != "" && (d == o.AirDate || d == o.AirDateUTC)
	}
	// A name the old app gives more than one of its episodes ("Reunion"
	// twice) places none by itself: its numbers or air day must agree.
	alone := !slices.ContainsFunc(x.listed, func(l library.OldEpisode) bool {
		return (l.Season != o.Season || l.Number != o.Number) && name.Same(sourceForm(l.Title))
	})
	for _, ok := range []func(int) bool{func(int) bool { return alone && len(same) == 1 }, numbers, day} {
		if i := one(ok, same); i >= 0 {
			if x.eps[i].Season != o.Season && !agreed(i) {
				return oldPlace{i: -1, reason: unplacedConflict, why: "the old app has it as " + label + ", and its name is that of " + x.refs[i].Label() + " here, in another season, while neither its numbers nor its air day agree"}
			}
			return place(i, checkListName)
		}
	}
	switch {
	case len(same) > 0 && !alone:
		tried = append(tried, "the old app gives that name to more than one episode, and here neither its numbers nor its air day confirm it")
	case len(same) > 1:
		return oldPlace{i: -1, reason: unplacedSameName, why: "the old app has it as " + label + ", and more than one episode here has that name"}
	case name.Plain == "":
		tried = append(tried, "it has no usable episode name")
	default:
		tried = append(tried, "no episode here has that name")
	}
	// From here on, its name must not be another episode's, exactly or
	// closely, with a file here or not.
	named := x.namedBy(name)
	gate := func(p oldPlace) oldPlace {
		if j := slices.IndexFunc(named, func(i int) bool { return i != p.i }); p.i >= 0 && j >= 0 {
			return oldPlace{i: -1, reason: unplacedConflict, why: fmt.Sprintf("its numbers or air day give %s, but its name is that of %s", x.refs[p.i].Label(), x.refs[named[j]].Label())}
		}
		return p
	}
	p := oldPlace{i: -1}
	if o.Season > 0 && x.matched[o.Season] {
		if i := one(func(i int) bool { return x.eps[i].Season == o.Season && x.eps[i].Number == o.Number }, every); i >= 0 {
			p = gate(place(i, checkListSeasonMatch))
		}
	} else if o.Season > 0 {
		tried = append(tried, fmt.Sprintf("season %d here is not the old app's one for one", o.Season))
	}
	if p.i < 0 && p.why == "" {
		p = x.byNumbersAndDay(o, name)
		if p.i >= 0 {
			p = gate(place(p.i, p.rule))
		}
	}
	if p.i < 0 {
		p.why = "the old app has it as " + label + ": " + strings.Join(append(tried, p.why), "; ")
	}
	return p
}

// signals counts what agrees that the old app's episode o, named name, is
// episode c: TheTVDB's id, the name (the same or close), the numbers
// (season and episode, or running number) and the air day.
func (x *episodeIndex) signals(o library.OldEpisode, name nameForm, c int) int {
	n := 0
	e := x.eps[c]
	for _, ok := range []bool{
		o.TVDB != "" && x.tvdb && e.ID == o.TVDB,
		slices.Contains(x.namedBy(name), c),
		e.Season == o.Season && e.Number == o.Number || slices.Contains(x.numberHits(o), c),
		e.AirDay != "" && (e.AirDay == o.AirDate || e.AirDay == o.AirDateUTC),
	} {
		if ok {
			n++
		}
	}
	return n
}

// oldAppOverrules is oldAppWins for a show added with its files, or none
// when the old app numbers the show's seasons differently.
func oldAppOverrules(files []library.AdoptEpisodeFile, sh metadata.Show, old *library.OldShow, seasonsDiffer bool) []string {
	if seasonsDiffer {
		return nil
	}
	out, _ := oldAppWins(files, sh, old)
	return out
}
