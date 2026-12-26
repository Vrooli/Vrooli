package safety

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// Facts are observations. Missing and unrecognised values match every
// restriction on that fact but can never establish a finding.
type (
	Facts map[string]string
	Part  struct {
		Kind  string `json:"kind"`
		Facts Facts  `json:"facts"`
	}
)

type Reason struct {
	ID      string   `json:"id"`
	Level   int      `json:"level"`
	Floor   bool     `json:"floor"`
	Missing []string `json:"missing"`
	Why     string   `json:"why"`
	Ways    []string `json:"ways"`
}
type Answer struct {
	Cover   bool     `json:"cover,omitempty"`
	Private bool     `json:"private,omitempty"`
	ID      string   `json:"id,omitempty"`
	Verdict string   `json:"verdict"`
	Because []Reason `json:"because"`
	Must    []string `json:"must"`
}

func (a Answer) Err() error {
	if a.Verdict == "allow" {
		return nil
	}
	if len(a.Because) == 0 {
		return fmt.Errorf("no permission decision")
	}
	r := a.Because[0]
	return fmt.Errorf("%s (%s): %s", a.Verdict, r.ID, r.Why)
}

type rule struct {
	ID         string
	Floor      bool
	When       map[string][]string
	Then, Why  string
	Ways, Must []string
}
type ruleSet struct {
	Facts, Parts map[string][]string
	Stages       map[string]struct{ Needs, Measured []string }
	Duties       map[string]struct {
		OnlyWhenCertain bool `json:"only_when_certain"`
	}
	Unsure struct {
		Why  string
		Ways []string
	}
	Rules []rule
	Yes   map[string]struct{ By []string }
}

//go:embed rules.json
var rulesJSON []byte

func RulesJSON() []byte { return slices.Clone(rulesJSON) }

var (
	levels     = []string{"allow", "ask", "refuse"}
	policyRows = func() ruleSet {
		var set ruleSet
		if err := json.Unmarshal(rulesJSON, &set); err != nil {
			panic(err)
		}
		for _, row := range set.Rules {
			if slices.Index(levels, row.Then) < 0 || row.Floor && row.Then != "refuse" {
				panic("invalid decision " + row.ID)
			}
			for k, vs := range row.When {
				for _, v := range vs {
					if !slices.Contains(set.Facts[k], v) {
						panic("invalid rule condition " + row.ID + ": " + k)
					}
				}
			}
		}
		return set
	}()
)

// match distinguishes an excluded row (nil) from an exact match (empty).
// Unknown inputs keep the restriction but cannot establish a finding.
func (r rule) match(f Facts) []string {
	missing := []string{}
	for k, want := range r.When {
		if !slices.Contains(policyRows.Facts[k], f[k]) {
			missing = append(missing, k)
		} else if !slices.Contains(want, f[k]) {
			return nil
		}
	}
	slices.Sort(missing)
	return missing
}

// Denials outrank questions. Among equal decisions prefer floors, then
// reasons supported by more of the available facts.
func compareReason(x, y Reason) int {
	if x.Level != y.Level {
		return y.Level - x.Level
	}
	if x.Floor != y.Floor {
		if x.Floor {
			return -1
		}
		return 1
	}
	return len(x.Missing) - len(y.Missing)
}

func Decide(f Facts) Answer {
	a := Answer{Verdict: "allow", Because: []Reason{}, Must: []string{}}
	for _, r := range policyRows.Rules {
		missing := r.match(f)
		if missing == nil {
			continue
		}
		for _, duty := range r.Must {
			if len(missing) == 0 || !policyRows.Duties[duty].OnlyWhenCertain {
				a.Must = addUnique(a.Must, duty)
			}
		}
		if r.Then == "allow" {
			continue
		}
		reason := Reason{r.ID, slices.Index(levels, r.Then), r.Floor, missing, r.Why, r.Ways}
		if len(missing) > 0 {
			reason.Why, reason.Ways = policyRows.Unsure.Why, policyRows.Unsure.Ways
		}
		a.Because = append(a.Because, reason)
	}
	slices.SortStableFunc(a.Because, compareReason)
	if len(a.Because) > 0 {
		a.Verdict = levels[a.Because[0].Level]
	}
	return a
}

// The rule table orders each scale from the least to the most restrictive.
// A new reading can tighten settings, observations and agreements at release.
func (dst Facts) restrict(src Facts, keys ...string) {
	for _, k := range keys {
		scale := policyRows.Facts[k]
		if slices.Index(scale, src[k]) > slices.Index(scale, dst[k]) {
			dst[k] = src[k]
		}
	}
}

var partDefaults = func() Facts {
	defaults := Facts{}
	for _, keys := range policyRows.Parts {
		for _, k := range keys {
			defaults[k] = policyRows.Facts[k][0]
		}
	}
	return defaults
}()

// Derive visits each input once. Losing an observation is permanent for
// this decision. Later parents cannot fill the gap. Only measured results
// supply the new picture's visual observations.
func Derive(stage string, parts ...Part) Facts {
	at, ok := policyRows.Stages[stage]
	if !ok {
		return Facts{}
	}
	out := maps.Clone(partDefaults)
	out["stage"] = stage
	held := map[string]bool{}
	for _, p := range parts {
		keys, ok := policyRows.Parts[p.Kind]
		if !ok {
			return Facts{}
		}
		held[p.Kind] = true
		out.addPart(p, keys, at.Measured)
	}
	for _, need := range at.Needs {
		if !held[need] {
			for _, k := range policyRows.Parts[need] {
				delete(out, k)
			}
		}
	}
	return out
}

func (dst Facts) addPart(p Part, keys, measured []string) {
	for _, k := range keys {
		if slices.Contains(measured, k) != (p.Kind == "result") {
			continue
		}
		if !slices.Contains(policyRows.Facts[k], p.Facts[k]) {
			delete(dst, k)
		} else if _, known := dst[k]; known {
			dst.restrict(p.Facts, k)
		}
	}
}

// ShowCover projects the same kept-picture rows for job and library views.
// Older originals have no model. A missing classification still fails closed.
func ShowCover(picture map[string]string) bool {
	f := Facts{"act": "show", "stage": "kept", "picture.private": picture["picture.private"], "picture.sexual": picture["picture.sexual"], "model.adult": picture["model.adult"]}
	if f["model.adult"] == "" {
		f["model.adult"] = "no"
	}
	return slices.Contains(Decide(f).Must, "cover")
}

// CoverReasons preserves per-variation feedback attribution. Ask each
// independent fact for its contribution to the kept-picture cover duty.
func CoverReasons(classifier, model bool) []string {
	var reasons []string
	if ShowCover(Facts{"picture.sexual": yes(classifier), "picture.private": "no", "model.adult": "no"}) {
		reasons = append(reasons, "classifier")
	}
	if ShowCover(Facts{"picture.sexual": "no", "picture.private": "no", "model.adult": yes(model)}) {
		reasons = append(reasons, "model")
	}
	return reasons
}
