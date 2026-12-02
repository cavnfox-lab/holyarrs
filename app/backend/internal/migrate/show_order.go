package migrate

import (
	"context"
	"fmt"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
)

// showOrder is the episode order a Sonarr series type means: an anime
// show goes by running number, a daily show by air day, a standard one by
// season and episode. A Sonarr backup keeps the type as a number (0
// standard, 1 daily, 2 anime), its API as a word. An unknown type gives
// "", which takes this server's default.
func showOrder(seriesType string) string {
	switch strings.ToLower(strings.TrimSpace(seriesType)) {
	case "anime", "2":
		return library.OrderAbsolute
	case "daily", "1":
		return library.OrderDaily
	case "standard", "0":
		return library.OrderAired
	}
	return ""
}

// withShowSource notes this server's show details source in ch for the
// plan; when it cannot be read, anime shows keep the default order.
func withShowSource(ctx context.Context, st *database.Store, ch Choices) Choices {
	if defs, err := library.ReadShowDefaults(ctx, st.Read()); err == nil {
		ch.showSource = defs.Source
	}
	return ch
}

// oldListNote says, in the dry run, what Sonarr's own list of each file's
// episodes changes when a show folder is adopted: the files it places
// where their names disagree with it, how it finds its files' episodes
// here (by TheTVDB id, name, numbers with air day or close name, or air
// day with close name), the files it leaves unlinked as their episodes
// there are not each one episode here (with why, counted), and the files
// whose episode names disagree with their numbers. It says nothing when skip (no folder, or
// seasons that differ, whose files wait anyway), in the plan's quick
// preview, or when the show cannot be looked up now.
func (r *run) oldListNote(t *TitlePlan, lib string, skip bool) string {
	if skip || t.Kind != "show" || r.preview {
		return ""
	}
	var sh metadata.Show
	if err := r.withShowIDs(t, func(id, _ string) error {
		var e error
		sh, e = r.lookupShow(id)
		return e
	}); err != nil {
		return ""
	}
	placed, c, disagree := shows.OldListChanges(lib, t.Folder, sh, t.EpisodeOrder, &library.OldShow{EpisodeOrder: t.EpisodeOrder, Episodes: t.OldEpisodes, Seasons: t.OldSeasons})
	note := ""
	if placed > 0 {
		note += fmt.Sprintf("; Sonarr's own list places %d files where their names disagree with it", placed)
	}
	var by []string
	for _, r := range []struct{ key, how string }{{"list_id", "TheTVDB id"}, {"list_name", "name"}, {"list_season_match", "season and episode in a season that matches one for one"},
		{"list_number_date", "numbers and air day"}, {"list_number_name", "numbers and a close name"}, {"list_date_name", "air day and a close name"}} {
		if n := c.By[r.key]; n > 0 {
			by = append(by, fmt.Sprintf("%d by %s", n, r.how))
		}
	}
	if len(by) > 0 {
		note += "; Sonarr's own list finds its files' episodes here: " + strings.Join(by, ", ")
	}
	if c.Unplaced > 0 {
		note += fmt.Sprintf("; %d files stay unlinked, as Sonarr's own list has them on episodes that are not each exactly one episode here", c.Unplaced)
		var why []string
		for _, r := range []struct{ key, how string }{{"not_listed", "not in Sonarr's list"}, {"shared", "two files on one episode"},
			{"same_name", "a name several episodes have"}, {"no_numbers", "no episode with its numbers"}, {"conflict", "numbers and air day or name disagree"},
			{"ambiguous", "several episodes with its numbers and air day"}, {"unconfirmed", "no air day of its own or close name to confirm its numbers"},
			{"special", "a special with no exact or close name on its air day"}} {
			if n := c.Reasons[r.key]; n > 0 {
				why = append(why, fmt.Sprintf("%d %s", n, r.how))
			}
		}
		if len(why) > 0 {
			note += " (" + strings.Join(why, ", ") + ")"
		}
	}
	if disagree > 0 {
		note += fmt.Sprintf("; %d files' episode names disagree with their numbers", disagree)
	}
	return note
}

// oldShowOf is what Sonarr knew of a show folder, so its own list of each
// file's episodes wins over the names; nil for any other title.
func oldShowOf(t *TitlePlan) *library.OldShow {
	if t.Kind != "show" {
		return nil
	}
	return &library.OldShow{EpisodeOrder: t.EpisodeOrder, Episodes: t.OldEpisodes, Seasons: t.OldSeasons}
}

// adoptedFilesNote names an adopted title's file, and the files Sonarr's
// own list placed where their names disagree, for the title's line.
func adoptedFilesNote(res library.AdoptResult) string {
	d := ""
	if res.File != "" {
		d += ", with " + res.File
	}
	if n := len(res.Overruled); n > 0 {
		d += fmt.Sprintf("; %d files placed by Sonarr's own list where their names disagree", n)
	}
	return d
}
