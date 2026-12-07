package clock

import (
	"slices"
	"testing"

	"relayclock/internal/domain"
)

// chainFixture is the same hand-derived scenario as examples/chain-flash.json.
// The far leave at raw 1520 (radius 1) propagates to reference [14180,14220]
// through the near camera, while the far camera's own marks predict
// [21190,21210]: disjoint, hence a time-sync dispute.
func chainFixture() domain.Trial {
	return domain.Trial{
		ID: "chain-flash",
		Sources: []domain.Source{
			{ID: "deck", Kind: domain.Timer},
			{ID: "pad", Kind: domain.Pad},
			{ID: "near", Kind: domain.Video, RawRadius: 1},
			{ID: "far", Kind: domain.Video, RawRadius: 1},
		},
		Marks: []domain.Mark{
			{ID: "pad-a", Source: "pad", Raw: 0, Ref: domain.Bounds{Lo: 0, Hi: 0}},
			{ID: "pad-b", Source: "pad", Raw: 70000, Ref: domain.Bounds{Lo: 70000, Hi: 70000}},
			{ID: "near-flash", Source: "near", Raw: 0, Ref: domain.Bounds{Lo: 0, Hi: 0}},
			{ID: "near-span", Source: "near", Raw: 4000, Ref: domain.Bounds{Lo: 80000, Hi: 80000}},
			{ID: "far-direct-a", Source: "far", Raw: 300, Ref: domain.Bounds{Lo: 9000, Hi: 9000}},
			{ID: "far-direct-b", Source: "far", Raw: 2700, Ref: domain.Bounds{Lo: 33000, Hi: 33000}},
		},
		Chains: []domain.Chain{{
			ID:   "chain-near",
			Far:  "far",
			Near: "near",
			Marks: []domain.ChainMark{
				{ID: "overlap-1", FarRaw: 500, NearRaw: 200},
				{ID: "overlap-2", FarRaw: 2500, NearRaw: 1200},
			},
		}},
	}
}

