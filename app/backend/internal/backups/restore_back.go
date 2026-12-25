package backups

import (
	"errors"
	"os"
	"time"
)

// errCopyNotReady says the copy from before the update is not a backup yet.
var errCopyNotReady = errors.New("the backup from before the update is not ready yet; try again in a few minutes, or see the log")

// PreUpdateFor returns the newest pre-update backup for a version that reads
// the main and events data only up to these (0: it reads them as they are),
// nil when none is kept. A newer copy that is not a backup yet is the one to
// go back to, so an older backup never stands in for it.
func (m *Manager) PreUpdateFor(main, events int) (*Info, error) {
	all, err := m.List()
	if err != nil {
		return nil, err
	}
	// A backup holds only the databases its update changed.
	helps := func(have, reads int) bool { return reads == 0 || (have > 0 && have <= reads) }
	var fits *Info
	for i, x := range all {
		if x.Kind != KindPreUpdate {
			continue
		}
		if meta, ok := readMeta(x.Path); ok && helps(meta.SchemaMain, main) && helps(meta.SchemaEvents, events) {
			fits = &all[i]
			break
		}
	}
	es, err := os.ReadDir(m.backupDir())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, e := range es {
		mm := migrationCopyRx.FindStringSubmatch(e.Name())
		if mm == nil {
			continue
		}
		// A backup carries the time of the copy it was made from.
		if at, err := time.Parse(stampLayout, mm[5]); err == nil && (fits == nil || at.After(fits.CreatedAt)) {
			return nil, errCopyNotReady
		}
	}
	return fits, nil
}

// StageFor is StageNamed for another version to start on: reads says whether
// that version can read the backup unpacked in dir. A backup of an update
// that changed only the events database will do too.
func (m *Manager) StageFor(name string, reads func(dir string) error) error {
	f, err := m.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	return m.stage(f, reads)
}
