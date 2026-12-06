package arrapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// requestAppRoutes adds the routes request apps call that the other tables
// leave out: the one-movie lookups by TMDB and IMDb id, the language list
// and the failed-download setting. The Silo requests plugin asks for all
// of them (see request_app_test.go).
func (h *handler) requestAppRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /language", h.languages)
	mux.HandleFunc("GET /language/{id}", h.oneLanguage)
	mux.HandleFunc("GET /config/downloadclient", h.getDownloadConfig)
	mux.HandleFunc("GET /config/downloadclient/{id}", h.getDownloadConfig)
	if h.side == "radarr" {
		mux.HandleFunc("GET /movie/lookup/tmdb", h.lookupMovieTMDB)
		mux.HandleFunc("GET /movie/lookup/imdb", h.lookupMovieIMDB)
	}
}

// languageRow is a language as /language lists it.
type languageRow struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	NameLower string `json:"nameLower"`
}

// languageRows is this side's language table, by id. It has the same
// numbers the files and titles carry (see languageIDs).
func (h *handler) languageRows() []languageRow {
	out := make([]languageRow, 0, len(sideLanguages[h.side]))
	for id, name := range sideLanguages[h.side] {
		out = append(out, languageRow{ID: int(id), Name: name, NameLower: strings.ToLower(name)})
	}
	slices.SortFunc(out, func(a, b languageRow) int { return a.ID - b.ID })
	return out
}

func (h *handler) languages(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.languageRows())
}

func (h *handler) oneLanguage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err == nil {
		for _, l := range h.languageRows() {
			if l.ID == id {
				writeJSON(w, http.StatusOK, l)
				return
			}
		}
	}
	notFound(w)
}

// getDownloadConfig answers the download handling setting. HolyArrs imports
// finished downloads, and turns a failed release down and searches again,
// so both switches are on. The id is always 1.
func (h *handler) getDownloadConfig(w http.ResponseWriter, r *http.Request) {
	if v := r.PathValue("id"); v != "" && v != "1" {
		notFound(w)
		return
	}
	writeJSON(w, http.StatusOK, obj{"id": 1, "downloadClientWorkingFolders": "_UNPACK_|_FAILED_", "enableCompletedDownloadHandling": true,
		"autoRedownloadFailed": true, "autoRedownloadFailedFromInteractiveSearch": true})
}

// lookupMovieTMDB answers one movie by ?tmdbId=, as Radarr does: the movie
// itself, not a list. A movie in the Library comes back as stored, with its
// id; any other has none. An id nothing has is a 404.
func (h *handler) lookupMovieTMDB(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tmdb := atoi64(query(r, "tmdbId"))
	if tmdb <= 0 {
		notFound(w)
		return
	}
	if id, err := library.TitleByTMDB(ctx, h.Store.Read(), itoa(tmdb)); err != nil {
		internalError(w, err)
		return
	} else if id != 0 {
		if m, found, err := h.oneMovie(ctx, id, true); err != nil {
			internalError(w, err)
			return
		} else if found {
			writeJSON(w, http.StatusOK, m)
			return
		}
	}
	h.writeLookedUpMovie(w, r, "tmdb:"+itoa(tmdb))
}

// lookupMovieIMDB is the same by ?imdbId=.
func (h *handler) lookupMovieIMDB(w http.ResponseWriter, r *http.Request) {
	imdb := strings.TrimSpace(query(r, "imdbId"))
	if imdb == "" {
		notFound(w)
		return
	}
	h.writeLookedUpMovie(w, r, "imdb:"+imdb)
}

// writeLookedUpMovie asks the metadata source for id ("tmdb:603") and
// answers the movie, as stored when the Library has it.
func (h *handler) writeLookedUpMovie(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	if h.Metadata == nil {
		notFound(w)
		return
	}
	m, err := h.Metadata.Movie(ctx, id)
	if errors.Is(err, metadata.ErrNotFound) {
		notFound(w)
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	out, err := h.lookedUpMovie(ctx, m)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// lookedUpMovie is a found movie as a lookup answers it: the stored one
// when the Library has its TMDB id, else the bare lookup form.
func (h *handler) lookedUpMovie(ctx context.Context, m metadata.Movie) (movie, error) {
	if tmdb := m.IDs["tmdb"]; tmdb != "" {
		id, err := library.TitleByTMDB(ctx, h.Store.Read(), tmdb)
		if err != nil {
			return movie{}, err
		}
		if id != 0 {
			if lm, found, err := h.oneMovie(ctx, id, true); err != nil || found {
				return lm, err
			}
		}
	}
	return h.lookupMovieOf(m), nil
}