func TestChainTwoHopConversionAndDispute(t *testing.T) {
	model := New(chainFixture())
	o := model.Project(domain.Signal{
		ID: "l1-far-leave", Source: "far", Lane: "L1", Kind: domain.Leave, Raw: 1520,
	})
	wantTime := domain.Bounds{Lo: 14180, Hi: 14220}
	if o.Status != "mapped" || o.Time == nil || *o.Time != wantTime {
		t.Fatalf("chain projection = status %q time %v, want mapped %v", o.Status, o.Time, wantTime)
	}
	wantMarks := []string{"overlap-1", "overlap-2", "near-flash", "near-span"}
	if !slices.Equal(o.Marks, wantMarks) {
		t.Fatalf("observation mark trace = %v, want %v", o.Marks, wantMarks)
	}
	c := o.Conversion
	if c == nil || len(c.Hops) != 2 {
		t.Fatalf("conversion trace missing: %#v", c)
	}
	if !c.Hops[0].Covered || c.Hops[0].Status != "mapped" ||
		c.Hops[0].Output == nil || *c.Hops[0].Output != (domain.Bounds{Lo: 709, Hi: 711}) {
		t.Fatalf("hop one trace wrong: %#v", c.Hops[0])
	}
	if c.Hops[0].Leg != "far_to_near" || c.Hops[0].From != "far" || c.Hops[0].To != "near" ||
		!slices.Equal(c.Hops[0].MarkIDs, []string{"overlap-1", "overlap-2"}) {
		t.Fatalf("hop one identity wrong: %#v", c.Hops[0])
	}
	if !c.Hops[1].Covered || c.Hops[1].Status != "mapped" ||
		c.Hops[1].Output == nil || *c.Hops[1].Output != wantTime {
		t.Fatalf("hop two trace wrong: %#v", c.Hops[1])
	}
	if c.Direct == nil {
		t.Fatal("expected direct far-camera check")
	}
	if c.Direct.Status != "mapped" || c.Direct.Compatible ||
		c.Direct.Time == nil || *c.Direct.Time != (domain.Bounds{Lo: 21190, Hi: 21210}) ||
		!slices.Equal(c.Direct.MarkIDs, []string{"far-direct-a", "far-direct-b"}) {
		t.Fatalf("direct check wrong: %#v", c.Direct)
	}
	d := o.Dispute
	if d == nil {
		t.Fatal("expected time-sync dispute for disjoint intervals")
	}
	if d.Code != DisputeCodeTimeSync || d.Label != "对时争议" || d.Signal != "l1-far-leave" ||
		d.ChainID != "chain-near" || d.FarSource != "far" || d.NearSource != "near" {
		t.Fatalf("dispute identity wrong: %#v", d)
	}
	if d.ChainTime == nil || *d.ChainTime != wantTime ||
		d.DirectTime == nil || *d.DirectTime != (domain.Bounds{Lo: 21190, Hi: 21210}) {
		t.Fatalf("dispute intervals wrong: %#v", d)
	}
	if !slices.Equal(d.ChainMarkIDs, []string{"overlap-1", "overlap-2"}) ||
		!slices.Equal(d.NearMarkIDs, []string{"near-flash", "near-span"}) ||
		!slices.Equal(d.DirectMarkIDs, []string{"far-direct-a", "far-direct-b"}) {
		t.Fatalf("dispute marker groups wrong: %#v", d)
	}

	views := model.ChainViews()
	if len(views) != 1 {
		t.Fatalf("ChainViews len = %d, want 1", len(views))
	}
	v := views[0]
	if v.ID != "chain-near" || v.Far != "far" || v.Near != "near" || len(v.Marks) != 2 {
		t.Fatalf("chain view header wrong: %#v", v)
	}
	if len(v.MarkGroups) != 2 {
		t.Fatalf("expected two marker groups, got %d", len(v.MarkGroups))
	}
	g1, g2 := v.MarkGroups[0], v.MarkGroups[1]
	if g1.Role != "overlap_flash_pair" || g1.Stage != "far_to_near" || len(g1.Marks) != 2 {
		t.Fatalf("group one wrong: %#v", g1)
	}
	if g1.Marks[0].ID != "overlap-1" || g1.Marks[0].Raw != 500 || g1.Marks[0].PairedRaw != 200 ||
		g1.Marks[1].ID != "overlap-2" || g1.Marks[1].Raw != 2500 || g1.Marks[1].PairedRaw != 1200 {
		t.Fatalf("overlap records wrong: %#v", g1.Marks)
	}
	if g2.Role != "near_reference_calibration" || g2.Stage != "near_to_reference" || len(g2.Marks) != 2 {
		t.Fatalf("group two wrong: %#v", g2)
	}
	if g2.Marks[1].ID != "near-span" || g2.Marks[1].Reference == nil ||
		*g2.Marks[1].Reference != (domain.Bounds{Lo: 80000, Hi: 80000}) {
		t.Fatalf("near reference records wrong: %#v", g2.Marks)
	}
	if len(v.NearMarks) != 2 || len(v.FarDirectMarks) != 2 {
		t.Fatalf("plain mark copies wrong: near=%d direct=%d", len(v.NearMarks), len(v.FarDirectMarks))
	}
}

