package downloads

import (
	"context"
	"database/sql"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// downloadStateTx reads a download's state inside a write.
func downloadStateTx(tx *sql.Tx, id int64) (string, error) {
	var cur string
	err := tx.QueryRow("SELECT state FROM downloads WHERE id = ?", id).Scan(&cur)
	return cur, err
}

// refusedMark reports whether a download is marked to go after seeding
// (removalAfterSeeding).
func refusedMark(ctx context.Context, db *sql.DB, id int64) bool {
	var p sql.NullInt64
	return db.QueryRowContext(ctx, "SELECT removal_pending FROM downloads WHERE id = ?", id).Scan(&p) == nil && p.Valid && p.Int64 == removalAfterSeeding
}

// clearRefusedMarkTx drops that mark from a download that ended another way,
// so its cleaned row does not keep hiding the Downloader's copy.
func clearRefusedMarkTx(tx *sql.Tx, id int64) error {
	_, err := tx.Exec("UPDATE downloads SET removal_pending = NULL WHERE id = ? AND removal_pending = ?", id, removalAfterSeeding)
	return err
}

// finishedRows lists the finished torrent downloads HolyArrs still shows,
// by Downloader, that no removal is pending for. One marked to go after
// seeding is listed too: the person may remove it in the Downloader first.
func finishedRows(ctx context.Context, db *sql.DB) map[int64][]domain.Download {
	out := map[int64][]domain.Download{}
	list, err := database.Select[domain.Download](ctx, db, "downloads", `state IN ('finished', 'seeding') AND (removal_pending IS NULL OR removal_pending = ?) AND clear_retry_at IS NULL
		AND downloader_id IN (SELECT id FROM downloaders WHERE protocol = 'torrent' AND removed = 0) ORDER BY id`, removalAfterSeeding)
	if err != nil {
		return out
	}
	for _, d := range list {
		out[d.DownloaderID] = append(out[d.DownloaderID], d)
	}
	return out
}
