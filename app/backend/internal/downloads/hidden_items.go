package downloads

import (
	"net/http"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// Hiding a job HolyArrs may not remove (#2547): on a Downloader set so
// HolyArrs only reads it, Remove takes a finished or failed job off the
// Downloads screen and leaves it in the Downloader, as the arr apps'
// "ignore" does. The mark lives on the job's dl_items row, so it ends with
// the row once the Downloader drops the job.

// hideKeyMax caps one item key; client ids are short (an info hash, a
// SABnzbd nzo id, an NZBGet number).
const hideKeyMax = 200

// hideOnly says Remove on a client job only hides it: its Downloader is
// read-only and the job has ended (finished or failed), so nothing in the
// Downloader is left waiting on HolyArrs.
func hideOnly(locked bool, state string) bool {
	return locked && (state == "done" || state == "finished" || state == "seeding" || state == "failed")
}

// hideItems answers a bulk "hide": the jobs must be ended jobs of a
// read-only Downloader the reader lists now. Hiding another app's job is a
// Downloader owner's call, as removing it is.
func (a *Web) hideItems(w http.ResponseWriter, r *http.Request, id int64, keys []string) {
	if len(keys) == 0 || len(keys) > 1000 {
		webserver.Fail(w, http.StatusBadRequest, "hashes needs 1 to 1000 item ids")
		return
	}
	for _, k := range keys {
		if strings.TrimSpace(k) == "" || len(k) > hideKeyMax {
			webserver.Fail(w, http.StatusBadRequest, "hashes are the Downloader's own item ids")
			return
		}
	}
	var d domain.Downloader
	if database.Get(r.Context(), a.read(), "downloaders", id, &d) != nil || d.Removed {
		webserver.Fail(w, http.StatusNotFound, ErrNoDownloader.Error())
		return
	}
	if !readOnlyFor(d) {
		webserver.Fail(w, http.StatusConflict, "HolyArrs may change this Downloader: remove the jobs instead")
		return
	}
	if a.DLSync == nil {
		webserver.Fail(w, http.StatusConflict, ErrNotSupported.Error())
		return
	}
	jobs := map[string]Job{}
	for _, j := range a.DLSync.Store.Current(id).Items {
		jobs[strings.ToLower(j.ID)] = j
	}
	exact := make([]string, 0, len(keys))
	for _, item := range keys {
		j, ok := jobs[strings.ToLower(item)]
		if !ok {
			webserver.Fail(w, http.StatusNotFound, "the Downloader does not list "+item)
			return
		}
		if _, st, _ := clientPhase(j); !hideOnly(true, st) {
			webserver.Fail(w, http.StatusConflict, "only finished or failed jobs can be hidden; "+item+" is still running")
			return
		}
		exact = append(exact, j.ID)
	}
	if !a.changeOutsideOK(w, r, id, keys) {
		return
	}
	if err := a.Manager().HideItems(r.Context(), id, exact); err != nil {
		webserver.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.manyChangedEvent(r, id, keys, "hide", "hid from Downloads", nil)
	webserver.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "count": len(keys)})
}
