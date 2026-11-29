package shows

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// aloneShow has a reunion at the end of season 1 and a season 4 the
// source names only "Episode N".
func aloneShow() metadata.Show {
	sh := spaced(7, ep(1, 11, "The Final Days"), ep(1, 12, "The Reunion"))
	for n := 10; n <= 11; n++ {
		sh.Episodes = append(sh.Episodes, metadata.Episode{Season: 4, Number: n, Name: fmt.Sprintf("Episode %d", n), AirDay: fmt.Sprintf("2026-09-%02d", 7*(n-9))})
	}
	return sh
}

// A file the old app does not track is never linked in a move; outside
// one, a name read loosely (a leading article away) places no file in
// another season than its numbers say.
func TestUntrackedAndAcrossSeasons(t *testing.T) {
	const reunion = "Alone Australia (2023) - S04E11 - Reunion [WEBDL-720p].mkv"
	sh := aloneShow()
	vids := []library.AdoptVideo{{Path: "Alone Australia (2023)/Season 04/" + reunion, Size: 1 << 20}}
	files := mapEpisodeFiles(vids, sh, "aired")
	if f := files[0]; len(f.Episodes) > 0 || f.Check != checkDisagree || !strings.Contains(f.Why, "in another season only once read loosely") {
		t.Fatalf("outside a move: %+v", f)
	}
	exact := mapEpisodeFiles([]library.AdoptVideo{{Path: "Season 04/Alone Australia (2023) - S04E11 - The Reunion [WEBDL-720p].mkv", Size: 1 << 20}}, sh, "aired")
	if f := exact[0]; !slices.Equal(f.Episodes, []string{"S01E12"}) || f.Check != checkByName {
		t.Fatalf("the exact name, article and all: %+v", f)
	}
	other := "Alone Australia (2023) - S04E10 - Episode 10 [WEBDL-720p].mkv"
	files = mapEpisodeFiles(append(vids, library.AdoptVideo{Path: "Alone Australia (2023)/Season 04/" + other, Size: 2 << 20}), sh, "aired")
	_, c := oldAppWins(files, sh, map[string][]library.OldEpisode{other: {{Season: 4, Number: 10, Title: "Episode 10", AirDate: "2026-09-07"}}}, nil)
	for _, f := range files {
		switch {
		case strings.HasSuffix(f.Path, reunion) && (len(f.Episodes) > 0 || !f.OldList || !strings.HasPrefix(f.Why, "not in the old app's list")):
			t.Errorf("an untracked file in a move: %+v", f)
		case strings.HasSuffix(f.Path, other) && !slices.Equal(f.Episodes, []string{"S04E10"}):
			t.Errorf("the tracked file: %+v", f)
		}
	}
	if c.Reasons[unplacedUntracked] != 1 {
		t.Errorf("reasons %v", c.Reasons)
	}
}

// listCase is one file of a show, the old app's episodes for it and the
// whole list, and where it must land.
type listCase struct {
	name   string
	show   metadata.Show
	file   string
	old    []library.OldEpisode
	listed []library.OldEpisode
	eps    []string
	check  string
	reason string
}

func runListCases(t *testing.T, cases []listCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := mapEpisodeFiles([]library.AdoptVideo{{Path: "Show/" + c.file, Size: 1 << 20}}, c.show, "aired")
			_, got := oldAppWins(files, c.show, map[string][]library.OldEpisode{c.file: c.old}, c.listed)
			f := files[0]
			if !slices.Equal(f.Episodes, c.eps) && (len(f.Episodes) > 0 || len(c.eps) > 0) {
				t.Errorf("episodes %v (%s), want %v", f.Episodes, f.Why, c.eps)
			}
			if f.Check != c.check {
				t.Errorf("check %q, want %q (%s)", f.Check, c.check, f.Why)
			}
			if c.reason != "" && got.Reasons[c.reason] != 1 {
				t.Errorf("reasons %v, want one %s (%s)", got.Reasons, c.reason, f.Why)
			}
		})
	}
}

