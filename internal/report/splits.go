package report

import (
	"encoding/csv"
	"io"
	"strconv"

	"relayclock/internal/domain"
	"relayclock/internal/exchange"
)

type Measurement struct {
	Status string         `json:"status"`
	Time   *domain.Bounds `json:"duration,omitempty"`
	From   exchange.Pick  `json:"from"`
	To     exchange.Pick  `json:"to"`
}

type Split struct {
	Lane     string             `json:"lane"`
	Leg      int                `json:"leg"`
	Swim     Measurement        `json:"swim"`
	Exchange *Measurement       `json:"exchange,omitempty"`
	Disputed bool               `json:"disputed,omitempty"`
	Dispute  *exchange.Dispute  `json:"dispute,omitempty"`
	Disputes []exchange.Dispute `json:"disputes,omitempty"`
}

type Review struct {
	Replay exchange.Replay `json:"replay"`
	Splits []Split         `json:"splits"`
}

func Assemble(replay exchange.Replay) Review {
	result := Review{Replay: replay, Splits: make([]Split, 0, len(replay.Boundaries))}
	times := make(map[string]*domain.Bounds)
	for _, observation := range replay.Observations {
		times[observation.Signal.ID] = observation.Time
	}
	starts := make(map[string]exchange.Pick)
	for _, b := range replay.Boundaries {
		from, ok := starts[b.Lane]
		if !ok {
			from = replay.Start
		}
		split := Split{
			Lane: b.Lane, Leg: b.Leg,
			Swim: difference(times, from, b.Touch, false),
		}
		if b.Leave != nil {
			gap := difference(times, b.Touch, *b.Leave, true)
			split.Exchange = &gap
			starts[b.Lane] = *b.Leave
		}
		result.Splits = append(result.Splits, split)
	}
	annotateDisputes(&result)
	return result
}

// annotateDisputes marks every split measurement that uses a disputed
// endpoint. A disputed handoff departure annotates both the exchange that
// ends at it and the next leg's swim that starts from it.
func annotateDisputes(result *Review) {
	bySignal := make(map[string][]exchange.Dispute)
	for _, b := range result.Replay.Boundaries {
		for _, d := range b.Disputes {
			bySignal[d.Signal] = append(bySignal[d.Signal], d)
		}
	}
	if len(bySignal) == 0 {
		return
	}
	for i := range result.Splits {
		split := &result.Splits[i]
		endpoints := []string{split.Swim.From.Signal, split.Swim.To.Signal}
		if split.Exchange != nil {
			endpoints = append(endpoints, split.Exchange.From.Signal, split.Exchange.To.Signal)
		}
		seen := make(map[string]bool)
		for _, id := range endpoints {
			for _, d := range bySignal[id] {
				key := d.Code + "|" + d.Signal + "|" + strconv.Itoa(d.Leg) + "|" + d.Where
				if seen[key] {
					continue
				}
				seen[key] = true
				split.Disputes = append(split.Disputes, d)
			}
		}
		if len(split.Disputes) > 0 {
			split.Disputed = true
			first := split.Disputes[0]
			split.Dispute = &first
		}
	}
}

func difference(times map[string]*domain.Bounds, from, to exchange.Pick, signed bool) Measurement {
	m := Measurement{Status: "unresolved", From: from, To: to}
	a, b := times[from.Signal], times[to.Signal]
	if a == nil || b == nil {
		return m
	}
	lo, hi := b.Lo-a.Hi, b.Hi-a.Lo
	m.Status = "bounded"
	if !signed && hi < 0 {
		m.Status = "order_conflict"
		return m
	}
	if !signed && lo < 0 {
		m.Status = "order_uncertain"
		lo = 0
	}
	m.Time = &domain.Bounds{Lo: lo, Hi: hi}
	return m
}

func WriteCSV(w io.Writer, review Review) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"trial", "revision", "lane", "leg", "kind", "status", "lower_ms", "upper_ms",
		"from_status", "from_signal", "to_status", "to_signal",
	}); err != nil {
		return err
	}
	for _, split := range review.Splits {
		write := func(kind string, m Measurement) error {
			lo, hi := "", ""
			if m.Time != nil {
				lo = strconv.FormatInt(m.Time.Lo, 10)
				hi = strconv.FormatInt(m.Time.Hi, 10)
			}
			return out.Write([]string{
				review.Replay.Trial, strconv.FormatUint(review.Replay.Revision, 10),
				split.Lane, strconv.Itoa(split.Leg), kind, m.Status, lo, hi,
				m.From.Status, m.From.Signal, m.To.Status, m.To.Signal,
			})
		}
		if err := write("swim", split.Swim); err != nil {
			return err
		}
		if split.Exchange != nil {
			if err := write("exchange", *split.Exchange); err != nil {
				return err
			}
		}
	}
	out.Flush()
	return out.Error()
}
