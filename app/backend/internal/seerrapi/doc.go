// Package seerrapi answers the part of the Seerr and Overseerr API that
// media servers and their plugins use to send requests: who is asking, which
// servers there are, and asking for a movie or a show by its TMDB id.
//
// It is off unless HOLYARRS_FLAGS lists seerr_api. It takes ordinary API
// keys with the admin scope, because it lists every person's email and asks
// in other people's names. It makes no people and no keys of its own.
package seerrapi
