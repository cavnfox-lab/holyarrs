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

// oldAppWins sets every mapped file of a show folder by the old app's own
// list of the episodes in each file, read at the move. The old app
// organised the folder, so its list decides each file it lists: each of
// the file's old episodes must be exactly one episode here (see
// oldEpisode), or the file is left alone with the reason, whatever its
// name gives; two listed files the list puts on one episode here are both
// left alone. A file the list does not hold keeps what its name gave,
// unless the list gives that episode to another file. It returns one note
// per file the list placed otherwise than its name, and how many listed
// files it left alone.
func oldAppWins(files []library.AdoptEpisodeFile, sh metadata.Show, old map[string][]library.OldEpisode) ([]string, int) {
	if len(old) == 0 {
		return nil, 0
	}
	x := newEpisodeIndex(sh)
	want, lost := map[int][][2]int{}, map[int]string{}
	for i, f := range files {
		eps := old[path.Base(f.Path)]
		keys := make([][2]int, 0, len(eps))
		for _, o := range eps {
			j, why := x.oldEpisode(o)
			if j < 0 {
				lost[i], keys = why+"; place it by hand", nil
				break
			}
			keys = append(keys, x.key(j))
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
		if slices.Equal(keys, sortedEpisodeKeys(f.Keys)) {
			continue
		}
		was := "none"
		if len(f.Episodes) > 0 {
			was = strings.Join(f.Episodes, ", ")
		}
		f.Keys, f.Episodes, f.Why, f.Check = keys, make([]string, 0, len(keys)), "", ""
		for _, k := range keys {
			f.Episodes = append(f.Episodes, fmt.Sprintf("S%02dE%02d", k[0], k[1]))
		}
		notes = append(notes, fmt.Sprintf("%s: the old app has it as %s, its name gives %s", f.Path, strings.Join(f.Episodes, ", "), was))
	}
	return notes, len(lost)
}

// OldListChanges is what adopting a show folder with the old app's list
// of each file's episodes would do, for a dry run: how many files the list
// places where their names disagree with it, how many listed files it
// leaves alone as their old episodes are not each one episode here, and
// how many files' episode names disagree with their numbers.
func OldListChanges(libPath, folder string, sh metadata.Show, order string, old map[string][]library.OldEpisode) (placed, unplaced, disagree int) {
	files := mapEpisodeFiles(library.ListVideosN(libPath, folder, maxShowVideos), sh, order)
	for _, f := range files {
		if f.Check == checkByName || f.Check == checkDisagree {
			disagree++
		}
	}
	notes, unplaced := oldAppWins(files, sh, old)
	return len(notes), unplaced, disagree
}

func sortedEpisodeKeys(keys [][2]int) [][2]int {
	out := slices.Clone(keys)
	slices.SortFunc(out, func(a, b [2]int) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
	return out
}

// oldEpisode is the episode here that the old app's episode o is, or -1
// and why none is. Both sides' TheTVDB episode id decides when both have
// one. Else the old app's episode name must be exactly one episode's name
// here, its numbers (in TheTVDB's numbering) or its air day picking among
// several of that name. With no name, or a stand-in ("TBA", "Episode 2"),
// in the old app's list, or none here, the episode must be the only one
// here that aired on its air day and have its numbers too: sources may
// date episodes a day apart, and a whole season may come out on one day,
// so a day alone places nothing.
func (x *episodeIndex) oldEpisode(o library.OldEpisode) (int, string) {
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
			return i, ""
		}
	}
	label := fmt.Sprintf("S%02dE%02d", o.Season, o.Number)
	day := func(i int) bool { return o.AirDate != "" && x.eps[i].AirDay == o.AirDate }
	numbers := func(i int) bool {
		s, e := x.refs[i].Named()
		if x.tvdb {
			s, e = x.refs[i].Season, x.refs[i].Episode
		}
		return s == o.Season && e == o.Number
	}
	byDay := func(unnamed bool) int {
		if i := one(day, all); i >= 0 && numbers(i) && (!unnamed || x.names[i].plain == "") {
			return i
		}
		return -1
	}
	name := sourceForm(o.Title)
	if name.plain == "" {
		if i := byDay(false); i >= 0 {
			return i, ""
		}
		return -1, fmt.Sprintf("the old app has it as %s with no episode name, and no episode here is both the only one that aired on its air day and numbered so", label)
	}
	var same []int
	for i := range x.names {
		if name.same(x.names[i]) {
			same = append(same, i)
		}
	}
	switch {
	case len(same) == 1:
		return same[0], ""
	case len(same) == 0:
		if i := byDay(true); i >= 0 {
			return i, ""
		}
		return -1, fmt.Sprintf("the old app has it as %s %q, which no episode here is called", label, o.Title)
	}
	if i := one(numbers, same); i >= 0 {
		return i, ""
	}
	if i := one(day, same); i >= 0 {
		return i, ""
	}
	return -1, fmt.Sprintf("the old app has it as %s %q, and more than one episode here has that name", label, o.Title)
}
