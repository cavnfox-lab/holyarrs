package library

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
)

// holdSubtitles plans where the beside subtitles of rel go in the holding folder.
// Each goes to its own free place in the same day of the holding folder. The
// two files of a VobSub pair get the same free name (name.N.idx and
// name.N.sub when name is taken), so they still match once held.
func holdSubtitles(root, rel string, now time.Time) []SubtitleMove {
	var out []SubtitleMove
	for _, group := range besideSubtitles(root, rel) {
		ms := make([]SubtitleMove, len(group))
		for i, sub := range group {
			ms[i] = SubtitleMove{From: sub, pair: i > 0}
		}
		for n := 0; n < 1000; n++ {
			free, skip := true, ""
			for i, sub := range group {
				want := sub
				if n > 0 {
					want = strings.TrimSuffix(sub, path.Ext(sub)) + "." + strconv.Itoa(n) + path.Ext(sub)
				}
				to, err := importer.HoldPath(root, want, now)
				if err != nil {
					skip = err.Error()
					break
				}
				r, err := filepath.Rel(root, to)
				if err != nil {
					skip = err.Error()
					break
				}
				if filepath.ToSlash(r) != path.Join(importer.HoldingDir, now.UTC().Format("2006-01-02"), want) {
					free = false // HoldPath had to add its own suffix: taken
				}
				ms[i].To = filepath.ToSlash(r)
			}
			if skip != "" {
				for i := range ms {
					ms[i].To, ms[i].Skip = "", skip
				}
				break
			}
			if free || len(group) == 1 {
				break
			}
		}
		out = append(out, ms...)
	}
	return out
}

// removeEmptyTree removes dir and the folders in it when none of them holds
// a file or a link; anything else leaves the whole tree as it is.
func removeEmptyTree(dir string) {
	var dirs []string
	empty := true
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			empty = false
			return filepath.SkipAll
		}
		dirs = append(dirs, p)
		return nil
	})
	if !empty {
		return
	}
	for i := len(dirs) - 1; i >= 0; i-- { // deepest first
		_ = os.Remove(dirs[i])
	}
}

// removeInPlace removes one file inside root without staging it in the
// holding folder. Links are removed as links; targets outside root are refused.
func removeInPlace(root, rel string) error {
	relPath := filepath.FromSlash(rel)
	if !filepath.IsLocal(relPath) {
		return errors.New("a link leads it outside the Library folder")
	}
	full := filepath.Join(root, relPath)
	if !importer.InsideReal(root, filepath.Dir(full)) {
		return errors.New("a link leads it outside the Library folder")
	}
	fi, err := os.Lstat(full)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return fmt.Errorf("%s is a folder", rel)
	}
	return os.Remove(full)
}
