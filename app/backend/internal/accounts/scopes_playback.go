package accounts

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"

// Household playback is read by the owner and admins and changed by the owner
// only; the handlers also refuse keys.
func init() {
	RoutePerms["GET /api/v1/media-servers/playback-sources"] = webserver.NeedUsers
	RoutePerms["GET /api/v1/media-servers/{id}/playback"] = webserver.NeedUsers
	RoutePerms["GET /api/v1/media-servers/{id}/playback/{play}/poster"] = webserver.NeedUsers
	RoutePerms["PUT /api/v1/media-servers/{id}/playback"] = webserver.NeedOwner
	RoutePerms["DELETE /api/v1/media-servers/{id}/playback"] = webserver.NeedOwner
	RoutePerms["POST /api/v1/media-servers/{id}/playback/tautulli"] = webserver.NeedOwner
}
