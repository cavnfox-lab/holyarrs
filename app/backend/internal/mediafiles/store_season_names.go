package mediafiles

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// AddSeasonNames gives the shows among refs the real names of their seasons,
// so a name that gives a season by its name finds its show. A failed read
// leaves the refs as they are, and the names are simply not read.
func AddSeasonNames(ctx context.Context, q database.Lister, refs []TitleRef) {
	parts, err := database.Select[Part](ctx, q, "parts", "kind = 'season' AND name <> ''")
	if err != nil {
		return
	}
	byTitle := map[int64][]Part{}
	for _, p := range parts {
		byTitle[p.TitleID] = append(byTitle[p.TitleID], p)
	}
	for i := range refs {
		if refs[i].Kind == "show" {
			refs[i].SeasonNames = SeasonNamesOf(byTitle[refs[i].ID])
		}
	}
}

// SeasonNamesOfTitle is the real names of one show's seasons; a failed read
// gives none.
func SeasonNamesOfTitle(ctx context.Context, q database.Lister, titleID int64) map[int]string {
	parts, err := PartsOfTitle(ctx, q, titleID)
	if err != nil {
		return nil
	}
	return SeasonNamesOf(parts)
}

// ShowOfVersion is the show a Version is of, with its other names and the
// real names of its seasons, for reading the names of its files; ShowOfSlot is
// the show a Slot is of. A failed read gives a show with no names.
func ShowOfVersion(ctx context.Context, q database.Lister, versionID int64) TitleRef {
	return showWhere(ctx, q, "id = (SELECT title_id FROM versions WHERE id = ?)", versionID)
}

// ShowOfSlot is ShowOfVersion for a Slot.
func ShowOfSlot(ctx context.Context, q database.Lister, slotID int64) TitleRef {
	return showWhere(ctx, q, "id = (SELECT i.title_id FROM slots s JOIN items i ON i.id = s.item_id WHERE s.id = ?)", slotID)
}

func showWhere(ctx context.Context, q database.Lister, where string, id int64) TitleRef {
	ts, err := database.Select[Title](ctx, q, "titles", where, id)
	if err != nil || len(ts) == 0 {
		return TitleRef{Kind: "show"}
	}
	return TitleRef{ID: ts[0].ID, Name: ts[0].SearchName(), Aliases: ts[0].SearchAliases(), Kind: "show", SeasonNames: SeasonNamesOfTitle(ctx, q, ts[0].ID)}
}
