package importer

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// refusedPerDay is how many downloads of one Slot may be refused in a day
// before a refusal stops asking for a new search. Each refused Release is
// turned down, so the same one is never picked again, but Pick rules that
// keep choosing what the import refuses would otherwise download Release
// after Release.
const refusedPerDay = 3

// chooseOtherVersion ends a refusal a person settles: the file may still
// suit another Version, imported by hand, so its download stays.
const chooseOtherVersion = "; choose another Version"

// unknownFormatWhy ends the refusal of an audio file whose format could not
// be read: a person may still look at it, so its download stays.
const unknownFormatWhy = "could not be read, so it may not replace the lossless copy in place"

// finalRefusal reports whether a refused file can never be placed on a later
// try: a fake, a file that is not what its name or Release said, or one no
// better than the copy in place. Only these let the download go. Refusals
// that wait for something (files still arriving, unpacking, free space,
// access) or for a person (a protected copy, an edition or language to
// confirm, a sample, a file that could not be read, another Version) never
// reach here or answer false, and their download stays.
func finalRefusal(why string) bool {
	return why != "" && !strings.HasSuffix(why, chooseOtherVersion) && !strings.HasSuffix(why, unknownFormatWhy)
}

// showRefusalFinal reports whether every Slot a show or album import refused
// was refused for good: a file that lied, or an episode the download did not
// hold.
func showRefusalFinal(slots map[int64]*showSlot) bool {
	for _, ss := range slots {
		if ss.outcome == "lied" && !finalRefusal(ss.reason) {
			return false
		}
	}
	return true
}

// afterRefusal runs the hooks of a refused import. When final, the download
// leaves its Downloader. Each Slot listed in again is searched again, unless
// refusedPerDay of its downloads were refused in the last day: History then
// says why no search followed.
func (im *Importer) afterRefusal(ctx context.Context, downloadID, titleID int64, final bool, again []int64, by domain.Actor) {
	if final && im.OnDownloadRejected != nil {
		im.OnDownloadRejected(ctx, downloadID)
	}
	if im.OnRejected == nil {
		return
	}
	for _, id := range again {
		n := im.refusedToday(ctx, id)
		if n < refusedPerDay {
			im.OnRejected(ctx, id)
			continue
		}
		slotID := id
		e := &domain.Event{Actor: by, Kind: "search_paused", TitleID: &titleID, SlotID: &slotID,
			Summary: fmt.Sprintf("Not searching again right away: %d downloads for this were refused in the last day. Search by hand to look again now", n),
			Data:    map[string]any{"refused": n, "limit": refusedPerDay}, GroupKey: "slot:" + strconv.FormatInt(id, 10)}
		if im.Store.AddEvent(ctx, e) == nil {
			im.publish("event", e)
		}
	}
}

// refusedToday counts the Slot's downloads refused in the last day, this one
// included. It reads History, where each refusal already left a line (a pack
// leaves one for the Slot and one for the whole download, so downloads are
// counted, not lines); a read that fails counts none, so a search is never
// held back by mistake.
func (im *Importer) refusedToday(ctx context.Context, slotID int64) int {
	evs, _, err := im.Store.Events(ctx, database.EventFilter{Kinds: []string{"import_rejected"}, SlotIDs: []int64{slotID},
		From: time.Now().Add(-24 * time.Hour), Limit: 100})
	if err != nil {
		return 0
	}
	seen := map[int64]bool{}
	for _, e := range evs {
		if e.DownloadID != nil {
			seen[*e.DownloadID] = true
		}
	}
	return len(seen)
}
