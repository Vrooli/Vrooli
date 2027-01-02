package strategy

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

// Rule is deliberately closed. New observers may supply new signals without
// adding a program interpreter or authorizing a new side effect.
type Rule struct {
	Signal string `json:"signal"`
	When   string `json:"when"`
	Action string `json:"action"`
}

func (r *Rule) UnmarshalJSON(b []byte) error {
	type plain Rule
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode((*plain)(r))
}
func (r Rule) matches(signal, state string) bool { return r.Signal == signal && r.When == state }

type Probe struct {
	Name   string `json:"name"`
	Signal string `json:"signal"`
	State  string `json:"state"`
	Expect bool   `json:"expect"`
	Actual bool   `json:"actual"`
}
type Replay struct {
	Rule Rule    `json:"rule"`
	Rows []Probe `json:"rows"`
	OK   bool    `json:"ok"`
}

func Test(r Rule, probes []Probe) (Replay, error) {
	r.Action = strings.TrimSpace(r.Action)
	if !validSignal(r.Signal) || r.When != "fail" && r.When != "pass" || r.Action == "" || len([]rune(r.Action)) > 170 {
		return Replay{}, errors.New("choose a valid signal, pass or fail, and a private investigation under 171 characters")
	}
	out := Replay{Rule: r, OK: true}
	if len(probes) == 0 {
		for _, s := range []string{"fail", "pass", "unknown", "stale", "conflict"} {
			probes = append(probes, Probe{Name: "Observation · " + s, Signal: r.Signal, State: s, Expect: s == r.When})
		}
		probes = append(probes, Probe{Name: "Unrelated check", Signal: "other_" + r.Signal, State: r.When})
	}
	var positive, negative bool
	for _, p := range probes {
		p.Actual = r.matches(p.Signal, p.State)
		if p.Expect {
			positive = true
		} else {
			negative = true
		}
		if p.Actual != p.Expect {
			out.OK = false
		}
		out.Rows = append(out.Rows, p)
	}
	out.OK = out.OK && positive && negative
	return out, nil
}
