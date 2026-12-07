package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
)

const MaxCoordinate int64 = 1_000_000_000_000

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
var ErrInvalid = errors.New("invalid trial data")

type SourceKind string

const (
	Timer SourceKind = "timer"
	Pad   SourceKind = "pad"
	Video SourceKind = "video"
)

type EventKind string

const (
	Start EventKind = "start"
	Touch EventKind = "touch"
	Leave EventKind = "leave"
)

type Bounds struct {
	Lo int64 `json:"lo_ms"`
	Hi int64 `json:"hi_ms"`
}

type Source struct {
	ID        string     `json:"id"`
	Kind      SourceKind `json:"kind"`
	RawRadius int64      `json:"raw_radius"`
}

type Mark struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Raw    int64  `json:"raw"`
	Ref    Bounds `json:"reference"`
}

// ChainMark is one overlap flash recorded by both cameras of a conversion
// chain. FarRaw is the flash frame on the remote (far) camera and NearRaw is
// the same flash frame on the bridging (near) camera.
type ChainMark struct {
	ID      string `json:"id"`
	FarRaw  int64  `json:"far_raw"`
	NearRaw int64  `json:"near_raw"`
}

// Chain is a two-segment time conversion for one far video source. The far
// camera is mapped onto the near camera's native timeline through the two
// overlap flashes in Marks; the near camera is then mapped onto reference
// milliseconds through its own two ordinary Marks.
type Chain struct {
	ID    string      `json:"id"`
	Far   string      `json:"far_source"`
	Near  string      `json:"near_source"`
	Marks []ChainMark `json:"marks"`
}

type Signal struct {
	ID     string    `json:"id"`
	Source string    `json:"source"`
	Lane   string    `json:"lane,omitempty"`
	Kind   EventKind `json:"kind"`
	Raw    int64     `json:"raw"`
}

type Window struct {
	From int64 `json:"from_ms"`
	To   int64 `json:"to_ms"`
}

type Lane struct {
	ID      string   `json:"id"`
	Windows []Window `json:"windows"`
}

type Trial struct {
	ID       string   `json:"id"`
	Revision uint64   `json:"revision,omitempty"`
	Sources  []Source `json:"sources"`
	Lanes    []Lane   `json:"lanes"`
	Marks    []Mark   `json:"marks"`
	Signals  []Signal `json:"signals"`
	Chains   []Chain  `json:"chains,omitempty"`

	// Compatibility aliases for the chain array accepted on input only. They
	// are folded into Chains by NormalizeChains before a trial is stored or
	// answered, so every emitted snapshot uses the canonical shape.
	Links       []Chain `json:"links,omitempty"`
	Conversions []Chain `json:"conversions,omitempty"`
	CameraLinks []Chain `json:"camera_links,omitempty"`
}

// NormalizeChains folds the accepted input aliases into the canonical Chains
// field and clears the aliases. It is safe to call on a value receiver's
// address; the store calls it on its writable trial copy.
func (t *Trial) NormalizeChains() {
	if len(t.Chains) == 0 {
		for _, alias := range [][]Chain{t.Links, t.Conversions, t.CameraLinks} {
			if len(alias) > 0 {
				t.Chains = alias
				break
			}
		}
	}
	t.Links = nil
	t.Conversions = nil
	t.CameraLinks = nil
}

func ValidID(id string) bool {
	return identifier.MatchString(id)
}

func invalid(message string, v ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(message, v...))
}

func coordinate(n int64) bool { return n >= 0 && n <= MaxCoordinate }

