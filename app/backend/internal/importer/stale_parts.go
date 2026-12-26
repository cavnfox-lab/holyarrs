package importer

import (
	"os"
	"path/filepath"
	"strings"
)

// SweepStaleParts removes the half copies a cut-off copy left in dir. One that
// is being written now stays.
func SweepStaleParts(dir string) { sweepStaleParts(dir) }

func sweepStaleParts(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		n := e.Name()
		if !e.Type().IsRegular() || !strings.HasPrefix(n, ".holyarrs-") || !strings.HasSuffix(n, ".part") {
			continue
		}
		p := filepath.Join(dir, n)
		if _, live := activeParts.Load(p); live {
			continue
		}
		_ = os.Remove(p)
	}
}
