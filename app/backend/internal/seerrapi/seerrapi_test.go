package seerrapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/accounts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
)

// fakeShows answers one show by any of its ids.
type fakeShows struct{ shows map[string]metadata.Show }

func (f *fakeShows) SearchShows(context.Context, string) ([]metadata.Show, error) { return nil, nil }

func (f *fakeShows) Show(_ context.Context, id string) (metadata.Show, error) {
	if sh, ok := f.shows[id]; ok {
		return sh, nil
	}
	return metadata.Show{}, metadata.ErrShowNotFound
}

type rig struct {
	t     *testing.T
	st    *database.Store
	h     *Handlers
	rt    *webserver.Router
	ids   map[string]int64
	owner webserver.Caller
}

func newRig(t *testing.T) *rig {
	t.Helper()
	t.Setenv("HOLYARRS_FLAGS", Flag)
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	r := &rig{t: t, st: st, ids: map[string]int64{}}
	err = st.Write(context.Background(), func(tx *sql.Tx) error {
		for _, f := range []struct{ kind, label string }{{"movie", "Movies"}, {"show", "Shows"}} {
			if _, err := database.Insert(tx, "library_folders", &mediafiles.LibraryFolder{Path: t.TempDir(), Kind: f.kind, Label: f.label, Health: "ok", SameDiskAs: []int64{}}, domain.System); err != nil {
				return err
			}
		}
		for _, u := range []struct{ name, role, perms, rating string }{
			{"luis", "owner", "[]", ""}, {"ana", "member", `["ask"]`, ""}, {"bo", "member", `["ask"]`, ""},
			{"kid", "member", `["ask"]`, "PG"}, {"mute", "member", "[]", ""}} {
			id, err := database.Insert(tx, "users", &domain.User{Name: u.name, Role: u.role, State: "active", Perms: u.perms, MaxRating: u.rating}, domain.System)
			if err != nil {
				return err
			}
			r.ids[u.name] = id
		}
		id, err := database.Insert(tx, "users", &domain.User{Name: "gone", Role: "member", State: "disabled", Perms: `["ask"]`}, domain.System)
		r.ids["gone"] = id
		if err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO user_ask_settings (user_id, email) VALUES (?, 'Ana@Example.com')", r.ids["ana"])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	show := metadata.Show{Source: "tmdb", Name: "Lab Show", Year: 2025, Status: "running", IDs: map[string]string{"tmdb": "100", "tvdb": "200"},
		Seasons: []metadata.Season{{Number: 1, Name: "Season 1"}, {Number: 2, Name: "Season 2"}},
		Episodes: []metadata.Episode{{Season: 1, Number: 1, Name: "Pilot", AirDate: ptr(time.Date(2025, 1, 6, 0, 0, 0, 0, time.UTC)), AirDay: "2025-01-05"},
			{Season: 2, Number: 1, Name: "Return", AirDate: ptr(time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)), AirDay: "2026-01-04"}}}
	d := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	md := &metadata.Static{Movies: []metadata.Movie{
		{Name: "Dune: Part Two", Year: 2024, IDs: map[string]string{"tmdb": "693134"}, CinemaDate: &d, DigitalDate: &d},
		{Name: "Paper Harbour", Year: 2023, IDs: map[string]string{"tmdb": "900002"}, CinemaDate: &d, DigitalDate: &d}}}
	lib := &library.Service{Store: st, Queue: jobs.New(st, jobs.Options{Workers: 1}), Metadata: md}
	lib.Shows = metadata.ShowSources{"tmdb": &fakeShows{shows: map[string]metadata.Show{"tmdb:100": show, "tvdb:200": show}}}
	svc := &requests.Service{Store: st, Library: lib, Metadata: md, Now: func() time.Time { return time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC) }}
	asks := &requests.AskHandlers{Svc: svc, Store: st, ShowError: func(w http.ResponseWriter, err error) { shows.ShowError(w, err, library.WriteError) }}
	r.h = &Handlers{Store: st, Svc: svc, Asks: asks, People: accounts.New(st, accounts.Options{})}
	r.rt = webserver.NewRouter()
	r.h.Routes(r.rt)
	r.owner = webserver.Caller{UserID: r.ids["luis"], Name: "luis", Via: "api_key", Role: webserver.RoleOwner, Scopes: []string{webserver.ScopeAdmin}}
	return r
}

func ptr[T any](v T) *T { return &v }

