package seerrapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
)

// Flag is the HOLYARRS_FLAGS name that switches the API on.
const Flag = "seerr_api"

// prefix is where the API lives; the real Seerr's own paths follow it.
const prefix = "/seerr/api/v1/"

const (
	maxBody  = 1 << 20 // the biggest request body read
	pageMax  = 100     // the most rows one list answers
	pageDef  = 10      // rows a list answers when take is left out
	idDigits = 12      // the longest id taken
)

// People reads an active person as the caller they would be. accounts.Auth
// is one; nil means sign-in is off, and only the key's owner can ask.
type People interface {
	CallerFor(ctx context.Context, id int64) (webserver.Caller, error)
}

// Handlers is the Seerr-compatible API.
type Handlers struct {
	Store *database.Store
	Svc   *requests.Service
	// Asks gives the refusals of the ask route, so an ask made here is
	// answered like one made there.
	Asks   *requests.AskHandlers
	People People
}

// Routes registers the prefix, one row per method so the permission, scope
// and part tables can name it. The rows are always there; while the switch
// is off every request answers a bare 404.
func (h *Handlers) Routes(m *webserver.Router) {
	m.Handle("GET /seerr/", webserver.NeedUsers, http.HandlerFunc(h.serve))
	m.Handle("POST /seerr/", webserver.NeedUsers, http.HandlerFunc(h.serve))
}

// serve strips the prefix and hands the rest to the inner routes.
func (h *Handlers) serve(w http.ResponseWriter, r *http.Request) {
	if !startup.FeatureOn(Flag) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	// Only an API key gets in: a browser session or the local-network skip
	// does not, so the people list is never one click away from a sign-in.
	if who, signed := keyOwner(r); signed && who.Via != "api_key" {
		fail(w, http.StatusForbidden, "this API takes an API key in X-Api-Key")
		return
	}
	inner, ok := strings.CutPrefix(r.URL.Path, prefix)
	if !ok {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	inner = "/" + strings.TrimSuffix(inner, "/")
	r2 := new(http.Request)
	*r2 = *r
	u := *r.URL
	u.Path, u.RawPath = inner, ""
	r2.URL = &u
	fn := h.route(r2)
	if fn == nil {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	fn(w, r2)
}

// route picks the handler for a method and an inner path, and sets the {id}
// the handler reads. It is a plain switch so the app's route tables stay
// the two rows above.
func (h *Handlers) route(r *http.Request) http.HandlerFunc {
	switch r.Method + " " + r.URL.Path {
	case "GET /auth/me":
		return h.me
	case "GET /user":
		return h.listUsers
	case "POST /user":
		return h.makeUser
	case "GET /service/radarr":
		return h.servers("movie")
	case "GET /service/sonarr":
		return h.servers("show")
	case "POST /request":
		return h.makeRequest
	case "GET /request":
		return h.listRequests
	}
	if r.Method != http.MethodGet {
		return nil
	}
	for _, p := range []struct {
		prefix string
		fn     http.HandlerFunc
	}{{"/request/", h.getRequest}, {"/movie/", h.lookup("movie")}, {"/tv/", h.lookup("show")}} {
		if id, ok := strings.CutPrefix(r.URL.Path, p.prefix); ok && id != "" && !strings.Contains(id, "/") {
			r.SetPathValue("id", id)
			return p.fn
		}
	}
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// fail answers in Seerr's shape: a JSON object with a message.
func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"message": msg})
}

// internal answers 500 without saying why; the log has it.
func internal(w http.ResponseWriter, err error) {
	webserver.Internal(w, "seerr api", err)
}

// keyOwner is who the key belongs to: the signed-in person, or user 1
// without sign-in (tests).
func keyOwner(r *http.Request) (webserver.Caller, bool) {
	return webserver.From(r.Context())
}

// ownerID is the id of the key's owner.
func ownerID(r *http.Request) int64 {
	if who, ok := keyOwner(r); ok {
		return who.UserID
	}
	return 1
}

// page reads take and skip from the query.
func page(r *http.Request) (take, skip int) {
	take, skip = pageDef, 0
	q := r.URL.Query()
	if n, ok := atoi(q.Get("take")); ok && n > 0 {
		take = min(n, pageMax)
	}
	if n, ok := atoi(q.Get("skip")); ok && n > 0 {
		skip = min(n, 1<<30)
	}
	return take, skip
}

// pageInfo is Seerr's page object for a list of total rows.
func pageInfo(total, take, skip int) map[string]int {
	return map[string]int{"pages": (total + take - 1) / take, "pageSize": take, "results": total, "page": skip/take + 1}
}

// atoi reads a short decimal number.
func atoi(s string) (int, bool) {
	n, ok := positive(s)
	return int(n), ok
}

// positive reads an id: digits only, up to idDigits of them, not zero.
func positive(s string) (int64, bool) {
	if s == "" || len(s) > idDigits {
		return 0, false
	}
	var n int64
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int64(c-'0')
	}
	return n, n > 0
}
