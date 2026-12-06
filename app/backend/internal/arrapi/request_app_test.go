package arrapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// What the Silo "Sonarr & Radarr Requests" plugin sends and reads, as its
// own types name the fields. The field lists are copied here so a change in
// an answer shows up as a failed decode; nothing is imported from the
// plugin.

type pluginRootFolder struct {
	Path       string `json:"path"`
	FreeSpace  int64  `json:"freeSpace"`
	TotalSpace int64  `json:"totalSpace"`
	Accessible bool   `json:"accessible"`
}

type pluginNamed struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Label string `json:"label"`
}

type pluginMovie struct {
	ID                  int                `json:"id,omitempty"`
	Title               string             `json:"title,omitempty"`
	TMDBID              int                `json:"tmdbId,omitempty"`
	Year                int                `json:"year,omitempty"`
	TitleSlug           string             `json:"titleSlug,omitempty"`
	QualityProfileID    int                `json:"qualityProfileId,omitempty"`
	RootFolderPath      string             `json:"rootFolderPath,omitempty"`
	Monitored           bool               `json:"monitored"`
	MinimumAvailability string             `json:"minimumAvailability,omitempty"`
	Tags                []int              `json:"tags,omitempty"`
	AddOptions          pluginAddMovieOpts `json:"addOptions,omitempty"`
}

type pluginAddMovieOpts struct {
	SearchForMovie bool   `json:"searchForMovie"`
	Monitor        string `json:"monitor,omitempty"`
}

type pluginMovieStatus struct {
	ID      int  `json:"id,omitempty"`
	HasFile bool `json:"hasFile"`
}

type pluginSeries struct {
	ID               int                 `json:"id,omitempty"`
	Title            string              `json:"title,omitempty"`
	TVDBID           int                 `json:"tvdbId,omitempty"`
	TMDBID           int                 `json:"tmdbId,omitempty"`
	TitleSlug        string              `json:"titleSlug,omitempty"`
	QualityProfileID int                 `json:"qualityProfileId,omitempty"`
	RootFolderPath   string              `json:"rootFolderPath,omitempty"`
	SeasonFolder     bool                `json:"seasonFolder"`
	Monitored        bool                `json:"monitored"`
	SeriesType       string              `json:"seriesType,omitempty"`
	Tags             []int               `json:"tags,omitempty"`
	Seasons          []pluginSeason      `json:"seasons,omitempty"`
	MonitorNewItems  string              `json:"monitorNewItems,omitempty"`
	Language         *struct{ ID int }   `json:"language,omitempty"`
	AddOptions       pluginAddSeriesOpts `json:"addOptions,omitempty"`
	Statistics       pluginSeriesStats   `json:"statistics"`
}

type pluginSeason struct {
	SeasonNumber int                `json:"seasonNumber"`
	Monitored    bool               `json:"monitored"`
	Statistics   *pluginSeriesStats `json:"statistics,omitempty"`
}

type pluginAddSeriesOpts struct {
	Monitor                      string `json:"monitor,omitempty"`
	SearchForMissingEpisodes     bool   `json:"searchForMissingEpisodes"`
	SearchForCutoffUnmetEpisodes bool   `json:"searchForCutoffUnmetEpisodes,omitempty"`
}

type pluginSeriesStats struct {
	EpisodeCount     int `json:"episodeCount"`
	EpisodeFileCount int `json:"episodeFileCount"`
}

type pluginQueue struct {
	ID                      int        `json:"id,omitempty"`
	MovieID                 int        `json:"movieId,omitempty"`
	SeriesID                int        `json:"seriesId,omitempty"`
	SeasonNumber            *int       `json:"seasonNumber,omitempty"`
	Title                   string     `json:"title,omitempty"`
	Status                  string     `json:"status,omitempty"`
	TrackedDownloadStatus   string     `json:"trackedDownloadStatus,omitempty"`
	TrackedDownloadState    string     `json:"trackedDownloadState,omitempty"`
	DownloadID              string     `json:"downloadId,omitempty"`
	OutputPath              string     `json:"outputPath,omitempty"`
	Size                    float64    `json:"size,omitempty"`
	SizeLeft                float64    `json:"sizeleft,omitempty"`
	EstimatedCompletionTime *time.Time `json:"estimatedCompletionTime,omitempty"`
}

