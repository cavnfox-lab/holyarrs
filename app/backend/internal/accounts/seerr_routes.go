package accounts

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"

// The Seerr-compatible API lists every person's email and asks in other
// people's names, so it needs an owner or admin; its scope row is in
// scope_routes.go.
func init() {
	RoutePerms["GET /seerr/"] = webserver.NeedUsers
	RoutePerms["POST /seerr/"] = webserver.NeedUsers
}
