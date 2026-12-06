package requests

import (
	"context"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// Progress is how far the downloads of an approved ask's own part have
// come, for the tier it asked for (4K or standard). It is for people who
// approve and for the API keys of apps that show progress; the people who
// asked see only the Step, with no percent and no download names.
type Progress struct {
	// Phase is downloading, stalled, paused, queued or importing (the
	// download is finished and waits to be imported). An ask with nothing on
	// its way has no Progress; one in the Library is state available.
	Phase     string `json:"phase"`
	Downloads int    `json:"downloads"`
	// SizeBytes is the release size (0 when not known); LeftBytes is what is
	// still to come and DoneBytes what has come.
	SizeBytes int64   `json:"size_bytes"`
	LeftBytes int64   `json:"left_bytes"`
	DoneBytes int64   `json:"done_bytes"`
	Percent   float64 `json:"percent"`
	// EtaSeconds is the longest time left of the downloading ones; left out
	// when not known.
	EtaSeconds *int64 `json:"eta_seconds,omitempty"`
}

// phaseRank orders what a mix of downloads is called: the busiest first.
var phaseRank = map[string]int{"downloading": 5, "stalled": 4, "paused": 3, "queued": 2, "importing": 1}

func phaseOf(state string) string {
	switch state {
	case "downloading", "stalled", "paused":
		return state
	case "finished":
		return "importing"
	}
	return "queued" // sent, queued
}

// progressOf adds up downloads. Nil for none.
func progressOf(ds []LiveDownload) *Progress {
	if len(ds) == 0 {
		return nil
	}
	p := &Progress{Downloads: len(ds)}
	var left float64
	for _, d := range ds {
		if ph := phaseOf(d.State); phaseRank[ph] > phaseRank[p.Phase] {
			p.Phase = ph
		}
		f := min(max(d.Progress, 0), 1)
		if d.State == "finished" {
			f = 1
		}
		p.SizeBytes += d.Size
		left += float64(d.Size) * (1 - f)
		if d.State == "downloading" && d.ETA >= 0 && (p.EtaSeconds == nil || d.ETA > *p.EtaSeconds) {
			e := d.ETA
			p.EtaSeconds = &e
		}
	}
	p.LeftBytes = int64(left)
	p.DoneBytes = p.SizeBytes - p.LeftBytes
	if p.SizeBytes > 0 {
		p.Percent = float64(p.DoneBytes) * 100 / float64(p.SizeBytes)
	}
	return p
}

// AddProgress fills Download on approved asks with live downloads, for the
// ask's own part and tier (the same filter Step uses). staff is false for
// people who only asked: they get nothing here beyond the Step.
func (s *Service) AddProgress(ctx context.Context, vs []View, staff bool) {
	if !staff {
		return
	}
	db := s.Store.Read()
	for i := range vs {
		v := &vs[i]
		// Step is set (by AddSteps, run first) for an approved ask not yet in
		// the Library: only that one can have a download on its way.
		if v.State != domain.AskApproved || v.TitleID == nil || v.Step == nil {
			continue
		}
		part, args := askPart(*v)
		if ds, err := LiveDownloads(ctx, db, *v.TitleID, part, args...); err == nil {
			v.Download = progressOf(ds)
		}
	}
}
