package downloads

import (
	"context"
	"database/sql"
	"log"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// The hide marks of #2547, kept on dl_items (see hidden_items.go).

// HideItems marks jobs of one Downloader hidden. A job the reader has not
// stored yet gets a bare row; the reader's next write fills it in and keeps
// the mark.
func (m *Manager) HideItems(ctx context.Context, downloaderID int64, keys []string) error {
	at := database.FormatTime(m.now())
	return m.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, k := range keys {
			if err := hideItem(tx, downloaderID, k, at); err != nil {
				return err
			}
		}
		return nil
	})
}

// hideItem marks one job hidden inside a write. The exact key uses the
// table's key; another spelling of it is looked for only when that misses.
// A job not stored yet gets a bare row (data '{}'): the reader's next write
// fills it, load never turns it into a job, and the sweep drops it when the
// Downloader never had the job.
func hideItem(tx *sql.Tx, downloaderID int64, key, at string) error {
	for _, q := range []string{
		"UPDATE dl_items SET hidden_at = ? WHERE downloader_id = ? AND key = ?",
		"UPDATE dl_items SET hidden_at = ? WHERE downloader_id = ? AND lower(key) = lower(?)",
	} {
		res, err := tx.Exec(q, at, downloaderID, key)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return nil
		}
	}
	_, err := tx.Exec("INSERT INTO dl_items (downloader_id, key, last_change_at, hidden_at) VALUES (?, ?, ?, ?) ON CONFLICT (downloader_id, key) DO UPDATE SET hidden_at = excluded.hidden_at",
		downloaderID, key, at, at)
	return err
}

// hiddenKeys reads every hidden job, by Downloader and lower-case key.
func hiddenKeys(ctx context.Context, db *sql.DB) map[clientKey]bool {
	out := map[clientKey]bool{}
	rows, err := db.QueryContext(ctx, "SELECT downloader_id, key FROM dl_items WHERE hidden_at IS NOT NULL")
	if err != nil {
		log.Printf("downloads: reading hidden jobs: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var k string
		if rows.Scan(&id, &k) == nil {
			out[clientKey{id, strings.ToLower(k)}] = true
		}
	}
	return out
}
