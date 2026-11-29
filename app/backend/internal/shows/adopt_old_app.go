package shows

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// oldAppWins checks every mapped file of a show folder against the old
// app's own list of the episodes in each file, read at the move. The old
// app organised the folder, so where its list and the file's name
// disagree its list wins, and the file is noted; a file it does not list
// gives up an episode the list gives another file. A file whose old
// episodes are not all found here, or that would share one with another
// listed file, keeps what its name gave. It returns one note per file
// changed.
func oldAppWins(files []library.AdoptEpisodeFile, sh metadata.Show, old map[string][]library.OldEpisode) []string {
	if len(old) == 0 {
		return nil
	}
	x := newEpisodeIndex(sh)
	want := map[int][][2]int{}
	for i, f := range files {
		eps := old[path.Base(f.Path)]
		keys := make([][2]int, 0, len(eps))
		for _, o := range eps {
			j := x.oldEpisode(o)
			if j < 0 {
				keys = nil
				break
			}
			keys = append(keys, [2]int{x.refs[j].Season, x.refs[j].Episode})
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
	for _, by := range claims() {
		if len(by) > 1 {
			for _, i := range by {
				delete(want, i)
			}
		}
	}
	held := claims()
	var notes []string
	for i := range files {
		f := &files[i]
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
	return notes
}

// OldListChanges is what adopting a show folder with the old app's list
// of each file's episodes would do, for a dry run: how many files the list
// places where their names disagree with it, and how many files' episode
// names disagree with their numbers.
func OldListChanges(libPath, folder string, sh metadata.Show, order string, old map[string][]library.OldEpisode) (placed, disagree int) {
	files := mapEpisodeFiles(library.ListVideosN(libPath, folder, maxShowVideos), sh, order)
	for _, f := range files {
		if f.Check == checkByName || f.Check == checkDisagree {
			disagree++
		}
	}
	return len(oldAppWins(files, sh, old)), disagree
}

func sortedEpisodeKeys(keys [][2]int) [][2]int {
	out := slices.Clone(keys)
	slices.SortFunc(out, func(a, b [2]int) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
	return out
}

// oldEpisode is the episode here that the old app's episode o is. Both
// sides' TheTVDB episode id decides when both have one. Else a name the
// old app gives must be exactly one episode's name here (its numbers, in
// TheTVDB's numbering, or its air day pick among several of that name);
// with no name, the air day, when exactly one episode aired that day. -1
// when nothing settles it: the old app's entry then overrides nothing, as
// an air day alone says little when a whole season came out at once.
func (x *episodeIndex) oldEpisode(o library.OldEpisode) int {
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
			return i
		}
	}
	day := func(i int) bool { return o.AirDate != "" && x.eps[i].AirDay == o.AirDate }
	name := formOf(o.Title)
	if name.plain == "" {
		return one(day, all)
	}
	var same []int
	for i := range x.names {
		if x.names[i].plain == name.plain {
			same = append(same, i)
		}
	}
	if len(same) == 1 {
		return same[0]
	}
	numbers := func(i int) bool {
		s, e := x.refs[i].Named()
		if x.tvdb {
			s, e = x.refs[i].Season, x.refs[i].Episode
		}
		return s == o.Season && e == o.Number
	}
	if i := one(numbers, same); i >= 0 {
		return i
	}
	return one(day, same)
}
