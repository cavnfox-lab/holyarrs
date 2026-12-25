package jobs

import (
	"context"
	"encoding/json"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// RunningFor says whether a Job of the kind is running for one of the
// subjects (Slots for a Slot search, seasons or albums for theirs).
func RunningFor(ctx context.Context, q database.Querier, kind string, subjectIDs []int64) (bool, error) {
	if len(subjectIDs) == 0 {
		return false, nil
	}
	ids, err := json.Marshal(subjectIDs)
	if err != nil {
		return false, err
	}
	var running bool
	err = q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM jobs WHERE kind = ? AND state = 'running'
		AND json_extract(subject, '$.id') IN (SELECT value FROM json_each(?)))`, kind, string(ids)).Scan(&running)
	return running, err
}

// KindRunning says whether a Job of the kind is running.
func KindRunning(ctx context.Context, q database.Querier, kind string) (bool, error) {
	var running bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM jobs WHERE kind = ? AND state = 'running')", kind).Scan(&running)
	return running, err
}
