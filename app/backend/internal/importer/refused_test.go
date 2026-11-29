package importer

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// Which refusals let the download go, in the importer's own words: a fake, a
// file that lied about itself or one no better than the copy in place is
// final; one that may suit another Version, or whose format could not be
// read, waits for a person.
func TestFinalRefusalReasons(t *testing.T) {
	rules := mediafiles.GoodEveryday()
	for why, final := range map[string]bool{
		lieOf("Dune.Part.Two.2024.720p.WEB.H264-HOLYARRS", "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", false, "", rules, nil): true,
		lieOf("Dune.Part.Two.2024.720p.HDTV.x264-OTHER", "", true, "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", rules, nil):    true,
		"the file is empty; likely a fake":                                                            true,
		"the file is 12 MB, too small to be the full video; likely a fake":                            true,
		"the Release said 4.0 GB but holds 50 MB of video or audio; likely a fake":                    true,
		"file is lossy (mp3), lower than the lossless copy in place":                                  true,
		lieOf("Dune.Part.Two.2024.DVDRip.x264-OTHER", "", true, "Dune - Part Two (2024)", rules, nil): false,
		"the format of the file (xyz) " + unknownFormatWhy:                                            false,
		"": false,
	} {
		if got := finalRefusal(why); got != final {
			t.Errorf("%q: final %v, want %v", why, got, final)
		}
	}
}

// A file below this Version's Pick rules may still suit another Version: its
// Release is turned down and the Slot searched again as before, but the
// download stays for a person to import by hand.
func TestRefusalBelowRulesKeepsItsDownload(t *testing.T) {
	w, relID, _ := upgradeWorld(t, "Dune.Part.Two.2024.DVDRip.x264-OTHER", "Dune.Part.Two.2024.DVDRip.x264-OTHER", "Dune - Part Two (2024)")
	var gone, again []int64
	im := &Importer{Store: w.s, OnDownloadRejected: func(_ context.Context, id int64) { gone = append(gone, id) },
		OnRejected: func(_ context.Context, id int64) { again = append(again, id) }}
	ctx := context.Background()
	imp, err := im.Import(ctx, w.dlID, false, domain.System)
	if err != nil || imp.State != "rejected" {
		t.Fatalf("import %+v %v", imp, err)
	}
	if st, why := releaseState(t, w.s, relID); st != "turned_down" || !strings.HasSuffix(why, chooseOtherVersion) {
		t.Fatalf("release %s %q", st, why)
	}
	if len(gone) != 0 {
		t.Fatalf("the download was let go: %v", gone)
	}
	if len(again) != 1 || again[0] != w.slotID {
		t.Fatalf("searched again %v", again)
	}
}

// addRefusal leaves a refused import of another download in the Slot's
// History, at, as an earlier refusal would.
func addRefusal(t *testing.T, s *database.Store, slotID, downloadID int64, at time.Time, slotIDs bool) {
	t.Helper()
	e := &domain.Event{At: at, Kind: "import_rejected", SlotID: &slotID, DownloadID: &downloadID, Summary: "Import rejected: file is 720p, name said 1080p", Data: map[string]any{}}
	if slotIDs {
		e.SlotID, e.Data["slot_ids"] = nil, []int64{slotID}
	}
	if err := s.AddEvent(context.Background(), e); err != nil {
		t.Fatal(err)
	}
}

// A Slot whose downloads were refused refusedPerDay times in the last day is
// not searched again on its own: History says why. Its download still goes,
// and older refusals do not count.
func TestRefusedTooOftenTodayHoldsTheSearch(t *testing.T) {
	ctx := context.Background()
	refuse := func(t *testing.T, prior func(w world)) (gone, again []int64, w world) {
		w, _, _ = upgradeWorld(t, "Dune.Part.Two.2024.720p.HDTV.x264-OTHER", "Dune.Part.Two.2024.720p.HDTV.x264-OTHER",
			"Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS")
		prior(w)
		im := &Importer{Store: w.s, OnDownloadRejected: func(_ context.Context, id int64) { gone = append(gone, id) },
			OnRejected: func(_ context.Context, id int64) { again = append(again, id) }}
		if imp, err := im.Import(ctx, w.dlID, false, domain.System); err != nil || imp.State != "rejected" {
			t.Fatalf("import %+v %v", imp, err)
		}
		return gone, again, w
	}
	now := time.Now()
	gone, again, w := refuse(t, func(w world) {
		addRefusal(t, w.s, w.slotID, 900, now.Add(-2*time.Hour), false)
		addRefusal(t, w.s, w.slotID, 901, now.Add(-time.Hour), false)
		addRefusal(t, w.s, w.slotID, 902, now.Add(-25*time.Hour), false)
	})
	if len(gone) != 1 || gone[0] != w.dlID {
		t.Fatalf("the refused download did not go: %v", gone)
	}
	if len(again) != 0 {
		t.Fatalf("searched again after %d refusals today: %v", refusedPerDay, again)
	}
	evs, _, err := w.s.Events(ctx, database.EventFilter{Kinds: []string{"search_paused"}, SlotIDs: []int64{w.slotID}})
	if err != nil || len(evs) != 1 || !strings.Contains(evs[0].Summary, "3 downloads for this were refused in the last day") {
		t.Fatalf("History %+v %v", evs, err)
	}

	// One earlier refusal today, told twice as a pack does (the Slot's line
	// and the whole download's), counts once: the search follows.
	_, again, w = refuse(t, func(w world) {
		addRefusal(t, w.s, w.slotID, 900, now.Add(-time.Hour), false)
		addRefusal(t, w.s, w.slotID, 900, now.Add(-time.Hour), true)
		addRefusal(t, w.s, w.slotID, 902, now.Add(-30*time.Hour), false)
	})
	if len(again) != 1 || again[0] != w.slotID {
		t.Fatalf("searched again %v", again)
	}
}

// A pack whose every file lied, or did not hold an episode, leaves its
// Downloader; a pack that placed some episodes stays (it may still seed).
func TestShowPackRefusedForGoodNamesItsDownload(t *testing.T) {
	ctx := context.Background()
	lie := func(n int) string { return strings.Replace(ep(n), "1080p", "720p", 1) }
	w := showSetup(t, []int{1, 2, 3}, lie(1), lie(2))
	var gone, again []int64
	im := &Importer{Store: w.s, OnDownloadRejected: func(_ context.Context, id int64) { gone = append(gone, id) },
		OnRejected: func(_ context.Context, id int64) { again = append(again, id) }}
	imp, err := im.Import(ctx, w.dlID, false, domain.System)
	if err != nil || imp.State != "rejected" {
		t.Fatalf("import %v %+v", err, imp)
	}
	if len(gone) != 1 || gone[0] != w.dlID {
		t.Fatalf("OnDownloadRejected %v, want [%d]", gone, w.dlID)
	}
	if len(again) != 3 {
		t.Fatalf("searched again %v", again)
	}

	w = showSetup(t, []int{1, 2}, ep(1), lie(2))
	gone = nil
	im = &Importer{Store: w.s, OnDownloadRejected: func(_ context.Context, id int64) { gone = append(gone, id) }}
	if imp, err := im.Import(ctx, w.dlID, false, domain.System); err != nil || imp.State != "partly_done" {
		t.Fatalf("import %v %+v", err, imp)
	}
	if len(gone) != 0 {
		t.Fatalf("OnDownloadRejected %v for a pack that placed an episode", gone)
	}
}
