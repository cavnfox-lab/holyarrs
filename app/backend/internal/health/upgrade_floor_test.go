package health

import (
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

func (w *world) upgradeFloorMB(t *testing.T, mb string) {
	t.Helper()
	w.exec(t, `INSERT INTO settings (grp, key, value, created_at, created_by, updated_at, updated_by) VALUES ('what_to_pick', ?, ?, '2026-10-01T00:00:00Z', '{}', '2026-10-01T00:00:00Z', '{}')
		ON CONFLICT (grp, key) DO UPDATE SET value = excluded.value`, sources.SettingUpgradeFloorMB, mb)
}

// Under the upgrade floor the free-space row of that disk says better copies
// are paused. It is a note: the state and the Events stay as they were, and
// the note goes once there is room or the floor is off.
func TestDiskSpaceUpgradeFloorNote(t *testing.T) {
	w := newWorld(t)
	if c := w.run(t)["disk_space:1"]; c.State != OK || c.Message != "" {
		t.Fatalf("floor off %+v", c)
	}
	roomy := t.TempDir()
	w.exec(t, "INSERT INTO library_folders (created_at, created_by, updated_at, updated_by, path, kind, label, health, same_disk_as) VALUES ('2026-10-01T00:00:00Z', '{}', '2026-10-01T00:00:00Z', '{}', ?, 'show', 'Shows', 'ok', '[]')", roomy)
	w.e.FreeSpace = func(dir string) int64 {
		if dir == roomy {
			return 500 << 30
		}
		return w.free
	}
	w.upgradeFloorMB(t, "102400") // 100 GB; the Movies disk has 50 GB
	w.run(t)
	cs := w.run(t)
	want := "Searches for better copies are paused: Library disk " + w.lib + " has 50.0 GB free, the floor is 100.0 GB"
	if c := cs["disk_space:1"]; c.State != OK || c.Message != want {
		t.Fatalf("under the floor %+v", c)
	}
	if c := cs["disk_space:2"]; c.State != OK || c.Message != "" {
		t.Fatalf("roomy disk %+v", c)
	}
	for _, e := range w.events(t) {
		if strings.HasPrefix(e.GroupKey, "health:disk_space") {
			t.Fatalf("the note sent an Event: %+v", e)
		}
	}

	// A low-space warning keeps its words, with the note after them.
	w.free = 500 << 20
	if c := w.run(t)["disk_space:1"]; c.State != Warning || !strings.HasPrefix(c.Message, "Only 500 MB are free on "+w.lib+". Searches for better copies are paused") {
		t.Fatalf("low and under the floor %+v", c)
	}

	// Room again: the note goes.
	w.free = 200 << 30
	if c := w.run(t)["disk_space:1"]; c.State != OK || c.Message != "" {
		t.Fatalf("room again %+v", c)
	}
	// Floor off: no note however low.
	w.free = 50 << 30
	w.upgradeFloorMB(t, "0")
	if c := w.run(t)["disk_space:1"]; c.State != OK || c.Message != "" {
		t.Fatalf("floor turned off %+v", c)
	}
}