// do sends a request as who (nil: nobody signed in) and decodes the answer.
func (r *rig) do(who *webserver.Caller, method, path, body string) (int, map[string]any) {
	r.t.Helper()
	req := httptest.NewRequest(method, "/seerr/api/v1"+path, strings.NewReader(body))
	if who != nil {
		req = req.WithContext(webserver.ContextWith(req.Context(), *who))
	}
	rec := httptest.NewRecorder()
	r.rt.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (r *rig) ask(body string) (int, map[string]any) {
	return r.do(&r.owner, "POST", "/request", body)
}

func num(v any) int { f, _ := v.(float64); return int(f) }

func TestSwitchOffAnswersBare404(t *testing.T) {
	r := newRig(t)
	t.Setenv("HOLYARRS_FLAGS", "")
	for _, p := range []string{"/auth/me", "/user", "/request"} {
		req := httptest.NewRequest("GET", "/seerr/api/v1"+p, nil)
		rec := httptest.NewRecorder()
		r.rt.ServeHTTP(rec, req)
		if rec.Code != 404 || rec.Body.Len() != 0 {
			t.Errorf("%s: %d %q", p, rec.Code, rec.Body.String())
		}
	}
}

func TestMeAndUnknownRoute(t *testing.T) {
	r := newRig(t)
	code, me := r.do(&r.owner, "GET", "/auth/me", "")
	if code != 200 || num(me["id"]) != int(r.ids["luis"]) || num(me["permissions"]) != 2 {
		t.Fatalf("me %d %v", code, me)
	}
	if code, body := r.do(&r.owner, "GET", "/nope", ""); code != 404 || body["message"] == nil {
		t.Fatalf("unknown %d %v", code, body)
	}
}

func TestUsersPageAndEmails(t *testing.T) {
	r := newRig(t)
	code, out := r.do(&r.owner, "GET", "/user?take=2&skip=0", "")
	res, _ := out["results"].([]any)
	if code != 200 || len(res) != 2 {
		t.Fatalf("page 1 %d %v", code, out)
	}
	info := out["pageInfo"].(map[string]any)
	if num(info["results"]) != 5 || num(info["pages"]) != 3 || num(info["page"]) != 1 {
		t.Fatalf("pageInfo %v", info)
	}
	_, out = r.do(&r.owner, "GET", "/user?take=100&skip=0", "")
	res = out["results"].([]any)
	if len(res) != 5 { // the disabled person is left out
		t.Fatalf("people %d", len(res))
	}
	found := false
	for _, p := range res {
		m := p.(map[string]any)
		if num(m["id"]) == int(r.ids["ana"]) {
			found = m["email"] == "Ana@Example.com"
		}
		if m["email"] == nil {
			t.Fatalf("email missing %v", m)
		}
	}
	if !found {
		t.Fatal("ana's email not listed")
	}
	_, out = r.do(&r.owner, "GET", "/user?take=100&skip=4", "")
	if len(out["results"].([]any)) != 1 {
		t.Fatalf("skip %v", out)
	}
}

func TestMakeUserRefused(t *testing.T) {
	r := newRig(t)
	code, out := r.do(&r.owner, "POST", "/user", `{"email":"x@y.z","permissions":2}`)
	if code != 403 || !strings.Contains(out["message"].(string), "email") {
		t.Fatalf("%d %v", code, out)
	}
}

func TestServiceLists(t *testing.T) {
	r := newRig(t)
	for _, p := range []string{"/service/radarr", "/service/sonarr"} {
		req := httptest.NewRequest("GET", "/seerr/api/v1"+p, nil)
		rec := httptest.NewRecorder()
		r.rt.ServeHTTP(rec, req)
		var list []server
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 2 || list[0].ID != 0 || list[0].Is4K || !list[0].IsDefault || list[1].ID != 1 || !list[1].Is4K {
			t.Fatalf("%s with 4K: %v %s", p, err, rec.Body.String())
		}
	}
	if err := r.exec("UPDATE pick_rules SET name = 'other' WHERE name = ?", mediafiles.FourKName); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/seerr/api/v1/service/radarr", nil)
	rec := httptest.NewRecorder()
	r.rt.ServeHTTP(rec, req)
	var list []server
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list) != 1 || list[0].Is4K {
		t.Fatalf("without 4K: %s", rec.Body.String())
	}
}