type pluginEpisode struct {
	ID           int  `json:"id"`
	SeasonNumber int  `json:"seasonNumber"`
	Monitored    bool `json:"monitored"`
}

// requestAppRig serves both sides over one store, with a Library that can
// add, the way the app wires them.
type requestAppRig struct {
	*pinRig
	deps Deps
	mov  string // the movie Library folder
}

type labShows struct{ show metadata.Show }

func (l labShows) SearchShows(context.Context, string) ([]metadata.Show, error) {
	s := l.show
	s.Episodes = nil
	return []metadata.Show{s}, nil
}

func (l labShows) Show(_ context.Context, id string) (metadata.Show, error) {
	kind, v, _ := strings.Cut(id, ":")
	if l.show.IDs[kind] != v {
		return metadata.Show{}, metadata.ErrShowNotFound
	}
	return l.show, nil
}

func newRequestAppRig(t *testing.T) *requestAppRig {
	t.Helper()
	r := &requestAppRig{pinRig: newPinRig(t)}
	lf, err := library.AddFolder(context.Background(), r.st, library.FolderInput{Path: t.TempDir(), Kind: "movie", Label: "Movies"}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	r.mov = lf.Path
	day := func(s string) *time.Time { d, _ := time.Parse("2006-01-02", s); return &d }
	films := &metadata.Static{Movies: []metadata.Movie{{Name: "Lab Film", Year: 2020, OriginalLanguage: "en", Overview: "A film.", Runtime: 100,
		IDs: map[string]string{"tmdb": "603", "imdb": "tt0133093"}, CinemaDate: day("2020-01-01"), DigitalDate: day("2020-03-01")}}}
	show := metadata.Show{Source: "tvdb", Name: "Lab Show", Year: 2025, Status: "running", Network: "Lab TV",
		IDs:     map[string]string{"tvdb": "200", "tmdb": "100", "imdb": "tt0100"},
		Seasons: []metadata.Season{{Number: 0}, {Number: 1}, {Number: 2}},
		Episodes: []metadata.Episode{
			{Season: 0, Number: 1, Name: "Extra", ID: "x1", AirDay: "2025-03-01", AirDate: ptr(time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC))},
			{Season: 1, Number: 1, Name: "Pilot", ID: "a1", AirDay: "2025-01-05", AirDate: ptr(time.Date(2025, 1, 6, 2, 0, 0, 0, time.UTC))},
			{Season: 1, Number: 2, Name: "Second", ID: "a2", AirDay: "2025-01-12", AirDate: ptr(time.Date(2025, 1, 13, 2, 0, 0, 0, time.UTC))},
			{Season: 2, Number: 1, Name: "Return", ID: "b1", AirDay: "2026-10-11", AirDate: ptr(time.Date(2026, 10, 12, 2, 0, 0, 0, time.UTC))},
		}}
	src := labShows{show}
	q := jobs.New(r.st, jobs.Options{})
	lib := &library.Service{Store: r.st, Queue: q, Metadata: films, Shows: metadata.ShowSources{"tvdb": src, "tmdb": src, "tvmaze": src},
		Now: func() time.Time { return pinClock }}
	r.deps = Deps{Store: r.st, Library: lib, Metadata: films, Queue: q, Now: func() time.Time { return pinClock }}
	return r
}

