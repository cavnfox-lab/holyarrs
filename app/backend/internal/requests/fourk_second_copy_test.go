package requests

import (
	"context"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// fallbackFourK saves Pick rules that take 1080p until a 4K copy is out and
// sets them as the 4K rules of movie asks.
func fallbackFourK(t *testing.T, r *rig) int64 {
	t.Helper()
	ctx := context.Background()
	body := mediafiles.FourK()
	for i, s := range body.Steps {
		if s.Quality == "1080p_web" {
			body.Steps[i].Allowed = true
		}
	}
	p, err := library.CreatePickRules(ctx, r.st, library.PickRulesInput{Name: "4K or 1080p", Kinds: []string{"movie", "show"}, Body: body}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	set, _ := ReadSettings(ctx, r.st.Read())
	set.FourKPickRulesID = p.ID
	if err := SaveSettings(ctx, r.st, set, domain.System); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

// copyRules is the Pick rules id of the title's 4K copy.
func copyRules(t *testing.T, r *rig, titleID int64) int64 {
	t.Helper()
	var id int64
	if err := r.st.Read().QueryRow("SELECT pick_rules_id FROM versions WHERE title_id = ? AND four_k = 1", titleID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// A 4K copy added beside another copy never takes 4K rules that also allow
// a lower quality: it would fetch the copy the title has a second time. The
// Pick rules named 4K stand in.
func TestFourKCopyBesideAnotherStaysFourKOnly(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	fallbackFourK(t, r)
	plain, err := r.svc.Ask(ctx, r.ana, "693134")
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.Approve(ctx, plain.Ask.ID, r.luis, ApproveOptions{})
	if err != nil || got.TitleID == nil {
		t.Fatalf("approve %+v %v", got, err)
	}
	uhd, err := r.svc.Ask4K(ctx, r.bo, "693134")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Approve(ctx, uhd.Ask.ID, r.luis, ApproveOptions{}); err != nil {
		t.Fatal(err)
	}
	if id, want := copyRules(t, r, *got.TitleID), rulesID(t, r, mediafiles.FourKName); id != want {
		t.Fatalf("4K copy beside the main copy is on Pick rules %d, want the 4K only rules %d", id, want)
	}
}

// A title whose only copy is the 4K one keeps the 4K rules from the
// settings, lower qualities and all: there is no other copy to double.
func TestFourKOnlyCopyKeepsTheSetRules(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	fallback := fallbackFourK(t, r)
	uhd, err := r.svc.Ask4K(ctx, r.bo, "693134")
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.Approve(ctx, uhd.Ask.ID, r.luis, ApproveOptions{})
	if err != nil || got.TitleID == nil {
		t.Fatalf("approve %+v %v", got, err)
	}
	if id := copyRules(t, r, *got.TitleID); id != fallback {
		t.Fatalf("only copy is on Pick rules %d, want the set 4K rules %d", id, fallback)
	}
}

// With the Pick rules named 4K gone, the set rules are all there is.
func TestFourKCopyBesideAnotherWithoutFourKOnlyRules(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	fallback := fallbackFourK(t, r)
	pinExec(t, r, "UPDATE pick_rules SET name = 'Ultra' WHERE name = ?", mediafiles.FourKName)
	plain, err := r.svc.Ask(ctx, r.ana, "693134")
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.Approve(ctx, plain.Ask.ID, r.luis, ApproveOptions{})
	if err != nil || got.TitleID == nil {
		t.Fatalf("approve %+v %v", got, err)
	}
	uhd, err := r.svc.Ask4K(ctx, r.bo, "693134")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Approve(ctx, uhd.Ask.ID, r.luis, ApproveOptions{}); err != nil {
		t.Fatal(err)
	}
	if id := copyRules(t, r, *got.TitleID); id != fallback {
		t.Fatalf("4K copy is on Pick rules %d, want the set 4K rules %d", id, fallback)
	}
}
