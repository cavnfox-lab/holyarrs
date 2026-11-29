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
// where their names disagree with it, the files it leaves unlinked as
// their episodes there are not each one episode here, and the files whose
// episode names disagree with their numbers. It says nothing when skip
// (no folder, or seasons that differ, whose files wait anyway), in the
// plan's quick preview, or when the show cannot be looked up now.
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
	placed, unplaced, disagree := shows.OldListChanges(lib, t.Folder, sh, t.EpisodeOrder, t.OldEpisodes)
	note := ""
	if placed > 0 {
		note += fmt.Sprintf("; Sonarr's own list places %d files where their names disagree with it", placed)
	}
	if unplaced > 0 {
		note += fmt.Sprintf("; %d files stay unlinked, as Sonarr's own list has them on episodes that are not each exactly one episode here", unplaced)
	}
	if disagree > 0 {
		note += fmt.Sprintf("; %d files' episode names disagree with their numbers", disagree)
	}
	return note
}
