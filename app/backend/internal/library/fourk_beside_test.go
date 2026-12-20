package library

import (
	"context"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A 4K copy beside a 1080p main one never takes 4K rules that also allow a
// lower quality: the Pick rules named 4K stand in, while they are 2160p only.
func TestSecondCopyBesideMainStaysFourKOnly(t *testing.T) {
	t.Parallel()
	s := open(t)
	ctx := context.Background()
	db := s.Read()
	fourK := presetID(t, s, mediafiles.FourKName)
	ge := presetID(t, s, mediafiles.GoodEverydayName)
	body := mediafiles.FourK()
	for i, st := range body.Steps {
		if st.Quality == "1080p_web" {
			body.Steps[i].Allowed = true
		}
	}
	p, err := CreatePickRules(ctx, s, PickRulesInput{Name: "4K or 1080p", Kinds: []string{"movie", "show"}, Body: body}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	v, main4K, ok, err := SecondCopy(ctx, db, "movie", Copies{FourK: true, FourKRules: p.ID}, ge, false, "")
	if err != nil || !ok || main4K || !v.FourK || v.PickRulesID != fourK {
		t.Fatalf("4K copy beside the main one: %+v %v %v %v, want Pick rules %d", v, main4K, ok, err, fourK)
	}
	if id, err := FourKRulesBeside(ctx, db, fourK); err != nil || id != fourK {
		t.Fatalf("2160p only rules changed: %d %v", id, err)
	}
	if id, err := FourKRulesBeside(ctx, db, 0); err != nil || id != 0 {
		t.Fatalf("no rules: %d %v", id, err)
	}
	// With no 2160p only rules named 4K, the set rules are all there is.
	if _, err := UpdatePickRules(ctx, s, fourK, PickRulesInput{Name: mediafiles.FourKName, Kinds: []string{"movie", "show"}, Body: body}, domain.System); err != nil {
		t.Fatal(err)
	}
	if id, err := FourKRulesBeside(ctx, db, p.ID); err != nil || id != p.ID {
		t.Fatalf("stand-in that allows 1080p was used: %d %v", id, err)
	}
}
