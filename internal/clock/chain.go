package clock

import (
	"relayclock/internal/domain"
)

// MarkRecord is the normalized, queryable form of one original marker that
// participated in a conversion segment. PairedRaw carries the coordinate on
// the other camera for an overlap-flash mark.
type MarkRecord struct {
	ID        string         `json:"id"`
	Source    string         `json:"source,omitempty"`
	Raw       int64          `json:"raw"`
	PairedRaw int64          `json:"paired_raw,omitempty"`
	Reference *domain.Bounds `json:"reference,omitempty"`
}

// MarkGroup is one of the two marker groups behind a chain conversion:
// the paired overlap flashes (far<->near) or the near camera's direct
// reference calibration (near<->reference clock).
type MarkGroup struct {
	Role   string       `json:"role"`
	Stage  string       `json:"stage"`
	Source string       `json:"source,omitempty"`
	Marks  []MarkRecord `json:"marks"`
}

// HopTrace describes one of the two conversion segments and its coverage.
type HopTrace struct {
	Leg     string         `json:"leg"`
	From    string         `json:"from_source"`
	To      string         `json:"to_source"`
	MarkIDs []string       `json:"mark_ids"`
	Input   *domain.Bounds `json:"input_native,omitempty"`
	Output  *domain.Bounds `json:"output_native,omitempty"`
	Covered bool           `json:"covered"`
	Status  string         `json:"status"`
}

// DirectCheck is the independent far-camera-to-reference projection when the
// far source carries its own ordinary marks.
type DirectCheck struct {
	Status     string         `json:"status"`
	Time       *domain.Bounds `json:"time,omitempty"`
	MarkIDs    []string       `json:"mark_ids"`
	Compatible bool           `json:"compatible"`
}

// Conversion is the full two-segment provenance attached to a chained signal.
type Conversion struct {
	ChainID string       `json:"chain_id"`
	Far     string       `json:"far_source"`
	Near    string       `json:"near_source"`
	Hops    []HopTrace   `json:"hops"`
	Groups  []MarkGroup  `json:"mark_groups"`
	Direct  *DirectCheck `json:"direct,omitempty"`
}

// Dispute marks a chained signal whose via-near interval and the far
// camera's own direct calibration give mutually incompatible times.
type Dispute struct {
	Code          string         `json:"code"`
	Label         string         `json:"label"`
	ChainID       string         `json:"chain_id"`
	FarSource     string         `json:"far_source"`
	NearSource    string         `json:"near_source"`
	Signal        string         `json:"signal"`
	ChainTime     *domain.Bounds `json:"chain_time_ms"`
	DirectTime    *domain.Bounds `json:"direct_time_ms"`
	ChainMarkIDs  []string       `json:"chain_mark_ids"`
	NearMarkIDs   []string       `json:"near_mark_ids"`
	DirectMarkIDs []string       `json:"direct_mark_ids"`
	Reason        string         `json:"reason"`
}

const DisputeCodeTimeSync = "time_sync_dispute"
const DisputeLabel = "对时争议"

// ChainView is the queryable description of one conversion chain together
// with both groups of original markers.
type ChainView struct {
	ID             string             `json:"id"`
	Far            string             `json:"far_source"`
	Near           string             `json:"near_source"`
	Marks          []domain.ChainMark `json:"marks"`
	NearMarks      []domain.Mark      `json:"near_marks"`
	FarDirectMarks []domain.Mark      `json:"far_direct_marks,omitempty"`
	MarkGroups     []MarkGroup        `json:"mark_groups"`
}

// ChainViews returns every chain in stable ID order with its two conversion
// marker groups and, when present, the far camera's direct marks used for
// the dispute cross-check.
func (m Model) ChainViews() []ChainView {
	views := make([]ChainView, 0, len(m.chains))
	for _, chain := range m.chains {
		nearMarks := append([]domain.Mark(nil), m.marks[chain.Near]...)
		farMarks := append([]domain.Mark(nil), m.marks[chain.Far]...)
		view := ChainView{
			ID:             chain.ID,
			Far:            chain.Far,
			Near:           chain.Near,
			Marks:          append([]domain.ChainMark(nil), chain.Marks...),
			NearMarks:      nearMarks,
			FarDirectMarks: farMarks,
			MarkGroups:     chainGroups(chain, nearMarks),
		}
		if view.NearMarks == nil {
			view.NearMarks = []domain.Mark{}
		}
		views = append(views, view)
	}
	return views
}

func chainGroups(chain domain.Chain, nearMarks []domain.Mark) []MarkGroup {
	groupOne := MarkGroup{
		Role:   "overlap_flash_pair",
		Stage:  "far_to_near",
		Source: chain.Far,
		Marks:  make([]MarkRecord, 0, len(chain.Marks)),
	}
	for _, mark := range chain.Marks {
		groupOne.Marks = append(groupOne.Marks, MarkRecord{
			ID: mark.ID, Source: chain.Far, Raw: mark.FarRaw, PairedRaw: mark.NearRaw,
		})
	}
	groupTwo := MarkGroup{
		Role:   "near_reference_calibration",
		Stage:  "near_to_reference",
		Source: chain.Near,
		Marks:  make([]MarkRecord, 0, len(nearMarks)),
	}
	for _, mark := range nearMarks {
		ref := mark.Ref
		groupTwo.Marks = append(groupTwo.Marks, MarkRecord{
			ID: mark.ID, Source: chain.Near, Raw: mark.Raw, Reference: &ref,
		})
	}
	return []MarkGroup{groupOne, groupTwo}
}

