package sources

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A trusted Source's season pack, posted before the listed air date of its
// later episodes, fills them once the season has started; an untrusted one
// is refused as before.
func TestFeedShow_TrustedPackFillsUnaired(t *testing.T) {
	const pack = "Copper.Valley.S02.1080p.WEB-DL.H.264-QUILL"
	ts := &tvServer{answer: func(url.Values) []string { return []string{pack} }}
	f := seedShow(t, ts.start(t), nil)
	feedOn(t, f.fixture)
	sr := &Searcher{Store: f.s}

	if j := runKind(t, f.fixture, sr, jobs.KindFeedCheck, nil, nil); j.State != "done" {
		t.Fatalf("feed %s %+v", j.State, j.Error)
	}
	r := relByName(t, f.fixture, pack)
	if r.State != "refused" || !hasCode(r, "hard.gate") || f.state(t, "S02E02") != mediafiles.SlotNotOutYet {
		t.Fatalf("untrusted pack: %s %v", r.State, reasonCodes(r))
	}

	setSetting(t, f.fixture, SettingTrustedSources, fmt.Sprint(f.srcID))
	if j := runKind(t, f.fixture, sr, jobs.KindFeedCheck, nil, nil); j.State != "done" {
		t.Fatalf("feed %s %+v", j.State, j.Error)
	}
	r = relByName(t, f.fixture, pack)
	got := PickSlots(r)
	want := []int64{f.slots["S02E01"], f.slots["S02E02"]}
	slices.Sort(got)
	if r.State != "chosen" || !slices.Equal(got, want) || f.state(t, "S02E02") != mediafiles.SlotChosen || !hasCode(r, "hard.safety:posted_early") {
		t.Fatalf("trusted pack: %s %v slots %v want %v", r.State, reasonCodes(r), got, want)
	}
}

// A trusted pack of a season whose premiere has not aired is still refused.
func TestFeedShow_TrustedPackBeforePremiere(t *testing.T) {
	const pack = "Copper.Valley.S02.1080p.WEB-DL.H.264-QUILL"
	ts := &tvServer{answer: func(url.Values) []string { return []string{pack} }}
	f := seedShow(t, ts.start(t), nil)
	feedOn(t, f.fixture)
	exec(t, f.fixture, `UPDATE items SET air_date = strftime('%Y-%m-%dT%H:%M:%SZ', 'now', '+10 days') WHERE id = ?`, f.items["S02E01"])
	exec(t, f.fixture, `UPDATE slots SET state = 'not_out_yet' WHERE id = ?`, f.slots["S02E01"])
	// S01 stays looking so the show is still searched.
	setSetting(t, f.fixture, SettingTrustedSources, fmt.Sprint(f.srcID))
	sr := &Searcher{Store: f.s}
	if j := runKind(t, f.fixture, sr, jobs.KindFeedCheck, nil, nil); j.State != "done" {
		t.Fatalf("feed %s %+v", j.State, j.Error)
	}
	r := relByName(t, f.fixture, pack)
	if r.State != "refused" || f.state(t, "S02E02") != mediafiles.SlotNotOutYet || f.state(t, "S02E01") != mediafiles.SlotNotOutYet {
		t.Fatalf("pack before the premiere: %s %v", r.State, reasonCodes(r))
	}
}

// A trusted single episode posted before its air date, in a season that has
// started, is taken; the same release from an untrusted Source is not.
func TestFeedShow_TrustedEpisodeBeforeAirDate(t *testing.T) {
	const ep = "Copper.Valley.S02E02.1080p.WEB-DL.H.264-QUILL"
	ts := &tvServer{answer: func(url.Values) []string { return []string{ep} }}
	f := seedShow(t, ts.start(t), nil)
	feedOn(t, f.fixture)
	sr := &Searcher{Store: f.s}
	runKind(t, f.fixture, sr, jobs.KindFeedCheck, nil, nil)
	if r := relByName(t, f.fixture, ep); r.State != "refused" || f.state(t, "S02E02") != mediafiles.SlotNotOutYet {
		t.Fatalf("untrusted: %s %v", r.State, reasonCodes(r))
	}
	setSetting(t, f.fixture, SettingTrustedSources, fmt.Sprint(f.srcID))
	runKind(t, f.fixture, sr, jobs.KindFeedCheck, nil, nil)
	if r := relByName(t, f.fixture, ep); r.State != "chosen" || f.state(t, "S02E02") != mediafiles.SlotChosen {
		t.Fatalf("trusted: %s %v", r.State, reasonCodes(r))
	}
}

