package sources

import (
	"context"
	"database/sql"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// addFolder adds a movie Library folder and returns its id and path.
func addFolder(t *testing.T, f fixture) (int64, string) {
	t.Helper()
	lf := &mediafiles.LibraryFolder{Path: t.TempDir(), Kind: "movie", Label: "More movies", Health: "ok", SameDiskAs: []int64{}}
	if err := f.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := database.Insert(tx, "library_folders", lf, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return lf.ID, lf.Path
}

// addMovie adds a movie kept in the Library folder with one Slot in the
// state, and returns the Slot's id.
func addMovie(t *testing.T, f fixture, name string, folder int64, state mediafiles.SlotState) int64 {
	t.Helper()
	var id int64
	err := f.s.Write(context.Background(), func(tx *sql.Tx) error {
		var pr int64
		if err := tx.QueryRow("SELECT id FROM pick_rules WHERE name = ?", mediafiles.GoodEverydayName).Scan(&pr); err != nil {
			return err
		}
		ti := &mediafiles.Title{Kind: "movie", GateDriver: "none", Name: name, SortName: name, Aliases: []string{},
			SourceIDs: map[string]string{"tmdb": name}, MetadataSource: "local", KeepUpToDate: true, NewPartsPolicy: "all",
			ReleaseGate: "released", MusicTypes: []string{}, WhyAdded: "by_hand", Artwork: []string{}, Status: "released", State: "active"}
		if _, err := database.Insert(tx, "titles", ti, domain.System); err != nil {
			return err
		}
		it := &mediafiles.Item{TitleID: ti.ID, Kind: "movie", KeepUpToDate: true}
		if _, err := database.Insert(tx, "items", it, domain.System); err != nil {
			return err
		}
		v := &mediafiles.Version{TitleID: ti.ID, Label: "HD", PickRulesID: pr, LibraryFolderID: folder, FolderName: name, KeepUpToDate: true, IsMain: true}
		if _, err := database.Insert(tx, "versions", v, domain.System); err != nil {
			return err
		}
		sl := &mediafiles.Slot{ItemID: it.ID, VersionID: v.ID, State: state}
		if _, err := database.Insert(tx, "slots", sl, domain.System); err != nil {
			return err
		}
		id = sl.ID
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// sweep runs one missing search with params (nil is the daily run). The
// searches it queues do nothing, so only what was queued is looked at.
func sweep(t *testing.T, f fixture, sr *Searcher, params map[string]any) domain.Job {
	t.Helper()
	exec(t, f, "DELETE FROM jobs")
	noop := func(context.Context, *jobs.Run) error { return nil }
	j := runKind(t, f, sr, jobs.KindSearchMissing, nil, params, func(q *jobs.Queue) {
		q.Handle(jobs.KindSearchSlot, noop)
		q.Handle(jobs.KindSearchSeason, noop)
		q.Handle(jobs.KindSearchAlbum, noop)
	})
	if j.State != "done" {
		t.Fatalf("%s %+v", j.State, j.Error)
	}
	return j
}

// queuedFor says whether a search of the kind was queued for the subject id.
func queuedFor(t *testing.T, f fixture, kind string, id int64) bool {
	t.Helper()
	var n int
	_ = f.s.Read().QueryRow("SELECT count(*) FROM jobs WHERE kind = ? AND json_extract(subject, '$.id') = ?", kind, id).Scan(&n)
	return n > 0
}

// floorWorld is a movie Library on two disks: low has 10 GB free, roomy
// 500 GB. Each disk holds a movie with a copy that wants a better one; low
// also holds a missing movie. The daily run looks for better copies.
type floorWorld struct {
	fixture
	sr                            *Searcher
	low, roomy                    string
	lowBetter, lowMissing, roomy2 int64
	reads                         map[string]int
}

func newFloorWorld(t *testing.T) *floorWorld {
	t.Helper()
	w := &floorWorld{fixture: seed(t, "http://127.0.0.1:1/api"), reads: map[string]int{}}
	lowID, low := addFolder(t, w.fixture)
	roomyID, roomy := addFolder(t, w.fixture)
	w.low, w.roomy = low, roomy
	w.lowBetter = addMovie(t, w.fixture, "Arrival", lowID, mediafiles.SlotBetterWanted)
	w.lowMissing = addMovie(t, w.fixture, "Sicario", lowID, mediafiles.SlotWanted)
	w.roomy2 = addMovie(t, w.fixture, "Prisoners", roomyID, mediafiles.SlotBetterWanted)
	setSetting(t, w.fixture, SettingMissingBetter, "true")
	w.sr = &Searcher{Store: w.s, FreeSpace: func(dir string) int64 {
		w.reads[dir]++
		if dir == low {
			return 10 << 30
		}
		return 500 << 30
	}}
	return w
}

func TestSweep_UpgradeFloorOffChangesNothing(t *testing.T) {
	w := newFloorWorld(t)
	j := sweep(t, w.fixture, w.sr, nil)
	for name, id := range map[string]int64{"low better": w.lowBetter, "low missing": w.lowMissing, "roomy better": w.roomy2, "dune": w.slotID} {
		if !queuedFor(t, w.fixture, jobs.KindSearchSlot, id) {
			t.Errorf("%s not searched with the floor off", name)
		}
	}
	if _, ok := j.Result["upgrades_paused"]; ok || len(w.reads) != 0 {
		t.Fatalf("floor off read disks or paused: %+v %v", j.Result, w.reads)
	}
}

func TestSweep_UpgradeFloorPausesOnlyTheLowDisk(t *testing.T) {
	w := newFloorWorld(t)
	setSetting(t, w.fixture, SettingUpgradeFloorMB, "102400") // 100 GB
	j := sweep(t, w.fixture, w.sr, nil)
	if queuedFor(t, w.fixture, jobs.KindSearchSlot, w.lowBetter) {
		t.Fatal("better copy searched on a disk under the floor")
	}
	if !queuedFor(t, w.fixture, jobs.KindSearchSlot, w.lowMissing) {
		t.Fatal("missing movie on the low disk not searched")
	}
	if !queuedFor(t, w.fixture, jobs.KindSearchSlot, w.roomy2) {
		t.Fatal("better copy on the roomy disk not searched")
	}
	if p, _ := j.Result["upgrades_paused"].([]any); len(p) != 1 || p[0] != w.low {
		t.Fatalf("paused %+v", j.Result)
	}
	if w.reads[w.low] != 1 || w.reads[w.roomy] != 1 {
		t.Fatalf("each disk read once a run: %v", w.reads)
	}

	// A run that looks for no better copies reads no disk.
	setSetting(t, w.fixture, SettingMissingBetter, "false")
	clear(w.reads)
	if j := sweep(t, w.fixture, w.sr, nil); len(w.reads) != 0 || j.Result["upgrades_paused"] != nil {
		t.Fatalf("read %v for a run without better copies: %+v", w.reads, j.Result)
	}
	setSetting(t, w.fixture, SettingMissingBetter, "true")

	// Room again: the better copy is searched.
	w.sr.FreeSpace = func(string) int64 { return 500 << 30 }
	sweep(t, w.fixture, w.sr, nil)
	if !queuedFor(t, w.fixture, jobs.KindSearchSlot, w.lowBetter) {
		t.Fatal("better copy still paused with room on the disk")
	}

	// Unknown free space never pauses.
	w.sr.FreeSpace = func(string) int64 { return -1 }
	sweep(t, w.fixture, w.sr, nil)
	if !queuedFor(t, w.fixture, jobs.KindSearchSlot, w.lowBetter) {
		t.Fatal("unknown free space paused the better copy")
	}
}

func TestSweep_UpgradeFloorLeavesPeopleAlone(t *testing.T) {
	w := newFloorWorld(t)
	setSetting(t, w.fixture, SettingUpgradeFloorMB, "102400")
	// A person's "Search all better copies" still covers the low disk.
	sweep(t, w.fixture, w.sr, map[string]any{"which": "better"})
	if !queuedFor(t, w.fixture, jobs.KindSearchSlot, w.lowBetter) {
		t.Fatal("a person's bulk search was held back by the floor")
	}
	// A search of one Slot by hand never goes through the daily run.
	lf := &liveFeed{}
	lf.set(feedOf())
	exec(t, w.fixture, "UPDATE sources SET url = ?", lf.url(t))
	runKind(t, w.fixture, w.sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: w.lowBetter}, map[string]any{"by_hand": true})
	if lf.hits == 0 {
		t.Fatal("a search by hand on the low disk did not ask the Source")
	}
}

func TestSweep_UpgradeFloorSeasonMissingOnly(t *testing.T) {
	ts := &tvServer{answer: func(url.Values) []string { return nil }}
	f := seedShow(t, ts.start(t), func(label string, sl *mediafiles.Slot) {
		if label == "S01E03" {
			sl.State = mediafiles.SlotBetterWanted
		}
	})
	setSetting(t, f.fixture, SettingMissingBetter, "true")
	setSetting(t, f.fixture, SettingUpgradeFloorMB, "102400")
	sr := &Searcher{Store: f.s, FreeSpace: func(string) int64 { return 10 << 30 }}
	sweep(t, f.fixture, sr, nil)
	var params string
	_ = f.s.Read().QueryRow("SELECT params FROM jobs WHERE kind = ? AND json_extract(subject, '$.id') = ?", jobs.KindSearchSeason, f.parts[1]).Scan(&params)
	if !strings.Contains(params, `"missing_only":true`) {
		t.Fatalf("season search on a disk under the floor: %q", params)
	}
	if queuedFor(t, f.fixture, jobs.KindSearchSlot, f.slots["S01E03"]) {
		t.Fatal("better copy of an episode searched on a disk under the floor")
	}

	// The season search looks only for the missing episodes.
	runKind(t, f.fixture, sr, jobs.KindSearchSeason, &domain.Subject{Type: "part", ID: f.parts[1]}, map[string]any{"version_id": f.verID, "missing_only": true})
	searched := func(label string) bool { return searchedAt(t, f.fixture, f.slots[label]) != nil }
	if !searched("S01E01") || !searched("S01E02") || searched("S01E03") {
		t.Fatalf("searched: E01 %v, E02 %v, E03 %v", searched("S01E01"), searched("S01E02"), searched("S01E03"))
	}
	if st := f.state(t, "S01E03"); st != mediafiles.SlotBetterWanted {
		t.Fatalf("S01E03 is %s", st)
	}
}

// setSearchedAt sets when the Slot's Item was last searched.
func setSearchedAt(t *testing.T, f fixture, slotID int64, at time.Time) {
	t.Helper()
	exec(t, f, "UPDATE items SET last_searched_at = ? WHERE id = (SELECT item_id FROM slots WHERE id = ?)", database.FormatTime(at), slotID)
}

func TestSweep_RetryDelay(t *testing.T) {
	f := seed(t, "http://127.0.0.1:1/api")
	sr := &Searcher{Store: f.s}
	now := time.Now().UTC()
	setSearchedAt(t, f, f.slotID, now.AddDate(0, 0, -1))

	// Off (the default): searched yesterday, searched again.
	sweep(t, f, sr, nil)
	if !queuedFor(t, f, jobs.KindSearchSlot, f.slotID) {
		t.Fatal("no wait set, yet not searched")
	}

	setSetting(t, f, SettingRetryDays, "3")
	fresh := addMovie(t, f, "Arrival", 1, mediafiles.SlotWanted)
	sweep(t, f, sr, nil)
	if queuedFor(t, f, jobs.KindSearchSlot, f.slotID) {
		t.Fatal("searched again within the wait")
	}
	if !queuedFor(t, f, jobs.KindSearchSlot, fresh) {
		t.Fatal("a movie never searched waited")
	}

	// A person's bulk search does not wait, nor does a search by hand.
	sweep(t, f, sr, map[string]any{"which": "missing"})
	if !queuedFor(t, f, jobs.KindSearchSlot, f.slotID) {
		t.Fatal("a person's bulk search waited")
	}
	lf := &liveFeed{}
	lf.set(feedOf())
	exec(t, f, "UPDATE sources SET url = ?", lf.url(t))
	runKind(t, f, sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, map[string]any{"by_hand": true})
	if lf.hits == 0 {
		t.Fatal("a search by hand within the wait did not ask the Source")
	}

	// The wait is over.
	setSearchedAt(t, f, f.slotID, now.AddDate(0, 0, -4))
	sweep(t, f, sr, nil)
	if !queuedFor(t, f, jobs.KindSearchSlot, f.slotID) {
		t.Fatal("not searched after the wait")
	}

	// A release day passed since the last search: searched at once.
	setSearchedAt(t, f, f.slotID, now.AddDate(0, 0, -1))
	exec(t, f, "UPDATE titles SET digital_date = ? WHERE id = (SELECT title_id FROM items WHERE id = (SELECT item_id FROM slots WHERE id = ?))",
		database.FormatTime(now.Add(-12*time.Hour)), f.slotID)
	sweep(t, f, sr, nil)
	if !queuedFor(t, f, jobs.KindSearchSlot, f.slotID) {
		t.Fatal("a movie out since its last search waited")
	}
	// A release day still to come does not count.
	exec(t, f, "UPDATE titles SET digital_date = ? WHERE id = (SELECT title_id FROM items WHERE id = (SELECT item_id FROM slots WHERE id = ?))",
		database.FormatTime(now.Add(48*time.Hour)), f.slotID)
	sweep(t, f, sr, nil)
	if queuedFor(t, f, jobs.KindSearchSlot, f.slotID) {
		t.Fatal("a release day to come cut the wait short")
	}
}

func TestSweep_RetryDelayNewEpisode(t *testing.T) {
	ts := &tvServer{answer: func(url.Values) []string { return nil }}
	f := seedShow(t, ts.start(t), nil)
	setSetting(t, f.fixture, SettingRetryDays, "10")
	// Everything was searched eight days ago; S02E01 aired a week ago, after that search.
	exec(t, f.fixture, "UPDATE items SET last_searched_at = ?", database.FormatTime(time.Now().UTC().AddDate(0, 0, -8)))
	sweep(t, f.fixture, &Searcher{Store: f.s}, nil)
	if !queuedFor(t, f.fixture, jobs.KindSearchSlot, f.slots["S02E01"]) {
		t.Fatal("an episode aired since its last search waited")
	}
	if queuedFor(t, f.fixture, jobs.KindSearchSeason, f.parts[1]) || queuedFor(t, f.fixture, jobs.KindSearchSlot, f.slots["S01E01"]) {
		t.Fatal("season 1 searched again within the wait")
	}
	if queuedFor(t, f.fixture, jobs.KindSearchSlot, f.slotID) {
		t.Fatal("the movie searched again within the wait")
	}
}

// A movie out today, searched at 01:00 today before it could be found, is
// searched again within the wait: release days are days, not times. One out
// the day before its last search waits.
func TestSweep_RetryDelayReleaseDay(t *testing.T) {
	f := seed(t, "http://127.0.0.1:1/api")
	sr := &Searcher{Store: f.s}
	setSetting(t, f, SettingRetryDays, "7")
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	setSearchedAt(t, f, f.slotID, today.Add(time.Hour))
	release := func(day string) {
		exec(t, f, "UPDATE titles SET digital_date = ? WHERE id = (SELECT title_id FROM items WHERE id = (SELECT item_id FROM slots WHERE id = ?))", day, f.slotID)
	}
	// The day as the app stores it, and as a bare date.
	for _, day := range []string{database.FormatTime(today), today.Format("2006-01-02")} {
		release(day)
		sweep(t, f, sr, nil)
		if !queuedFor(t, f, jobs.KindSearchSlot, f.slotID) {
			t.Fatalf("out %s and searched at 01:00 that day, yet it waited", day)
		}
	}
	release(database.FormatTime(today.AddDate(0, 0, -1)))
	sweep(t, f, sr, nil)
	if queuedFor(t, f, jobs.KindSearchSlot, f.slotID) {
		t.Fatal("a movie out the day before its last search skipped the wait")
	}
}

// An album search kept to missing tracks neither searches nor marks as
// searched a track that only wants a better copy, so once there is room the
// retry wait does not hold that better copy back.
func TestAlbumSearch_MissingOnlyLeavesUpgradesUnmarked(t *testing.T) {
	ms := &musicServer{answer: func(url.Values) []string { return nil }}
	f := seedArtist(t, ms.start(t))
	exec(t, f.fixture, "UPDATE slots SET state = 'better_wanted' WHERE id = ?", f.slots["Low Tide Atlas 2-2"])
	sr := &Searcher{Store: f.s, FreeSpace: func(string) int64 { return 500 << 30 }}
	f.albumJob(t, sr, lta, map[string]any{"missing_only": true})
	if searchedAt(t, f.fixture, f.slots["Low Tide Atlas 1-1"]) == nil || searchedAt(t, f.fixture, f.slots["Low Tide Atlas 2-2"]) != nil {
		t.Fatalf("searched: 1-1 %v, 2-2 %v", searchedAt(t, f.fixture, f.slots["Low Tide Atlas 1-1"]), searchedAt(t, f.fixture, f.slots["Low Tide Atlas 2-2"]))
	}
	if st := f.state(t, "Low Tide Atlas 2-2"); st != mediafiles.SlotBetterWanted {
		t.Fatalf("2-2 is %s", st)
	}

	// Room again, with the wait on: the better copy is looked for at once.
	setSetting(t, f.fixture, SettingMissingBetter, "true")
	setSetting(t, f.fixture, SettingUpgradeFloorMB, "102400")
	setSetting(t, f.fixture, SettingRetryDays, "7")
	sweep(t, f.fixture, sr, nil)
	var params string
	_ = f.s.Read().QueryRow("SELECT params FROM jobs WHERE kind = ? AND json_extract(subject, '$.id') = ?", jobs.KindSearchAlbum, f.albums[lta]).Scan(&params)
	if params == "" || strings.Contains(params, "missing_only") {
		t.Fatalf("album search for the better copy: %q", params)
	}
}
