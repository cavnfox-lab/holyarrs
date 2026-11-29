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
// the listed files it left alone, and of those the files whose numbers
// and air day, or numbers and name, point at different episodes here.
type OldListCounts struct {
	By       map[string]int
	Unplaced int
	Conflict int
}

// oldAppWins sets every mapped file of a show folder by the old app's own
// list of the episodes in each file, read at the move. The old app
// organised the folder, so its list decides each file it lists: each of
// the file's old episodes must be exactly one episode here (see
// oldEpisode), or the file is left alone with the reason, whatever its
// name gives; two listed files the list puts on one episode here are both
// left alone. A file placed by the list has the rule that placed it as its
// check. A file the list does not hold keeps what its name gave, unless
// the list gives that episode to another file. It returns one note per
// file the list placed otherwise than its name, and the counts.
func oldAppWins(files []library.AdoptEpisodeFile, sh metadata.Show, old map[string][]library.OldEpisode) ([]string, OldListCounts) {
	c := OldListCounts{By: map[string]int{}}
	if len(old) == 0 {
		return nil, c
	}
	x := newEpisodeIndex(sh)
	want, lost, rule := map[int][][2]int{}, map[int]string{}, map[int]string{}
	conflict := map[int]bool{}
	for i, f := range files {
		eps := old[path.Base(f.Path)]
		keys := make([][2]int, 0, len(eps))
		for _, o := range eps {
			p := x.oldEpisode(o)
			if p.i < 0 {
				lost[i], conflict[i], keys = p.why+"; place it by hand", p.conflict, nil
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
	claims := func() map[[2]int][]int {
		out := map[[2]int][]int{}
		for i, keys := range want {
			for _, k := range keys {
				out[k] = append(out[k], i)
			}
		}
		return out
	}
	shared := claims()
	for _, k := range sortedEpisodeKeys(slices.Collect(maps.Keys(shared))) {
		for _, i := range shared[k] {
			if _, ok := want[i]; ok && len(shared[k]) > 1 {
				delete(want, i)
				lost[i] = fmt.Sprintf("the old app's list puts this file and another in this folder on S%02dE%02d here; place them by hand", k[0], k[1])
			}
		}
	}
	held := claims()
	var notes []string
	for i := range files {
		f := &files[i]
		if why, ok := lost[i]; ok {
			f.Keys, f.Episodes, f.Check, f.Why, f.OldList = nil, []string{}, "", why, true
			c.Unplaced++
			if conflict[i] {
				c.Conflict++
			}
			continue
		}
		keys, listed := want[i]
		if !listed {
			if j := slices.IndexFunc(f.Keys, func(k [2]int) bool { return held[k] != nil }); j >= 0 {
				notes = append(notes, fmt.Sprintf("%s: the old app has another file on %s", f.Path, f.Episodes[j]))
				f.Keys, f.Episodes, f.Check = nil, []string{}, ""
				f.Why = "another file in this folder holds the same episode in the old app's list"
			}
			continue
		}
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
func OldListChanges(libPath, folder string, sh metadata.Show, order string, old map[string][]library.OldEpisode) (placed int, c OldListCounts, disagree int) {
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
// TheTVDB's numbering) or its air day picking among several of that name.
// With no such name (none, a stand-in such as "TBA", or no episode called
// so), its numbers and its air day or a close name must agree on one
// episode (byNumbersAndDay).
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
	if o.TVDB != "" && x.tvdb {
		if i := one(func(i int) bool { return x.eps[i].ID == o.TVDB }, all); i >= 0 {
			return oldPlace{i: i, rule: checkListID}
		}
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
	if len(same) == 0 {
		return x.byNumbersAndDay(o, name, label)
	}
	numbers := func(i int) bool {
		s, e := x.refs[i].Named()
		if x.tvdb {
			s, e = x.refs[i].Season, x.refs[i].Episode
		}
		return s == o.Season && e == o.Number
	}
	day := func(i int) bool { return o.AirDate != "" && x.eps[i].AirDay == o.AirDate }
	for _, ok := range []func(int) bool{func(int) bool { return true }, numbers, day} {
		if i := one(ok, same); i >= 0 {
			return oldPlace{i: i, rule: checkListName}
		}
	}
	return oldPlace{i: -1, why: "the old app has it as " + label + ", and more than one episode here has that name"}
}
