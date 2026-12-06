package seerrapi

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// Seerr's request statuses.
const (
	reqPending   = 1
	reqApproved  = 2
	reqDeclined  = 3
	reqCompleted = 5
)

// Seerr's media statuses.
const (
	mediaUnknown    = 1
	mediaPending    = 2
	mediaProcessing = 3
	mediaAvailable  = 5
)

// requestStatus maps an ask's state to Seerr's request status.
func requestStatus(state string) int {
	switch state {
	case domain.AskApproved:
		return reqApproved
	case domain.AskTurnedDown:
		return reqDeclined
	case domain.AskAvailable:
		return reqCompleted
	}
	return reqPending
}

// mediaStatus maps the newest ask of one tier to Seerr's media status. No
// ask, or one turned down, is unknown.
func mediaStatus(state string) int {
	switch state {
	case domain.AskAsked:
		return mediaPending
	case domain.AskApproved:
		return mediaProcessing
	case domain.AskAvailable:
		return mediaAvailable
	}
	return mediaUnknown
}

// kindWord is the media type Seerr calls an ask's kind.
func kindWord(kind string) string {
	if kind == "show" {
		return "tv"
	}
	return "movie"
}

// mediaInfo is the title's record, one status per tier.
type mediaInfo struct {
	ID               int64          `json:"id"`
	TMDBID           int64          `json:"tmdbId"`
	MediaType        string         `json:"mediaType"`
	Status           int            `json:"status"`
	Status4K         int            `json:"status4k"`
	DownloadStatus   []downloadItem `json:"downloadStatus"`
	DownloadStatus4K []downloadItem `json:"downloadStatus4k"`
	Requests         []mediaRequest `json:"requests,omitempty"`
}