// call sends one request to a side the way an app does and returns the
// status and body.
func (r *requestAppRig) call(side, method, path, body string) (int, []byte) {
	r.t.Helper()
	h := Sonarr(r.deps)
	if side == "radarr" {
		h = Radarr(r.deps)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, "/"+side+"/api/"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	b, _ := io.ReadAll(rec.Body)
	return rec.Code, b
}

// ok sends a request, wants the status and decodes the answer into out.
func (r *requestAppRig) ok(side, method, path, body string, want int, out any) {
	r.t.Helper()
	st, b := r.call(side, method, path, body)
	if st != want {
		r.t.Fatalf("%s %s: %d, want %d: %.300s", method, path, st, want, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			r.t.Fatalf("%s %s: %v: %.300s", method, path, err, b)
		}
	}
}

func (r *requestAppRig) post(side, path string, in, out any, want int) {
	r.t.Helper()
	b, _ := json.Marshal(in)
	r.ok(side, "POST", path, string(b), want, out)
}

// The plugin's connection test and option lists, on both sides.
func TestRequestApp_ConnectionAndOptions(t *testing.T) {
	r := newRequestAppRig(t)
	r.send("POST", "tag", `{"label":"vip"}`)
	for side, app := range map[string]string{"sonarr": "Sonarr", "radarr": "Radarr"} {
		var status struct{ AppName, Version string }
		r.ok(side, "GET", "v3/system/status", "", 200, &status)
		if status.AppName != app || status.Version == "" {
			t.Fatalf("%s status: %+v", side, status)
		}
		var roots []pluginRootFolder
		r.ok(side, "GET", "v3/rootfolder", "", 200, &roots)
		if len(roots) != 1 || !roots[0].Accessible || roots[0].Path == "" {
			t.Fatalf("%s root folders: %+v", side, roots)
		}
		var profiles []pluginNamed
		r.ok(side, "GET", "v3/qualityprofile", "", 200, &profiles)
		if len(profiles) == 0 || profiles[0].ID == 0 || profiles[0].Name == "" {
			t.Fatalf("%s profiles: %+v", side, profiles)
		}
		var tags []pluginNamed
		r.ok(side, "GET", "v3/tag", "", 200, &tags)
		if len(tags) != 1 || tags[0].Label != "vip" {
			t.Fatalf("%s tags: %+v", side, tags)
		}
		// Sonarr v5's metadata setting: a bare 404 tells the plugin this is v4.
		if st, _ := r.call(side, "GET", "v5/settings/metadata", ""); st != 404 {
			t.Fatalf("%s v5 settings: %d", side, st)
		}
	}
}

// The language list has the numbers files and titles carry, and the plugin's
// own rule (ids above zero are languages) leaves English first.
func TestRequestApp_Languages(t *testing.T) {
	r := newRequestAppRig(t)
	for side, german := range map[string]int{"sonarr": 4, "radarr": 4} {
		var all []struct {
			ID        int
			Name      string
			NameLower string
		}
		r.ok(side, "GET", "v3/language", "", 200, &all)
		var english, deutsch bool
		for _, l := range all {
			english = english || (l.ID == 1 && l.Name == "English" && l.NameLower == "english")
			deutsch = deutsch || (l.ID == german && l.Name == "German")
		}
		if !english || !deutsch || len(all) < 40 {
			t.Fatalf("%s languages: %d rows", side, len(all))
		}
		var one pluginNamed
		r.ok(side, "GET", "v3/Language/1", "", 200, &one)
		if one.Name != "English" {
			t.Fatalf("%s one language: %+v", side, one)
		}
		if st, _ := r.call(side, "GET", "v3/language/9999", ""); st != 404 {
			t.Fatalf("%s unknown language: %d", side, st)
		}
	}
}

// The failed-download setting: the plugin reads autoRedownloadFailed to
// tell a failed download that is retried from one that is final.
func TestRequestApp_DownloadClientConfig(t *testing.T) {
	r := newRequestAppRig(t)
	for _, side := range []string{"sonarr", "radarr"} {
		var cfg struct {
			AutoRedownloadFailed *bool `json:"autoRedownloadFailed"`
		}
		r.ok(side, "GET", "v3/config/downloadclient", "", 200, &cfg)
		if cfg.AutoRedownloadFailed == nil || !*cfg.AutoRedownloadFailed {
			t.Fatalf("%s: %+v", side, cfg)
		}
		r.ok(side, "GET", "v3/config/downloadclient/1", "", 200, nil)
		if st, _ := r.call(side, "GET", "v3/config/downloadclient/2", ""); st != 404 {
			t.Fatalf("%s other id: %d", side, st)
		}
	}
}

// One movie by TMDB id: an object, not a list; 404 for an id nobody has;
// the stored movie, with its id, once the Library has it.
func TestRequestApp_MovieLookupByID(t *testing.T) {
	r := newRequestAppRig(t)
	var m pluginMovie
	r.ok("radarr", "GET", "v3/movie/lookup/tmdb?tmdbId=603", "", 200, &m)
	if m.ID != 0 || m.TMDBID != 603 || m.Title != "Lab Film" || m.Year != 2020 || m.TitleSlug == "" {
		t.Fatalf("lookup: %+v", m)
	}
	var byIMDB pluginMovie
	r.ok("radarr", "GET", "v3/movie/lookup/imdb?imdbId=tt0133093", "", 200, &byIMDB)
	if byIMDB.TMDBID != 603 || byIMDB.ID != 0 {
		t.Fatalf("imdb lookup: %+v", byIMDB)
	}
	for _, p := range []string{"v3/movie/lookup/tmdb?tmdbId=1", "v3/movie/lookup/tmdb", "v3/movie/lookup/tmdb?tmdbId=abc", "v3/movie/lookup/imdb?imdbId=tt1", "v3/movie/lookup/imdb"} {
		if st, _ := r.call("radarr", "GET", p, ""); st != 404 {
			t.Fatalf("%s: %d", p, st)
		}
	}
	// Sonarr has no movies.
	if st, _ := r.call("sonarr", "GET", "v3/movie/lookup/tmdb?tmdbId=603", ""); st != 404 {
		t.Fatalf("sonarr side: %d", st)
	}
	var added pluginMovie
	r.post("radarr", "v3/movie", pluginMovie{Title: "Lab Film", TMDBID: 603, RootFolderPath: r.mov, Monitored: true}, &added, 201)
	var again pluginMovie
	r.ok("radarr", "GET", "v3/movie/lookup/tmdb?tmdbId=603", "", 200, &again)
	if again.ID != added.ID || again.ID == 0 {
		t.Fatalf("stored movie not returned: %+v vs %+v", again, added)
	}
}

// A movie request as the plugin makes it: test the connection, list the
// options, check the Library, look the movie up by TMDB id, add it with its
// own payload, then read it back and its queue.
func TestRequestApp_RadarrFlow(t *testing.T) {
	r := newRequestAppRig(t)
	var status struct{ AppName string }
	r.ok("radarr", "GET", "v3/system/status", "", 200, &status)
	var roots []pluginRootFolder
	r.ok("radarr", "GET", "v3/rootfolder", "", 200, &roots)
	var profiles []pluginNamed
	r.ok("radarr", "GET", "v3/qualityprofile", "", 200, &profiles)
	if status.AppName != "Radarr" || len(roots) == 0 || len(profiles) == 0 {
		t.Fatalf("options: %+v %v %v", status, roots, profiles)
	}

	var existing []pluginMovie
	r.ok("radarr", "GET", "v3/movie?tmdbId=603", "", 200, &existing)
	if len(existing) != 0 {
		t.Fatalf("already there: %+v", existing)
	}
	var m pluginMovie
	r.ok("radarr", "GET", "v3/movie/lookup/tmdb?tmdbId=603", "", 200, &m)
	m.RootFolderPath, m.QualityProfileID, m.Monitored, m.MinimumAvailability = roots[0].Path, profiles[0].ID, true, "released"
	m.AddOptions = pluginAddMovieOpts{SearchForMovie: true, Monitor: "movieOnly"}
	var created pluginMovie
	r.post("radarr", "v3/movie", m, &created, 201)
	if created.ID <= 0 || created.TMDBID != 603 {
		t.Fatalf("created: %+v", created)
	}

	// Read back: the Library list by tmdbId, the movie by id and its queue.
	var found []pluginMovie
	r.ok("radarr", "GET", "v3/movie?tmdbId=603", "", 200, &found)
	if len(found) != 1 || found[0].ID != created.ID || found[0].QualityProfileID != profiles[0].ID || !found[0].Monitored {
		t.Fatalf("found: %+v", found)
	}
	var state pluginMovieStatus
	r.ok("radarr", "GET", "v3/movie/"+itoa(int64(created.ID)), "", 200, &state)
	if state.ID != created.ID || state.HasFile {
		t.Fatalf("status: %+v", state)
	}
	var queue []pluginQueue
	r.ok("radarr", "GET", "v3/queue/details?movieId="+itoa(int64(created.ID)), "", 200, &queue)
	if len(queue) != 0 {
		t.Fatalf("queue: %+v", queue)
	}
	// A second add is refused, and the plugin then finds the first by tmdbId.
	if st, b := r.call("radarr", "POST", "v3/movie", string(appJSON(m))); st != 400 || !strings.Contains(string(b), "MovieExistsValidator") {
		t.Fatalf("second add: %d %s", st, b)
	}
	// A movie nobody has: the add path stops at the lookup.
	if st, _ := r.call("radarr", "GET", "v3/movie/lookup/tmdb?tmdbId=424242", ""); st != 404 {
		t.Fatalf("unknown movie: %d", st)
	}
}

// A download in the queue reads as the plugin decodes it: the movie and
// series ids, the season, byte sizes and the finish estimate.
func TestRequestApp_QueueFields(t *testing.T) {
	r := newRequestAppRig(t)
	show, items := r.show("Queue Show", "555", true, 2, func(k int) string { return pinDay(-k) })
	movieID := r.movie("Queue Film", "556", 1)
	var itemMovie int64
	if err := r.st.Read().QueryRow("SELECT id FROM items WHERE title_id = ?", movieID).Scan(&itemMovie); err != nil {
		t.Fatal(err)
	}
	slotOf := func(item int64) int64 {
		var s int64
		if err := r.st.Read().QueryRow("SELECT id FROM slots WHERE item_id = ?", item).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	client := r.exec(`INSERT INTO downloaders (created_at, created_by, updated_at, updated_by, name, adapter, protocol, url) VALUES (?, '{}', ?, '{}', 'qb', 'qbittorrent', 'torrent', 'http://x')`, pinStamp, pinStamp)
	for _, item := range []int64{items[0], itemMovie} {
		r.exec(`INSERT INTO downloads (created_at, created_by, updated_at, updated_by, downloader_id, slot_ids, external_id, progress, state, started_by)
			VALUES (?, '{}', ?, '{}', ?, ?, ?, 0.25, 'downloading', '{}')`, pinStamp, pinStamp, client, "["+itoa(slotOf(item))+"]", "hash"+itoa(item))
	}
	var q []pluginQueue
	r.ok("sonarr", "GET", "v3/queue/details?seriesId="+itoa(show), "", 200, &q)
	if len(q) != 1 || q[0].SeriesID != int(show) || q[0].SeasonNumber == nil || *q[0].SeasonNumber != 1 || q[0].Status != "downloading" ||
		q[0].DownloadID == "" || q[0].TrackedDownloadState != "downloading" {
		t.Fatalf("sonarr queue: %+v", q)
	}
	q = nil
	r.ok("radarr", "GET", "v3/queue/details?movieId="+itoa(movieID), "", 200, &q)
	if len(q) != 1 || q[0].MovieID != int(movieID) || q[0].Status != "downloading" {
		t.Fatalf("radarr queue: %+v", q)
	}
}

// A series request as the plugin makes it for two seasons of three: look the
// show up by TVDB id, add it with only the wanted season on, then take a
// second season over an existing show the plugin's way.
func TestRequestApp_SonarrFlow(t *testing.T) {
	r := newRequestAppRig(t)
	var roots []pluginRootFolder
	r.ok("sonarr", "GET", "v3/rootfolder", "", 200, &roots)
	var profiles []pluginNamed
	r.ok("sonarr", "GET", "v3/qualityprofile", "", 200, &profiles)

	var existing []pluginSeries
	r.ok("sonarr", "GET", "v3/series?tvdbId=200", "", 200, &existing)
	if len(existing) != 0 {
		t.Fatalf("already there: %+v", existing)
	}
	var matches []pluginSeries
	r.ok("sonarr", "GET", "v3/series/lookup?term=tvdb%3A200", "", 200, &matches)
	if len(matches) != 1 || matches[0].TVDBID != 200 || len(matches[0].Seasons) != 3 {
		t.Fatalf("lookup: %+v", matches)
	}
	s := matches[0]
	seasons := make([]pluginSeason, 0, len(s.Seasons))
	for _, se := range s.Seasons {
		seasons = append(seasons, pluginSeason{SeasonNumber: se.SeasonNumber, Monitored: se.SeasonNumber == 1})
	}
	s.RootFolderPath, s.QualityProfileID, s.SeasonFolder, s.Monitored, s.SeriesType = roots[0].Path, profiles[0].ID, true, true, "anime"
	s.Seasons, s.MonitorNewItems = seasons, "none"
	s.AddOptions = pluginAddSeriesOpts{SearchForMissingEpisodes: true}
	var created pluginSeries
	r.post("sonarr", "v3/series", s, &created, 201)
	if created.ID <= 0 || created.TVDBID != 200 {
		t.Fatalf("created: %+v", created)
	}

	// Status: the series by id has season statistics, and nothing is queued.
	var state pluginSeries
	r.ok("sonarr", "GET", "v3/series/"+itoa(int64(created.ID)), "", 200, &state)
	got := map[int]pluginSeason{}
	for _, se := range state.Seasons {
		got[se.SeasonNumber] = se
	}
	if !got[1].Monitored || got[2].Monitored || got[1].Statistics == nil || got[1].Statistics.EpisodeCount != 2 || state.SeriesType != "anime" {
		t.Fatalf("state: %+v", state)
	}
	var queue []pluginQueue
	r.ok("sonarr", "GET", "v3/queue/details?seriesId="+itoa(int64(created.ID)), "", 200, &queue)
	if len(queue) != 0 {
		t.Fatalf("queue: %+v", queue)
	}
	if st, b := r.call("sonarr", "POST", "v3/series", string(appJSON(s))); st != 400 || !strings.Contains(string(b), "AlreadyInLibrary") {
		t.Fatalf("second add: %d %s", st, b)
	}

	// An existing show asked for another season: read it whole, switch the
	// season on, write it back, switch the season's episodes on, search it.
	var raw map[string]any
	r.ok("sonarr", "GET", "v3/series/"+itoa(int64(created.ID)), "", 200, &raw)
	for _, e := range raw["seasons"].([]any) {
		if se := e.(map[string]any); se["seasonNumber"].(float64) == 2 {
			se["monitored"] = true
		}
	}
	raw["monitored"] = true
	r.ok("sonarr", "PUT", "v3/series/"+itoa(int64(created.ID)), string(appJSON(raw)), 202, nil)
	var eps []pluginEpisode
	r.ok("sonarr", "GET", "v3/episode?seriesId="+itoa(int64(created.ID))+"&seasonNumber=2", "", 200, &eps)
	if len(eps) != 1 || !eps[0].Monitored || eps[0].SeasonNumber != 2 {
		t.Fatalf("season 2 episodes: %+v", eps)
	}
	r.ok("sonarr", "PUT", "v3/episode/monitor", `{"episodeIds":[`+itoa(int64(eps[0].ID))+`],"monitored":true}`, 202, nil)
	r.post("sonarr", "v3/command", map[string]any{"name": "SeasonSearch", "seriesId": created.ID, "seasonNumber": 2}, nil, 201)
	r.ok("sonarr", "GET", "v3/series/"+itoa(int64(created.ID)), "", 200, &state)
	for _, se := range state.Seasons {
		if se.SeasonNumber == 2 && !se.Monitored {
			t.Fatalf("season 2 not on: %+v", state.Seasons)
		}
	}

	// A whole-series request names a monitor policy and no seasons.
	r.ok("sonarr", "GET", "v3/series/lookup?term=tvdb%3A200", "", 200, &matches)
	if matches[0].ID != created.ID {
		t.Fatalf("lookup of a stored show: %+v", matches[0])
	}
}

func appJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
