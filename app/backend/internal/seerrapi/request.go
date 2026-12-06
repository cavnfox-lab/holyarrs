package seerrapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"

	"github.com/HolyArrs/holyarrs/app/backend/internal/accounts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
)

// askBody is what a request sends. Seerr clients send more than this (a
// profile, a root folder); those fields are not read.
type askBody struct {
	MediaType string          `json:"mediaType"`
	MediaID   int64           `json:"mediaId"`
	Is4K      bool            `json:"is4k"`
	Seasons   json.RawMessage `json:"seasons"`
	UserID    int64           `json:"userId"`
	ServerID  *int            `json:"serverId"`
}

// seasonMax bounds a season number and the length of a season list.
const seasonMax = 500

// readBody reads the body, at most maxBody bytes, into b.
func readBody(w http.ResponseWriter, r *http.Request, b *askBody) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		fail(w, http.StatusRequestEntityTooLarge, "request body too large")
		return false
	}
	if err != nil || json.Unmarshal(raw, b) != nil {
		fail(w, http.StatusBadRequest, "send JSON: mediaType (movie or tv), mediaId (a TMDB id), is4k, seasons (tv), userId, serverId")
		return false
	}
	return true
}

// seasonsOf reads a show's seasons: "all", null or nothing is the whole
// show (nil); a list of numbers is those seasons.
func seasonsOf(raw json.RawMessage) ([]int, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) || bytes.Equal(raw, []byte(`"all"`)) {
		return nil, true
	}
	var list []int
	if json.Unmarshal(raw, &list) != nil || len(list) > seasonMax {
		return nil, false
	}
	for _, n := range list {
		if n < 0 || n > seasonMax {
			return nil, false
		}
	}
	return list, true
}

// asker is who the ask is made for, with what they may do. Without sign-in
// (tests) the key's owner is user 1 with every right.
func (h *Handlers) asker(w http.ResponseWriter, r *http.Request, userID int64) (requests.Person, bool) {
	ctx := r.Context()
	owner, signed := keyOwner(r)
	if signed && owner.Via != "api_key" {
		fail(w, http.StatusForbidden, "this API takes an API key in X-Api-Key")
		return requests.Person{}, false
	}
	who := owner
	switch {
	case userID > 0 && (!signed || userID != owner.UserID):
		if h.People == nil {
			fail(w, http.StatusNotFound, "no such person")
			return requests.Person{}, false
		}
		c, err := h.People.CallerFor(ctx, userID)
		if errors.Is(err, accounts.ErrNoSuchPerson) {
			fail(w, http.StatusNotFound, "no such person")
			return requests.Person{}, false
		}
		if err != nil {
			internal(w, err)
			return requests.Person{}, false
		}
		// A key never asks with more rights than its owner has: only the
		// owner's key asks in the name of the owner or an admin.
		if signed && owner.Role != webserver.RoleOwner && c.Role != webserver.RoleMember {
			fail(w, http.StatusForbidden, "only the owner's key can ask in the name of the owner or an admin")
			return requests.Person{}, false
		}
		who = c
	case !signed:
		return requests.PersonOf(r, nil, func(ctx context.Context) string { return requests.OwnerName(ctx, h.Store.Read()) }), true
	}
	// The person needs the permission the ask route asks for.
	if !who.Has(accounts.RoutePerms["POST /api/v1/asks"]) {
		fail(w, http.StatusForbidden, "that person may not ask for titles")
		return requests.Person{}, false
	}
	return requests.PersonFrom(who, accounts.KidMaxFor(who)), true
}

// makeRequest asks for a movie or a show in a person's name.
func (h *Handlers) makeRequest(w http.ResponseWriter, r *http.Request) {
	var b askBody
	if !readBody(w, r, &b) {
		return
	}
	kind := ""
	switch b.MediaType {
	case "movie":
		kind = "movie"
	case "tv":
		kind = "show"
	default:
		fail(w, http.StatusBadRequest, "mediaType must be movie or tv")
		return
	}
	if b.MediaID <= 0 || len(strconv.FormatInt(b.MediaID, 10)) > idDigits {
		fail(w, http.StatusBadRequest, "mediaId must be a TMDB id")
		return
	}
	if b.UserID < 0 {
		fail(w, http.StatusBadRequest, "userId must be a person's id")
		return
	}
	want := serverPlain
	if b.Is4K {
		want = serverFourK
	}
	if b.ServerID != nil && *b.ServerID != want {
		fail(w, http.StatusBadRequest, "serverId does not match is4k: HolyArrs is server 0 and HolyArrs 4K is server 1")
		return
	}
	var seasons []int
	if kind == "show" {
		var ok bool
		if seasons, ok = seasonsOf(b.Seasons); !ok {
			fail(w, http.StatusBadRequest, `seasons must be "all" or a list of season numbers`)
			return
		}
	}
	// No one can ask for a title of a part that is off.
	if off, why := h.Asks.KindOff(kind); off {
		fail(w, http.StatusConflict, why)
		return
	}
	p, ok := h.asker(w, r, b.UserID)
	if !ok {
		return
	}
	ctx := r.Context()
	id := strconv.FormatInt(b.MediaID, 10)
	quality := requests.QualityStandard
	if b.Is4K {
		quality = requests.QualityFourK
	}
	var res requests.Result
	var err error
	if kind == "movie" {
		res, err = h.Svc.AskQuality(ctx, p, id, quality)
	} else {
		res, err = h.Svc.AskShowQuality(ctx, p, "tmdb:"+id, seasons, nil, false, quality)
	}
	if err != nil {
		// Asking for a title already in the Library still follows it.
		var in *requests.InLibraryError
		if errors.As(err, &in) && in.TitleID != 0 {
			if ferr := h.Svc.FollowAdded(ctx, p, in.TitleID); ferr != nil {
				log.Printf("seerr api: follow on ask: %v", ferr)
			}
		}
		code, msg := h.Asks.Refusal(err)
		if code == http.StatusTooManyRequests {
			code = http.StatusForbidden // a weekly limit is a refusal here, as Seerr's quota is
		}
		fail(w, code, msg)
		return
	}
	if err := h.Svc.FollowAsk(ctx, p, res.Ask.ID, true); err != nil {
		log.Printf("seerr api: follow on ask %d: %v", res.Ask.ID, err)
	}
	var a domain.Ask
	if err := database.Get(ctx, h.Store.Read(), "asks", res.Ask.ID, &a); err != nil {
		internal(w, err)
		return
	}
	req, err := h.newView(ctx).request(a, false)
	if err != nil {
		internal(w, err)
		return
	}
	code := http.StatusCreated
	if res.Joined || res.Already {
		code = http.StatusOK
	}
	writeJSON(w, code, req)
}
