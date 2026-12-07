package report

import (
	"encoding/csv"
	"io"
	"strconv"
	"strings"

	"relayclock/internal/clock"
	"relayclock/internal/exchange"
)

// WriteDisputesCSV exports every time-sync dispute attached to the replay's
// boundaries, including both compared intervals and the marker identity
// groups behind the via-near conversion and the far direct check.
func WriteDisputesCSV(w io.Writer, review Review) error {
	out := csv.NewWriter(w)
	header := []string{
		"trial", "revision", "lane", "leg", "where", "code", "label", "signal",
		"chain_id", "far_source", "near_source",
		"chain_lower_ms", "chain_upper_ms", "direct_lower_ms", "direct_upper_ms",
		"chain_mark_ids", "near_mark_ids", "direct_mark_ids", "reason",
	}
	if err := out.Write(header); err != nil {
		return err
	}
	revision := strconv.FormatUint(review.Replay.Revision, 10)
	for _, d := range exchange.FlatDisputes(review.Replay) {
		chainLo, chainHi, directLo, directHi := "", "", "", ""
		if d.ChainTime != nil {
			chainLo, chainHi = intText(d.ChainTime.Lo), intText(d.ChainTime.Hi)
		}
		if d.DirectTime != nil {
			directLo, directHi = intText(d.DirectTime.Lo), intText(d.DirectTime.Hi)
		}
		if err := out.Write([]string{
			review.Replay.Trial, revision, d.Lane, strconv.Itoa(d.Leg), d.Where,
			d.Code, d.Label, d.Signal, d.ChainID, d.FarSource, d.NearSource,
			chainLo, chainHi, directLo, directHi,
			strings.Join(d.ChainMarkIDs, " "), strings.Join(d.NearMarkIDs, " "),
			strings.Join(d.DirectMarkIDs, " "), d.Reason,
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteChainsCSV exports the original markers of every conversion chain in
// long form: the paired overlap flashes and the near camera's reference
// calibration anchors (plus the far camera's direct anchors when present).
func WriteChainsCSV(w io.Writer, trial string, revision uint64, chains []clock.ChainView) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"trial", "revision", "chain", "far_source", "near_source", "marker_group",
		"mark_id", "raw", "paired_raw", "reference_lower_ms", "reference_upper_ms",
	}); err != nil {
		return err
	}
	rev := strconv.FormatUint(revision, 10)
	writeRow := func(chain clock.ChainView, group, id string, raw, paired int64, refLo, refHi *int64) error {
		pairedText := ""
		if paired != 0 || group == "overlap_flash_pair" {
			pairedText = intText(paired)
		}
		lo, hi := "", ""
		if refLo != nil && refHi != nil {
			lo, hi = intText(*refLo), intText(*refHi)
		}
		return out.Write([]string{
			trial, rev, chain.ID, chain.Far, chain.Near, group, id,
			intText(raw), pairedText, lo, hi,
		})
	}
	for _, chain := range chains {
		for _, mark := range chain.Marks {
			m := mark.NearRaw
			if err := writeRow(chain, "overlap_flash_pair", mark.ID, mark.FarRaw, m, nil, nil); err != nil {
				return err
			}
		}
		for _, mark := range chain.NearMarks {
			lo, hi := mark.Ref.Lo, mark.Ref.Hi
			if err := writeRow(chain, "near_reference_calibration", mark.ID, mark.Raw, 0, &lo, &hi); err != nil {
				return err
			}
		}
		for _, mark := range chain.FarDirectMarks {
			lo, hi := mark.Ref.Lo, mark.Ref.Hi
			if err := writeRow(chain, "far_direct_calibration", mark.ID, mark.Raw, 0, &lo, &hi); err != nil {
				return err
			}
		}
	}
	out.Flush()
	return out.Error()
}
