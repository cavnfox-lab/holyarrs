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

// The old app's list of each file's episodes is checked for every file,
// and wins where it and the file's name disagree.
func TestOldAppWins(t *testing.T) {
	type oe = library.OldEpisode
	cases := []struct {
		name  string
		show  metadata.Show
		files []string
		old   map[string][]oe
		want  map[string][]string
		notes int
	}{
		{"the list agrees: nothing changes", fmab("tvdb", true),
			[]string{"Fullmetal Alchemist Brotherhood - S01E21 - 022 - Advance of the Fool [Bluray-1080p].mkv"},
			map[string][]oe{"Fullmetal Alchemist Brotherhood - S01E21 - 022 - Advance of the Fool [Bluray-1080p].mkv": {{Season: 1, Number: 21, Title: "Advance of the Fool"}}},
			map[string][]string{"Fullmetal Alchemist Brotherhood - S01E21 - 022 - Advance of the Fool [Bluray-1080p].mkv": {"S01E21"}}, 0},
		{"the list wins over a name", labSeasons(),
			[]string{"Lab Show - S03E03 - Swap Two [HDTV-720p].mkv"},
			map[string][]oe{"Lab Show - S03E03 - Swap Two [HDTV-720p].mkv": {{Season: 3, Number: 3, Title: "Swap One"}}},
			map[string][]string{"Lab Show - S03E03 - Swap Two [HDTV-720p].mkv": {"S03E03"}}, 1},
		{"the list links a file its name left alone", fmab("tvdb", true),
			[]string{"[SubsPlease] Fullmetal Alchemist Brotherhood - 21 (1080p).mkv"},
			map[string][]oe{"[SubsPlease] Fullmetal Alchemist Brotherhood - 21 (1080p).mkv": {{Season: 0, Number: 1, Title: "The Blind Alchemist"}}},
			map[string][]string{"[SubsPlease] Fullmetal Alchemist Brotherhood - 21 (1080p).mkv": {"S00E01"}}, 1},
		{"a file the list does not hold gives up the episode", lost(false),
			[]string{"Lost (2004) - S01E03 - Tabula Rasa [Bluray-1080p].mkv", "Lost.S01E03.720p.HDTV-GRP.mkv"},
			map[string][]oe{"Lost.S01E03.720p.HDTV-GRP.mkv": {{Season: 1, Number: 3, Title: "Tabula Rasa"}}},
			map[string][]string{"Lost (2004) - S01E03 - Tabula Rasa [Bluray-1080p].mkv": nil, "Lost.S01E03.720p.HDTV-GRP.mkv": {"S01E03"}}, 2},
		{"an old episode not found here changes nothing", labSeasons(),
			[]string{"Lab Show - S03E03 - Swap Two [HDTV-720p].mkv"},
			map[string][]oe{"Lab Show - S03E03 - Swap Two [HDTV-720p].mkv": {{Season: 3, Number: 3, Title: "Another Name"}}},
			map[string][]string{"Lab Show - S03E03 - Swap Two [HDTV-720p].mkv": {"S03E04"}}, 0},
		{"two listed files on one episode change nothing", func() metadata.Show { sh := lost(true); sh.Episodes[0].AirDay = "2004-09-22"; return sh }(),
			[]string{"Lost (2004) - S01E01 - Pilot (1) [Bluray-1080p].mkv", "Lost (2004) - S01E02 - Pilot (2) [Bluray-1080p].mkv"},
			map[string][]oe{"Lost (2004) - S01E01 - Pilot (1) [Bluray-1080p].mkv": {{Season: 1, Number: 1, Title: "TBA", AirDate: "2004-09-22"}},
				"Lost (2004) - S01E02 - Pilot (2) [Bluray-1080p].mkv": {{Season: 1, Number: 2, Title: "TBA", AirDate: "2004-09-22"}}},
			map[string][]string{"Lost (2004) - S01E01 - Pilot (1) [Bluray-1080p].mkv": {"S01E01"}, "Lost (2004) - S01E02 - Pilot (2) [Bluray-1080p].mkv": nil}, 0},
		{"TheTVDB episode id settles a renamed episode", func() metadata.Show {
			sh := lost(false)
			for i := range sh.Episodes {
				sh.Episodes[i].ID = fmt.Sprint(301 + i)
			}
			return sh
		}(),
			[]string{"Lost (2004) - S01E04 - Tabula Rasa [Bluray-1080p].mkv"},
			map[string][]oe{"Lost (2004) - S01E04 - Tabula Rasa [Bluray-1080p].mkv": {{Season: 1, Number: 4, Title: "Walkabout (old name)", TVDB: "304"}}},
			map[string][]string{"Lost (2004) - S01E04 - Tabula Rasa [Bluray-1080p].mkv": {"S01E04"}}, 1},
		// A season that came out on one day, laid out one episode on here:
		// the old app's names place its files, the shared day alone never.
		{"same-day season goes by the old app's names", sameDay(),
			[]string{"Show - S01E01 - Alpha [WEBDL-1080p].mkv", "Show - S01E02 - Beta [WEBDL-1080p].mkv", "Show.S01E03.1080p.WEB-DL-GRP.mkv"},
			map[string][]oe{"Show - S01E01 - Alpha [WEBDL-1080p].mkv": {{Season: 1, Number: 1, Title: "Alpha", AirDate: "2023-03-10"}},
				"Show - S01E02 - Beta [WEBDL-1080p].mkv": {{Season: 1, Number: 2, Title: "Beta", AirDate: "2023-03-10"}},
				"Show.S01E03.1080p.WEB-DL-GRP.mkv":       {{Season: 1, Number: 3, Title: "Gamma", AirDate: "2023-03-10"}}},
			map[string][]string{"Show - S01E01 - Alpha [WEBDL-1080p].mkv": {"S01E02"}, "Show - S01E02 - Beta [WEBDL-1080p].mkv": {"S01E03"},
				"Show.S01E03.1080p.WEB-DL-GRP.mkv": {"S01E04"}}, 1},
		{"same-day season with no names in the old app's list", sameDay(),
			[]string{"Show - S01E01 - Alpha [WEBDL-1080p].mkv", "Show.S01E03.1080p.WEB-DL-GRP.mkv"},
			map[string][]oe{"Show - S01E01 - Alpha [WEBDL-1080p].mkv": {{Season: 1, Number: 1, AirDate: "2023-03-10"}},
				"Show.S01E03.1080p.WEB-DL-GRP.mkv": {{Season: 1, Number: 3, AirDate: "2023-03-10"}}},
			map[string][]string{"Show - S01E01 - Alpha [WEBDL-1080p].mkv": {"S01E02"}, "Show.S01E03.1080p.WEB-DL-GRP.mkv": nil}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var vids []library.AdoptVideo
			for i, p := range c.files {
				vids = append(vids, library.AdoptVideo{Path: "Show/" + p, Size: int64(10-i) << 20})
			}
			files := mapEpisodeFiles(vids, c.show, "aired")
			old := map[string][]library.OldEpisode{}
			for k, v := range c.old {
				old[k] = v
			}
			notes := oldAppWins(files, c.show, old)
			if len(notes) != c.notes {
				t.Errorf("notes %q, want %d", notes, c.notes)
			}
			for _, f := range files {
				w := c.want[strings.TrimPrefix(f.Path, "Show/")]
				if !slices.Equal(f.Episodes, w) && (len(f.Episodes) > 0 || len(w) > 0) {
					t.Errorf("%s: %v (%s), want %v", f.Path, f.Episodes, f.Why, w)
				}
				if len(f.Keys) != len(f.Episodes) {
					t.Errorf("%s: %d keys for %d episodes", f.Path, len(f.Keys), len(f.Episodes))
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
