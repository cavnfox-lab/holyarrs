package migrate

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	hshows "github.com/HolyArrs/holyarrs/app/backend/internal/shows"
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
// The show source here is source, which answers for the shows.
func sonarrShowLab(t *testing.T, source, seriesType string, shows []metadata.Show, old []TitleFile, files ...string) *moveLab {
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
	l.mv.Library.Shows = metadata.ShowSources{source: &manyShows{list: shows}}
	ctx := context.Background()
	defs, err := library.ReadShowDefaults(ctx, l.st.Read())
	if err != nil {
		t.Fatal(err)
	}
	defs.Source = source
	if err := hshows.SetShowDefaults(ctx, l.st, defs, domain.System); err != nil {
		t.Fatal(err)
	}
	sonarr := &Snapshot{Kind: Sonarr, Via: ViaAPI, Folders: []Folder{{Path: "/tv"}},
		Titles: []Title{{SourceID: 1, Kind: "show", Name: "Cunk on Earth", Year: 2022, IDs: cunkSonarr, Path: "/tv/Cunk on Earth", Monitored: true,
			Seasons: cunkSeasons, Files: old, Extra: map[string]any{"show_type": seriesType}}}}
	sonarr.finish()
	saved, err := Save(ctx, l.st, 1, sonarr)
	if err != nil {
		t.Fatal(err)
	}
	l.snaps = append(l.snaps, saved.ID)
	l.rules = append(l.rules, PathRule{From: "/tv", To: filepath.ToSlash(tv)})
	return l
}

// cunkThree is Cunk on Earth's first three episodes from source, a day
// apart, and the files Sonarr kept for the first two: the second file's
// name gives the third episode's name, while Sonarr has it as the second.
func cunkThree(source string) (metadata.Show, []TitleFile, []string) {
	sh := cunk(map[string]string{"tmdb": "211", "tvdb": "414217", "imdb": "tt16867040"})
	sh.Source = source
	names := []string{"In the Beginnings", "Faith/Off", "Renaissance Woman"}
	files := []string{"Season 01/Cunk on Earth - S01E01 - In the Beginnings WEBDL-1080p.mkv",
		"Season 01/Cunk on Earth - S01E02 - Renaissance Woman WEBDL-1080p.mkv"}
	var old []TitleFile
	for i, n := range names {
		aired := time.Date(2022, 9, 20+i, 21, 0, 0, 0, time.UTC)
		day := aired.Format("2006-01-02")
		sh.Episodes = append(sh.Episodes, metadata.Episode{Season: 1, Number: i + 1, Name: n, AirDate: &aired, AirDay: day})
		if i < len(files) {
			old = append(old, TitleFile{Name: filepath.Base(files[i]), Quality: "WEBDL-1080p", Episodes: []OldEpisode{{Season: 1, Number: i + 1, AirDate: day, Title: n}}})
		}
	}
	return sh, old, files
}

