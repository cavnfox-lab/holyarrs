package requests

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"

// PersonFrom is a signed-in person as Requests sees them, with maxRating as
// their age-rating limit ("" for none). PersonOf is the same for a request.
func PersonFrom(who webserver.Caller, maxRating string) Person {
	return Person{UserID: who.UserID, Name: who.Name, AutoApprove: who.Has(webserver.PermAutoApprove), AutoApproveFourK: who.Has(webserver.PermAutoApproveFourK), NoFourK: !who.Has(webserver.PermAskFourK), NoLimit: who.Has(webserver.PermApprove), Owner: who.Role == webserver.RoleOwner, MaxRating: maxRating}
}
