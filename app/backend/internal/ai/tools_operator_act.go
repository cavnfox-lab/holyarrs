package ai

import (
	"fmt"
	"net/http"
	"strconv"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// The operator actions: each takes two calls, the first a summary and a
// confirm token, the second the route, and each lands in History.

// act is the two calls of an operator action. The key's tick boxes are
// checked first, so nobody is asked to agree to what the key may not do.
// Without a token summary says what would happen and a token is handed out;
// with a valid token do runs the route.
func (h *Handlers) act(r *http.Request, who webserver.Caller, tool string, args map[string]any, path string, summary func() (map[string]any, error), do func() (any, error)) (any, error) {
	if why := refused(who, http.MethodPost, path); why != "" {
		return nil, failure{why}
	}
	var s map[string]any
	if str(args, "confirm_token") == "" {
		var err error
		if s, err = summary(); err != nil {
			return nil, err
		}
	}
	out, goAhead, err := h.confirmStep(r, who, tool, args, s)
	if err != nil || !goAhead {
		return out, err
	}
	return do()
}

// target is what a download or title action works on, for its History line.
type target struct {
	name                string
	titleID, downloadID *int64
}

// actedOn writes an action on a download or a title to History, as acted
// does for an ask, and answers it.
func (h *Handlers) actedOn(r *http.Request, who webserver.Caller, tool string, args map[string]any, kind, did string, on target, code int, v any) (any, error) {
	ok := code >= 200 && code < 300
	logged := map[string]any{}
	for k, val := range args {
		if k != "confirm_token" {
			logged[k] = Tidy(val, 4)
		}
	}
	client := h.clientOf(who.KeyID)
	label := clean(who.KeyLabel, 64)
	summary := fmt.Sprintf("AI (%s, key %s) %s %s for %s", client, label, did, clean(on.name, 120), who.Name)
	data := map[string]any{"key_id": who.KeyID, "key": label, "client": client, "tool": tool, "args": logged, "ok": ok}
	if !ok {
		kind = "ai_action_failed"
		summary = fmt.Sprintf("AI (%s, key %s) could not use %s for %s", client, label, tool, who.Name)
		data["error"] = routeError(code, v)
	}
	_ = h.Store.AddEvent(r.Context(), &domain.Event{Actor: domain.Actor{Kind: "ai", ID: who.UserID}, Kind: kind, TitleID: on.titleID, DownloadID: on.downloadID, Summary: summary, Data: data})
	if !ok {
		return nil, failure{routeError(code, v)}
	}
	return map[string]any{"done": true}, nil
}

// askTarget reads the request an approve or turn-down acts on, for the
// summary the person agrees to.
func askTarget(h *Handlers, r *http.Request, who webserver.Caller, id int64) (map[string]any, error) {
	v, err := h.read(r, who, "/api/v1/asks/"+strconv.FormatInt(id, 10))
	if err != nil {
		return nil, err
	}
	return askRow(v), nil
}

// askDecided answers an approve or turn-down: History through acted, then
// the request in short.
func (h *Handlers) askDecided(r *http.Request, who webserver.Caller, tool string, args map[string]any, kind, did string, code int, v any) (any, error) {
	out, err := h.acted(r, who, tool, args, kind, did, code, v)
	if m := asMap(out); m != nil {
		m["result"] = askRow(asMap(v)["ask"])
	}
	return out, err
}

func toolApproveAsk(h *Handlers, r *http.Request, who webserver.Caller, args map[string]any) (any, error) {
	id, err := idArg(args, "ask_id")
	if err != nil {
		return nil, err
	}
	path := "/api/v1/asks/" + strconv.FormatInt(id, 10) + "/approve"
	return h.act(r, who, "approve_ask", args, path, func() (map[string]any, error) {
		s, err := askTarget(h, r, who, id)
		if err == nil {
			s["will_do"] = "Approve this request as " + who.Name + ". HolyArrs adds the title to the Library and starts looking for it."
		}
		return s, err
	}, func() (any, error) {
		code, v := h.call(r, who, webserver.ScopeWrite, http.MethodPost, path, nil)
		return h.askDecided(r, who, "approve_ask", args, "ai_ask_approved", "approved", code, v)
	})
}

func toolTurnDownAsk(h *Handlers, r *http.Request, who webserver.Caller, args map[string]any) (any, error) {
	id, err := idArg(args, "ask_id")
	if err != nil {
		return nil, err
	}
	note := str(args, "note")
	if len(note) > 500 {
		return nil, failure{"a note can be at most 500 characters"}
	}
	path := "/api/v1/asks/" + strconv.FormatInt(id, 10) + "/turn-down"
	return h.act(r, who, "turn_down_ask", args, path, func() (map[string]any, error) {
		s, err := askTarget(h, r, who, id)
		if err == nil {
			s["will_do"] = "Turn this request down as " + who.Name + "."
			if note != "" {
				s["will_do"] = "Turn this request down as " + who.Name + ", with the note: " + note
			}
		}
		return s, err
	}, func() (any, error) {
		var body any
		if note != "" {
			body = map[string]any{"note": clean(note, 500)}
		}
		code, v := h.call(r, who, webserver.ScopeWrite, http.MethodPost, path, body)
		return h.askDecided(r, who, "turn_down_ask", args, "ai_ask_turned_down", "turned down", code, v)
	})
}

func toolSearchTitle(h *Handlers, r *http.Request, who webserver.Caller, args map[string]any) (any, error) {
	id, err := idArg(args, "title_id")
	if err != nil {
		return nil, err
	}
	season, bySeason, err := optInt(args, "season")
	if err != nil {
		return nil, err
	}
	item, byItem, err := optInt(args, "item_id")
	if err != nil {
		return nil, err
	}
	if bySeason && byItem {
		return nil, failure{"send season or item_id, not both"}
	}
	path := "/api/v1/titles/" + strconv.FormatInt(id, 10) + "/search"
	return h.act(r, who, "search_title", args, path, func() (map[string]any, error) {
		on, kind, err := titleTarget(h, r, who, id)
		if err != nil {
			return nil, err
		}
		if kind == "movie" && (bySeason || byItem) {
			return nil, failure{"season and item_id are for shows and artists"}
		}
		s := map[string]any{"title_id": id, "name": on.name, "kind": kind}
		what := on.name
		switch {
		case bySeason:
			s["season"] = season
			what += fmt.Sprintf(", season %d", season)
		case byItem:
			s["item_id"] = item
			what += " (one part)"
		}
		s["will_do"] = "Search the Sources now for " + what + " and send the best release to a Downloader. A finished download of it still waiting to import is imported again instead."
		return s, nil
	}, func() (any, error) {
		var body any
		switch {
		case bySeason:
			body = map[string]any{"season": season}
		case byItem:
			body = map[string]any{"item_id": item}
		}
		code, v := h.call(r, who, webserver.ScopeWrite, http.MethodPost, path, body)
		on, _, _ := titleTarget(h, r, who, id)
		out, err := h.actedOn(r, who, "search_title", args, "ai_search_started", "started a search for", on, code, v)
		if m := asMap(out); m != nil {
			m["result"] = pickSaid(asMap(v), "job_ids", "imports_again")
		}
		return out, err
	})
}

// titleTarget reads the Library title a search works on, for the summary
// and History. Only a title that does not exist stops the action: a key
// without See still searches, under a plain name.
func titleTarget(h *Handlers, r *http.Request, who webserver.Caller, id int64) (target, string, error) {
	ids := strconv.FormatInt(id, 10)
	on := target{name: "title " + ids, titleID: &id}
	code, v := h.call(r, who, webserver.ScopeRead, http.MethodGet, "/api/v1/titles/"+ids, nil)
	if code == http.StatusNotFound {
		return on, "", failure{routeError(code, v)}
	}
	t := asMap(v)
	kind, _ := t["kind"].(string)
	if n, _ := t["name"].(string); code == http.StatusOK && n != "" {
		on.name = n
	}
	return on, kind, nil
}

// downloadTarget reads the download an action works on, for the summary and
// History. The route has the last word, so a download the list does not
// show (or a key without See) still gets a plain name.
func downloadTarget(h *Handlers, r *http.Request, who webserver.Caller, id int64) (map[string]any, target) {
	on := target{name: "download " + strconv.FormatInt(id, 10), downloadID: &id}
	row, err := h.findDownload(r, who, id)
	if err != nil || row == nil {
		return map[string]any{"download_id": id}, on
	}
	if n, _ := row["name"].(string); n != "" {
		on.name = n
	}
	if t := idOf(row["title_id"]); t > 0 {
		on.titleID = &t
	}
	s := pickSaid(row, "id", "title", "state", "label", "progress", "downloader")
	for k, v := range downloadRow(row) {
		if k == "name" || k == "text" {
			s[k] = v
		}
	}
	return s, on
}

func toolRetryImport(h *Handlers, r *http.Request, who webserver.Caller, args map[string]any) (any, error) {
	id, err := idArg(args, "download_id")
	if err != nil {
		return nil, err
	}
	path := "/api/v1/downloads/" + strconv.FormatInt(id, 10) + "/import"
	return h.act(r, who, "retry_import", args, path, func() (map[string]any, error) {
		s, _ := downloadTarget(h, r, who, id)
		s["will_do"] = "Read this finished download's folder again and import its files into the Library."
		return s, nil
	}, func() (any, error) {
		_, on := downloadTarget(h, r, who, id)
		code, v := h.call(r, who, webserver.ScopeWrite, http.MethodPost, path, nil)
		return h.actedOn(r, who, "retry_import", args, "ai_import_retried", "asked again to import", on, code, v)
	})
}

func toolMarkFailed(h *Handlers, r *http.Request, who webserver.Caller, args map[string]any) (any, error) {
	id, err := idArg(args, "download_id")
	if err != nil {
		return nil, err
	}
	path := "/api/v1/downloads/" + strconv.FormatInt(id, 10) + "/mark-failed"
	return h.act(r, who, "mark_download_failed", args, path, func() (map[string]any, error) {
		s, _ := downloadTarget(h, r, who, id)
		removes := "If Remove failed downloads from the Downloader is on (it is by default), the download and its unfinished files are removed from the Downloader."
		if set, err := h.read(r, who, "/api/v1/settings/downloaders"); err == nil {
			switch asMap(set)["remove_failed"] {
			case true:
				removes = "The download and its unfinished files are removed from the Downloader (Remove failed downloads is on)."
			case false:
				removes = "The download stays in the Downloader (Remove failed downloads is off)."
			}
		}
		s["will_do"] = "Mark this download failed. HolyArrs turns its release down so it is not picked again, then searches for another copy. " + removes + " Library files are not touched."
		return s, nil
	}, func() (any, error) {
		_, on := downloadTarget(h, r, who, id)
		code, v := h.call(r, who, webserver.ScopeWrite, http.MethodPost, path, nil)
		out, err := h.actedOn(r, who, "mark_download_failed", args, "ai_download_marked_failed", "marked failed", on, code, v)
		if m := asMap(out); m != nil {
			res := pickSaid(asMap(v), "id", "state", "label")
			markIn(res, asMap(v), "text")
			m["result"] = res
		}
		return out, err
	})
}
