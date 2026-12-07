package api

import (
	"bytes"
	"fmt"
	"net/http"

	"relayclock/internal/clock"
	"relayclock/internal/domain"
	"relayclock/internal/exchange"
	"relayclock/internal/report"
)

// chainCatalog is the read model for the cross-camera conversion chains.
// Both "chains" and "links" keys carry the same catalog so callers using
// either vocabulary can read the two original marker groups.
type chainCatalog struct {
	Trial    string            `json:"trial"`
	Revision uint64            `json:"revision"`
	Chains   []clock.ChainView `json:"chains"`
	Links    []clock.ChainView `json:"links"`
}

type disputeCatalog struct {
	Trial    string             `json:"trial"`
	Revision uint64             `json:"revision"`
	Disputes []exchange.Dispute `json:"disputes"`
}

func (s server) chains(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.Read(r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	replay := exchange.Build(t)
	respond(w, http.StatusOK, chainCatalog{
		Trial:    t.ID,
		Revision: t.Revision,
		Chains:   replay.Chains,
		Links:    replay.Chains,
	})
}

func (s server) setChains(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Revision uint64         `json:"revision"`
		Chains   []domain.Chain `json:"chains"`
	}
	if err := decode(w, r, &body); err != nil {
		fail(w, err)
		return
	}
	if body.Chains == nil {
		fail(w, fmt.Errorf("%w: supply a chains array; [] clears camera links", domain.ErrInvalid))
		return
	}
	t, err := s.store.SetChains(r.PathValue("id"), body.Revision, body.Chains)
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, http.StatusOK, t)
}

func (s server) disputes(w http.ResponseWriter, r *http.Request) {
	review, err := s.loadReview(r)
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, http.StatusOK, disputeCatalog{
		Trial:    review.Replay.Trial,
		Revision: review.Replay.Revision,
		Disputes: exchange.FlatDisputes(review.Replay),
	})
}

func (s server) chainsCSV(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.Read(r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	replay := exchange.Build(t)
	var buf bytes.Buffer
	if err := report.WriteChainsCSV(&buf, t.ID, t.Revision, replay.Chains); err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename="+t.ID+"-chains.csv")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

func (s server) disputesCSV(w http.ResponseWriter, r *http.Request) {
	review, err := s.loadReview(r)
	if err != nil {
		fail(w, err)
		return
	}
	var buf bytes.Buffer
	if err := report.WriteDisputesCSV(&buf, review); err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename="+review.Replay.Trial+"-disputes.csv")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}
