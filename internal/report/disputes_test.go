package report_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"relayclock/internal/domain"
	"relayclock/internal/exchange"
	"relayclock/internal/report"
)

func loadChainReview(t *testing.T) report.Review {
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
		t.Fatal(err)
	}
	return report.Assemble(exchange.Build(trial))
}

func TestChainDisputesPropagateToSplits(t *testing.T) {
	review := loadChainReview(t)
	if len(review.Splits) != 4 {
		t.Fatalf("splits = %d, want 4", len(review.Splits))
	}

	// Splits are ordered by lane windows: L1 leg1, L1 leg2, L2 leg1, L2 leg2.
	l1leg1 := review.Splits[0]
	if l1leg1.Lane != "L1" || l1leg1.Leg != 1 || !l1leg1.Disputed || l1leg1.Dispute == nil {
		t.Fatalf("L1 leg1 must be disputed: %#v", l1leg1)
	}
	if l1leg1.Exchange == nil || l1leg1.Exchange.Time == nil ||
		*l1leg1.Exchange.Time != (domain.Bounds{Lo: 180, Hi: 220}) {
		t.Fatalf("L1 leg1 exchange wrong: %#v", l1leg1.Exchange)
	}
	if l1leg1.Dispute.Signal != "l1-far-leave" || len(l1leg1.Disputes) != 1 {
		t.Fatalf("L1 leg1 dispute payload wrong: %#v", l1leg1.Dispute)
	}

	l1leg2 := review.Splits[1]
	if l1leg2.Lane != "L1" || l1leg2.Leg != 2 || !l1leg2.Disputed || l1leg2.Dispute == nil {
		t.Fatalf("L1 leg2 swim starts at the disputed leave and must be annotated: %#v", l1leg2)
	}
	if l1leg2.Swim.Time == nil || *l1leg2.Swim.Time != (domain.Bounds{Lo: 43780, Hi: 43820}) {
		t.Fatalf("L1 leg2 swim wrong: %#v", l1leg2.Swim.Time)
	}

	l2leg1 := review.Splits[2]
	if l2leg1.Lane != "L2" || l2leg1.Disputed || l2leg1.Dispute != nil || len(l2leg1.Disputes) != 0 {
		t.Fatalf("L2 leg1 must replay clean: %#v", l2leg1)
	}
	if l2leg1.Exchange == nil || l2leg1.Exchange.Time == nil ||
		*l2leg1.Exchange.Time != (domain.Bounds{Lo: 180, Hi: 220}) {
		t.Fatalf("L2 leg1 exchange wrong: %#v", l2leg1.Exchange)
	}

	l2leg2 := review.Splits[3]
	if l2leg2.Lane != "L2" || l2leg2.Disputed {
		t.Fatalf("L2 leg2 must replay clean: %#v", l2leg2)
	}
	if l2leg2.Swim.Time == nil || *l2leg2.Swim.Time != (domain.Bounds{Lo: 30780, Hi: 30820}) {
		t.Fatalf("L2 leg2 swim wrong: %#v", l2leg2.Swim.Time)
	}
}

func TestChainAndDisputeCSVExports(t *testing.T) {
	review := loadChainReview(t)

	var disputes bytes.Buffer
	if err := report.WriteDisputesCSV(&disputes, review); err != nil {
		t.Fatal(err)
	}
	dCSV := disputes.String()
	for _, want := range []string{
		"code,label", "time_sync_dispute", "对时争议", "l1-far-leave", "L1,1,leave",
		"14180,14220", "21190,21210",
		"overlap-1 overlap-2", "near-flash near-span", "far-direct-a far-direct-b",
	} {
		if !strings.Contains(dCSV, want) {
			t.Errorf("disputes CSV missing %q\n---\n%s", want, dCSV)
		}
	}
	if rows := strings.Count(strings.TrimSpace(dCSV), "\n"); rows != 1 {
		t.Fatalf("disputes CSV should have header + one row, got %d newlines", rows)
	}

	var chains bytes.Buffer
	if err := report.WriteChainsCSV(&chains, review.Replay.Trial, review.Replay.Revision, review.Replay.Chains); err != nil {
		t.Fatal(err)
	}
	cCSV := chains.String()
	for _, want := range []string{
		"marker_group", "overlap_flash_pair", "near_reference_calibration", "far_direct_calibration",
		"overlap-1,500,200", "overlap-2,2500,1200",
		"near-flash", "near-span", "0,0", "80000,80000",
		"far-direct-a", "far-direct-b",
	} {
		if !strings.Contains(cCSV, want) {
			t.Errorf("chains CSV missing %q\n---\n%s", want, cCSV)
		}
	}
	// 2 overlap + 2 near + 2 far-direct rows plus header.
	if rows := strings.Count(strings.TrimSpace(cCSV), "\n"); rows != 6 {
		t.Fatalf("chains CSV should have header + 6 rows, got %d newlines:\n%s", rows, cCSV)
	}

	// The classic splits contract stays 12 columns and gains no dispute columns.
	var splits bytes.Buffer
	if err := report.WriteCSV(&splits, review); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(splits.String()), "\n")
	wantHeader := "trial,revision,lane,leg,kind,status,lower_ms,upper_ms,from_status,from_signal,to_status,to_signal"
	if lines[0] != wantHeader {
		t.Fatalf("splits CSV header changed:\n%q", lines[0])
	}
	// 4 swim rows + 2 exchange rows (one per lane's first leg).
	if len(lines) != 7 {
		t.Fatalf("splits CSV rows = %d, want 7:\n%s", len(lines), splits.String())
	}
}
