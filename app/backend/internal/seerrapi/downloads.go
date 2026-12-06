package seerrapi

import (
	"context"
	"database/sql"
	"time"
)

// downloadItem is one download as Seerr's tracker keeps it.
type downloadItem struct {
	Size                    float64 `json:"size"`
	SizeLeft                float64 `json:"sizeLeft"`
	Status                  string  `json:"status"`
	EstimatedCompletionTime *string `json:"estimatedCompletionTime"`
	DownloadID              string  `json:"downloadId"`
	Title                   string  `json:"title"`
}

// downloadsSQL reads the live downloads of a title: each slot that points at
// a download, with the copy (version) it is for and the release's size.
const downloadsSQL = `SELECT d.id, d.external_id, d.state, d.progress, d.eta, COALESCE(r.size, 0), COALESCE(r.name, ''), v.four_k
	FROM items i
	JOIN slots s ON s.item_id = i.id
	JOIN versions v ON v.id = s.version_id
	JOIN downloads d ON d.id = s.active_download_id
	LEFT JOIN releases r ON r.id = d.release_id
	WHERE i.title_id = ? AND d.state IN ('sent', 'queued', 'downloading', 'stalled', 'paused', 'finished')
	ORDER BY d.id`

// arrStatus is the word the Radarr and Sonarr queue uses for a download
// state; the plugin reads these.
func arrStatus(state string) string {
	switch state {
	case "downloading":
		return "downloading"
	case "paused":
		return "paused"
	case "stalled":
		return "warning"
	case "finished":
		return "completed"
	}
	return "queued"
}

// downloadsOf lists the live downloads of a Library title, split by tier.
// A download is 4K when its copy carries the stored 4K mark, which a rename
// of the copy does not change.
func downloadsOf(ctx context.Context, db *sql.DB, titleID int64, _ bool, now time.Time) (plain, fourK []downloadItem, err error) {
	plain, fourK = []downloadItem{}, []downloadItem{}
	rows, err := db.QueryContext(ctx, downloadsSQL, titleID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	seen := map[int64]bool{} // a season pack sits in many slots, and counts once
	for rows.Next() {
		var (
			id       int64
			ext      string
			state    string
			progress float64
			eta      sql.NullInt64
			size     int64
			name     string
			mark     bool
		)
		if err := rows.Scan(&id, &ext, &state, &progress, &eta, &size, &name, &mark); err != nil {
			return nil, nil, err
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		it := downloadItem{Size: float64(size), SizeLeft: float64(size) * (1 - progress), Status: arrStatus(state), DownloadID: ext, Title: name}
		if eta.Valid && eta.Int64 >= 0 {
			t := now.Add(time.Duration(eta.Int64) * time.Second).UTC().Format(time.RFC3339)
			it.EstimatedCompletionTime = &t
		}
		if mark {
			fourK = append(fourK, it)
		} else {
			plain = append(plain, it)
		}
	}
	return plain, fourK, rows.Err()
}
