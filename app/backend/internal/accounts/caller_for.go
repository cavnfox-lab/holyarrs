package accounts

import (
	"context"
	"database/sql"
	"errors"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// ErrNoSuchPerson says no active person has the id.
var ErrNoSuchPerson = errors.New("no such active person")

// CallerFor reads an active person as the signed-in Caller they would be:
// their role, permissions and age-rating limit as stored now. It is for
// routes that act in another person's name. Via and the key fields are
// left empty, so the result is never mistaken for a sign-in.
func (a *Auth) CallerFor(ctx context.Context, id int64) (webserver.Caller, error) {
	var who webserver.Caller
	perms, err := activeCaller(ctx, a.s.Read(), id, &who)
	if errors.Is(err, sql.ErrNoRows) {
		return webserver.Caller{}, ErrNoSuchPerson
	}
	if err != nil {
		return webserver.Caller{}, err
	}
	a.fill(&who, perms)
	return who, nil
}

// KidMaxFor is who's age-rating limit: "" for no limit, and for owners and
// admins, as KidMax says it for a request.
func KidMaxFor(who webserver.Caller) string {
	if who.Role != webserver.RoleMember {
		return ""
	}
	return who.MaxRating
}
