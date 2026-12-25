package importer

import (
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// matchByHand finds the Title of a file read as p: by the file's name, else by
// its folder's, else by a season's name in the file's name. named is that
// season, 0 for the other two.
func matchByHand(f *ByHandFile, p releasename.Result, refs []mediafiles.TitleRef) (m mediafiles.Match, named int) {
	if m = mediafiles.MatchTitle(p, refs); m.Title != nil {
		return m, 0
	}
	if fp := releasename.Parse(filepath.Base(filepath.Dir(f.Path)), releasename.Hints{Size: f.Size}); fp.Title.Value != "" {
		if fm := mediafiles.MatchTitle(fp, refs); fm.Title != nil {
			return fm, 0
		}
	}
	if sm, season := bySeasonName(f, refs); sm.Title != nil {
		return sm, season
	}
	return m, 0
}

// bySeasonName matches a file that names its show with a season's name
// ("Show Rising - 03") to the show. Only a name that needs the season's name
// to match counts, and one with a year or with no clear episode number ("Show
// Rising 3 1080p") may well be a movie, so it matches nothing.
func bySeasonName(f *ByHandFile, refs []mediafiles.TitleRef) (mediafiles.Match, int) {
	name, h := filepath.Base(f.Path), releasename.Hints{Size: f.Size, Show: true}
	plain, p := releasename.Parse(name, h), mediafiles.ParseForLibrary(name, h, refs)
	if !p.IsShow() || mediafiles.IsPack(p) || p.Year.Value > 0 || plain.Year.Value > 0 || !plain.IsShow() && p.Fix == 0 ||
		mediafiles.MatchTitle(plain, refs).Title != nil || p.Show == nil || len(p.Show.Seasons) != 1 {
		return mediafiles.Match{}, 0
	}
	return mediafiles.MatchTitle(p, refs), p.Show.Seasons[0]
}

// EpisodeFileNames is the names of the videos among files that are episodes,
// not samples, previews or other extras.
func EpisodeFileNames(files []Candidate) []string {
	var out []string
	for _, c := range files {
		name := filepath.Base(filepath.FromSlash(c.Path))
		if videoExt[candidateExt(c.Path)] && !extraName(c.Path) && !strings.Contains(strings.ToLower(name), "preview") &&
			!isSample(c.Path, releasename.Parse(name, releasename.Hints{Size: c.Size, Show: true})) {
			out = append(out, name)
		}
	}
	return out
}