func chainMarkIDs(marks []domain.ChainMark) []string {
	ids := make([]string, 0, len(marks))
	for _, mark := range marks {
		ids = append(ids, mark.ID)
	}
	return ids
}

func markIDs(marks []domain.Mark) []string {
	ids := make([]string, 0, len(marks))
	for _, mark := range marks {
		ids = append(ids, mark.ID)
	}
	return ids
}

// projectChain converts a far-camera signal through the two bounded
// segments. The chained reference interval is returned as the observation
// time only when both segments are backed by their two markers and the
// propagated interval is fully covered at each segment.
func (m Model) projectChain(o Observation, signal domain.Signal, chain domain.Chain, farLo, farHi int64) Observation {
	conversion := &Conversion{
		ChainID: chain.ID,
		Far:     chain.Far,
		Near:    chain.Near,
		Hops:    make([]HopTrace, 0, 2),
		Groups:  chainGroups(chain, m.marks[chain.Near]),
	}

	// Segment 1: far native frames -> near native frames. The paired near
	// coordinates are point reference anchors for the bounded linear map.
	linkAnchors := make([]domain.Mark, 0, len(chain.Marks))
	for _, mark := range chain.Marks {
		o.Marks = append(o.Marks, mark.ID)
		linkAnchors = append(linkAnchors, domain.Mark{
			ID:     mark.ID,
			Source: chain.Far,
			Raw:    mark.FarRaw,
			Ref:    domain.Bounds{Lo: mark.NearRaw, Hi: mark.NearRaw},
		})
	}
	hopOne := HopTrace{
		Leg:     "far_to_near",
		From:    chain.Far,
		To:      chain.Near,
		MarkIDs: chainMarkIDs(chain.Marks),
		Input:   &domain.Bounds{Lo: farLo, Hi: farHi},
	}
	nearInterval, statusOne := calibrate(linkAnchors, farLo, farHi)
	hopOne.Output = nearInterval
	hopOne.Status = statusOne
	hopOne.Covered = statusOne == "mapped"
	conversion.Hops = append(conversion.Hops, hopOne)

	// Segment 2: near native frames -> reference milliseconds via the near
	// camera's own two calibration marks.
	nearMarks := m.marks[chain.Near]
	for _, mark := range nearMarks {
		o.Marks = append(o.Marks, mark.ID)
	}
	hopTwo := HopTrace{
		Leg:     "near_to_reference",
		From:    chain.Near,
		To:      "reference",
		MarkIDs: markIDs(nearMarks),
	}
	statusTwo := "uncalibrated"
	var reference *domain.Bounds
	if nearInterval != nil {
		reference, statusTwo = calibrate(nearMarks, nearInterval.Lo, nearInterval.Hi)
	}
	hopTwo.Input = nearInterval
	hopTwo.Output = reference
	hopTwo.Status = statusTwo
	hopTwo.Covered = statusTwo == "mapped"
	conversion.Hops = append(conversion.Hops, hopTwo)

	if statusOne == "mapped" && statusTwo == "mapped" {
		o.Time = reference
		o.Status = "mapped"
	} else {
		o.Time = nil
		// Report the first segment that could not support the interval.
		o.Status = statusOne
		if statusOne == "mapped" {
			o.Status = statusTwo
		}
	}

	// Optional independent direct calibration on the far camera. When both
	// routes produce intervals that do not overlap, record a time-sync
	// dispute on the signal; segmentation still uses the chain result.
	if directMarks := m.marks[chain.Far]; len(directMarks) == 2 {
		directTime, directStatus := calibrate(directMarks, farLo, farHi)
		check := &DirectCheck{Status: directStatus, Time: directTime, MarkIDs: markIDs(directMarks)}
		if directStatus == "mapped" && o.Time != nil && directTime != nil {
			check.Compatible = intervalsOverlap(*o.Time, *directTime)
			if !check.Compatible {
				o.Dispute = &Dispute{
					Code:          DisputeCodeTimeSync,
					Label:         DisputeLabel,
					ChainID:       chain.ID,
					FarSource:     chain.Far,
					NearSource:    chain.Near,
					Signal:        signal.ID,
					ChainTime:     o.Time,
					DirectTime:    directTime,
					ChainMarkIDs:  chainMarkIDs(chain.Marks),
					NearMarkIDs:   markIDs(nearMarks),
					DirectMarkIDs: check.MarkIDs,
					Reason:        "the via-near conversion and the far camera direct marks yield disjoint reference intervals",
				}
			}
		}
		conversion.Direct = check
	}

	o.Conversion = conversion
	return o
}

// intervalsOverlap reports whether two closed uncertainty intervals share at
// least one instant (endpoint touching counts as compatible).
func intervalsOverlap(a, b domain.Bounds) bool {
	return !(a.Hi < b.Lo || b.Hi < a.Lo)
}
