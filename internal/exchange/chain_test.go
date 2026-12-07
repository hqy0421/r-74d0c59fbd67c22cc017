package exchange_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"relayclock/internal/domain"
	"relayclock/internal/exchange"
)

func loadChainFixture(t *testing.T) domain.Trial {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "examples", "chain-flash.json"))
	if err != nil {
		t.Fatal(err)
	}
	var trial domain.Trial
	if err := json.Unmarshal(b, &trial); err != nil {
		t.Fatal(err)
	}
	trial.NormalizeChains()
	if err := trial.Validate(); err != nil {
		t.Fatalf("chain fixture must validate: %v", err)
	}
	return trial
}

func findObservation(t *testing.T, r exchange.Replay, id string) struct {
	Time   *domain.Bounds
	Status string
} {
	t.Helper()
	for _, o := range r.Observations {
		if o.Signal.ID == id {
			return struct {
				Time   *domain.Bounds
				Status string
			}{Time: o.Time, Status: o.Status}
		}
	}
	t.Fatalf("observation %s not found", id)
	return struct {
		Time   *domain.Bounds
		Status string
	}{}
}

func TestChainReplayDisputeAndCleanLane(t *testing.T) {
	r := exchange.Build(loadChainFixture(t))
	if len(r.Chains) != 1 || len(r.Links) != 1 {
		t.Fatalf("chain catalog = %d chains / %d links", len(r.Chains), len(r.Links))
	}
	if r.Start.Status != "observed" || r.Start.Signal != "horn" {
		t.Fatalf("start pick wrong: %#v", r.Start)
	}
	if len(r.Boundaries) != 4 {
		t.Fatalf("boundaries = %d, want 4", len(r.Boundaries))
	}

	// L1 leg 1: the far-camera leave goes through the near camera and is
	// observed inside the window, carrying the time-sync dispute.
	b0 := r.Boundaries[0]
	if b0.Lane != "L1" || b0.Leg != 1 {
		t.Fatalf("boundary order wrong: %s leg %d", b0.Lane, b0.Leg)
	}
	if b0.Touch.Status != "observed" || b0.Touch.Signal != "l1-touch1" {
		t.Fatalf("L1 leg1 touch wrong: %#v", b0.Touch)
	}
	if b0.Leave == nil || b0.Leave.Status != "observed" || b0.Leave.Signal != "l1-far-leave" {
		t.Fatalf("L1 leg1 leave must be observed via chain: %#v", b0.Leave)
	}
	if !b0.Disputed || len(b0.Disputes) != 1 || b0.Dispute == nil {
		t.Fatalf("L1 leg1 must carry exactly one dispute: %#v", b0.Disputes)
	}
	d := b0.Disputes[0]
	if d.Code != "time_sync_dispute" || d.Label != "对时争议" || d.Where != "leave" ||
		d.Signal != "l1-far-leave" || d.Lane != "L1" || d.Leg != 1 ||
		d.ChainID != "chain-near" || d.FarSource != "far" || d.NearSource != "near" {
		t.Fatalf("boundary dispute identity wrong: %#v", d)
	}
	if d.ChainTime == nil || *d.ChainTime != (domain.Bounds{Lo: 14180, Hi: 14220}) ||
		d.DirectTime == nil || *d.DirectTime != (domain.Bounds{Lo: 21190, Hi: 21210}) {
		t.Fatalf("boundary dispute intervals wrong: %#v", d)
	}

	// L1 leg 2 has no outgoing leave slot and inherits nothing on the boundary
	// itself; split-level propagation is tested in the report package.
	b1 := r.Boundaries[1]
	if b1.Lane != "L1" || b1.Leg != 2 || b1.Leave != nil || b1.Disputed || len(b1.Disputes) != 0 {
		t.Fatalf("L1 leg2 boundary should be clean: %#v", b1)
	}

	// L2 uses the near camera directly and must replay exactly as before.
	b2 := r.Boundaries[2]
	if b2.Lane != "L2" || b2.Leg != 1 {
		t.Fatalf("boundary order wrong: %s leg %d", b2.Lane, b2.Leg)
	}
	if b2.Touch.Signal != "l2-touch1" || b2.Touch.Status != "observed" {
		t.Fatalf("L2 leg1 touch wrong: %#v", b2.Touch)
	}
	if b2.Leave == nil || b2.Leave.Status != "observed" || b2.Leave.Signal != "l2-near-leave" {
		t.Fatalf("L2 leg1 leave wrong: %#v", b2.Leave)
	}
	if b2.Disputed || len(b2.Disputes) != 0 {
		t.Fatalf("L2 leg1 must have no dispute: %#v", b2.Disputes)
	}
	b3 := r.Boundaries[3]
	if b3.Lane != "L2" || b3.Leg != 2 || b3.Leave != nil || b3.Disputed {
		t.Fatalf("L2 leg2 should be clean: %#v", b3)
	}

	flat := exchange.FlatDisputes(r)
	if len(flat) != 1 || flat[0].Signal != "l1-far-leave" {
		t.Fatalf("FlatDisputes = %#v", flat)
	}

	far := findObservation(t, r, "l1-far-leave")
	if far.Status != "mapped" || far.Time == nil || *far.Time != (domain.Bounds{Lo: 14180, Hi: 14220}) {
		t.Fatalf("chained observation wrong: %#v", far)
	}
	near := findObservation(t, r, "l2-near-leave")
	if near.Status != "mapped" || near.Time == nil || *near.Time != (domain.Bounds{Lo: 30180, Hi: 30220}) {
		t.Fatalf("ordinary near observation wrong: %#v", near)
	}
}

