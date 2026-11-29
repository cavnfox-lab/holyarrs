package shows

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// spaced is a TMDB show of the given episodes, the regular ones aired gap
// days apart from 3 January 2021 in list order.
func spaced(gap int, eps ...metadata.Episode) metadata.Show {
	sh := metadata.Show{Source: "tmdb", Name: "Show", Year: 2021, Episodes: eps}
	day := time.Date(2021, 1, 3, 0, 0, 0, 0, time.UTC)
	for i := range sh.Episodes {
		if sh.Episodes[i].Season > 0 {
			sh.Episodes[i].AirDay = day.Format(time.DateOnly)
			day = day.AddDate(0, 0, gap)
		}
	}
	return sh
}

func ep(season, number int, name string) metadata.Episode {
	return metadata.Episode{Season: season, Number: number, Name: name}
}

// weekly is a show aired a week apart whose seasons start at 1 again,
// with two specials.
func weekly() metadata.Show {
	sh := spaced(7, ep(1, 1, "Hollow One"), ep(1, 2, "Hollow Two"), ep(1, 3, "Hollow Three"), ep(1, 4, "The Color of Magic"),
		ep(2, 1, "Second One"), ep(2, 2, "Second Two"))
	sh.Episodes = append(sh.Episodes, metadata.Episode{Season: 0, Number: 1, Name: "Behind the Scenes Special", AirDay: "2021-03-01"},
		metadata.Episode{Season: 0, Number: 2, Name: "Cast Interview", AirDay: "2021-03-08"})
	return sh
}

// dayOf is the air day of season s episode e of sh.
func dayOf(sh metadata.Show, s, e int) string {
	for _, x := range sh.Episodes {
		if x.Season == s && x.Number == e {
			return x.AirDay
		}
	}
	return ""
}

