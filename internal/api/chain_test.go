package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"relayclock/internal/clock"
	"relayclock/internal/domain"
	"relayclock/internal/exchange"
	"relayclock/internal/report"
)

const chainTrialURL = "/trials/chain-flash"

func TestChainFlashAPI(t *testing.T) {
	dir := t.TempDir()
	handler := reopen(t, dir)
	request(t, handler, http.MethodPost, "/trials", fixture(t, "chain-flash.json"), http.StatusCreated)

	// The replay review carries the chained observation, boundary dispute and
	// split propagation.
	raw := request(t, handler, http.MethodGet, chainTrialURL+"/replay", nil, http.StatusOK)
	var review report.Review
	if err := json.Unmarshal(raw, &review); err != nil {
		t.Fatal(err)
	}
	if review.Replay.Revision != 1 || len(review.Splits) != 4 {
		t.Fatalf("unexpected chain review: revision=%d splits=%d", review.Replay.Revision, len(review.Splits))
	}
	if !review.Splits[0].Disputed || review.Splits[0].Dispute == nil ||
		review.Splits[0].Dispute.Code != "time_sync_dispute" {
		t.Fatalf("L1 leg1 split not disputed: %#v", review.Splits[0])
	}
	if !review.Splits[1].Disputed {
		t.Fatal("L1 leg2 split must inherit the dispute from the chained leave")
	}
	if review.Splits[2].Disputed || review.Splits[3].Disputed {
		t.Fatal("clean L2 lane must not be disputed")
	}

	// Chain catalog with both original marker groups, under both vocabularies.
	raw = request(t, handler, http.MethodGet, chainTrialURL+"/chains", nil, http.StatusOK)
	var catalog struct {
		Trial    string            `json:"trial"`
		Revision uint64            `json:"revision"`
		Chains   []clock.ChainView `json:"chains"`
		Links    []clock.ChainView `json:"links"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	if catalog.Trial != "chain-flash" || catalog.Revision != 1 ||
		len(catalog.Chains) != 1 || len(catalog.Links) != 1 {
		t.Fatalf("chain catalog wrong: %+v", catalog)
	}
	body := string(raw)
	for _, want := range []string{
		"chain-near", "far", "near",
		"overlap-1", "overlap-2", "overlap_flash_pair", "far_to_near",
		"near-flash", "near-span", "near_reference_calibration", "near_to_reference",
		"far-direct-a", "far-direct-b",
		`"lo_ms":80000`, `"hi_ms":80000`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/chains response missing %q", want)
		}
	}
	request(t, handler, http.MethodGet, chainTrialURL+"/links", nil, http.StatusOK)

	// Dispute JSON catalog.
	raw = request(t, handler, http.MethodGet, chainTrialURL+"/disputes", nil, http.StatusOK)
	var disputeCatalog struct {
		Disputes []exchange.Dispute `json:"disputes"`
	}
	if err := json.Unmarshal(raw, &disputeCatalog); err != nil {
		t.Fatal(err)
	}
	if len(disputeCatalog.Disputes) != 1 {
		t.Fatalf("disputes = %d", len(disputeCatalog.Disputes))
	}
	d := disputeCatalog.Disputes[0]
	if d.Code != "time_sync_dispute" || d.Label != "对时争议" || d.Signal != "l1-far-leave" ||
		d.ChainTime == nil || *d.ChainTime != (domain.Bounds{Lo: 14180, Hi: 14220}) ||
		d.DirectTime == nil || *d.DirectTime != (domain.Bounds{Lo: 21190, Hi: 21210}) {
		t.Fatalf("dispute catalog entry wrong: %#v", d)
	}

	// Standalone CSV exports.
	disputesCSV := request(t, handler, http.MethodGet, chainTrialURL+"/disputes.csv", nil, http.StatusOK)
	if !strings.Contains(string(disputesCSV), "对时争议") ||
		!strings.Contains(string(disputesCSV), "overlap-1 overlap-2") {
		t.Fatalf("disputes CSV content wrong:\n%s", disputesCSV)
	}
	chainsCSV := request(t, handler, http.MethodGet, chainTrialURL+"/chains.csv", nil, http.StatusOK)
	if !strings.Contains(string(chainsCSV), "overlap_flash_pair") ||
		!strings.Contains(string(chainsCSV), "near_reference_calibration") ||
		!strings.Contains(string(chainsCSV), "overlap-1,500,200") {
		t.Fatalf("chains CSV content wrong:\n%s", chainsCSV)
	}

	// Workshop sheet aliases with the revision guard.
	request(t, handler, http.MethodGet, chainTrialURL+"/workshop/chains.csv?revision=1", nil, http.StatusOK)
	request(t, handler, http.MethodGet, chainTrialURL+"/workshop/disputes.csv?revision=1", nil, http.StatusOK)
	request(t, handler, http.MethodGet, chainTrialURL+"/workshop/chains.csv?revision=99", nil, http.StatusConflict)

	// PUT chains: same catalog at revision 1 succeeds and bumps the revision;
	// a stale revision and a null array are rejected; invalid geometry is rejected.
	var fixtureTrial domain.Trial
	if err := json.Unmarshal(fixture(t, "chain-flash.json"), &fixtureTrial); err != nil {
		t.Fatal(err)
	}
	putBody, err := json.Marshal(map[string]any{"revision": 1, "chains": fixtureTrial.Chains})
	if err != nil {
		t.Fatal(err)
	}
	updated := request(t, handler, http.MethodPut, chainTrialURL+"/chains", putBody, http.StatusOK)
	var updatedTrial domain.Trial
	if err := json.Unmarshal(updated, &updatedTrial); err != nil {
		t.Fatal(err)
	}
	if updatedTrial.Revision != 2 || len(updatedTrial.Chains) != 1 {
		t.Fatalf("PUT chains did not persist revision bump: rev=%d chains=%d", updatedTrial.Revision, len(updatedTrial.Chains))
	}
	request(t, handler, http.MethodPut, chainTrialURL+"/chains", putBody, http.StatusConflict)
	request(t, handler, http.MethodPut, chainTrialURL+"/chains",
		[]byte(`{"revision":2,"chains":null}`), http.StatusBadRequest)
	invalid := []byte(`{"revision":2,"chains":[{"id":"c-bad","far_source":"far","near_source":"near","marks":[
		{"id":"x1","far_raw":1,"near_raw":2},{"id":"x2","far_raw":2,"near_raw":1}]}]}`)
	request(t, handler, http.MethodPut, chainTrialURL+"/chains", invalid, http.StatusBadRequest)

	// The catalog survives a process-style reopen from the data directory.
	handler = reopen(t, dir)
	persisted := request(t, handler, http.MethodGet, chainTrialURL+"/chains", nil, http.StatusOK)
	if !strings.Contains(string(persisted), "chain-near") || !strings.Contains(string(persisted), "overlap-2") {
		t.Fatalf("chains did not survive reopen:\n%s", persisted)
	}
}

func TestChainEndpointUnknownTrial(t *testing.T) {
	handler := reopen(t, t.TempDir())
	request(t, handler, http.MethodGet, "/trials/missing/chains", nil, http.StatusNotFound)
	request(t, handler, http.MethodGet, "/trials/missing/disputes.csv", nil, http.StatusNotFound)
}