// A season the old app lists one for one, every episode on its own air
// day, numbers its files as here, though a whole season came out on one
// day and the names here are stand-ins.
func TestOldListSeasonMatch(t *testing.T) {
	sh := metadata.Show{Source: "tmdb", Name: "Show", Year: 2020}
	listed := []library.OldEpisode{}
	for n, title := range []string{"Dead or Alive", "Tag", "Hide-and-Seek"} {
		sh.Episodes = append(sh.Episodes, metadata.Episode{Season: 1, Number: n + 1, Name: fmt.Sprintf("Episode %d", n+1), AirDay: "2020-12-10"})
		listed = append(listed, library.OldEpisode{Season: 1, Number: n + 1, Title: title, AirDate: "2020-12-10"})
	}
	offDay := slices.Clone(listed)
	offDay[2].AirDate = "2020-12-11"
	more := append(slices.Clone(listed), library.OldEpisode{Season: 1, Number: 4, Title: "Extra", AirDate: "2020-12-10"})
	const file = "Show - S01E02 - Episode 2 [WEBDL-1080p].mkv"
	runListCases(t, []listCase{
		{"one for one on one day", sh, file, listed[1:2], listed, []string{"S01E02"}, checkListSeasonMatch, ""},
		{"one air day apart", sh, file, offDay[1:2], offDay, nil, "", unplacedUnconfirmed},
		{"one episode more in the old app", sh, file, more[1:2], more, nil, "", unplacedUnconfirmed},
		{"no list of the season", sh, file, listed[1:2], nil, nil, "", unplacedUnconfirmed},
	})
}

// Two episodes shown back to back on one day are told apart by their
// running numbers when the old app's episodes of that day are the ones
// here one for one, and no episode aired the day before or after.
func TestOldListDayGroup(t *testing.T) {
	week := func(next bool) metadata.Show {
		sh := spaced(7, ep(1, 5, "Five"), ep(1, 6, "Six"), ep(1, 7, "Grand Duel"), ep(1, 9, "Nine"))
		sh.Episodes = append(sh.Episodes, metadata.Episode{Season: 1, Number: 8, Name: "Who Will Win", AirDay: dayOf(sh, 1, 7)})
		if next {
			sh.Episodes[3].AirDay = "2021-01-18"
		}
		return sh
	}
	w := week(false)
	d := dayOf(w, 1, 7)
	pair := []library.OldEpisode{{Season: 1, Number: 7, Absolute: 7, Title: "Epic Showdown", AirDate: d}, {Season: 1, Number: 8, Absolute: 8, Title: "Who Is the Victor", AirDate: d}}
	three := append(slices.Clone(pair), library.OldEpisode{Season: 1, Number: 9, Absolute: 9, Title: "Nine", AirDate: d})
	const file = "Show - S01E08 - Who Is the Victor [HDTV-720p].mkv"
	runListCases(t, []listCase{
		{"two on one day, one for one", w, file, pair[1:], pair, []string{"S01E08"}, checkListNumberDate, ""},
		{"an episode the day after", week(true), file, pair[1:], pair, nil, "", unplacedUnconfirmed},
		{"three on that day in the old app", w, file, pair[1:], three, nil, "", unplacedUnconfirmed},
	})
}

