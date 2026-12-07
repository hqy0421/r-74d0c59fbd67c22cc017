package exchange

import (
	"relayclock/internal/clock"
	"relayclock/internal/domain"
)

// Dispute is the boundary-level annotation for a signal whose two time
// conversions (via the bridging camera and the far camera's own marks)
// yield mutually incompatible intervals.
type Dispute struct {
	Code          string         `json:"code"`
	Label         string         `json:"label,omitempty"`
	Lane          string         `json:"lane"`
	Leg           int            `json:"leg"`
	Where         string         `json:"where"`
	Signal        string         `json:"signal"`
	ChainID       string         `json:"chain_id,omitempty"`
	FarSource     string         `json:"far_source,omitempty"`
	NearSource    string         `json:"near_source,omitempty"`
	ChainTime     *domain.Bounds `json:"chain_time_ms,omitempty"`
	DirectTime    *domain.Bounds `json:"direct_time_ms,omitempty"`
	ChainMarkIDs  []string       `json:"chain_mark_ids,omitempty"`
	NearMarkIDs   []string       `json:"near_mark_ids,omitempty"`
	DirectMarkIDs []string       `json:"direct_mark_ids,omitempty"`
	Reason        string         `json:"reason,omitempty"`
}

// attachDisputes copies signal-level disputes onto every boundary pick that
// lists the disputed signal as a candidate. The chain projection still feeds
// the normal picks; the dispute is an annotation, not a suppression.
func attachDisputes(r *Replay) {
	bySignal := make(map[string]clock.Dispute)
	for _, o := range r.Observations {
		if o.Dispute != nil {
			bySignal[o.Signal.ID] = *o.Dispute
		}
	}
	if len(bySignal) == 0 {
		return
	}
	for i := range r.Boundaries {
		b := &r.Boundaries[i]
		collect := func(pick *Pick, where string) {
			if pick == nil {
				return
			}
			for _, id := range pick.Candidates {
				d, ok := bySignal[id]
				if !ok {
					continue
				}
				b.Disputes = append(b.Disputes, Dispute{
					Code:          d.Code,
					Label:         d.Label,
					Lane:          b.Lane,
					Leg:           b.Leg,
					Where:         where,
					Signal:        id,
					ChainID:       d.ChainID,
					FarSource:     d.FarSource,
					NearSource:    d.NearSource,
					ChainTime:     d.ChainTime,
					DirectTime:    d.DirectTime,
					ChainMarkIDs:  d.ChainMarkIDs,
					NearMarkIDs:   d.NearMarkIDs,
					DirectMarkIDs: d.DirectMarkIDs,
					Reason:        d.Reason,
				})
			}
		}
		collect(&b.Touch, "touch")
		if b.Leave != nil {
			collect(b.Leave, "leave")
		}
		if len(b.Disputes) > 0 {
			b.Disputed = true
			first := b.Disputes[0]
			b.Dispute = &first
		}
	}
}

// FlatDisputes returns all boundary disputes in boundary order.
func FlatDisputes(r Replay) []Dispute {
	out := make([]Dispute, 0)
	for _, b := range r.Boundaries {
		out = append(out, b.Disputes...)
	}
	return out
}
