package arrapi

import (
	"net/http"
	"strconv"
	"strings"
)

// requestAppRoutes adds the routes request apps call that the other tables
// leave out: one language by id and the failed-download setting. The Silo
// requests plugin asks for both (see request_app_test.go). The language list
// and the one-movie lookups by TMDB and IMDb id are upstream's.
func (h *handler) requestAppRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /language/{id}", h.oneLanguage)
	mux.HandleFunc("GET /config/downloadclient", h.getDownloadConfig)
	mux.HandleFunc("GET /config/downloadclient/{id}", h.getDownloadConfig)
}

// oneLanguage answers one row of the language list, by id.
func (h *handler) oneLanguage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	n, ok := sideLanguages[h.side][id]
	if err != nil || !ok {
		notFound(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": n, "nameLower": strings.ToLower(n)})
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