func askedBy(t *testing.T, r *rig, id int) int64 {
	t.Helper()
	var who int64
	if err := r.st.Read().QueryRow("SELECT asked_by FROM asks WHERE id = ?", id).Scan(&who); err != nil {
		t.Fatal(err)
	}
	return who
}

func TestMovieRequests(t *testing.T) {
	r := newRig(t)
	code, mine := r.ask(`{"mediaType":"movie","mediaId":693134}`)
	if code != 201 || num(mine["status"]) != 2 || mine["is4k"] != false || num(mine["serverId"]) != 0 {
		t.Fatalf("own %d %v", code, mine)
	}
	if askedBy(t, r, num(mine["id"])) != r.ids["luis"] {
		t.Fatal("asked by the wrong person")
	}
	media := mine["media"].(map[string]any)
	if num(media["tmdbId"]) != 693134 || media["mediaType"] != "movie" || num(media["status"]) != 3 || num(media["status4k"]) != 1 {
		t.Fatalf("media %v", media)
	}
	// Again: the same ask, answered 200.
	code, again := r.ask(`{"mediaType":"movie","mediaId":693134}`)
	if code != 200 || num(again["id"]) != num(mine["id"]) {
		t.Fatalf("repeat %d %v", code, again)
	}
	// For another person.
	code, other := r.ask(`{"mediaType":"movie","mediaId":900002,"userId":` + itoa(r.ids["ana"]) + `}`)
	if code != 201 || askedBy(t, r, num(other["id"])) != r.ids["ana"] {
		t.Fatalf("for ana %d %v", code, other)
	}
	if num(other["status"]) != 1 || num(other["media"].(map[string]any)["status"]) != 2 { // a member's ask waits
		t.Fatalf("waiting ask %v", other)
	}
	rb := other["requestedBy"].(map[string]any)
	if rb["email"] != "Ana@Example.com" {
		t.Fatalf("requestedBy %v", rb)
	}
	// 4K is its own ask.
	code, uhd := r.ask(`{"mediaType":"movie","mediaId":693134,"is4k":true,"serverId":1}`)
	if code != 201 || uhd["is4k"] != true || num(uhd["serverId"]) != 1 || num(uhd["id"]) == num(mine["id"]) {
		t.Fatalf("4K %d %v", code, uhd)
	}
	um := uhd["media"].(map[string]any)
	if num(um["status"]) != 3 || num(um["status4k"]) != 3 {
		t.Fatalf("4K media %v", um)
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestAskerRights(t *testing.T) {
	r := newRig(t)
	for name, c := range map[string]struct {
		user int64
		want int
	}{"unknown person": {99999, 404}, "disabled": {r.ids["gone"], 404}, "may not ask": {r.ids["mute"], 403}, "kid over limit": {r.ids["kid"], 403}} {
		code, out := r.ask(`{"mediaType":"movie","mediaId":693134,"userId":` + itoa(c.user) + `}`)
		if name == "kid over limit" {
			// The movie has no rating in the fixture, so the Kid's limit must refuse it.
			if code != c.want {
				t.Errorf("%s: %d %v", name, code, out)
			}
			continue
		}
		if code != c.want || out["message"] == nil {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	// A browser session may not use the API to ask.
	sess := r.owner
	sess.Via = "session"
	if code, _ := r.do(&sess, "POST", "/request", `{"mediaType":"movie","mediaId":693134}`); code != 403 {
		t.Errorf("session ask %d", code)
	}
}

func TestShowRequests(t *testing.T) {
	r := newRig(t)
	code, all := r.ask(`{"mediaType":"tv","mediaId":100,"seasons":"all"}`)
	if code != 201 || all["type"] != "tv" {
		t.Fatalf("all %d %v", code, all)
	}
	var seasons string
	_ = r.st.Read().QueryRow("SELECT seasons FROM asks WHERE id = ?", num(all["id"])).Scan(&seasons)
	if seasons != "[]" && seasons != "null" {
		t.Fatalf("whole show stored %q", seasons)
	}
	// A 4K show ask with a season list.
	code, some := r.ask(`{"mediaType":"tv","mediaId":100,"is4k":true,"seasons":[1]}`)
	if code != 201 {
		t.Fatalf("seasons %d %v", code, some)
	}
	_ = r.st.Read().QueryRow("SELECT seasons FROM asks WHERE id = ?", num(some["id"])).Scan(&seasons)
	if seasons != "[1]" {
		t.Fatalf("seasons stored %q", seasons)
	}
	for _, bad := range []string{`"some"`, `[1,"x"]`, `[-1]`, `{"a":1}`} {
		if code, _ := r.ask(`{"mediaType":"tv","mediaId":100,"seasons":` + bad + `}`); code != 400 {
			t.Errorf("seasons %s: %d", bad, code)
		}
	}
	if code, _ := r.ask(`{"mediaType":"tv","mediaId":404404}`); code != 404 {
		t.Errorf("unknown show %d", code)
	}
}

func TestBadBodies(t *testing.T) {
	r := newRig(t)
	for name, c := range map[string]struct {
		body string
		want int
	}{
		"not json":       {`nope`, 400},
		"wrong type":     {`{"mediaType":"music","mediaId":1}`, 400},
		"no id":          {`{"mediaType":"movie"}`, 400},
		"negative id":    {`{"mediaType":"movie","mediaId":-4}`, 400},
		"huge id":        {`{"mediaType":"movie","mediaId":99999999999999999}`, 400},
		"string id":      {`{"mediaType":"movie","mediaId":"12"}`, 400},
		"negative user":  {`{"mediaType":"movie","mediaId":1,"userId":-1}`, 400},
		"4K on HD":       {`{"mediaType":"movie","mediaId":693134,"serverId":1}`, 400},
		"HD on 4K":       {`{"mediaType":"movie","mediaId":693134,"is4k":true,"serverId":0}`, 400},
		"unknown server": {`{"mediaType":"movie","mediaId":693134,"serverId":7}`, 400},
		"unknown movie":  {`{"mediaType":"movie","mediaId":123}`, 404},
	} {
		if code, out := r.ask(c.body); code != c.want || out["message"] == nil {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	big := `{"mediaType":"movie","mediaId":1,"pad":"` + strings.Repeat("a", 2<<20) + `"}`
	if code, _ := r.ask(big); code != 413 {
		t.Errorf("big body %d", code)
	}
}

func TestStatusMapping(t *testing.T) {
	r := newRig(t)
	_, first := r.ask(`{"mediaType":"movie","mediaId":693134}`)
	id := num(first["id"])
	for _, c := range []struct {
		state      string
		req, media int
	}{{"asked", 1, 2}, {"approved", 2, 3}, {"turned_down", 3, 1}, {"available", 5, 5}} {
		if err := r.exec("UPDATE asks SET state = ? WHERE id = ?", c.state, id); err != nil {
			t.Fatal(err)
		}
		code, got := r.do(&r.owner, "GET", "/request/"+itoa(int64(id)), "")
		m := got["media"].(map[string]any)
		if code != 200 || num(got["status"]) != c.req || num(m["status"]) != c.media || num(m["status4k"]) != 1 {
			t.Errorf("%s: %d %v", c.state, code, got)
		}
	}
	if code, _ := r.do(&r.owner, "GET", "/request/9999", ""); code != 404 {
		t.Errorf("missing request %d", code)
	}
	if code, _ := r.do(&r.owner, "GET", "/request/abc", ""); code != 404 {
		t.Errorf("bad request id %d", code)
	}
}

func TestLookupsAndList(t *testing.T) {
	r := newRig(t)
	if code, out := r.do(&r.owner, "GET", "/movie/693134", ""); code != 200 || num(out["id"]) != 693134 || out["mediaInfo"] != nil {
		t.Fatalf("untouched %d %v", code, out)
	}
	r.ask(`{"mediaType":"movie","mediaId":693134}`)
	r.ask(`{"mediaType":"movie","mediaId":693134,"is4k":true}`)
	r.ask(`{"mediaType":"tv","mediaId":100}`)
	code, out := r.do(&r.owner, "GET", "/movie/693134", "")
	info := out["mediaInfo"].(map[string]any)
	reqs := info["requests"].([]any)
	if code != 200 || len(reqs) != 2 || num(info["status"]) != 3 || num(info["status4k"]) != 3 {
		t.Fatalf("movie %d %v", code, out)
	}
	if code, out = r.do(&r.owner, "GET", "/tv/100", ""); code != 200 || len(out["mediaInfo"].(map[string]any)["requests"].([]any)) != 1 {
		t.Fatalf("tv %d %v", code, out)
	}
	code, out = r.do(&r.owner, "GET", "/request?take=2&skip=0&sort=added", "")
	res := out["results"].([]any)
	if code != 200 || len(res) != 2 || num(res[0].(map[string]any)["id"]) < num(res[1].(map[string]any)["id"]) {
		t.Fatalf("list %d %v", code, out)
	}
	if num(out["pageInfo"].(map[string]any)["results"]) != 3 {
		t.Fatalf("pageInfo %v", out["pageInfo"])
	}
}

func TestArrStatus(t *testing.T) {
	for state, want := range map[string]string{"downloading": "downloading", "paused": "paused", "stalled": "warning", "finished": "completed", "sent": "queued", "queued": "queued"} {
		if got := arrStatus(state); got != want {
			t.Errorf("%s: %s", state, got)
		}
	}
}

// The plugin's own shapes, copied here so a change to either side shows.
type pluginDownloadItem struct {
	Size                    float64 `json:"size"`
	SizeLeft                float64 `json:"sizeLeft"`
	Status                  string  `json:"status"`
	EstimatedCompletionTime string  `json:"estimatedCompletionTime"`
	DownloadID              string  `json:"downloadId"`
	Title                   string  `json:"title"`
}
type pluginMediaInfo struct {
	Status           int                  `json:"status"`
	Status4K         int                  `json:"status4k"`
	TMDBID           int                  `json:"tmdbId"`
	MediaType        string               `json:"mediaType"`
	DownloadStatus   []pluginDownloadItem `json:"downloadStatus"`
	DownloadStatus4K []pluginDownloadItem `json:"downloadStatus4k"`
}
type pluginMediaRequest struct {
	ID       int             `json:"id"`
	Status   int             `json:"status"`
	Is4K     bool            `json:"is4k"`
	Media    pluginMediaInfo `json:"media"`
	ServerID *int            `json:"serverId"`
}
type pluginUser struct {
	ID          int    `json:"id"`
	Email       string `json:"email"`
	Permissions int    `json:"permissions"`
}
type pluginServer struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Is4K      bool   `json:"is4k"`
	IsDefault bool   `json:"isDefault"`
}

func TestAnswersFitThePluginsTypes(t *testing.T) {
	r := newRig(t)
	get := func(path string, v any) {
		t.Helper()
		req := httptest.NewRequest("GET", "/seerr/api/v1"+path, nil)
		req = req.WithContext(webserver.ContextWith(req.Context(), r.owner))
		rec := httptest.NewRecorder()
		r.rt.ServeHTTP(rec, req)
		if err := json.Unmarshal(rec.Body.Bytes(), v); rec.Code != 200 || err != nil {
			t.Fatalf("%s: %d %v %s", path, rec.Code, err, rec.Body.String())
		}
	}
	var me struct {
		ID int `json:"id"`
	}
	get("/auth/me", &me)
	if me.ID <= 0 {
		t.Fatal("me id")
	}
	var users struct {
		Results []pluginUser `json:"results"`
	}
	get("/user?take=100&skip=0", &users)
	if len(users.Results) != 5 || users.Results[0].ID <= 0 {
		t.Fatalf("users %+v", users)
	}
	var srv []pluginServer
	get("/service/radarr", &srv)
	if len(srv) != 2 || srv[0].IsDefault != true || srv[1].Is4K != true {
		t.Fatalf("servers %+v", srv)
	}
	_, made := r.ask(`{"mediaType":"movie","mediaId":693134,"is4k":true}`)
	raw, _ := json.Marshal(made)
	var req pluginMediaRequest
	if err := json.Unmarshal(raw, &req); err != nil || req.ID <= 0 || !req.Is4K || req.ServerID == nil || *req.ServerID != 1 ||
		req.Media.TMDBID != 693134 || req.Media.MediaType != "movie" || req.Media.Status4K != 3 || req.Media.DownloadStatus == nil {
		t.Fatalf("request %v %+v", err, req)
	}
	var page struct {
		Results []pluginMediaRequest `json:"results"`
	}
	get("/request?take=100&sort=added", &page)
	if len(page.Results) != 1 {
		t.Fatalf("page %+v", page)
	}
	var details struct {
		MediaInfo struct {
			pluginMediaInfo
			Requests []pluginMediaRequest `json:"requests"`
		} `json:"mediaInfo"`
	}
	get("/movie/693134", &details)
	if len(details.MediaInfo.Requests) != 1 || details.MediaInfo.TMDBID != 693134 {
		t.Fatalf("details %+v", details)
	}
}

func (r *rig) exec(q string, args ...any) error {
	return r.st.Write(context.Background(), func(tx *sql.Tx) error { _, err := tx.Exec(q, args...); return err })
}
