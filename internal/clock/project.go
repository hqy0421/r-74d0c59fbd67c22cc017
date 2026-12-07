package clock

import (
	"math/big"
	"sort"

	"relayclock/internal/domain"
)

type Observation struct {
	Signal     domain.Signal  `json:"signal"`
	Time       *domain.Bounds `json:"time,omitempty"`
	Marks      []string       `json:"marks,omitempty"`
	Status     string         `json:"status"`
	Conversion *Conversion    `json:"conversion,omitempty"`
	Dispute    *Dispute       `json:"dispute,omitempty"`
}

type Model struct {
	sources    map[string]domain.Source
	marks      map[string][]domain.Mark
	chains     []domain.Chain
	chainByFar map[string]domain.Chain
}

// New uses a validated trial and keeps the original signal coordinates intact.
func New(t domain.Trial) Model {
	m := Model{
		sources:    make(map[string]domain.Source),
		marks:      make(map[string][]domain.Mark),
		chainByFar: make(map[string]domain.Chain),
	}
	for _, src := range t.Sources {
		m.sources[src.ID] = src
	}
	for _, mark := range t.Marks {
		m.marks[mark.Source] = append(m.marks[mark.Source], mark)
	}
	for _, pair := range m.marks {
		if len(pair) == 2 && pair[0].Raw > pair[1].Raw {
			pair[0], pair[1] = pair[1], pair[0]
		}
	}
	for _, chain := range t.Chains {
		chain.Marks = append([]domain.ChainMark(nil), chain.Marks...)
		sort.Slice(chain.Marks, func(i, j int) bool { return chain.Marks[i].FarRaw < chain.Marks[j].FarRaw })
		m.chains = append(m.chains, chain)
		m.chainByFar[chain.Far] = chain
	}
	sort.Slice(m.chains, func(i, j int) bool { return m.chains[i].ID < m.chains[j].ID })
	return m
}

func (m Model) Project(signal domain.Signal) Observation {
	source := m.sources[signal.Source]
	rawLo, rawHi := signal.Raw-source.RawRadius, signal.Raw+source.RawRadius
	o := Observation{Signal: signal}
	if source.Kind == domain.Timer {
		// The timer is already in reference milliseconds.
		o.Time = &domain.Bounds{Lo: rawLo, Hi: rawHi}
		o.Status = "mapped"
		return o
	}
	if chain, ok := m.chainByFar[signal.Source]; ok {
		return m.projectChain(o, signal, chain, rawLo, rawHi)
	}
	pair := m.marks[signal.Source]
	for _, mark := range pair {
		o.Marks = append(o.Marks, mark.ID)
	}
	o.Time, o.Status = calibrate(pair, rawLo, rawHi)
	return o
}

// calibrate propagates a native uncertainty interval through exactly two
// ordered anchors. The low endpoint follows the anchors' low reference line
// and floors; the high endpoint follows the high reference line and rounds
// outward (up when fractional). It returns nil time with a status reason
// when the anchors are missing or the interval is not fully covered.
func calibrate(marks []domain.Mark, rawLo, rawHi int64) (*domain.Bounds, string) {
	if len(marks) != 2 {
		return nil, "uncalibrated"
	}
	a, b := marks[0], marks[1]
	if rawLo < a.Raw || rawHi > b.Raw {
		return nil, "outside_calibration"
	}
	width := b.Raw - a.Raw
	return &domain.Bounds{
		Lo: interpolate(a.Ref.Lo, b.Ref.Lo, rawLo-a.Raw, width, false),
		Hi: interpolate(a.Ref.Hi, b.Ref.Hi, rawHi-a.Raw, width, true),
	}, "mapped"
}

// All terms are nonnegative. Using a wide numerator avoids overflow even
// when the native clock and the reference clock are both near their limits.
func interpolate(first, last, offset, width int64, roundUp bool) int64 {
	numerator := new(big.Int).Mul(big.NewInt(last-first), big.NewInt(offset))
	var quotient, remainder big.Int
	quotient.QuoRem(numerator, big.NewInt(width), &remainder)
	result := first + quotient.Int64()
	if roundUp && remainder.Sign() != 0 {
		result++
	}
	return result
}
