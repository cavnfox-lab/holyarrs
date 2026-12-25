package sources

import (
	"context"
	"encoding/json"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// ReleaseFacts is what the old apps' History and hooks tell of a Release.
type ReleaseFacts struct {
	Size        int64
	Protocol    string
	PublishedAt string // empty when unknown
	InfoHash    string // empty when unknown
	SourceName  string
	InfoURL     string // the release's page on its Source, http(s) only; empty when unknown
	// FromSource is false when the Release's Source is gone.
	FromSource bool
}

// ReleaseFactsOf reads the facts of these Releases, by id. It returns the
// rows read so far along with any error, so a caller that only wants what it
// can get may ignore the error.
func ReleaseFactsOf(ctx context.Context, q database.Lister, ids []int64) (map[int64]ReleaseFacts, error) {
	out := map[int64]ReleaseFacts{}
	if len(ids) == 0 {
		return out, nil
	}
	in, err := json.Marshal(ids)
	if err != nil {
		return out, err
	}
	rows, err := q.QueryContext(ctx, `SELECT r.id, r.size, r.protocol, COALESCE(r.published_at, ''), COALESCE(r.info_hash, ''),
		COALESCE(s.name, ''), s.id IS NOT NULL, COALESCE(json_extract(r.parsed, '$.info_url'), '')
		FROM releases r LEFT JOIN sources s ON s.id = r.source_id WHERE r.id IN (SELECT value FROM json_each(?))`, string(in))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var f ReleaseFacts
		if err := rows.Scan(&id, &f.Size, &f.Protocol, &f.PublishedAt, &f.InfoHash, &f.SourceName, &f.FromSource, &f.InfoURL); err != nil {
			return out, err
		}
		f.InfoURL = webLink(f.InfoURL)
		out[id] = f
	}
	return out, rows.Err()
}

// DownloadReleaseSQL lets the send journal and active downloads read the
// same release details in a single snapshot.
const DownloadReleaseSQL = `SELECT id, created_at, name, size FROM releases`

// listingKey names a listing that carries no info hash.
type listingKey struct {
	sourceID int64
	name     string
	size     int64
}

// listingKeys reads the listings these Releases came from.
func listingKeys(ctx context.Context, q database.Lister, ids []int64) map[listingKey]bool {
	out := map[listingKey]bool{}
	in, _ := json.Marshal(ids)
	rows, err := q.QueryContext(ctx, `SELECT source_id, name, size FROM releases WHERE id IN (SELECT value FROM json_each(?))`, string(in))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k listingKey
		if rows.Scan(&k.sourceID, &k.name, &k.size) == nil {
			out[k] = true
		}
	}
	return out
}

// heldReleases reads those of the Releases that are held, oldest first.
func heldReleases(ctx context.Context, q database.Lister, ids []int64) ([]domain.Release, error) {
	return database.Select[domain.Release](ctx, q, "releases", "state = 'held' AND id IN (SELECT value FROM json_each(?)) ORDER BY id", jsonText(ids))
}