// route: GET /api/v1/settings/search
// route: PUT /api/v1/settings/search
func TestTrustedSourcesSetting(t *testing.T) {
	t.Parallel()
	srv, _ := sourceServer(t)
	u := srv.URL + "/api/v1"
	put := func(body string) SearchSettings {
		var st SearchSettings
		if err := json.Unmarshal(do(t, "PUT", u+"/settings/search", body, 200), &st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	var st SearchSettings
	_ = json.Unmarshal(do(t, "GET", u+"/settings/search", "", 200), &st)
	if st.TrustedSources == nil || len(st.TrustedSources) != 0 {
		t.Fatalf("default %#v", st.TrustedSources)
	}
	if st = put(`{"trusted_sources":[7,3,7,0,-2]}`); !slices.Equal(st.TrustedSources, []int64{3, 7}) {
		t.Fatalf("set %v", st.TrustedSources)
	}
	if st = put(`{"early_release_grace_hours":36}`); !slices.Equal(st.TrustedSources, []int64{3, 7}) || st.EarlyReleaseGraceHours != 36 {
		t.Fatalf("a PUT without the field kept %v", st.TrustedSources)
	}
	if st = put(`{"trusted_sources":[]}`); len(st.TrustedSources) != 0 {
		t.Fatalf("cleared %v", st.TrustedSources)
	}
}

// Nothing is looking (every aired episode has a copy or is on its way) and the
// rest of the season waits for its air dates: the feed still judges a trusted
// pack for them, and an untrusted one fills nothing.
func TestFeedShow_TrustedPackNothingLooking(t *testing.T) {
	const pack = "Copper.Valley.S02.1080p.WEB-DL.H.264-QUILL"
	for _, st := range []mediafiles.SlotState{mediafiles.SlotInLibrary, mediafiles.SlotDownloading} {
		t.Run(string(st), func(t *testing.T) {
			ts := &tvServer{answer: func(url.Values) []string { return []string{pack} }}
			f := seedShow(t, ts.start(t), func(label string, sl *mediafiles.Slot) {
				if sl.State == mediafiles.SlotWanted {
					sl.State = st
				}
			})
			feedOn(t, f.fixture)
			if st == mediafiles.SlotInLibrary {
				addFile(t, f, f.slots["S02E01"], "Copper.Valley.S02E01.1080p.WEB-DL.H.264-OTHER")
			}
			sr := &Searcher{Store: f.s}
			if j := runKind(t, f.fixture, sr, jobs.KindFeedCheck, nil, nil); j.State != "done" {
				t.Fatalf("feed %s %+v", j.State, j.Error)
			}
			if f.state(t, "S02E02") != mediafiles.SlotNotOutYet || f.state(t, "S02E01") != st {
				t.Fatalf("untrusted: %s %s", f.state(t, "S02E01"), f.state(t, "S02E02"))
			}
			setSetting(t, f.fixture, SettingTrustedSources, fmt.Sprint(f.srcID))
			if j := runKind(t, f.fixture, sr, jobs.KindFeedCheck, nil, nil); j.State != "done" {
				t.Fatalf("feed %s %+v", j.State, j.Error)
			}
			r := relByName(t, f.fixture, pack)
			if r.State != "chosen" || f.state(t, "S02E02") != mediafiles.SlotChosen || f.state(t, "S02E01") != st ||
				!hasCode(r, "match.pack_share") {
				t.Fatalf("trusted: %s %v, E01 %s", r.State, reasonCodes(r), f.state(t, "S02E01"))
			}
		})
	}
}

// Under "every episode must gain" a trusted pack that fills unaired Slots is not
// refused for an aired episode that would not gain; that one is left out.
func TestFeedShow_TrustedPackNoGainWarns(t *testing.T) {
	const pack = "Copper.Valley.S02.1080p.WEB-DL.H.264-QUILL"
	ts := &tvServer{answer: func(url.Values) []string { return []string{pack} }}
	f := seedShow(t, ts.start(t), func(label string, sl *mediafiles.Slot) {
		if label == "S02E01" {
			sl.State = mediafiles.SlotInLibrary
		}
	})
	feedOn(t, f.fixture)
	addFile(t, f, f.slots["S02E01"], "Copper.Valley.S02E01.1080p.WEB-DL.H.264-OTHER")
	setSetting(t, f.fixture, SettingPackUpgrade, "all")
	setSetting(t, f.fixture, SettingTrustedSources, fmt.Sprint(f.srcID))
	sr := &Searcher{Store: f.s}
	runKind(t, f.fixture, sr, jobs.KindFeedCheck, nil, nil)
	r := relByName(t, f.fixture, pack)
	if r.State != "chosen" || f.state(t, "S02E01") != mediafiles.SlotInLibrary || f.state(t, "S02E02") != mediafiles.SlotChosen {
		t.Fatalf("%s %v", r.State, reasonCodes(r))
	}
}

// A season whose only aired-soon episode airs within a day has not started.
func TestFeedShow_TrustedPackDayBeforePremiere(t *testing.T) {
	const pack = "Copper.Valley.S02.1080p.WEB-DL.H.264-QUILL"
	ts := &tvServer{answer: func(url.Values) []string { return []string{pack} }}
	f := seedShow(t, ts.start(t), nil)
	feedOn(t, f.fixture)
	exec(t, f.fixture, `UPDATE items SET air_date = strftime('%Y-%m-%dT%H:%M:%SZ', 'now', '+12 hours') WHERE id = ?`, f.items["S02E01"])
	setSetting(t, f.fixture, SettingTrustedSources, fmt.Sprint(f.srcID))
	sr := &Searcher{Store: f.s}
	runKind(t, f.fixture, sr, jobs.KindFeedCheck, nil, nil)
	r := relByName(t, f.fixture, pack)
	if r.State != "refused" || f.state(t, "S02E02") != mediafiles.SlotNotOutYet {
		t.Fatalf("%s %v", r.State, reasonCodes(r))
	}
}

// An ordinary pick on a Slot that moved to not out yet is busy; only a trusted fill may take it.
func TestSettle_NotOutYetOnlyForFills(t *testing.T) {
	f := seedShow(t, "", nil)
	sr := &Searcher{Store: f.s}
	id := f.slots["S02E02"]
	if err := sr.settleChosen(t.Context(), id, 0, "x", domain.System); !errors.Is(err, ErrBusy) {
		t.Fatalf("settleChosen %v", err)
	}
	if err := sr.settleChosenMany(t.Context(), []int64{f.slots["S02E01"], id}, 0, "x", domain.System); !errors.Is(err, ErrBusy) {
		t.Fatalf("settleChosenMany %v", err)
	}
	if err := sr.settleHeldMany(t.Context(), []int64{f.slots["S02E01"], id}, 0, "x", time.Now(), domain.System); !errors.Is(err, ErrBusy) {
		t.Fatalf("settleHeldMany %v", err)
	}
	if !pickable(mediafiles.SlotNotOutYet, id, []int64{id}) || pickable(mediafiles.SlotNotOutYet, id, nil) || pickable(mediafiles.SlotNotOutYet, id, []int64{id + 1}) {
		t.Fatal("pickable")
	}
}
