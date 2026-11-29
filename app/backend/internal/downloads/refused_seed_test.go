package downloads

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
)

// refusedImportRow gives download id a refused import as its only one and
// marks it, as Discard does, to go after seeding.
func refusedImportRow(t *testing.T, w *world, id int64, state string) {
	t.Helper()
	for _, q := range []string{
		`UPDATE downloads SET state = '` + state + `', progress = 1, removal_pending = ` + fmt.Sprint(removalAfterSeeding) + ` WHERE id = ` + fmt.Sprint(id),
		`DELETE FROM imports`,
		`INSERT INTO imports (download_id, state, plan, from_path, kind, mode, created_at, created_by, updated_at, updated_by)
			VALUES (` + fmt.Sprint(id) + `, 'rejected', '[]', '/x', 'movie', 'auto', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')`,
	} {
		if err := execSQL(w, q); err != nil {
			t.Fatal(err)
		}
	}
}

func pendingOf(t *testing.T, w *world, id int64) sql.NullInt64 {
	t.Helper()
	var p sql.NullInt64
	if err := w.s.Read().QueryRow("SELECT removal_pending FROM downloads WHERE id = ?", id).Scan(&p); err != nil {
		t.Fatal(err)
	}
	return p
}

// A refused torrent marked to go after seeding that the person removes in the
// Downloader first is closed out as removed outside HolyArrs: one History
// line, no failure, and the mark is gone so the row hides nothing. On a
// Downloader that keeps downloads after seeding nothing else would end it.
func TestRefusedTorrentRemovedByHandIsClosedOut(t *testing.T) {
	keep := Job{ID: "2222222222222222222222222222222222222222", Category: "holyarrs", State: StateDownloading, Progress: 0.1}
	w, m, id := onEngine(t, "qbittorrent", &seedEngine{jobs: []Job{keep}})
	refusedImportRow(t, w, id, "finished")
	w.oldRow(t, w.download(t, id).DownloaderID, keep.ID, "downloading")
	missAll(w, m, missedSyncs)
	d := w.download(t, id)
	if d.State != "cleaned" || d.StateReason == nil || !strings.Contains(*d.StateReason, "removed outside HolyArrs") {
		t.Fatalf("download %s %v", d.State, d.StateReason)
	}
	if p := pendingOf(t, w, id); p.Valid {
		t.Fatalf("still marked %d", p.Int64)
	}
	if n := countEvents(t, w, "download_removed", id); n != 1 {
		t.Fatalf("%d removed lines", n)
	}
	if countEvents(t, w, "download_failed", id) != 0 || countEvents(t, w, "download_not_removed", id) != 0 || len(w.failedSlots) != 0 {
		t.Fatalf("treated as a failure: searched %v", w.failedSlots)
	}
}

// A refused download in the older "seeding" state is finished all the same:
// Discard marks it and the seeding cleanup removes it with its files once
// seeding is done. One whose import placed files is never marked.
func TestRefusedSeedingRowIsMarkedLikeAFinishedOne(t *testing.T) {
	w, m, id, eng := seededDownload(t, "qbittorrent", `{}`, Job{Detail: "stoppedUP"})
	ctx := context.Background()
	// The helper's import is done: it placed files, so it stays.
	if err := execSQL(w, `UPDATE downloads SET state = 'seeding'`); err != nil {
		t.Fatal(err)
	}
	if err := m.Discard(ctx, id); err != nil {
		t.Fatal(err)
	}
	if p := pendingOf(t, w, id); p.Valid || !strings.Contains(summaryOf(t, w, "download_kept", id), "some of its files are already in the Library") {
		t.Fatalf("marked %v; History says %q", p, summaryOf(t, w, "download_kept", id))
	}
	refusedImportRow(t, w, id, "seeding")
	if err := execSQL(w, `UPDATE downloads SET removal_pending = NULL`); err != nil {
		t.Fatal(err)
	}
	if err := m.Discard(ctx, id); err != nil {
		t.Fatal(err)
	}
	if p := pendingOf(t, w, id); p.Int64 != removalAfterSeeding || len(eng.removed) != 0 {
		t.Fatalf("pending %v removed %v", p, eng.removed)
	}
	m.cleanSeeded(ctx)
	if len(eng.removed) != 1 || eng.removed[0] != hash+"|files" {
		t.Fatalf("removed %v, want the torrent with its files", eng.removed)
	}
	if d := w.download(t, id); d.State != "cleaned" || d.StateReason == nil || !strings.Contains(*d.StateReason, "its import was refused") {
		t.Fatalf("download %s %v", d.State, d.StateReason)
	}
}