// mediaRequest is a Seerr request, made from one ask.
type mediaRequest struct {
	ID          int64      `json:"id"`
	Status      int        `json:"status"`
	Is4K        bool       `json:"is4k"`
	ServerID    int        `json:"serverId"`
	Type        string     `json:"type"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	RequestedBy *person    `json:"requestedBy,omitempty"`
	Media       *mediaInfo `json:"media,omitempty"`
}

// titleKey names a title as asks know it.
type titleKey struct{ kind, tmdb string }

// view builds the answers: it keeps what it read, so a list reads each
// title and person once.
type view struct {
	h      *Handlers
	ctx    context.Context
	now    time.Time
	titles map[titleKey]*mediaInfo
	people map[int64]*person
}

func (h *Handlers) newView(ctx context.Context) *view {
	return &view{h: h, ctx: ctx, now: time.Now(), titles: map[titleKey]*mediaInfo{}, people: map[int64]*person{}}
}

// asksOf reads the movie and show asks of one title, newest first.
func (v *view) asksOf(k titleKey) ([]domain.Ask, error) {
	return database.Select[domain.Ask](v.ctx, v.h.Store.Read(), "asks", "kind = ? AND tmdb_id = ? ORDER BY id DESC", k.kind, k.tmdb)
}

// media builds the title's record from its asks: each tier takes the status
// of its own newest ask.
func (v *view) media(k titleKey) (*mediaInfo, error) {
	if m, ok := v.titles[k]; ok {
		return m, nil
	}
	asks, err := v.asksOf(k)
	if err != nil {
		return nil, err
	}
	id, _ := strconv.ParseInt(k.tmdb, 10, 64)
	m := &mediaInfo{ID: id, TMDBID: id, MediaType: kindWord(k.kind), Status: mediaUnknown, Status4K: mediaUnknown,
		DownloadStatus: []downloadItem{}, DownloadStatus4K: []downloadItem{}}
	var title int64
	var seenPlain, seenFourK, openPlain, openFourK bool
	for _, a := range asks { // newest first
		if title == 0 && a.TitleID != nil {
			title = *a.TitleID
		}
		open := a.State == domain.AskAsked || a.State == domain.AskApproved
		switch {
		case a.FourK && !seenFourK:
			seenFourK, m.Status4K = true, mediaStatus(a.State)
		case !a.FourK && !seenPlain:
			seenPlain, m.Status = true, mediaStatus(a.State)
		}
		openPlain, openFourK = openPlain || (open && !a.FourK), openFourK || (open && a.FourK)
	}
	if title != 0 {
		m.DownloadStatus, m.DownloadStatus4K, err = downloadsOf(v.ctx, v.h.Store.Read(), title, openFourK && !openPlain, v.now)
		if err != nil {
			return nil, err
		}
	}
	v.titles[k] = m
	return m, nil
}

// who reads a person as Seerr shows a requester.
func (v *view) who(id int64) (*person, error) {
	if p, ok := v.people[id]; ok {
		return p, nil
	}
	p, err := scanPerson(v.h.Store.Read().QueryRowContext(v.ctx, "SELECT u.id, u.name, COALESCE(s.email, '') FROM users u LEFT JOIN user_ask_settings s ON s.user_id = u.id WHERE u.id = ?", id))
	if err != nil {
		return nil, err
	}
	v.people[id] = &p
	return &p, nil
}

// request builds one request. nested leaves out the media record, which
// the caller holds already.
func (v *view) request(a domain.Ask, nested bool) (mediaRequest, error) {
	req := mediaRequest{ID: a.ID, Status: requestStatus(a.State), Is4K: a.FourK, Type: kindWord(a.Kind), CreatedAt: a.AskedAt, UpdatedAt: a.UpdatedAt}
	if a.FourK {
		req.ServerID = serverFourK
	}
	who, err := v.who(a.AskedBy)
	if err != nil {
		return req, err
	}
	req.RequestedBy = who
	if !nested {
		m, err := v.media(titleKey{a.Kind, a.TMDBID})
		if err != nil {
			return req, err
		}
		plain := *m
		req.Media = &plain
	}
	return req, nil
}

// askable says an ask is one this API shows: a movie or show with a TMDB id.
func askable(a domain.Ask) bool {
	if a.Kind != "movie" && a.Kind != "show" {
		return false
	}
	_, ok := positive(a.TMDBID)
	return ok
}

// getRequest answers one request by its ask id.
func (h *Handlers) getRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := positive(r.PathValue("id"))
	if !ok {
		fail(w, http.StatusNotFound, "request not found")
		return
	}
	var a domain.Ask
	if err := database.Get(r.Context(), h.Store.Read(), "asks", id, &a); err != nil || !askable(a) {
		fail(w, http.StatusNotFound, "request not found")
		return
	}
	req, err := h.newView(r.Context()).request(a, false)
	if err != nil {
		internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}

// listRequests answers the requests, newest first, a page at a time.
func (h *Handlers) listRequests(w http.ResponseWriter, r *http.Request) {
	take, skip := page(r)
	const where = "kind IN ('movie', 'show') AND tmdb_id != ''"
	var total int
	if err := h.Store.Read().QueryRowContext(r.Context(), "SELECT count(*) FROM asks WHERE "+where).Scan(&total); err != nil {
		internal(w, err)
		return
	}
	asks, err := database.Select[domain.Ask](r.Context(), h.Store.Read(), "asks", where+" ORDER BY id DESC LIMIT ? OFFSET ?", take, skip)
	if err != nil {
		internal(w, err)
		return
	}
	v := h.newView(r.Context())
	out := []mediaRequest{}
	for _, a := range asks {
		if !askable(a) {
			continue
		}
		req, err := v.request(a, false)
		if err != nil {
			internal(w, err)
			return
		}
		out = append(out, req)
	}
	writeJSON(w, http.StatusOK, map[string]any{"pageInfo": pageInfo(total, take, skip), "results": out})
}

// lookup answers one title by TMDB id: its record with every request for it,
// or only the id when nobody has asked.
func (h *Handlers) lookup(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := positive(r.PathValue("id"))
		if !ok {
			fail(w, http.StatusNotFound, "not found")
			return
		}
		k := titleKey{kind, strconv.FormatInt(id, 10)}
		v := h.newView(r.Context())
		asks, err := v.asksOf(k)
		if err != nil {
			internal(w, err)
			return
		}
		if len(asks) == 0 {
			writeJSON(w, http.StatusOK, map[string]any{"id": id})
			return
		}
		m, err := v.media(k)
		if err != nil {
			internal(w, err)
			return
		}
		info := *m
		info.Requests = []mediaRequest{}
		for _, a := range asks {
			req, err := v.request(a, true)
			if err != nil {
				internal(w, err)
				return
			}
			info.Requests = append(info.Requests, req)
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "mediaInfo": info})
	}
}
