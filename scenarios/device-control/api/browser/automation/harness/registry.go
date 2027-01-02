// Package harness describes clients that can operate through an already-owned
// Device Control browser session. Harness adapters are deliberately not session owners.
package harness

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

type Descriptor struct {
	ID               string   `json:"id"`
	Version          string   `json:"version"`
	Summary          string   `json:"summary"`
	ObservationModes []string `json:"observation_modes"`
	ActionVocabulary []string `json:"action_vocabulary"`
	EffectClasses    []string `json:"effect_classes"`
	ReplayFidelity   string   `json:"replay_fidelity"`
	InferenceRoles   []string `json:"inference_roles"`
	Upstream         string   `json:"upstream,omitempty"`
	PinnedVersion    string   `json:"pinned_version,omitempty"`
	Transport        string   `json:"transport"`
	Runtime          string   `json:"runtime,omitempty"`
	Cost             string   `json:"cost,omitempty"`
}

type Outcome string

const (
	OutcomeQualified   Outcome = "qualified"
	OutcomeUnsupported Outcome = "unsupported"
	OutcomeFailed      Outcome = "failed"
)

type Qualification struct {
	AdapterID string   `json:"adapter_id"`
	Outcome   Outcome  `json:"outcome"`
	CheckedAt string   `json:"checked_at,omitempty"`
	Evidence  []string `json:"evidence,omitempty"`
	Limits    []string `json:"limits,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// Registry is a snapshot of the adapters supported by this build. A descriptor
// has no browser authority. The owner supplies one read-only check at call time.
type Registry struct {
	entries map[string]Descriptor
}

func NewRegistry(adapters ...Descriptor) (*Registry, error) {
	r := &Registry{entries: make(map[string]Descriptor, len(adapters))}
	for _, d := range adapters {
		d.ID = strings.TrimSpace(d.ID)
		if d.ID == "" || strings.TrimSpace(d.Version) == "" || strings.TrimSpace(d.ReplayFidelity) == "" {
			return nil, errors.New("harness descriptor requires id, version, and replay fidelity")
		}
		if _, exists := r.entries[d.ID]; exists {
			return nil, fmt.Errorf("harness %q already registered", d.ID)
		}
		if (d.Upstream != "") != (d.PinnedVersion != "") {
			return nil, fmt.Errorf("harness %q upstream must be pinned", d.ID)
		}
		switch d.Transport {
		case TransportStdio, TransportExternal, TransportDisabled:
		default:
			return nil, fmt.Errorf("harness %q has unknown transport", d.ID)
		}
		d.ObservationModes = clean(d.ObservationModes)
		d.ActionVocabulary = clean(d.ActionVocabulary)
		d.EffectClasses = clean(d.EffectClasses)
		d.InferenceRoles = clean(d.InferenceRoles)
		r.entries[d.ID] = d
	}
	return r, nil
}

func (r *Registry) List() []Descriptor {
	if r == nil {
		return nil
	}
	out := make([]Descriptor, 0, len(r.entries))
	for _, d := range r.entries {
		out = append(out, cloneDescriptor(d))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (r *Registry) Lookup(id string) (Descriptor, bool) {
	if r == nil {
		return Descriptor{}, false
	}
	d, ok := r.entries[id]
	return cloneDescriptor(d), ok
}

// Qualify tests one prerequisite shared by every supported client. Neither the
// registry nor an external adapter receives the tree, session or credentials.
func (r *Registry) Qualify(id string, readAccessibilityTree func() error) Qualification {
	result := Qualification{AdapterID: id, Outcome: OutcomeUnsupported}
	d, ok := r.Lookup(id)
	switch {
	case !ok:
		result.Limits = []string{"Adapter is not registered."}
	case d.Transport == TransportDisabled:
		result.Limits = []string{d.Summary}
	case readAccessibilityTree == nil:
		result.Limits = []string{"An existing managed session is required."}
	default:
		result.Limits = []string{"This read-only probe checks the current grant and accessible tree. It does not launch a client, run a model, test actions or guarantee replay."}
		if d.Transport == TransportExternal {
			result.Limits = append(result.Limits, d.Runtime, d.Cost)
		}
		result.CheckedAt = time.Now().UTC().Format(time.RFC3339)
		if err := readAccessibilityTree(); err != nil {
			result.Outcome = OutcomeFailed
			result.Error = "Unable to read the accessible tree for this session."
		} else {
			result.Outcome = OutcomeQualified
			result.Evidence = []string{"Read the accessible tree on the current managed session."}
		}
	}
	return result
}

func clean(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func cloneDescriptor(d Descriptor) Descriptor {
	d.ObservationModes = append([]string(nil), d.ObservationModes...)
	d.ActionVocabulary = append([]string(nil), d.ActionVocabulary...)
	d.EffectClasses = append([]string(nil), d.EffectClasses...)
	d.InferenceRoles = append([]string(nil), d.InferenceRoles...)
	return d
}
