package main

import "github.com/HolyArrs/holyarrs/app/backend/internal/seerrapi"

// seerr is the Seerr-compatible API. It answers only while the seerr_api
// switch is on in HOLYARRS_FLAGS.
func (a *handlers) seerr() *seerrapi.Handlers {
	h := &seerrapi.Handlers{Store: a.s.Store, Svc: a.s.Asks, Asks: a.askHandlers()}
	if a.s.Auth != nil {
		h.People = a.s.Auth
	}
	return h
}
