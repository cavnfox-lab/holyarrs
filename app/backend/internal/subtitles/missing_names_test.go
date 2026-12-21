package subtitles

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// spanishNames keeps a Spanish name for every title.
type spanishNames struct{ *metadata.Static }

func (spanishNames) KeptText(_ context.Context, _, id, lang string) (metadata.TitleText, bool) {
	return metadata.TitleText{Name: "Título " + id}, lang == "es"
}

// The missing list and its title filter name titles in the page's language
// (#2053); English and a name the user set stay as stored.
func TestMissingSubtitlesInPageLanguage(t *testing.T) {
	f := newFix(t)
	ts := database.FormatTime(now())
	for _, id := range []int64{f.movieFile, f.ep1File} {
		subPinExec(t, f.st, `INSERT INTO subtitles (created_at, created_by, updated_at, updated_by, file_id, language, place, origin, state)
			VALUES (?, ?, ?, ?, ?, 'es', 'wish', 'fetched', 'wanted')`, ts, sysActor, ts, sysActor, id)
	}
	subPinExec(t, f.st, "UPDATE titles SET custom_name = name WHERE id = ?", f.show)
	h := NewHandlers(f.st, nil, &Service{Store: f.st})
	h.Metadata = spanishNames{metadata.Lab()}
	m := http.NewServeMux()
	h.Routes(m)
	get := func(lang string) string {
		r := httptest.NewRequest("GET", "/api/v1/subtitles/missing", nil)
		r.Header.Set("X-HolyArrs-Language", lang)
		rec := httptest.NewRecorder()
		m.ServeHTTP(rec, r)
		return rec.Body.String()
	}
	if es := get("es"); strings.Count(es, "Título 101") != 2 || strings.Contains(es, "The Lantern") || strings.Count(es, "Quiet Harbour") != 2 {
		t.Fatalf("es: %s", es)
	}
	if en := get("en"); strings.Count(en, "The Lantern") != 2 {
		t.Fatalf("en: %s", en)
	}
}

func TestMissingSubtitlesIDsOnly(t *testing.T) {
	f := newFix(t)
	ts := database.FormatTime(now())
	for _, row := range []struct {
		fileID int64
		lang   string
	}{
		{f.movieFile, "es"},
		{f.ep1File, "es"},
		{f.ep1File, "de"},
	} {
		subPinExec(t, f.st, `INSERT INTO subtitles (created_at, created_by, updated_at, updated_by, file_id, language, place, origin, state)
			VALUES (?, ?, ?, ?, ?, ?, 'wish', 'fetched', 'wanted')`, ts, sysActor, ts, sysActor, row.fileID, row.lang)
	}
	h := NewHandlers(f.st, nil, &Service{Store: f.st})
	h.Metadata = metadata.Lab()
	m := http.NewServeMux()
	h.Routes(m)

	get := func(path string, wantCode int) []int64 {
		t.Helper()
		rec := httptest.NewRecorder()
		m.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != wantCode {
			t.Fatalf("%s: status %d, want %d: %s", path, rec.Code, wantCode, rec.Body.String())
		}
		if wantCode != http.StatusOK {
			return nil
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		if _, hasMissing := raw["missing"]; hasMissing {
			t.Fatalf("%s: unexpected missing key in %s", path, rec.Body.String())
		}
		if _, hasTitles := raw["titles"]; hasTitles {
			t.Fatalf("%s: unexpected titles key in %s", path, rec.Body.String())
		}
		if strings.TrimSpace(string(raw["title_ids"])) == "null" {
			t.Fatalf("%s: title_ids is null, want array", path)
		}
		var ids []int64
		if err := json.Unmarshal(raw["title_ids"], &ids); err != nil {
			t.Fatal(err)
		}
		return ids
	}

	if got := get("/api/v1/subtitles/missing?kind=episode&ids_only=1", http.StatusOK); len(got) != 1 || got[0] != f.show {
		t.Fatalf("episode ids = %v, want [%d]", got, f.show)
	}
	if got := get("/api/v1/subtitles/missing?kind=movie&ids_only=1", http.StatusOK); len(got) != 1 || got[0] != f.movie {
		t.Fatalf("movie ids = %v, want [%d]", got, f.movie)
	}
	all := get("/api/v1/subtitles/missing?ids_only=1", http.StatusOK)
	slices.Sort(all)
	wantAll := []int64{f.movie, f.show}
	slices.Sort(wantAll)
	if !slices.Equal(all, wantAll) {
		t.Fatalf("all ids = %v, want %v", all, wantAll)
	}
	if got := get("/api/v1/subtitles/missing?kind=episode&language=fr&ids_only=1", http.StatusOK); len(got) != 0 {
		t.Fatalf("fr ids = %v, want []", got)
	}
	get("/api/v1/subtitles/missing?kind=album&ids_only=1", http.StatusBadRequest)
}
