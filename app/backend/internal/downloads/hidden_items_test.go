package downloads

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// On a read-only Downloader, Remove hides ended jobs (#2547): the view stops
// listing them and the client is never asked. Running jobs, writable
// Downloaders, unknown ids and bad bodies are refused.
func TestHideEndedJobsOfReadOnlyDownloader(t *testing.T) {
	t.Parallel()
	x := seed41(t, mediafiles.SlotDownloading, "downloading")
	running := fmt.Sprintf(`{"hash":"%040x","name":"Running","category":"linux","size":100,"progress":0.5,"state":"downloading","added_on":1700000009}`, 9)
	list := outsideTorrents(3, 0)
	list = list[:len(list)-1] + "," + running + "]"
	pointQB(t, x, qbList(t, list).URL)
	feedStore(t, x.dl)
	var id int64
	_ = x.s.Read().QueryRow("SELECT id FROM downloaders LIMIT 1").Scan(&id)
	bulk := fmt.Sprintf("%s/api/v1/downloaders/%d/bulk", x.srv.URL, id)
	one, two := fmt.Sprintf("%040x", 1), fmt.Sprintf("%040X", 2)

	// Writable: hiding is refused, the person removes instead.
	do(t, "POST", bulk, `{"action":"hide","hashes":["`+one+`"]}`, 409)

	exec41(t, x.s, "UPDATE downloaders SET writable = 0")
	v := view(t, x.srv.URL+"/api/v1/downloads/view")
	if v.OutsideTotal != 4 {
		t.Fatalf("outside %d", v.OutsideTotal)
	}
	for _, r := range v.Downloads {
		if !r.ClientItem {
			continue
		}
		if want := r.Hash != fmt.Sprintf("%040x", 9); r.HideOnly != want {
			t.Fatalf("%s hide_only %v", r.Hash, r.HideOnly)
		}
	}
	do(t, "POST", bulk, `{"action":"hide","hashes":[]}`, 400)
	do(t, "POST", bulk, `{"action":"hide","hashes":["  "]}`, 400)
	do(t, "POST", bulk, `{"action":"hide","hashes":["nope"]}`, 404)
	do(t, "POST", bulk, `{"action":"hide","hashes":["`+fmt.Sprintf("%040x", 9)+`"]}`, 409)
	// Any case finds the job; a refused batch hides nothing.
	do(t, "POST", bulk, `{"action":"hide","hashes":["`+one+`","nope"]}`, 404)
	if v := view(t, x.srv.URL+"/api/v1/downloads/view"); v.OutsideTotal != 4 {
		t.Fatalf("refused batch hid some: %d", v.OutsideTotal)
	}
	do(t, "POST", bulk, `{"action":"hide","hashes":["`+one+`","`+two+`"]}`, 200)
	if v := view(t, x.srv.URL+"/api/v1/downloads/view"); v.OutsideTotal != 2 {
		t.Fatalf("after hide: outside %d", v.OutsideTotal)
	}
	// The reader's next write keeps the mark.
	feedStore(t, x.dl)
	if v := view(t, x.srv.URL+"/api/v1/downloads/view"); v.OutsideTotal != 2 {
		t.Fatalf("after a new read: outside %d", v.OutsideTotal)
	}
	var n int
	_ = x.s.Read().QueryRow("SELECT COUNT(*) FROM dl_items WHERE hidden_at IS NOT NULL").Scan(&n)
	if n != 2 {
		t.Fatalf("%d hidden rows", n)
	}
}

// HideItems on a job the reader has not stored yet leaves a row that keeps
// the mark once the reader writes the job.
func TestHideItemsBeforeTheReaderStoresIt(t *testing.T) {
	w, m := setup(t)
	ctx := context.Background()
	var dl int64
	_ = m.Store.Read().QueryRow("SELECT id FROM downloaders LIMIT 1").Scan(&dl)
	if err := m.HideItems(ctx, dl, []string{"SABnzbd_nzo_abc"}); err != nil {
		t.Fatal(err)
	}
	if err := m.HideItems(ctx, dl, []string{"sabnzbd_NZO_abc"}); err != nil {
		t.Fatal(err)
	}
	got := hiddenKeys(ctx, m.Store.Read())
	if len(got) != 1 || !got[clientKey{dl, "sabnzbd_nzo_abc"}] {
		t.Fatalf("%v", got)
	}
	if err := execSQL(w, `UPDATE dl_items SET name = 'filled', data = '{"name":"filled"}'`); err != nil {
		t.Fatal(err)
	}
	if len(hiddenKeys(ctx, m.Store.Read())) != 1 {
		t.Fatal("mark lost")
	}
}

// hideOnly needs a locked Downloader and an ended job.
func TestHideOnly(t *testing.T) {
	for _, c := range []struct {
		locked bool
		state  string
		want   bool
	}{{true, "done", true}, {true, "seeding", true}, {true, "finished", true}, {true, "failed", true},
		{true, "downloading", false}, {true, "queued", false}, {true, "paused", false}, {false, "done", false}, {true, "", false}} {
		if got := hideOnly(c.locked, c.state); got != c.want {
			t.Errorf("%v %q: %v", c.locked, c.state, got)
		}
	}
	if errors.Is(nil, ErrDownloaderReadOnly) {
		t.Fatal()
	}
}

// A bare hide row is never loaded as a job, and the daily sweep drops it
// once it is old: the Downloader never had that job.
func TestBareHideRowNotLoadedAndSwept(t *testing.T) {
	_, m := setup(t)
	ctx := context.Background()
	var dl int64
	_ = m.Store.Read().QueryRow("SELECT id FROM downloaders LIMIT 1").Scan(&dl)
	if err := m.HideItems(ctx, dl, []string{"gone_job"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	p := &persister{db: m.Store, now: func() time.Time { return now }}
	got, err := p.load(ctx)
	if err != nil || len(got[dl]) != 0 {
		t.Fatalf("loaded %v %v", got, err)
	}
	now = now.Add(goneKeep + time.Hour)
	if err := p.flush(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = m.Store.Read().QueryRow("SELECT COUNT(*) FROM dl_items").Scan(&n)
	if n != 0 {
		t.Fatalf("%d rows left", n)
	}
}
