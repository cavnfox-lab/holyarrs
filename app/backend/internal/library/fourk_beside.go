package library

import (
	"context"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// FourKRulesBeside is the Pick rules of a 4K copy added beside another copy
// of the title. Rules that also allow a quality below 2160p would fetch the
// copy the title has a second time, so the Pick rules named 4K stand in for
// them while they are there and 2160p only. Rules that are gone are left as
// they are: adding the copy says so.
func FourKRulesBeside(ctx context.Context, db database.Lister, rules int64) (int64, error) {
	if rules == 0 {
		return rules, nil
	}
	set, err := database.Select[mediafiles.PickRules](ctx, db, "pick_rules", "id = ?", rules)
	if err != nil || len(set) == 0 || !allowsBelowFourK(set[0].Body) {
		return rules, err
	}
	only, err := database.Select[mediafiles.PickRules](ctx, db, "pick_rules", "name = ? ORDER BY id", mediafiles.FourKName)
	if err != nil || len(only) == 0 || allowsBelowFourK(only[0].Body) {
		return rules, err
	}
	return only[0].ID, nil
}

// allowsBelowFourK says the rules take a quality step below 2160p.
func allowsBelowFourK(b mediafiles.PickRulesBody) bool {
	for _, s := range b.Steps {
		if s.Allowed && !strings.HasPrefix(s.Quality, "2160p") {
			return true
		}
	}
	return false
}
