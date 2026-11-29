package importer

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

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

// eventChosenByHand is the History kind of a Release a person chose by hand
// (sources writes it).
const eventChosenByHand = "release_chosen_by_hand"

// finalRefusal reports whether a refused file can never be placed on a later
// try: a fake, a file that is not what its name or Release said, or one no
// better than the copy in place. Refusals that wait for something (files
// still arriving or copying, unpacking, free space, access) or for a person
// (a protected copy, an edition or language to confirm, a sample, a file
// that could not be read, another Version) never reach here or answer false.
// An empty file alone is never final: it may be a file still being moved.
func finalRefusal(why string) bool {
	return why != "" && why != emptyFileWhy && !strings.HasSuffix(why, chooseOtherVersion) && !strings.HasSuffix(why, unknownFormatWhy)
}

// keepWhy says, as History words it, why a download whose import refused it
// as a whole stays where it is, or "" when the refusal is final and the
// download may go. unsure is an archive left unpacked or a file outside the
// download's folder, which may still hold what is missing. A download that
// placed files before, or whose Release a person chose by hand, always stays;
// so does one these cannot be read for.
func (im *Importer) keepWhy(ctx context.Context, d domain.Download, downloader string, whys []string, unsure bool) string {
	kept := "Kept in " + downloader
	for _, why := range whys {
		if !finalRefusal(why) {
			return kept + " for you to decide: " + why
		}
	}
	if unsure {
		return kept + " for you to decide: an archive was left unpacked, or a file sits outside its folder"
	}
	if placed, err := mediafiles.ImportPlacedAny(ctx, im.Store.Read(), d.ID); err != nil || placed {
		return kept + ": some of its files are already in the Library"
	}
	if hand, err := im.pickedByHand(ctx, d); err != nil || hand {
		return kept + " for you to decide: you picked this Release by hand"
	}
	return ""
}

// pickedByHand reports whether a person chose the download's Release by hand
// for one of its Slots.
func (im *Importer) pickedByHand(ctx context.Context, d domain.Download) (bool, error) {
	if d.ReleaseID == nil || len(d.SlotIDs) == 0 {
		return false, nil
	}
	evs, _, err := im.Store.Events(ctx, database.EventFilter{Kinds: []string{eventChosenByHand}, SlotIDs: d.SlotIDs, Limit: 100})
	if err != nil {
		return false, err
	}
	for _, e := range evs {
		if id, ok := idOf(e.Data["release_id"]); ok && id == *d.ReleaseID {
			return true, nil
		}
	}
	return false, nil
}

// idOf reads an id from event data in any form it may take: a JSON number
// read back (float64 or json.Number), a Go integer from an event still in
// memory, or text.
func idOf(v any) (int64, bool) {
	switch x := v.(type) {
	case float64:
		return int64(x), x == float64(int64(x))
	case int64:
		return x, true
	case int:
		return int64(x), true
	case json.Number:
		n, err := x.Int64()
		return n, err == nil
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n, err == nil
	}
	return 0, false
}

// afterRefusal runs the hooks of an import that refused the whole download.
// keep is why the download stays, said in History, or "" for a final
// refusal: OnDownloadRejected then lets it go. The Slots in again are
// searched again (searchAgain).
func (im *Importer) afterRefusal(ctx context.Context, d domain.Download, titleID int64, group, keep string, again []int64, by domain.Actor) {
	switch {
	case keep == "" && im.OnDownloadRejected != nil:
		im.OnDownloadRejected(ctx, d.ID)
	case keep != "":
		dlID, slotID := d.ID, d.SlotIDs[0]
		e := &domain.Event{Actor: by, Kind: "download_kept", TitleID: &titleID, SlotID: &slotID, DownloadID: &dlID, Summary: keep,
			Data: map[string]any{"release_id": d.ReleaseID}, GroupKey: group}
		if im.Store.AddEvent(ctx, e) == nil {
			im.publish("event", e)
		}
	}
	im.searchAgain(ctx, titleID, again, by)
}

// afterShowRefusal is afterRefusal for a show or album import. Only an import
// that refused the whole download (whole: nothing placed, stuck or still
// downloading this run) decides about the download; otherwise only the
// refused Slots are searched again.
func (im *Importer) afterShowRefusal(ctx context.Context, d domain.Download, downloader string, titleID int64, whole, unsure bool,
	slots map[int64]*showSlot, again []int64, by domain.Actor) {
	if !whole {
		im.searchAgain(ctx, titleID, again, by)
		return
	}
	var whys []string
	for _, ss := range slots {
		if ss.outcome == "lied" {
			whys = append(whys, ss.reason)
		}
	}
	im.afterRefusal(ctx, d, titleID, "download:"+strconv.FormatInt(d.ID, 10), im.keepWhy(ctx, d, downloader, whys, unsure), again, by)
}

// searchAgain searches each Slot again, unless refusedPerDay of its downloads
// were refused in the last day: History then says why no search followed.
func (im *Importer) searchAgain(ctx context.Context, titleID int64, again []int64, by domain.Actor) {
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