// When the old app's episode name matches no name here, its numbers and
// its air day, or its numbers and a close name, must agree on one episode;
// a special needs its air day and a close name. Every way that could put a
// file on the wrong episode leaves it alone.
func TestOldListNumbersAndDates(t *testing.T) {
	type oe = library.OldEpisode
	w := weekly()
	run := spaced(7, ep(1, 1, "Run One"), ep(1, 2, "Run Two"), ep(1, 3, "Run Three"), ep(2, 4, "Run Four"), ep(2, 5, "Run Five"))
	// This source opens season 1 with a prologue Sonarr does not list:
	// Sonarr's S01E02 is S01E03 here.
	shifted := spaced(7, ep(1, 1, "Prologue"), ep(1, 2, "Hollow One"), ep(1, 3, "Hollow Two"), ep(1, 4, "Hollow Three"))
	// The same, aired a night apart, and dated a day later here than in
	// Sonarr: Sonarr's S01E02 has the number and the air day of S01E02
	// here, which is another episode.
	nightly := spaced(1, ep(1, 1, "Prologue"), ep(1, 2, "Night A"), ep(1, 3, "Night B"), ep(1, 4, "Night C"))
	withIDs := lost(false)
	for i := range withIDs.Episodes {
		withIDs.Episodes[i].ID = fmt.Sprint(301 + i)
	}
	const file = "Show - S01E02 - Fremd [HDTV-720p].mkv"
	cases := []struct {
		name     string
		show     metadata.Show
		file     string
		old      []oe
		eps      []string
		check    string
		conflict int
	}{
		{"TheTVDB id", withIDs, "Lost (2004) - S01E04 - Tabula Rasa [Bluray-1080p].mkv", []oe{{Season: 1, Number: 4, Title: "Walkabout (old name)", TVDB: "304"}},
			[]string{"S01E04"}, checkListID, 0},
		{"exact name", w, file, []oe{{Season: 1, Number: 2, Title: "Hollow Two"}}, []string{"S01E02"}, checkListName, 0},
		{"numbers and air day, the name in another language", w, file, []oe{{Season: 1, Number: 2, Title: "Zweite Folge", AirDate: dayOf(w, 1, 2)}},
			[]string{"S01E02"}, checkListNumberDate, 0},
		{"the UTC air day counts too", w, file, []oe{{Season: 1, Number: 3, Title: "Dritte", AirDate: "2021-01-16", AirDateUTC: dayOf(w, 1, 3)}},
			[]string{"S01E03"}, checkListNumberDate, 0},
		{"numbers and a close name, the air day a day off", w, file, []oe{{Season: 1, Number: 4, Title: "The Colour of Magic", AirDate: "2021-01-25"}},
			[]string{"S01E04"}, checkListNumberName, 0},
		{"a running number in a show numbered on across seasons", run, file, []oe{{Season: 2, Number: 1, Absolute: 4, Title: "Fremd", AirDate: dayOf(run, 2, 4)}},
			[]string{"S02E04"}, checkListNumberDate, 0},
		{"a running number is no episode number where seasons start at 1 again", w, file, []oe{{Season: 9, Number: 9, Absolute: 2, Title: "Fremd", AirDate: dayOf(w, 2, 2)}},
			nil, "", 1},
		{"a running number counted by place, the seasons laid out otherwise", w, file, []oe{{Season: 9, Number: 9, Absolute: 5, Title: "Fremd", AirDate: dayOf(w, 2, 1)}},
			[]string{"S02E01"}, checkListNumberDate, 0},
		{"shifted numbers with exact air days", shifted, file, []oe{{Season: 1, Number: 2, Title: "Zweite", AirDate: dayOf(shifted, 1, 3)}},
			nil, "", 1},
		{"shifted numbers with air days a day off", nightly, file, []oe{{Season: 1, Number: 2, Title: "Zwei", AirDate: "2021-01-04"}},
			nil, "", 0},
		{"a name close to another episode than its numbers and air day", w, file, []oe{{Season: 1, Number: 1, Title: "Hollow Twoo", AirDate: dayOf(w, 1, 1)}},
			nil, "", 1},
		{"a name close to another episode than its numbers, with no air day", w, file, []oe{{Season: 1, Number: 1, Title: "Hollow Twoo"}},
			nil, "", 1},
		{"a special by its air day and a close name", w, "Show - S00E05 - Fremd [HDTV-720p].mkv", []oe{{Season: 0, Number: 5, Title: "Behind the Scenes Specials", AirDate: "2021-03-01"}},
			[]string{"S00E01"}, checkListDateName, 0},
		{"a special by its numbers and air day alone", w, "Show - S00E01 - Fremd [HDTV-720p].mkv", []oe{{Season: 0, Number: 1, Title: "Making Of", AirDate: "2021-03-01"}},
			nil, "", 0},
		{"a double episode, both by numbers and air day", w, "Show - S01E01-E02 - Doppel [HDTV-720p].mkv",
			[]oe{{Season: 1, Number: 1, Title: "Doppel 1", AirDate: dayOf(w, 1, 1)}, {Season: 1, Number: 2, Title: "Doppel 2", AirDate: dayOf(w, 1, 2)}},
			[]string{"S01E01", "S01E02"}, checkListNumberDate, 0},
		{"a double episode one part of which is not placed", w, "Show - S01E01-E02 - Doppel [HDTV-720p].mkv",
			[]oe{{Season: 1, Number: 1, Title: "Doppel 1", AirDate: dayOf(w, 1, 1)}, {Season: 1, Number: 3, Title: "Doppel 3", AirDate: dayOf(w, 1, 4)}},
			nil, "", 1},
		{"a double episode takes its weakest part's rule", w, "Show - S01E03-E04 - Doppel [HDTV-720p].mkv",
			[]oe{{Season: 1, Number: 3, Title: "Hollow Three"}, {Season: 1, Number: 4, Title: "The Colour of Magic"}},
			[]string{"S01E03", "S01E04"}, checkListNumberName, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := mapEpisodeFiles([]library.AdoptVideo{{Path: "Show/" + c.file, Size: 1 << 20}}, c.show, "aired")
			_, got := oldAppWins(files, c.show, &library.OldShow{Episodes: map[string][]oe{c.file: c.old}})
			f := files[0]
			if !slices.Equal(f.Episodes, c.eps) && (len(f.Episodes) > 0 || len(c.eps) > 0) {
				t.Errorf("episodes %v (%s), want %v", f.Episodes, f.Why, c.eps)
			}
			if f.Check != c.check || got.Conflict != c.conflict {
				t.Errorf("check %q, %d conflicts, want %q and %d (%s)", f.Check, got.Conflict, c.check, c.conflict, f.Why)
			}
			if len(c.eps) == 0 && (!f.OldList || f.Why == "" || got.Unplaced != 1) {
				t.Errorf("left alone without the old list's reason: %+v", f)
			}
			if len(c.eps) > 0 && got.By[c.check] != 1 {
				t.Errorf("counts %+v, want one %s", got.By, c.check)
			}
		})
	}
}

// A source numbers episodes on across seasons when each season starts
// past the end of the one before; one season says nothing.
func TestContinuousNumbers(t *testing.T) {
	cases := []struct {
		name string
		show metadata.Show
		want bool
	}{
		{"numbered on", spaced(7, ep(1, 1, "a"), ep(1, 2, "b"), ep(2, 3, "c"), ep(3, 4, "d")), true},
		{"seasons start at 1 again", weekly(), false},
		{"one season", spaced(7, ep(1, 1, "a"), ep(1, 2, "b")), false},
		{"seasons that overlap", spaced(7, ep(1, 1, "a"), ep(1, 5, "b"), ep(2, 3, "c")), false},
	}
	for _, c := range cases {
		if got := newEpisodeIndex(c.show).continuous(); got != c.want {
			t.Errorf("%s: continuous %v, want %v", c.name, got, c.want)
		}
	}
}
