package requests

import (
	"context"
	"database/sql"
)

// LiveDownload is one download that is still on its way for a title.
type LiveDownload struct {
	ID         int64
	ExternalID string
	State      string  // sent, queued, downloading, stalled, paused or finished
	Progress   float64 // 0 to 1
	ETA        int64   // seconds left; -1 when not known
	Size       int64   // the release's size in bytes; 0 when not known
	Name       string
	FourK      bool // the copy the download is for carries the 4K mark
}

// liveDownloadsSQL reads the live downloads of a title: each slot that
// points at a download, with the copy (version) it is for and the release's
// size. A filter from askPart narrows it to an ask's own part.
const liveDownloadsSQL = `SELECT d.id, d.external_id, d.state, d.progress, d.eta, COALESCE(r.size, 0), COALESCE(r.name, ''), v.four_k
	FROM items i
	JOIN slots s ON s.item_id = i.id
	JOIN versions v ON v.id = s.version_id
	JOIN downloads d ON d.id = s.active_download_id
	LEFT JOIN releases r ON r.id = d.release_id
	LEFT JOIN parts p ON p.id = i.part_id
	WHERE i.title_id = ? AND d.state IN ('sent', 'queued', 'downloading', 'stalled', 'paused', 'finished')`

// LiveDownloads lists the live downloads of a Library title, oldest first.
// filter is extra SQL starting with " AND " (see askPart), with its args.
// A download is 4K when its copy carries the stored 4K mark, which a rename
// of the copy does not change. A season pack sits in many slots and counts
// once.
func LiveDownloads(ctx context.Context, db *sql.DB, titleID int64, filter string, args ...any) ([]LiveDownload, error) {
	rows, err := db.QueryContext(ctx, liveDownloadsSQL+filter+" ORDER BY d.id", append([]any{titleID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LiveDownload{}
	seen := map[int64]bool{}
	for rows.Next() {
		var d LiveDownload
		var eta sql.NullInt64
		if err := rows.Scan(&d.ID, &d.ExternalID, &d.State, &d.Progress, &eta, &d.Size, &d.Name, &d.FourK); err != nil {
			return nil, err
		}
		if seen[d.ID] {
			continue
		}
		seen[d.ID] = true
		d.ETA = -1
		if eta.Valid && eta.Int64 >= 0 {
			d.ETA = eta.Int64
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
