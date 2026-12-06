package requests

import (
	"context"
	"database/sql"
	"testing"
)

// An approved ask carries its own tier's download progress for people who
// approve, and nothing for the people who only asked.
func TestAskDownloadProgress(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		if err := r.st.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(q, args...); return err }); err != nil {
			t.Fatal(err)
		}
	}
	res, err := r.svc.Ask(ctx, r.ana, "693134")
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.Approve(ctx, res.Ask.ID, r.luis, ApproveOptions{})
	if err != nil || got.TitleID == nil {
		t.Fatalf("approve %+v %v", got, err)
	}
	progress := func(staff bool) *Progress {
		vs, err := r.svc.Views(ctx, "a.id = ?", res.Ask.ID)
		if err != nil || len(vs) != 1 {
			t.Fatalf("views %v %v", vs, err)
		}
		r.svc.AddSteps(ctx, vs, staff) // Step marks an ask that can have a download
		r.svc.AddProgress(ctx, vs, staff)
		return vs[0].Download
	}
	if p := progress(true); p != nil {
		t.Fatalf("nothing downloading yet: %+v", p)
	}
	const stamp = `'2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}'`
	exec(`INSERT INTO sources (created_at, created_by, updated_at, updated_by, name, protocol, format, url, state) VALUES (` + stamp + `, 'S', 'torrent', 'torznab', 'http://x', 'disabled')`)
	exec(`INSERT INTO downloaders (created_at, created_by, updated_at, updated_by, name, adapter, protocol, url) VALUES (` + stamp + `, 'qb', 'qbittorrent', 'torrent', 'http://x')`)
	exec(`INSERT INTO releases (created_at, created_by, updated_at, updated_by, source_id, name, link_ref, protocol, size, found_by) VALUES (` + stamp + `, (SELECT max(id) FROM sources), 'Dune.2160p', 'l', 'torrent', 1000, 'auto_search')`)
	exec(`INSERT INTO downloads (created_at, created_by, updated_at, updated_by, downloader_id, release_id, external_id, progress, eta, state, started_by) VALUES (` + stamp + `, (SELECT max(id) FROM downloaders), (SELECT max(id) FROM releases), 'h1', 0.25, 90, 'downloading', '{}')`)
	// The download sits on the title's 4K copy, so a plain ask sees nothing of it.
	exec(`UPDATE versions SET four_k = 1 WHERE title_id = ? AND id = (SELECT max(id) FROM versions WHERE title_id = ?)`, *got.TitleID, *got.TitleID)
	exec(`UPDATE slots SET active_download_id = (SELECT max(id) FROM downloads) WHERE id = (SELECT s.id FROM slots s JOIN items i ON i.id = s.item_id JOIN versions v ON v.id = s.version_id WHERE i.title_id = ? AND v.four_k = 1 LIMIT 1)`, *got.TitleID)
	var onFourK int
	_ = r.st.Read().QueryRow(`SELECT count(*) FROM slots WHERE active_download_id IS NOT NULL`).Scan(&onFourK)
	if onFourK == 0 {
		t.Skip("the fixture title has one copy only")
	}
	if p := progress(true); p != nil {
		t.Fatalf("plain ask sees the 4K download: %+v", p)
	}
	// Move the mark: the plain copy is downloading.
	exec(`UPDATE versions SET four_k = 0 WHERE title_id = ?`, *got.TitleID)
	p := progress(true)
	if p == nil || p.Phase != "downloading" || p.SizeBytes != 1000 || p.LeftBytes != 750 || p.DoneBytes != 250 || p.Percent != 25 || p.EtaSeconds == nil || *p.EtaSeconds != 90 || p.Downloads != 1 {
		t.Fatalf("progress %+v", p)
	}
	if p := progress(false); p != nil {
		t.Fatalf("a person who only asked sees %+v", p)
	}
	for state, want := range map[string]string{"paused": "paused", "stalled": "stalled", "queued": "queued", "sent": "queued", "finished": "importing"} {
		exec(`UPDATE downloads SET state = ?`, state)
		if p := progress(true); p == nil || p.Phase != want || (state == "finished" && p.LeftBytes != 0) || p.EtaSeconds != nil {
			t.Fatalf("%s: %+v", state, p)
		}
	}
	exec(`UPDATE downloads SET state = 'cleaned'`)
	if p := progress(true); p != nil {
		t.Fatalf("done download: %+v", p)
	}
}

func TestProgressOfSums(t *testing.T) {
	if progressOf(nil) != nil {
		t.Fatal("no downloads, no progress")
	}
	p := progressOf([]LiveDownload{{State: "downloading", Progress: 0.5, ETA: 10, Size: 200}, {State: "paused", Progress: 0, ETA: -1, Size: 200}, {State: "downloading", Progress: 0.5, ETA: 30, Size: 0}})
	if p.Phase != "downloading" || p.SizeBytes != 400 || p.LeftBytes != 300 || *p.EtaSeconds != 30 || p.Downloads != 3 {
		t.Fatalf("%+v", p)
	}
}