// On TheTVDB an anime show comes over in absolute order. Every file is
// checked against Sonarr's own list of its episodes, not only when
// seasons differ: the dry run counts the files the list will place, and a
// file whose name says another episode than Sonarr's list lands where
// Sonarr had it, and the line says so.
func TestMoveShowSeriesTypeAndSonarrList(t *testing.T) {
	sh, old, files := cunkThree("tvdb")
	l := sonarrShowLab(t, "tvdb", "anime", []metadata.Show{sh}, old, files...)
	it := item(t, l.plan(t), GroupTitles, cunkKey)
	if it.Title.EpisodeOrder != library.OrderAbsolute || !strings.Contains(it.Detail, "episodes by running number") {
		t.Fatalf("plan order %q, detail %q", it.Title.EpisodeOrder, it.Detail)
	}
	dry := l.mv.Run(context.Background(), 0, l.plan(t), true, domain.Actor{Kind: "user", ID: 1}, nil)
	if got := lineOf(t, dry, cunkKey); !strings.Contains(got.Detail, "Sonarr's own list places 1 files where their names disagree") ||
		!strings.Contains(got.Detail, "1 files' episode names disagree with their numbers") {
		t.Fatalf("dry run %+v", got)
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

// On TMDB, whose running numbers are counted by place, Sonarr's anime
// type does not become absolute order: the show keeps the default, and
// the plan says why.
func TestMoveAnimeTypeNeedsTheTVDB(t *testing.T) {
	sh, old, files := cunkThree("tmdb")
	l := sonarrShowLab(t, "tmdb", "anime", []metadata.Show{sh}, old, files...)
	p := l.plan(t)
	if it := item(t, p, GroupTitles, cunkKey); it.Title.EpisodeOrder != "" || strings.Contains(it.Detail, "running number") {
		t.Fatalf("plan order %q, detail %q", it.Title.EpisodeOrder, it.Detail)
	}
	if !slices.ContainsFunc(p.NotMoved, func(n NotMoved) bool { return strings.Contains(n.Why, "needs TheTVDB") }) {
		t.Fatalf("no warning in %+v", p.NotMoved)
	}
	if got := lineOf(t, l.move(t, Choices{}).Report, cunkKey); got.Result != ResAdopted {
		t.Fatalf("line %+v", got)
	}
	if n := l.count(t, `SELECT count(*) FROM titles WHERE kind = 'show' AND episode_order = 'aired'`); n != 1 {
		t.Fatalf("%d shows in aired order", n)
	}
}

// Sonarr's list decides every file it lists: a file whose episode there is
// no one episode here stays unlinked, though its name agrees with its
// numbers, and the dry run says so.
func TestMoveSonarrListEntryNotHereLeavesFileAlone(t *testing.T) {
	sh, old, files := cunkThree("tmdb")
	old[0].Episodes[0].Title = "In the Beginnings (Extended)"
	l := sonarrShowLab(t, "tmdb", "standard", []metadata.Show{sh}, old, files...)
	dry := l.mv.Run(context.Background(), 0, l.plan(t), true, domain.Actor{Kind: "user", ID: 1}, nil)
	if got := lineOf(t, dry, cunkKey); !strings.Contains(got.Detail, "1 files stay unlinked, as Sonarr's own list has them on episodes that are not each exactly one episode here") ||
		!strings.Contains(got.Detail, "Sonarr's own list finds its files' episodes here: 1 by name") ||
		!strings.Contains(got.Detail, "(1 no air day of its own or close name to confirm its numbers)") {
		t.Fatalf("dry run %+v", got)
	}
	if got := lineOf(t, l.move(t, Choices{}).Report, cunkKey); got.Result != ResAdopted {
		t.Fatalf("line %+v", got)
	}
	if n := l.count(t, `SELECT count(*) FROM files f JOIN slots s ON s.file_id = f.id WHERE f.relative_path LIKE ?`, "%"+filepath.Base(files[0])); n != 0 {
		t.Fatalf("%s holds %d episodes: Sonarr's entry is no episode here", files[0], n)
	}
	if n := l.count(t, `SELECT count(*) FROM files f JOIN slots s ON s.file_id = f.id WHERE f.relative_path LIKE ?`, "%"+filepath.Base(files[1])); n != 1 {
		t.Fatalf("%s holds %d episodes, want Sonarr's S01E02", files[1], n)
	}
	// The leftover says what was tried, for placing it by hand.
	var id int64
	if err := l.st.Read().QueryRow(`SELECT id FROM titles WHERE kind = 'show'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	los, err := l.mv.Library.Leftovers(context.Background(), id)
	if err != nil || len(los) != 1 || los[0].Reason != "old_list_unplaced" || !strings.Contains(los[0].Note, "no episode here has that name") ||
		!strings.Contains(los[0].Note, "no close name confirms it") {
		t.Fatalf("leftovers %+v %v", los, err)
	}
}

// Sonarr's whole episode list comes over by show, every regular episode
// with its numbers, air days and name, for seasons matched one for one.
func TestEpisodeDaysByTitle(t *testing.T) {
	rows := []any{
		map[string]any{"seriesid": 1.0, "seasonnumber": 1.0, "episodenumber": 2.0, "absoluteepisodenumber": 2.0, "airdate": "2022-09-21", "airdateutc": "2022-09-21T23:30:00Z", "title": "Faith/Off"},
		map[string]any{"seriesid": 1.0, "seasonnumber": 0.0, "episodenumber": 1.0, "airdate": "2022-09-01"},
		map[string]any{"seriesid": 2.0, "seasonnumber": 3.0, "episodenumber": 1.0, "airdate": "2023-01-02 00:00:00", "airdateutc": "2023-01-02 05:00:00Z"},
	}
	got := episodeDaysByTitle(episodeDayRows(rows, 0))
	want := map[int64][]OldEpisode{
		1: {{Season: 1, Number: 2, Absolute: 2, AirDate: "2022-09-21", AirDateUTC: "2022-09-21", Title: "Faith/Off"}},
		2: {{Season: 3, Number: 1, AirDate: "2023-01-02", AirDateUTC: "2023-01-02"}},
	}
	if len(got) != len(want) || !slices.Equal(got[1], want[1]) || !slices.Equal(got[2], want[2]) {
		t.Fatalf("%+v", got)
	}
}

// A daily show comes over in daily order; a standard one keeps aired.
func TestMoveShowDailyType(t *testing.T) {
	sh := cunk(map[string]string{"tmdb": "211", "tvdb": "414217", "imdb": "tt16867040"})
	l := sonarrShowLab(t, "tmdb", "1", []metadata.Show{sh}, nil)
	if it := item(t, l.plan(t), GroupTitles, cunkKey); it.Title.EpisodeOrder != library.OrderDaily || !strings.Contains(it.Detail, "episodes by air day") {
		t.Fatalf("daily plan %q %q", it.Title.EpisodeOrder, it.Detail)
	}
	l = sonarrShowLab(t, "tmdb", "standard", []metadata.Show{sh}, nil)
	if it := item(t, l.plan(t), GroupTitles, cunkKey); it.Title.EpisodeOrder != library.OrderAired || strings.Contains(it.Detail, "episodes by") {
		t.Fatalf("standard plan %q %q", it.Title.EpisodeOrder, it.Detail)
	}
}

// Sonarr's TheTVDB episode id, running number and UTC air day come over
// with each file's episodes.
func TestOldEpisodesKeepTheTVDBID(t *testing.T) {
	got := oldEpisodesByFile([]any{
		map[string]any{"episodeFileId": int64(7), "seasonNumber": int64(1), "episodeNumber": int64(2), "title": "Faith/Off", "airDate": "2022-09-21", "tvdbId": int64(9001),
			"absoluteEpisodeNumber": int64(2), "airDateUtc": "2022-09-21T23:30:00Z"},
		map[string]any{"episodeFileId": int64(8), "seasonNumber": int64(1), "episodeNumber": int64(3), "title": "Renaissance Woman", "airDateUtc": "2022-09-22 01:00:00+02:00"},
	})
	if got[7][0].TVDB != "9001" || got[8][0].TVDB != "" || got[7][0].Title != "Faith/Off" {
		t.Fatalf("%+v", got)
	}
	if got[7][0].Absolute != 2 || got[7][0].AirDateUTC != "2022-09-21" || got[8][0].Absolute != 0 || got[8][0].AirDateUTC != "2022-09-21" {
		t.Fatalf("running number and UTC air day %+v", got)
	}
	kept := keepEpisode(map[string]any{"episodefileid": int64(7), "tvdbid": int64(9001), "absoluteepisodenumber": int64(2), "airdateutc": "2022-09-21T23:30:00Z"})
	if kept["tvdbid"] == nil || kept["absoluteepisodenumber"] == nil || kept["airdateutc"] == nil {
		t.Fatalf("the API read drops the TheTVDB id, running number or UTC air time: %v", kept)
	}
}
