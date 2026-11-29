package downloads

import (
	"context"
	"database/sql"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// refusal is the world's movie finished in a real save folder, with a copy
// in place in a real Library folder, and the real importer wired as the
// program wires it: a refusal for good goes to Discard, and the new searches
// it asks for are kept in searched.
type refusal struct {
	w            *world
	m            *Manager
	im           *importer.Importer
	id, oldID    int64
	lib, oldPath string
	content      string
	searched     []int64
	removeErrors []error
}

// refusedDownload sets the scene for a download of file (also the Release's
// name) over a copy in place named old, protected or not, with edition its
// edition ("" for none).
func refusedDownload(t *testing.T, file, old string, protected bool, edition string) *refusal {
	t.Helper()
	w, m := setup(t)
	letChange(t, m)
	r := &refusal{w: w, m: m, id: grabbed(t, w, m), lib: t.TempDir()}
	save := t.TempDir()
	m.SavePath = save
	r.content = filepath.Join(save, file+".mkv")
	if err := os.WriteFile(r.content, make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	w.exec(t, `INSERT INTO settings (grp, key, value, created_at, created_by, updated_at, updated_by) VALUES ('what_to_pick', 'import_size_floors', 'false', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')
		ON CONFLICT (grp, key) DO UPDATE SET value = excluded.value`)
	w.exec(t, "UPDATE library_folders SET path = ?", r.lib)
	w.exec(t, "UPDATE versions SET keep_up_to_date = 1, pick_rules_id = (SELECT id FROM pick_rules WHERE name = ?)", mediafiles.GoodEverydayName)
	w.exec(t, "UPDATE items SET keep_up_to_date = 1")
	w.exec(t, "UPDATE releases SET name = ? WHERE id = ?", file, w.relID)
	w.exec(t, "UPDATE downloads SET state = 'finished', progress = 1, files_seen = json_array(json_object('name', ?, 'size', 2048)), save_path = ? WHERE id = ?", file+".mkv", save, r.id)
	w.exec(t, "UPDATE slots SET state = 'downloading', active_download_id = ? WHERE id = ?", r.id, w.slotID)
	w.fake.set(hash, map[string]any{"progress": 1.0, "state": "stalledUP", "save_path": save, "content_path": r.content})
	w.fake.files[hash] = []map[string]any{{"name": file + ".mkv", "size": 2048, "progress": 1}}
	rel := "Dune Part Two (2024)/" + old + ".mkv"
	r.oldPath = filepath.Join(r.lib, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(r.oldPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.oldPath, make([]byte, 100), 0o644); err != nil {
		t.Fatal(err)
	}
	info := map[string]any{}
	if edition != "" {
		info["edition"] = edition
	}
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		var vID int64
		if err := tx.QueryRow("SELECT version_id FROM slots WHERE id = ?", w.slotID).Scan(&vID); err != nil {
			return err
		}
		f := &mediafiles.File{SlotIDs: []int64{w.slotID}, VersionID: vID, RelativePath: rel, Size: 100, AddedAt: time.Now().Add(-time.Hour), Languages: []string{},
			MediaInfo: info, ReleaseName: &old, Origin: "imported", PlacedBy: "hardlink", Role: "main", State: "present", Protected: protected}
		id, err := database.Insert(tx, "files", f, domain.System)
		if err != nil {
			return err
		}
		r.oldID = id
		_, err = tx.Exec("UPDATE slots SET file_id = ? WHERE id = ?", id, w.slotID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	r.im = &importer.Importer{Store: w.s, SavePath: save,
		OnDownloadRejected: func(ctx context.Context, id int64) {
			if err := m.Discard(ctx, id); err != nil {
				r.removeErrors = append(r.removeErrors, err)
			}
		},
		OnRejected: func(_ context.Context, id int64) { r.searched = append(r.searched, id) }}
	return r
}

func (r *refusal) run(t *testing.T) *mediafiles.Import {
	t.Helper()
	imp, err := r.im.Import(context.Background(), r.id, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.removeErrors) > 0 {
		t.Fatalf("Discard: %v", r.removeErrors)
	}
	return imp
}

// libraryUntouched checks the copy in place is still there, whole and
// recorded, and nothing else came into the Library folder.
func (r *refusal) libraryUntouched(t *testing.T) {
	t.Helper()
	var files []string
	_ = filepath.WalkDir(r.lib, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if len(files) != 1 || files[0] != r.oldPath {
		t.Fatalf("Library folder holds %v, want only %s", files, r.oldPath)
	}
	if fi, err := os.Stat(r.oldPath); err != nil || fi.Size() != 100 {
		t.Fatalf("copy in place: %v %v", fi, err)
	}
	var f mediafiles.File
	if err := database.Get(context.Background(), r.w.s.Read(), "files", r.oldID, &f); err != nil || f.State != "present" {
		t.Fatalf("copy in place row %s %v", f.State, err)
	}
	if sl := r.w.slot(t); sl.FileID == nil || *sl.FileID != r.oldID {
		t.Fatalf("slot file %v, want %d", sl.FileID, r.oldID)
	}
}

func (r *refusal) said(t *testing.T, kind string) string {
	t.Helper()
	var s string
	_ = r.w.s.ReadEvents().QueryRow("SELECT summary FROM events WHERE kind = ? AND (download_id = ? OR slot_id = ?) ORDER BY id DESC LIMIT 1", kind, r.id, r.w.slotID).Scan(&s)
	return s
}

const lowerThanInPlace = "file is 720p tv, lower than the copy in place (1080p web)"

// A download refused for good is handled as a failed one: its Release is
// turned down, it leaves the Downloader with its files (the setting is on by
// default), the movie is searched again, and History says why. The Library
// copy is never touched.
func TestRefusedImportLeavesTheDownloaderAndSearchesAgain(t *testing.T) {
	r := refusedDownload(t, "Dune.Part.Two.2024.720p.HDTV.x264-OTHER", "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", false, "")
	if imp := r.run(t); imp.State != "rejected" {
		t.Fatalf("import %s", imp.State)
	}
	w := r.w
	if st, why := w.releaseState(t); st != "turned_down" || why != lowerThanInPlace {
		t.Fatalf("release %s %q", st, why)
	}
	if len(w.fake.deleted) != 1 || w.fake.deleted[0] != hash+"|true" {
		t.Fatalf("deleted %v, want the torrent with its files", w.fake.deleted)
	}
	d := w.download(t, r.id)
	if d.State != "cleaned" || d.StateReason == nil || *d.StateReason != refusedReason {
		t.Fatalf("download %s %v", d.State, d.StateReason)
	}
	var pending sql.NullInt64
	_ = w.s.Read().QueryRow("SELECT removal_pending FROM downloads WHERE id = ?", r.id).Scan(&pending)
	if pending.Valid {
		t.Fatalf("removal still pending: %d", pending.Int64)
	}
	if len(r.searched) != 1 || r.searched[0] != w.slotID {
		t.Fatalf("searched again %v", r.searched)
	}
	if got := r.said(t, "import_rejected"); got != "Import rejected: "+lowerThanInPlace {
		t.Fatalf("History says %q", got)
	}
	if got := r.said(t, "download_removed"); got != "Download "+refusedReason {
		t.Fatalf("History says %q", got)
	}
	r.libraryUntouched(t)
	if _, err := os.Stat(r.content); err != nil {
		t.Fatalf("HolyArrs deleted the download's file itself: %v", err)
	}
}

// With "Remove failed downloads" off the refused download stays in the
// Downloader, but its Release is still turned down and the movie searched
// again.
func TestRefusedImportStaysWithTheSettingOff(t *testing.T) {
	r := refusedDownload(t, "Dune.Part.Two.2024.720p.HDTV.x264-OTHER", "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", false, "")
	r.w.setting(t, SettingRemoveFailed, "false")
	if imp := r.run(t); imp.State != "rejected" {
		t.Fatalf("import %s", imp.State)
	}
	w := r.w
	if len(w.fake.deleted) != 0 {
		t.Fatalf("removed with the setting off: %v", w.fake.deleted)
	}
	if d := w.download(t, r.id); d.State != "finished" {
		t.Fatalf("download %s", d.State)
	}
	if st, why := w.releaseState(t); st != "turned_down" || why != lowerThanInPlace {
		t.Fatalf("release %s %q", st, why)
	}
	if len(r.searched) != 1 || r.searched[0] != w.slotID {
		t.Fatalf("searched again %v", r.searched)
	}
	r.libraryUntouched(t)
}

// A refusal a person may still settle, or one that could pass later, leaves
// the download where it is. A file below this Version's Pick rules keeps its
// old handling (Release turned down, searched again) but the download stays
// for an import by hand; the others wait for a decision with nothing turned
// down or searched.
func TestRefusalThatWaitsLeavesTheDownload(t *testing.T) {
	for _, c := range []struct {
		name, file, old string
		protected       bool
		edition         string
		decide          bool // the Slot waits for a decision
		why             string
	}{
		{"another Version", "Dune.Part.Two.2024.DVDRip.x264-OTHER", "Dune - Part Two (2024)", false, "", false, "choose another Version"},
		{"protected copy", "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", "Dune.Part.Two.2024.720p.HDTV.x264-OLD", true, "", true, "the copy in place is protected"},
		{"edition to confirm", "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", "Dune.Part.Two.2024.720p.HDTV.x264-OLD", false, "Director's Cut", true, "edition"},
		{"only a sample", "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS.sample", "Dune.Part.Two.2024.720p.HDTV.x264-OLD", false, "", true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := refusedDownload(t, c.file, c.old, c.protected, c.edition)
			r.run(t)
			w := r.w
			if len(w.fake.deleted) != 0 {
				t.Fatalf("removed from the Downloader: %v", w.fake.deleted)
			}
			if d := w.download(t, r.id); d.State != "finished" {
				t.Fatalf("download %s", d.State)
			}
			sl := w.slot(t)
			st, why := w.releaseState(t)
			if c.decide {
				if sl.State != mediafiles.SlotNeedsADecision || st == "turned_down" || len(r.searched) != 0 {
					t.Fatalf("slot %s release %s searched %v", sl.State, st, r.searched)
				}
				if c.why != "" && (sl.LastReason == nil || !strings.Contains(*sl.LastReason, c.why)) {
					t.Fatalf("slot reason %v, want %q", sl.LastReason, c.why)
				}
			} else if st != "turned_down" || !strings.Contains(why, c.why) || len(r.searched) != 1 {
				t.Fatalf("release %s %q searched %v", st, why, r.searched)
			}
			r.libraryUntouched(t)
		})
	}
}

// A movie whose downloads were refused three times in a day is not searched
// again on its own, so Pick rules that keep choosing what the import refuses
// cannot download Release after Release. The refused download still goes.
func TestRefusedThreeTimesTodayIsNotSearchedAgain(t *testing.T) {
	r := refusedDownload(t, "Dune.Part.Two.2024.720p.HDTV.x264-OTHER", "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", false, "")
	for i, at := range []time.Duration{3 * time.Hour, time.Hour} {
		slotID, dl := r.w.slotID, int64(500+i)
		if err := r.w.s.AddEvent(context.Background(), &domain.Event{At: time.Now().Add(-at), Kind: "import_rejected", SlotID: &slotID, DownloadID: &dl,
			Summary: "Import rejected: " + lowerThanInPlace}); err != nil {
			t.Fatal(err)
		}
	}
	if imp := r.run(t); imp.State != "rejected" {
		t.Fatalf("import %s", imp.State)
	}
	if len(r.searched) != 0 {
		t.Fatalf("searched again after three refusals today: %v", r.searched)
	}
	if got := r.said(t, "search_paused"); !strings.Contains(got, "3 downloads for this were refused in the last day") {
		t.Fatalf("History says %q", got)
	}
	if len(r.w.fake.deleted) != 1 || r.w.fake.deleted[0] != hash+"|true" {
		t.Fatalf("deleted %v", r.w.fake.deleted)
	}
	r.libraryUntouched(t)
}
