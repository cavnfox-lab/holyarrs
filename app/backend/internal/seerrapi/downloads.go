package seerrapi

import (
	"context"
	"database/sql"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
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

// downloadsOf lists the live downloads of a Library title, split by tier
// (requests.LiveDownloads reads them).
func downloadsOf(ctx context.Context, db *sql.DB, titleID int64, _ bool, now time.Time) (plain, fourK []downloadItem, err error) {
	plain, fourK = []downloadItem{}, []downloadItem{}
	ds, err := requests.LiveDownloads(ctx, db, titleID, "")
	if err != nil {
		return nil, nil, err
	}
	for _, d := range ds {
		it := downloadItem{Size: float64(d.Size), SizeLeft: float64(d.Size) * (1 - d.Progress), Status: arrStatus(d.State), DownloadID: d.ExternalID, Title: d.Name}
		if d.ETA >= 0 {
			t := now.Add(time.Duration(d.ETA) * time.Second).UTC().Format(time.RFC3339)
			it.EstimatedCompletionTime = &t
		}
		if d.FourK {
			fourK = append(fourK, it)
		} else {
			plain = append(plain, it)
		}
	}
	return plain, fourK, nil
}