func (t Trial) Validate() error {
	if !ValidID(t.ID) {
		return invalid("bad trial id")
	}
	if len(t.Sources) < 1 || len(t.Sources) > 32 || len(t.Lanes) < 1 || len(t.Lanes) > 32 ||
		len(t.Signals) > 10_000 || len(t.Marks) > 64 || len(t.Chains) > 16 {
		return invalid("source, lane, signal, mark or chain count out of range")
	}
	sources := make(map[string]SourceKind)
	timerCount := 0
	for _, source := range t.Sources {
		if sources[source.ID] != "" || !ValidID(source.ID) || source.RawRadius < 0 || source.RawRadius > 1000 {
			return invalid("bad or duplicate source %q", source.ID)
		}
		switch source.Kind {
		case Timer:
			timerCount++
		case Pad, Video:
		default:
			return invalid("unknown source kind %q", source.Kind)
		}
		sources[source.ID] = source.Kind
	}
	if timerCount != 1 {
		return invalid("a trial needs exactly one reference timer")
	}
	lanes := make(map[string]bool)
	for _, lane := range t.Lanes {
		if lanes[lane.ID] || !ValidID(lane.ID) || len(lane.Windows) == 0 || len(lane.Windows) > 16 {
			return invalid("bad lane %q", lane.ID)
		}
		lanes[lane.ID] = true
		for i, win := range lane.Windows {
			if !coordinate(win.From) || !coordinate(win.To) || win.To <= win.From ||
				(i > 0 && lane.Windows[i-1].To > win.From) {
				return invalid("lane %s: windows must be ordered and disjoint", lane.ID)
			}
		}
	}
	if err := validateMarks(t.Marks, sources); err != nil {
		return err
	}
	if err := validateChains(t.Chains, t.Marks, sources); err != nil {
		return err
	}
	seen := make(map[string]bool)
	for _, sig := range t.Signals {
		if !ValidID(sig.ID) || seen[sig.ID] || !coordinate(sig.Raw) {
			return invalid("bad or duplicate signal %q", sig.ID)
		}
		seen[sig.ID] = true
		kind := sources[sig.Source]
		switch {
		case sig.Kind == Start && kind == Timer && sig.Lane == "":
		case sig.Kind == Touch && kind == Pad && lanes[sig.Lane]:
		case sig.Kind == Leave && kind == Video && lanes[sig.Lane]:
		default:
			return invalid("signal %s: source, event kind or lane disagree", sig.ID)
		}
	}
	return nil
}

func validateMarks(marks []Mark, sources map[string]SourceKind) error {
	bySource := make(map[string][]Mark)
	seen := make(map[string]bool)
	for _, mark := range marks {
		kind := sources[mark.Source]
		if !ValidID(mark.ID) || seen[mark.ID] || (kind != Pad && kind != Video) ||
			!coordinate(mark.Raw) || !coordinate(mark.Ref.Lo) || !coordinate(mark.Ref.Hi) || mark.Ref.Lo > mark.Ref.Hi {
			return invalid("bad or duplicate mark %q", mark.ID)
		}
		seen[mark.ID] = true
		bySource[mark.Source] = append(bySource[mark.Source], mark)
		if len(bySource[mark.Source]) > 2 {
			return invalid("source %s has more than two marks", mark.Source)
		}
	}
	for _, pair := range bySource {
		if len(pair) != 2 {
			continue
		}
		a, b := pair[0], pair[1]
		if b.Raw < a.Raw {
			a, b = b, a
		}
		if a.Raw == b.Raw || a.Ref.Hi >= b.Ref.Lo {
			return invalid("source %s has unordered calibration endpoints", a.Source)
		}
	}
	return nil
}