func TestChainCoverageGate(t *testing.T) {
	t.Run("first hop outside overlap span", func(t *testing.T) {
		model := New(chainFixture())
		// raw 2600 + radius 1 -> farHi 2601 exceeds overlap far endpoint 2500.
		o := model.Project(domain.Signal{Source: "far", Kind: domain.Leave, Raw: 2600})
		if o.Time != nil || o.Status != "outside_calibration" {
			t.Fatalf("hop-one failure: time=%v status=%q", o.Time, o.Status)
		}
		if o.Conversion == nil || o.Conversion.Hops[0].Covered ||
			o.Conversion.Hops[0].Status != "outside_calibration" {
			t.Fatalf("hop one should record uncovered failure: %#v", o.Conversion)
		}
		if o.Dispute != nil {
			t.Fatal("no dispute cross-check may run for an unchained mapped result")
		}
	})

	t.Run("second hop outside near mark span", func(t *testing.T) {
		trial := domain.Trial{
			Sources: []domain.Source{
				{ID: "near", Kind: domain.Video},
				{ID: "far", Kind: domain.Video},
			},
			Marks: []domain.Mark{
				{ID: "n0", Source: "near", Raw: 0, Ref: domain.Bounds{Lo: 0, Hi: 0}},
				{ID: "n1", Source: "near", Raw: 2000, Ref: domain.Bounds{Lo: 20000, Hi: 20000}},
			},
			Chains: []domain.Chain{{
				ID: "c", Far: "far", Near: "near",
				Marks: []domain.ChainMark{
					{ID: "p1", FarRaw: 0, NearRaw: 5000},
					{ID: "p2", FarRaw: 1000, NearRaw: 6000},
				},
			}},
		}
		model := New(trial)
		o := model.Project(domain.Signal{Source: "far", Kind: domain.Leave, Raw: 500})
		if o.Time != nil || o.Status != "outside_calibration" {
			t.Fatalf("hop-two failure: time=%v status=%q", o.Time, o.Status)
		}
		h1, h2 := o.Conversion.Hops[0], o.Conversion.Hops[1]
		if !h1.Covered || h1.Output == nil || *h1.Output != (domain.Bounds{Lo: 5500, Hi: 5500}) {
			t.Fatalf("hop one should map to near 5500: %#v", h1)
		}
		if h2.Covered || h2.Status != "outside_calibration" || h2.Output != nil {
			t.Fatalf("hop two should be uncovered: %#v", h2)
		}
	})

	t.Run("near camera lacks two marks", func(t *testing.T) {
		trial := domain.Trial{
			Sources: []domain.Source{
				{ID: "near", Kind: domain.Video},
				{ID: "far", Kind: domain.Video},
			},
			Chains: []domain.Chain{{
				ID: "c", Far: "far", Near: "near",
				Marks: []domain.ChainMark{
					{ID: "p1", FarRaw: 0, NearRaw: 100},
					{ID: "p2", FarRaw: 1000, NearRaw: 200},
				},
			}},
		}
		model := New(trial)
		o := model.Project(domain.Signal{Source: "far", Kind: domain.Leave, Raw: 500})
		if o.Time != nil || o.Status != "uncalibrated" {
			t.Fatalf("missing near marks: time=%v status=%q", o.Time, o.Status)
		}
		if len(o.Conversion.Hops) != 2 || o.Conversion.Hops[1].Status != "uncalibrated" ||
			o.Conversion.Hops[1].Covered {
			t.Fatalf("hop two should report uncalibrated: %#v", o.Conversion.Hops)
		}
	})
}

func TestChainDirectOverlappingIntervalIsCompatible(t *testing.T) {
	trial := chainFixture()
	for i := range trial.Marks {
		switch trial.Marks[i].ID {
		case "far-direct-a":
			trial.Marks[i].Ref = domain.Bounds{Lo: 14000, Hi: 14000}
		case "far-direct-b":
			trial.Marks[i].Ref = domain.Bounds{Lo: 14400, Hi: 14400}
		}
	}
	model := New(trial)
	o := model.Project(domain.Signal{Source: "far", Kind: domain.Leave, Raw: 1520})
	if o.Time == nil || *o.Time != (domain.Bounds{Lo: 14180, Hi: 14220}) {
		t.Fatalf("chain time changed: %#v", o.Time)
	}
	if o.Dispute != nil {
		t.Fatalf("overlapping direct interval must not dispute: %#v", o.Dispute)
	}
	if o.Conversion.Direct == nil || !o.Conversion.Direct.Compatible ||
		o.Conversion.Direct.Time == nil || *o.Conversion.Direct.Time != (domain.Bounds{Lo: 14203, Hi: 14204}) {
		t.Fatalf("direct check should be compatible [14203,14204]: %#v", o.Conversion.Direct)
	}
}

func TestIntervalsOverlapEndpointTouch(t *testing.T) {
	if !intervalsOverlap(domain.Bounds{Lo: 0, Hi: 10}, domain.Bounds{Lo: 10, Hi: 20}) {
		t.Fatal("closed intervals touching at an endpoint overlap")
	}
	if intervalsOverlap(domain.Bounds{Lo: 0, Hi: 9}, domain.Bounds{Lo: 10, Hi: 20}) {
		t.Fatal("strictly separated intervals must not overlap")
	}
}
