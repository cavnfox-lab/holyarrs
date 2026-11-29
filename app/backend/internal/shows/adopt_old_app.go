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

func sortedEpisodeKeys(keys [][2]int) [][2]int {
	out := slices.Clone(keys)
	slices.SortFunc(out, func(a, b [2]int) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
	return out
}

// oldEpisode is the episode here that the old app's episode o is: the
// only one with its numbers (TheTVDB's, which the old app used: the
// source's own on TheTVDB, release-name numbers on another source) whose
// name or air day agrees, or else the only one whose name and air day
// both agree. On TheTVDB an old episode with neither name nor day goes by
// its numbers alone. -1 when no single episode is.
func (x *episodeIndex) oldEpisode(o library.OldEpisode) int {
	name := formOf(o.Title)
	nameOK := func(i int) bool { return name.agrees(x.names[i]) }
	dayOK := func(i int) bool { return o.AirDate != "" && x.eps[i].AirDay == o.AirDate }
	bare := name.plain == "" && o.AirDate == ""
	var byNumber, byBoth []int
	for i := range x.refs {
		s, e := x.refs[i].Named()
		if x.tvdb {
			s, e = x.refs[i].Season, x.refs[i].Episode
		}
		if s == o.Season && e == o.Number && (nameOK(i) || dayOK(i) || (bare && x.tvdb)) {
			byNumber = append(byNumber, i)
		}
		if nameOK(i) && dayOK(i) {
			byBoth = append(byBoth, i)
		}
	}
	switch {
	case len(byNumber) == 1:
		return byNumber[0]
	case len(byBoth) == 1:
		return byBoth[0]
	}
	return -1
}
