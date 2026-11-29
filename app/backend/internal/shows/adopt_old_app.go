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

// oldAppWins sets every mapped file of a show folder by the old app's own
// list of the episodes in each file (old, by base name), read at the move;
// listed is every episode the old app lists, with a file or not. The old
// app organised the folder and tracked its files, so its list decides each
// file: each of a listed file's old episodes must be exactly one episode
// here (see oldEpisode), or the file is left alone with the steps tried,
// whatever its name gives; two listed files the list puts on one episode
// here are both left alone, unless all but one got there the weakest way;
// a file the list does not hold is left alone too, as the old app did not
// track it. A file placed by the list has the rule that placed it as its
// check. It returns one note per file the list placed otherwise than its
// name, and the counts.
func oldAppWins(files []library.AdoptEpisodeFile, sh metadata.Show, old map[string][]library.OldEpisode, listed []library.OldEpisode) ([]string, OldListCounts) {
	c := OldListCounts{By: map[string]int{}, Reasons: map[string]int{}}
	if len(old) == 0 {
		return nil, c
	}
	x := newEpisodeIndex(sh)
	x.listed, x.matched = listed, x.seasonsMatch(listed)
	want, lost, rule := map[int][][2]int{}, map[int]oldPlace{}, map[int]string{}
	for i, f := range files {
		eps := old[path.Base(f.Path)]
		if len(eps) == 0 {
			lost[i] = oldPlace{reason: unplacedUntracked, why: "not in the old app's list, which tracked the files of this folder"}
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
	// Two files on one episode are both left alone, but a file placed by
	// its air day and name against its numbers, the weakest way, gives way
	// to one placed otherwise (the halves of a two-part episode kept as one
	// here, say).
	for _, k := range sortedEpisodeKeys(slices.Collect(maps.Keys(shared))) {
		by := shared[k]
		sure := slices.DeleteFunc(slices.Clone(by), func(i int) bool { return rule[i] == checkListDateName })
		for _, i := range by {
			if _, ok := want[i]; ok && len(by) > 1 && !(len(sure) == 1 && sure[0] == i) {
				delete(want, i)
				lost[i] = oldPlace{reason: unplacedShared, why: fmt.Sprintf("the old app's list puts this file and another in this folder on S%02dE%02d here", k[0], k[1])}
			}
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

// OldListChanges is what adopting a show folder with the old app's list
// of each file's episodes would do, for a dry run: how many files the list
// places where their names disagree with it, the counts of oldAppWins,
// and how many files' episode names disagree with their numbers.
func OldListChanges(libPath, folder string, sh metadata.Show, order string, old map[string][]library.OldEpisode, listed []library.OldEpisode) (placed int, c OldListCounts, disagree int) {
	files := mapEpisodeFiles(library.ListVideosN(libPath, folder, maxShowVideos), sh, order)
	for _, f := range files {
		if f.Check == checkByName || f.Check == checkDisagree {
			disagree++
		}
	}
	notes, c := oldAppWins(files, sh, old, listed)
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
// TheTVDB's numbering) or its air day picking among several of that name.
// Else, in a season the old app lists one for one with the same air days,
// its season and episode decide. Else its numbers and its air day or a
// close name must agree on one episode (byNumbersAndDay). With none, why
// says each step tried.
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
	all := make([]int, len(x.eps))
	for i := range all {
		all[i] = i
	}
	var tried []string
	if o.TVDB != "" && x.tvdb {
		if i := one(func(i int) bool { return x.eps[i].ID == o.TVDB }, all); i >= 0 {
			return oldPlace{i: i, rule: checkListID}
		}
		tried = append(tried, "its TheTVDB id is no one episode's here")
	}
	label := fmt.Sprintf("S%02dE%02d", o.Season, o.Number)
	name := sourceForm(o.Title)
	if name.plain != "" {
		label += fmt.Sprintf(" %q", o.Title)
	}
	var same []int
	for i := range x.names {
		if name.same(x.names[i]) {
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
	// A name the old app gives more than one of its episodes ("Reunion"
	// twice) places none by itself: its numbers or air day must agree.
	alone := !slices.ContainsFunc(x.listed, func(l library.OldEpisode) bool {
		return (l.Season != o.Season || l.Number != o.Number) && name.same(sourceForm(l.Title))
	})
	for _, ok := range []func(int) bool{func(int) bool { return alone && len(same) == 1 }, numbers, day} {
		if i := one(ok, same); i >= 0 {
			return oldPlace{i: i, rule: checkListName}
		}
	}
	switch {
	case len(same) > 0 && !alone:
		tried = append(tried, "the old app gives that name to more than one episode, and here neither its numbers nor its air day confirm it")
	case len(same) > 1:
		return oldPlace{i: -1, reason: unplacedSameName, why: "the old app has it as " + label + ", and more than one episode here has that name"}
	case name.plain == "":
		tried = append(tried, "it has no usable episode name")
	default:
		tried = append(tried, "no episode here has that name")
	}
	if o.Season > 0 {
		if x.matched[o.Season] {
			if i := one(func(i int) bool { return x.eps[i].Season == o.Season && x.eps[i].Number == o.Number }, all); i >= 0 {
				return oldPlace{i: i, rule: checkListSeasonMatch}
			}
		}
		tried = append(tried, fmt.Sprintf("season %d here is not the old app's one for one with the same air days", o.Season))
	}
	p := x.byNumbersAndDay(o, name)
	if p.i < 0 {
		p.why = "the old app has it as " + label + ": " + strings.Join(append(tried, p.why), "; ")
	}
	return p
}