func validateChains(chains []Chain, marks []Mark, sources map[string]SourceKind) error {
	seenChain := make(map[string]bool)
	seenMark := make(map[string]bool)
	for _, mark := range marks {
		seenMark[mark.ID] = true
	}
	farUsed := make(map[string]string)
	for _, chain := range chains {
		if !ValidID(chain.ID) || seenChain[chain.ID] {
			return invalid("bad or duplicate chain %q", chain.ID)
		}
		seenChain[chain.ID] = true
		farKind, farOK := sources[chain.Far]
		nearKind, nearOK := sources[chain.Near]
		if !farOK || !nearOK {
			return invalid("chain %s references an unknown camera source", chain.ID)
		}
		if farKind != Video || nearKind != Video {
			return invalid("chain %s must link two video sources", chain.ID)
		}
		if chain.Far == chain.Near {
			return invalid("chain %s must link distinct far and near cameras", chain.ID)
		}
		if owner, dup := farUsed[chain.Far]; dup {
			return invalid("far camera %s is used by chains %s and %s", chain.Far, owner, chain.ID)
		}
		farUsed[chain.Far] = chain.ID
		if len(chain.Marks) != 2 {
			return invalid("chain %s needs exactly two overlap flash marks", chain.ID)
		}
		type ordered struct{ far, near int64 }
		pairs := make([]ordered, 0, 2)
		for _, mark := range chain.Marks {
			if !ValidID(mark.ID) || seenMark[mark.ID] || seenChain[mark.ID] {
				return invalid("bad or duplicate chain mark %q in chain %s", mark.ID, chain.ID)
			}
			seenMark[mark.ID] = true
			if !coordinate(mark.FarRaw) || !coordinate(mark.NearRaw) {
				return invalid("chain mark %s coordinates out of range", mark.ID)
			}
			pairs = append(pairs, ordered{mark.FarRaw, mark.NearRaw})
		}
		if pairs[0].far > pairs[1].far {
			pairs[0], pairs[1] = pairs[1], pairs[0]
		}
		if pairs[0].far == pairs[1].far || pairs[0].near >= pairs[1].near {
			return invalid("chain %s has unordered overlap flash endpoints", chain.ID)
		}
	}
	return nil
}

// UnmarshalJSON accepts the canonical chain-mark keys as well as the common
// frame-coordinate aliases used by field exports and older fixtures.
func (m *ChainMark) UnmarshalJSON(data []byte) error {
	type alias struct {
		ID         string `json:"id"`
		MarkID     string `json:"mark_id"`
		FarRaw     *int64 `json:"far_raw"`
		FarFrame   *int64 `json:"far_frame"`
		RawFar     *int64 `json:"raw_far"`
		FarNative  *int64 `json:"far_native"`
		NearRaw    *int64 `json:"near_raw"`
		NearFrame  *int64 `json:"near_frame"`
		RawNear    *int64 `json:"raw_near"`
		NearNative *int64 `json:"near_native"`
	}
	var d alias
	if err := json.Unmarshal(data, &d); err != nil {
		return err
	}
	m.ID = firstNonEmpty(d.ID, d.MarkID)
	m.FarRaw = firstInt64(d.FarRaw, d.FarFrame, d.RawFar, d.FarNative)
	m.NearRaw = firstInt64(d.NearRaw, d.NearFrame, d.RawNear, d.NearNative)
	return nil
}

// UnmarshalJSON accepts the canonical chain keys plus a small set of aliases
// for the two camera roles and the paired-flash array.
func (c *Chain) UnmarshalJSON(data []byte) error {
	type alias struct {
		ID         string      `json:"id"`
		ChainID    string      `json:"chain_id"`
		FarSource  string      `json:"far_source"`
		Far        string      `json:"far"`
		FarCamera  string      `json:"far_camera"`
		Remote     string      `json:"remote_source"`
		NearSource string      `json:"near_source"`
		Near       string      `json:"near"`
		NearCamera string      `json:"near_camera"`
		Bridge     string      `json:"bridge_source"`
		Anchor     string      `json:"anchor_source"`
		Marks      []ChainMark `json:"marks"`
		FlashPairs []ChainMark `json:"flash_pairs"`
		LinkMarks  []ChainMark `json:"link_marks"`
	}
	var d alias
	if err := json.Unmarshal(data, &d); err != nil {
		return err
	}
	c.ID = firstNonEmpty(d.ID, d.ChainID)
	c.Far = firstNonEmpty(d.FarSource, d.Far, d.FarCamera, d.Remote)
	c.Near = firstNonEmpty(d.NearSource, d.Near, d.NearCamera, d.Bridge, d.Anchor)
	switch {
	case len(d.Marks) > 0:
		c.Marks = d.Marks
	case len(d.FlashPairs) > 0:
		c.Marks = d.FlashPairs
	case len(d.LinkMarks) > 0:
		c.Marks = d.LinkMarks
	default:
		c.Marks = nil
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func firstInt64(values ...*int64) int64 {
	for _, v := range values {
		if v != nil {
			return *v
		}
	}
	return 0
}