// TestChainCoverageFailureExcludesLeave proves the strict two-segment gate:
// a far leave whose native interval is not covered by the overlap pair gets no
// mapped time and therefore cannot become a leave candidate.
func TestChainCoverageFailureExcludesLeave(t *testing.T) {
	trial := domain.Trial{
		ID: "chain-gate",
		Sources: []domain.Source{
			{ID: "deck", Kind: domain.Timer},
			{ID: "near", Kind: domain.Video},
			{ID: "far", Kind: domain.Video},
		},
		Lanes: []domain.Lane{{ID: "L1", Windows: []domain.Window{
			{From: 0, To: 40000},
			{From: 50000, To: 60000},
		}}},
		Marks: []domain.Mark{
			{ID: "n0", Source: "near", Raw: 0, Ref: domain.Bounds{Lo: 0, Hi: 0}},
			{ID: "n1", Source: "near", Raw: 1000, Ref: domain.Bounds{Lo: 10000, Hi: 10000}},
		},
		Chains: []domain.Chain{{
			ID: "c", Far: "far", Near: "near",
			Marks: []domain.ChainMark{
				{ID: "p1", FarRaw: 0, NearRaw: 0},
				{ID: "p2", FarRaw: 1000, NearRaw: 1000},
			},
		}},
		Signals: []domain.Signal{
			{ID: "horn", Source: "deck", Kind: domain.Start, Raw: 0},
			{ID: "bad-leave", Source: "far", Lane: "L1", Kind: domain.Leave, Raw: 5000},
		},
	}
	if err := trial.Validate(); err != nil {
		t.Fatal(err)
	}
	r := exchange.Build(trial)
	obs := findObservation(t, r, "bad-leave")
	if obs.Time != nil || obs.Status != "outside_calibration" {
		t.Fatalf("uncovered chain signal must stay unmapped: %#v", obs)
	}
	b0 := r.Boundaries[0]
	if b0.Leave == nil || b0.Leave.Status != "missing" || len(b0.Leave.Candidates) != 0 {
		t.Fatalf("uncovered leave must not enter candidates: %#v", b0.Leave)
	}
	if b0.Disputed {
		t.Fatal("failed conversion must not produce a dispute")
	}
}
