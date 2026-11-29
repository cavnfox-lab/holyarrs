package shows

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// sameDay is a season released all on one day, which this source opens
// with a prologue the old app did not list.
func sameDay() metadata.Show {
	sh := metadata.Show{Source: "tmdb", Name: "Show", Year: 2023}
	for i, n := range []string{"Prologue", "Alpha", "Beta", "Gamma"} {
		sh.Episodes = append(sh.Episodes, metadata.Episode{Season: 1, Number: i + 1, Name: n, AirDay: "2023-03-10"})
	}
	return sh
}

// miniseries aired on three nights in a row, which this source dates a
// day later than the old app did.
func miniseries() metadata.Show {
	sh := metadata.Show{Source: "tmdb", Name: "Show", Year: 2020}
	for i, n := range []string{"The Arrival", "The Storm", "The End"} {
		sh.Episodes = append(sh.Episodes, metadata.Episode{Season: 1, Number: i + 1, Name: n, AirDay: fmt.Sprintf("2020-01-%02d", i+2)})
	}
	return sh
}

// The old app's list of each file's episodes decides every file it lists:
// it wins where it and the file's name disagree, and a file whose old
// episode is not exactly one episode here is left alone, whatever its name
// gives.
func TestOldAppWins(t *testing.T) {
	type oe = library.OldEpisode
	const (
		advance = "Fullmetal Alchemist Brotherhood - S01E21 - 022 - Advance of the Fool [Bluray-1080p].mkv"
		swapTwo = "Lab Show - S03E03 - Swap Two [HDTV-720p].mkv"
		swapOne = "Lab Show - S03E03 - Swap One [HDTV-720p].mkv"
		bare21  = "[SubsPlease] Fullmetal Alchemist Brotherhood - 21 (1080p).mkv"
		tabula  = "Lost (2004) - S01E03 - Tabula Rasa [Bluray-1080p].mkv"
		pilot1  = "Lost (2004) - S01E01 - Pilot (1) [Bluray-1080p].mkv"
		pilot2  = "Lost (2004) - S01E02 - Pilot (2) [Bluray-1080p].mkv"
		alpha   = "Show - S01E01 - Alpha [WEBDL-1080p].mkv"
		beta    = "Show - S01E02 - Beta [WEBDL-1080p].mkv"
		scene3  = "Show.S01E03.1080p.WEB-DL-GRP.mkv"
		night1  = "Show - S01E01 - Episode 1 [HDTV-720p].mkv"
		night2  = "Show - S01E02 - Episode 2 [HDTV-720p].mkv"
	)
	pilotDay := func(apart bool) metadata.Show {
		sh := lost(true)
		sh.Episodes[0].AirDay = "2004-09-22"
		if apart {
			sh.Episodes[1].AirDay, sh.Episodes[2].AirDay = "2004-09-29", "2004-10-06"
		}
		return sh
	}
	withIDs := func() metadata.Show {
		sh := lost(false)
		for i := range sh.Episodes {
			sh.Episodes[i].ID = fmt.Sprint(301 + i)
		}
		return sh
	}
	// The fansub run around TheTVDB's gap, and One Piece past it, that the
	// file names alone leave alone: Sonarr's list places each, its numbers
	// TheTVDB's (S01E21 is broadcast 21, TheTVDB's running number 22).
	fansub := func(n int) string {
		return fmt.Sprintf("[HorribleSubs] Fullmetal Alchemist Brotherhood - %02d [1080p].mkv", n)
	}
	runFiles, runOld, runWant := []string{}, map[string][]oe{}, map[string][]string{}
	for n := 20; n <= 25; n++ {
		title := map[int]string{20: "Father Before the Grave", 21: "Advance of the Fool", 22: "Distant Backs"}[n]
		if title == "" {
			title = fmt.Sprintf("Story %02d", n)
		}
		runFiles = append(runFiles, fansub(n))
		runOld[fansub(n)] = []oe{{Season: 1, Number: n, Title: title}}
		runWant[fansub(n)] = []string{fmt.Sprintf("S01E%02d", n)}
	}
	const moon = "[Erai-raws] One Piece - 1085 [1080p].mkv"
	cases := []struct {
		name  string
		show  metadata.Show
		files []string
		old   map[string][]oe
		want  map[string][]string
		notes int
		lost  int
	}{
		{"the list agrees: nothing changes", fmab("tvdb", true), []string{advance},
			map[string][]oe{advance: {{Season: 1, Number: 21, Title: "Advance of the Fool"}}},
			map[string][]string{advance: {"S01E21"}}, 0, 0},
		{"the list wins over a name", labSeasons(), []string{swapTwo},
			map[string][]oe{swapTwo: {{Season: 3, Number: 3, Title: "Swap One"}}},
			map[string][]string{swapTwo: {"S03E03"}}, 1, 0},
		{"the list wins over a name that agrees with its numbers", labSeasons(), []string{swapOne},
			map[string][]oe{swapOne: {{Season: 3, Number: 4, Title: "Swap Two"}}},
			map[string][]string{swapOne: {"S03E04"}}, 1, 0},
		{"the list links a file its name left alone", fmab("tvdb", true), []string{bare21},
			map[string][]oe{bare21: {{Season: 0, Number: 1, Title: "The Blind Alchemist"}}},
			map[string][]string{bare21: {"S00E01"}}, 1, 0},
		{"the list places a fansub run on TheTVDB", fmab("tvdb", true), runFiles, runOld, runWant, 6, 0},
		{"the list places a fansub run on TMDB", fmab("tmdb", true), runFiles, runOld, runWant, 6, 0},
		{"the list places One Piece 1085 on TheTVDB", onePiece("tvdb"), []string{moon},
			map[string][]oe{moon: {{Season: 21, Number: 194, Title: "Toward the Moon", TVDB: "9194"}}},
			map[string][]string{moon: {"S21E194"}}, 1, 0},
		{"the list places One Piece 1085 on TMDB by its name", onePiece("tmdb"), []string{moon},
			map[string][]oe{moon: {{Season: 21, Number: 194, Title: "Toward the Moon", TVDB: "9194"}}},
			map[string][]string{moon: {"S21E195"}}, 1, 0},
		{"a file the list does not hold is left alone", lost(false), []string{tabula, "Lost.S01E03.720p.HDTV-GRP.mkv"},
			map[string][]oe{"Lost.S01E03.720p.HDTV-GRP.mkv": {{Season: 1, Number: 3, Title: "Tabula Rasa"}}},
			map[string][]string{tabula: nil, "Lost.S01E03.720p.HDTV-GRP.mkv": {"S01E03"}}, 1, 1},
		{"an old episode not found here leaves the file alone, whatever its name gives", labSeasons(), []string{swapTwo},
			map[string][]oe{swapTwo: {{Season: 3, Number: 3, Title: "Another Name"}}},
			map[string][]string{swapTwo: nil}, 0, 1},
		// Two listed files on one episode: the one more signals agree on
		// keeps it (name and numbers over a name alone); as many, neither.
		{"two listed files on one episode: the surer keeps it", lost(true), []string{tabula, "Lost.S01E02.720p.HDTV-GRP.mkv"},
			map[string][]oe{tabula: {{Season: 1, Number: 3, Title: "Tabula Rasa"}}, "Lost.S01E02.720p.HDTV-GRP.mkv": {{Season: 1, Number: 2, Title: "Tabula Rasa"}}},
			map[string][]string{tabula: nil, "Lost.S01E02.720p.HDTV-GRP.mkv": {"S01E02"}}, 1, 1},
		{"two listed files on one episode as surely are both left alone", lost(true), []string{tabula, "Lost.S01E04.720p.HDTV-GRP.mkv"},
			map[string][]oe{tabula: {{Season: 1, Number: 3, Title: "Tabula Rasa"}}, "Lost.S01E04.720p.HDTV-GRP.mkv": {{Season: 1, Number: 4, Title: "Tabula Rasa"}}},
			map[string][]string{tabula: nil, "Lost.S01E04.720p.HDTV-GRP.mkv": nil}, 0, 2},
		{"a stand-in name and a shared air day place only the episode with those numbers", pilotDay(true), []string{pilot1, pilot2},
			map[string][]oe{pilot1: {{Season: 1, Number: 1, Title: "TBA", AirDate: "2004-09-22"}}, pilot2: {{Season: 1, Number: 2, Title: "TBA", AirDate: "2004-09-22"}}},
			map[string][]string{pilot1: {"S01E01"}, pilot2: nil}, 0, 1},
		// An episode next to it with no air day may have aired within a day.
		{"an undated episode beside it leaves its numbers and air day unconfirmed", pilotDay(false), []string{pilot1},
			map[string][]oe{pilot1: {{Season: 1, Number: 1, Title: "TBA", AirDate: "2004-09-22"}}},
			map[string][]string{pilot1: nil}, 0, 1},
		{"TheTVDB episode id settles a renamed episode", withIDs(), []string{"Lost (2004) - S01E04 - Tabula Rasa [Bluray-1080p].mkv"},
			map[string][]oe{"Lost (2004) - S01E04 - Tabula Rasa [Bluray-1080p].mkv": {{Season: 1, Number: 4, Title: "Walkabout (old name)", TVDB: "304"}}},
			map[string][]string{"Lost (2004) - S01E04 - Tabula Rasa [Bluray-1080p].mkv": {"S01E04"}}, 1, 0},
		// A season that came out on one day, laid out one episode on here:
		// the old app's names place its files, the shared day alone never.
		{"same-day season goes by the old app's names", sameDay(), []string{alpha, beta, scene3},
			map[string][]oe{alpha: {{Season: 1, Number: 1, Title: "Alpha", AirDate: "2023-03-10"}},
				beta:   {{Season: 1, Number: 2, Title: "Beta", AirDate: "2023-03-10"}},
				scene3: {{Season: 1, Number: 3, Title: "Gamma", AirDate: "2023-03-10"}}},
			map[string][]string{alpha: {"S01E02"}, beta: {"S01E03"}, scene3: {"S01E04"}}, 1, 0},
		{"same-day season with no names in the old app's list", sameDay(), []string{alpha, scene3},
			map[string][]oe{alpha: {{Season: 1, Number: 1, AirDate: "2023-03-10"}}, scene3: {{Season: 1, Number: 3, AirDate: "2023-03-10"}}},
			map[string][]string{alpha: nil, scene3: nil}, 0, 2},
		// A stand-in name in the old app's list, on air days a day off: the
		// only episode of the day must also have the old app's numbers.
		{"a stand-in name a day off places nothing", miniseries(), []string{night1, night2},
			map[string][]oe{night1: {{Season: 1, Number: 1, Title: "Episode 1", AirDate: "2020-01-01"}}, night2: {{Season: 1, Number: 2, Title: "Episode 2", AirDate: "2020-01-02"}}},
			map[string][]string{night1: nil, night2: nil}, 0, 2},
		{"a stand-in name on its own day with its numbers, a night from the next, places nothing", miniseries(), []string{night2},
			map[string][]oe{night2: {{Season: 1, Number: 2, Title: "Episode 2", AirDate: "2020-01-03"}}},
			map[string][]string{night2: nil}, 0, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var vids []library.AdoptVideo
			for i, p := range c.files {
				vids = append(vids, library.AdoptVideo{Path: "Show/" + p, Size: int64(10-i) << 20})
			}
			files := mapEpisodeFiles(vids, c.show, "aired")
			notes, got := oldAppWins(files, c.show, &library.OldShow{Episodes: c.old})
			if len(notes) != c.notes || got.Unplaced != c.lost {
				t.Errorf("notes %q and %d left alone, want %d and %d", notes, got.Unplaced, c.notes, c.lost)
			}
			for _, f := range files {
				w := c.want[strings.TrimPrefix(f.Path, "Show/")]
				if !slices.Equal(f.Episodes, w) && (len(f.Episodes) > 0 || len(w) > 0) {
					t.Errorf("%s: %v (%s), want %v", f.Path, f.Episodes, f.Why, w)
				}
				if len(f.Keys) != len(f.Episodes) {
					t.Errorf("%s: %d keys for %d episodes", f.Path, len(f.Keys), len(f.Episodes))
				}
				if len(f.Episodes) == 0 && f.Why == "" {
					t.Errorf("%s: left alone with no reason", f.Path)
				}
			}
			for _, n := range notes {
				if !strings.Contains(n, "the old app") {
					t.Errorf("note %q", n)
				}
			}
		})
	}
}
