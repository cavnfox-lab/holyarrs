package seerrapi

import (
	"database/sql"
	"errors"
	"net/http"
)

// adminBit is Overseerr's ADMIN permission, which every person answered
// here holds as far as the plugin can tell: the key itself is admin only.
const adminBit = 2

// person is a Seerr user.
type person struct {
	ID          int64  `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	Permissions int    `json:"permissions"`
}

// personSQL reads active people with their alert email. The email is empty
// when none is set, and also when another active person has the same one:
// people set it themselves, so a shared address names nobody.
const personSQL = `SELECT u.id, u.name, CASE WHEN COALESCE(s.email, '') = '' OR (
		SELECT count(*) FROM users u2 JOIN user_ask_settings s2 ON s2.user_id = u2.id
		WHERE u2.state = 'active' AND lower(trim(s2.email)) = lower(trim(s.email))) > 1
	THEN '' ELSE s.email END FROM users u
	LEFT JOIN user_ask_settings s ON s.user_id = u.id WHERE u.state = 'active'`

func scanPerson(row interface{ Scan(...any) error }) (person, error) {
	p := person{Permissions: adminBit}
	err := row.Scan(&p.ID, &p.DisplayName, &p.Email)
	return p, err
}

// me answers the key's owner.
func (h *Handlers) me(w http.ResponseWriter, r *http.Request) {
	p, err := scanPerson(h.Store.Read().QueryRowContext(r.Context(), personSQL+" AND u.id = ?", ownerID(r)))
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusUnauthorized, "this key's owner is not an active person")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// listUsers answers the active people, a page at a time.
func (h *Handlers) listUsers(w http.ResponseWriter, r *http.Request) {
	take, skip := page(r)
	db := h.Store.Read()
	var total int
	if err := db.QueryRowContext(r.Context(), "SELECT count(*) FROM users WHERE state = 'active'").Scan(&total); err != nil {
		internal(w, err)
		return
	}
	rows, err := db.QueryContext(r.Context(), personSQL+" ORDER BY u.id LIMIT ? OFFSET ?", take, skip)
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	out := []person{}
	for rows.Next() {
		p, err := scanPerson(rows)
		if err != nil {
			internal(w, err)
			return
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pageInfo": pageInfo(total, take, skip), "results": out})
}

// makeUser refuses: people are made in HolyArrs, never by another app.
func (h *Handlers) makeUser(w http.ResponseWriter, r *http.Request) {
	fail(w, http.StatusForbidden, "HolyArrs does not create people from another app. Set the person's email on their HolyArrs account, and their requests will be made in their name.")
}
