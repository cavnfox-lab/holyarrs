package seerrapi

import (
	"net/http"

	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
)

// server is one entry of a service list. HolyArrs has one server per tier:
// id 0 is the plain one, id 1 the 4K one.
type server struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Is4K      bool   `json:"is4k"`
	IsDefault bool   `json:"isDefault"`
}

// serverIDs are the ids of the two tiers.
const (
	serverPlain = 0
	serverFourK = 1
)

// servers answers the servers of one kind ("movie" for Radarr, "show" for
// Sonarr). The 4K one is listed only when 4K asks are set up for the kind.
func (h *Handlers) servers(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out := []server{{ID: serverPlain, Name: "HolyArrs", IsDefault: true}}
		ready, err := requests.FourKReady(r.Context(), h.Store.Read(), kind)
		if err != nil {
			internal(w, err)
			return
		}
		if ready {
			out = append(out, server{ID: serverFourK, Name: "HolyArrs 4K", Is4K: true, IsDefault: true})
		}
		writeJSON(w, http.StatusOK, out)
	}
}