// A file whose air day and a close name, which only one episode has,
// agree goes there though its numbers say another (seasons laid out
// apart); a name several episodes are close to places nothing; a name
// the old app gives two episodes needs its numbers or air day; and the
// weakest placement gives way on a shared episode.
func TestOldListDayAndName(t *testing.T) {
	puff := spaced(7, ep(6, 1, "Little Miss"), ep(6, 2, "Night Mayor"), ep(6, 3, "Custody Battle"), ep(6, 5, "Aspirations"))
	puff.Episodes = append(puff.Episodes, metadata.Episode{Season: 6, Number: 4, Name: "City of Nutsville", AirDay: dayOf(puff, 6, 3)})
	d := dayOf(puff, 6, 3)
	pilots := spaced(7, ep(1, 1, "Pilot (1)"), ep(1, 3, "Third"))
	pilots.Episodes = append(pilots.Episodes, metadata.Episode{Season: 1, Number: 2, Name: "Pilot (2)", AirDay: dayOf(pilots, 1, 1)})
	bleach := spaced(7, ep(1, 41, "Reunion, Ichigo and Rukia"), ep(1, 114, "Reunion, Ichigo and Rukia and Soul Reapers"))
	twice := []library.OldEpisode{{Season: 2, Number: 21, Title: "Reunion, Ichigo and Rukia", AirDate: dayOf(bleach, 1, 41)},
		{Season: 6, Number: 5, Title: "Reunion, Ichigo and Rukia", AirDate: dayOf(bleach, 1, 114)}}
	runListCases(t, []listCase{
		{"air day and a close name, the numbers laid out apart", puff, "Show - S06E12-E13 - Custody Battle and City of Nutsvillle [WEBDL-720p].mkv",
			[]library.OldEpisode{{Season: 6, Number: 12, Title: "Custody Battle", AirDate: d}, {Season: 6, Number: 13, Title: "City of Nutsvillle", AirDate: d}},
			nil, []string{"S06E03", "S06E04"}, checkListDateName, ""},
		{"a name close to two episodes of that day", pilots, "Show - S01E05 - Pilot [WEBDL-720p].mkv",
			[]library.OldEpisode{{Season: 1, Number: 5, Title: "Pilot", AirDate: dayOf(pilots, 1, 1)}}, nil, nil, "", unplacedNoNumbers},
		{"a name close to two episodes, one aired that day", spaced(7, ep(1, 1, "Pilot (1)"), ep(1, 2, "Pilot (2)"), ep(1, 3, "Third")), "Show - S01E05 - Pilot [WEBDL-720p].mkv",
			[]library.OldEpisode{{Season: 1, Number: 5, Title: "Pilot", AirDate: "2021-01-03"}}, nil, nil, "", unplacedNoNumbers},
		{"a name the old app gives twice, its air day agreeing", bleach, "Show - S02E21 - Reunion Ichigo and Rukia [Bluray-1080p].mkv",
			twice[:1], twice, []string{"S01E41"}, checkListName, ""},
		{"a name the old app gives twice, its air day another's", bleach, "Show - S06E05 - Reunion Ichigo and Rukia [WEBDL-1080p].mkv",
			twice[1:], twice, nil, "", unplacedNoNumbers},
	})
	// The halves of a two-part episode kept as one here: the first, by its
	// numbers and air day, keeps it; the second, by air day and name only,
	// gives way.
	mask := spaced(7, ep(1, 1, "The Haunted Mask"), ep(1, 2, "Say Cheese"), ep(1, 3, "Night of the Living Dummy"))
	first, second := "Goosebumps - S01E01 - The Haunted Mask 1 [WEBRip-1080p].mkv", "Goosebumps - S01E02 - The Haunted Mask 2 [WEBRip-1080p].mkv"
	files := mapEpisodeFiles([]library.AdoptVideo{{Path: "Show/" + first, Size: 2 << 20}, {Path: "Show/" + second, Size: 1 << 20}}, mask, "aired")
	md := dayOf(mask, 1, 1)
	_, c := oldAppWins(files, mask, map[string][]library.OldEpisode{
		first:  {{Season: 1, Number: 1, Title: "The Haunted Mask (1)", AirDate: md}},
		second: {{Season: 1, Number: 2, Title: "The Haunted Mask (2)", AirDate: md}},
	}, nil)
	for _, f := range files {
		want := []string{"S01E01"}
		if strings.HasSuffix(f.Path, second) {
			want = nil
		}
		if !slices.Equal(f.Episodes, want) && (len(f.Episodes) > 0 || len(want) > 0) {
			t.Errorf("%s: %v (%s), want %v", f.Path, f.Episodes, f.Why, want)
		}
	}
	if c.Reasons[unplacedShared] != 1 {
		t.Errorf("reasons %v", c.Reasons)
	}
}
