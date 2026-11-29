package migrate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// Sonarr's series type, as its API writes it or its backup keeps it,
// becomes the show's episode order.
func TestShowOrderFromSeriesType(t *testing.T) {
	cases := map[string]string{
		"anime": library.OrderAbsolute, "Anime": library.OrderAbsolute, "2": library.OrderAbsolute,
		"daily": library.OrderDaily, "1": library.OrderDaily,
		"standard": library.OrderAired, "0": library.OrderAired,
		"": "", "cartoon": "",
	}
	for in, want := range cases {
		if got := showOrder(in); got != want {
			t.Errorf("showOrder(%q) = %q, want %q", in, got, want)
		}
	}
}

// sonarrShowLab reads a Sonarr holding one show of the given series type,
// with files made in its folder and the episodes Sonarr lists for each.
func sonarrShowLab(t *testing.T, seriesType string, shows []metadata.Show, old []TitleFile, files ...string) *moveLab {
	t.Helper()
	l := newMoveLab(t)
	tv := filepath.Join(t.TempDir(), "tv")
	for _, f := range files {
		p := filepath.Join(tv, "Cunk on Earth", filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("not really an episode "+f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	l.mv.Library.Shows = metadata.ShowSources{"tmdb": &manyShows{list: shows}}
	sonarr := &Snapshot{Kind: Sonarr, Via: ViaAPI, Folders: []Folder{{Path: "/tv"}},
		Titles: []Title{{SourceID: 1, Kind: "show", Name: "Cunk on Earth", Year: 2022, IDs: cunkSonarr, Path: "/tv/Cunk on Earth", Monitored: true,
			Seasons: cunkSeasons, Files: old, Extra: map[string]any{"show_type": seriesType}}}}
	sonarr.finish()
	saved, err := Save(context.Background(), l.st, 1, sonarr)
	if err != nil {
		t.Fatal(err)
	}
	l.snaps = append(l.snaps, saved.ID)
	l.rules = append(l.rules, PathRule{From: "/tv", To: filepath.ToSlash(tv)})
	return l
}

// An anime show comes over in absolute order. Every file is checked
// against Sonarr's own list of its episodes, not only when seasons
// differ: a file whose name says another episode than Sonarr's list
// lands where Sonarr had it, and the line says so.
func TestMoveShowSeriesTypeAndSonarrList(t *testing.T) {
	sh := cunk(map[string]string{"tmdb": "211", "tvdb": "414217", "imdb": "tt16867040"})
	names := []string{"In the Beginnings", "Faith/Off", "Renaissance Woman"}
	var old []TitleFile
	files := []string{"Season 01/Cunk on Earth - S01E01 - In the Beginnings WEBDL-1080p.mkv",
		"Season 01/Cunk on Earth - S01E02 - Renaissance Woman WEBDL-1080p.mkv"}
	for i, n := range names {
		aired := time.Date(2022, 9, 20+i, 21, 0, 0, 0, time.UTC)
		day := aired.Format("2006-01-02")
		sh.Episodes = append(sh.Episodes, metadata.Episode{Season: 1, Number: i + 1, Name: n, AirDate: &aired, AirDay: day})
		if i < len(files) {
			// The second file's name gives the third episode's name; Sonarr
			// has it as the second episode.
			old = append(old, TitleFile{Name: filepath.Base(files[i]), Quality: "WEBDL-1080p", Episodes: []OldEpisode{{Season: 1, Number: i + 1, AirDate: day, Title: n}}})
		}
	}
	l := sonarrShowLab(t, "anime", []metadata.Show{sh}, old, files...)
	it := item(t, l.plan(t), GroupTitles, cunkKey)
	if it.Title.EpisodeOrder != library.OrderAbsolute || !strings.Contains(it.Detail, "episodes by running number") {
		t.Fatalf("plan order %q, detail %q", it.Title.EpisodeOrder, it.Detail)
	}
	got := lineOf(t, l.move(t, Choices{}).Report, cunkKey)
	if got.Result != ResAdopted || !strings.Contains(got.Detail, "1 files placed by Sonarr's own list") {
		t.Fatalf("line %+v", got)
	}
	if n := l.count(t, `SELECT count(*) FROM titles WHERE kind = 'show' AND episode_order = 'absolute'`); n != 1 {
		t.Fatalf("%d shows in absolute order", n)
	}
	// filled counts the episode's Slots holding the file.
	filled := func(ep int, file string) int {
		return l.count(t, `SELECT count(*) FROM slots s JOIN items i ON i.id = s.item_id JOIN files f ON f.id = s.file_id
			WHERE json_extract(i.numbers, '$.season') = 1 AND json_extract(i.numbers, '$.episode') = ? AND f.relative_path LIKE ?`, ep, "%"+filepath.Base(file))
	}
	if a, b := filled(1, files[0]), filled(2, files[1]); a != 1 || b != 1 {
		t.Fatalf("S01E01 %d, S01E02 %d: want each file on Sonarr's episode", a, b)
	}
	if n := l.count(t, `SELECT count(*) FROM slots s JOIN items i ON i.id = s.item_id WHERE json_extract(i.numbers, '$.episode') = 3 AND s.file_id IS NOT NULL`); n != 0 {
		t.Fatalf("S01E03 has %d files: the name won over Sonarr's list", n)
	}
}

// A daily show comes over in daily order; a standard one keeps aired.
func TestMoveShowDailyType(t *testing.T) {
	sh := cunk(map[string]string{"tmdb": "211", "tvdb": "414217", "imdb": "tt16867040"})
	l := sonarrShowLab(t, "1", []metadata.Show{sh}, nil)
	if it := item(t, l.plan(t), GroupTitles, cunkKey); it.Title.EpisodeOrder != library.OrderDaily || !strings.Contains(it.Detail, "episodes by air day") {
		t.Fatalf("daily plan %q %q", it.Title.EpisodeOrder, it.Detail)
	}
	l = sonarrShowLab(t, "standard", []metadata.Show{sh}, nil)
	if it := item(t, l.plan(t), GroupTitles, cunkKey); it.Title.EpisodeOrder != library.OrderAired || strings.Contains(it.Detail, "episodes by") {
		t.Fatalf("standard plan %q %q", it.Title.EpisodeOrder, it.Detail)
	}
}
