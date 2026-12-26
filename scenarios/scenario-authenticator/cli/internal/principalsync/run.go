package principalsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/api-core/serviceprincipal"
)

// CredentialStore says whether a principal's credential is issued. It reads
// metadata only, never the credential.
type CredentialStore interface {
	// Issued reports whether the credential authority holds the principal's
	// credential. An error means the authority could not be asked.
	Issued(name, resource string) (bool, error)
}

// Issued describes a credential just issued. It never carries the credential.
type Issued struct {
	Audience           string
	Scopes             []string
	CredentialIdentity string
}

// Issuer issues or rotates a configured principal's credential into the
// credential authority.
type Issuer interface {
	Issue(ctx context.Context, name string) (Issued, error)
}

// Lifecycle restarts scenario-authenticator and waits until it is serving, so
// it loads the configuration the sync wrote.
type Lifecycle interface {
	Restart(ctx context.Context) error
}

// PolicyChange binds an activation to the exact before and after manifest.
type PolicyChange struct {
	Path, Before, After string
}

func (change PolicyChange) Write() error {
	return writeIfUnchanged(change.Path, change.Before, change.After)
}

func (change PolicyChange) Restore() error {
	return writeIfUnchanged(change.Path, change.After, change.Before)
}

type Activation struct {
	Written, Restarted    bool
	Release, RecoveryFile string
}

type RetainedActivator interface {
	Activate(context.Context, PolicyChange) (Activation, error)
}

// Deps are what a run needs from the host.
type Deps struct {
	// Root is the repository root.
	Root string
	// ConfigPath is scenario-authenticator's service manifest.
	ConfigPath string
	// Issuers are the issuers a new profile receives; empty takes the
	// DefaultIssuerProfile's.
	Issuers   []string
	Store     CredentialStore
	Issuer    Issuer
	Lifecycle Lifecycle
	Retained  RetainedActivator
}

// Options are the operator's choices.
type Options struct {
	// Apply writes the configuration, restarts once if it changed, and issues.
	// Without it the run only reports.
	Apply bool
	// Rotate names principals whose credential is replaced even though it is issued.
	Rotate []string
	// Only limits configuration and issuance to named declarations.
	Only []string
	// ExpectedPlanDigest refuses an apply if the reviewed declarations,
	// effective profile diff, or credential states have changed since preview.
	ExpectedPlanDigest string
}

// Credential states.
const (
	CredentialIssued  = "issued"
	CredentialMissing = "missing"
	CredentialUnknown = "unknown"
)

// PrincipalState is one principal's state before the run, and what the run did.
type PrincipalState struct {
	Name     string
	Resource string
	Audience string
	Scopes   []string
	Issuers  []string
	Sources  []string
	// Config is "added", "changed" or "unchanged" for a declared principal, and
	// "unmanaged" for a configured one no scenario declares (only listed when
	// it is rotated).
	Config string
	// Credential is CredentialIssued, CredentialMissing or CredentialUnknown.
	Credential string
	// Detail says why the credential state is unknown.
	Detail string
	// Action is what the run will do (dry run) or did (apply): "issue", "rotate" or "".
	Action string
	// Result is the outcome of Action once applied: "issued", "rotated" or a failure.
	Result string
}

// Report is the outcome of a run.
type Report struct {
	Plan       Plan
	Principals []PrincipalState
	PlanDigest string
	Apply      bool
	Scoped     bool
	// Wrote and Restarted say what an apply did to the configuration.
	Wrote     bool
	Restarted bool
	// Release and RecoveryFile identify the activated runtime and its prior policy.
	Release, RecoveryFile string
	// Failures are the issues that did not succeed.
	Failures []string
}

// Run reads the declarations, plans, and, with Options.Apply, applies.
func Run(ctx context.Context, deps Deps, opts Options) (Report, error) {
	cfg, err := ReadConfig(deps.ConfigPath)
	if err != nil {
		return Report{}, err
	}
	declared, err := Discover(deps.Root)
	if err != nil {
		return Report{}, err
	}
	if len(opts.Only) > 0 {
		selected := make([]Declared, 0, len(opts.Only))
		for _, name := range opts.Only {
			index := slices.IndexFunc(declared, func(d Declared) bool { return d.Name == name })
			if index < 0 {
				return Report{}, fmt.Errorf("principal %q is not declared", name)
			}
			if !slices.ContainsFunc(selected, func(d Declared) bool { return d.Name == name }) {
				selected = append(selected, declared[index])
			}
		}
		for _, name := range opts.Rotate {
			if !slices.Contains(opts.Only, name) {
				return Report{}, fmt.Errorf("rotation of %q is outside --only", name)
			}
		}
		declared = selected
	}
	plan, err := BuildPlan(cfg, declared, deps.Issuers)
	if err != nil {
		return Report{}, err
	}
	report := Report{Plan: plan, Apply: opts.Apply, Scoped: len(opts.Only) > 0}
	states, err := principalStates(deps.Store, cfg, plan, declared, opts.Rotate)
	if err != nil {
		return report, err
	}
	report.Principals = states
	report.PlanDigest = planDigest(plan, states)
	if expected := strings.TrimSpace(opts.ExpectedPlanDigest); expected != "" && expected != report.PlanDigest {
		return report, errors.New("service-principal plan changed after review; refresh the preview before applying")
	}
	if !opts.Apply {
		return report, nil
	}
	// Credential state is part of the apply preflight. If secure storage is
	// unavailable, do not write a new authorization policy or restart the
	// authenticator and only discover afterward that issuance could not be
	// reconciled. That would leave an enabled principal without a known
	// credential state and force an operator to recover a partial apply.
	for _, state := range report.Principals {
		if state.Credential == CredentialUnknown {
			return report, fmt.Errorf("cannot apply for %q because credential storage is unreadable and we cannot tell whether it is issued (%s). Unlock credential storage and retry", state.Name, state.Detail)
		}
	}

	if plan.Changed() {
		text, err := cfg.rewrite(plan.newAudiences, plan.newProfiles)
		if err != nil {
			return report, err
		}
		change := PolicyChange{Path: cfg.Path, Before: cfg.Text, After: text}
		if deps.Retained != nil {
			result, err := deps.Retained.Activate(ctx, change)
			report.Wrote, report.Restarted = result.Written, result.Restarted
			report.Release, report.RecoveryFile = result.Release, result.RecoveryFile
			if err != nil {
				return report, err
			}
		} else {
			if err := change.Write(); err != nil {
				return report, err
			}
			report.Wrote = true
			if deps.Lifecycle == nil {
				return report, errors.New("no way to restart scenario-authenticator")
			}
			if err := deps.Lifecycle.Restart(ctx); err != nil {
				return report, fmt.Errorf("the configuration is written, but restarting scenario-authenticator failed: %w; restart it, then run this command again", err)
			}
			report.Restarted = true
		}
	}

	for i := range report.Principals {
		state := &report.Principals[i]
		if state.Action == "" {
			if state.Credential == CredentialUnknown {
				state.Result = "not attempted: " + state.Detail
				report.Failures = append(report.Failures, state.Name+": cannot tell whether it is issued ("+state.Detail+")")
			}
			continue
		}
		if deps.Issuer == nil {
			return report, errors.New("no way to issue credentials")
		}
		if _, err := deps.Issuer.Issue(ctx, state.Name); err != nil {
			state.Result = "failed: " + err.Error()
			report.Failures = append(report.Failures, state.Name+": "+err.Error())
			continue
		}
		state.Result = map[string]string{"issue": "issued", "rotate": "rotated"}[state.Action]
	}
	if len(report.Failures) > 0 {
		return report, fmt.Errorf("%d credential(s) were not issued: %s", len(report.Failures), strings.Join(report.Failures, "; "))
	}
	return report, nil
}

// planDigest pins the complete pre-effect plan and metadata-only credential
// state. It contains no credential values and is recomputed inside the apply
// process immediately before any configuration write or issuance.
func planDigest(plan Plan, principals []PrincipalState) string {
	type principalFact struct {
		Name       string   `json:"name"`
		Resource   string   `json:"resource"`
		Audience   string   `json:"audience"`
		Scopes     []string `json:"scopes"`
		Issuers    []string `json:"issuers"`
		Sources    []string `json:"sources"`
		Config     string   `json:"config"`
		Credential string   `json:"credential"`
		Action     string   `json:"action"`
	}
	type profileFact struct {
		Name    string                    `json:"name"`
		Kind    string                    `json:"kind"`
		Before  *serviceprincipal.Profile `json:"before,omitempty"`
		After   serviceprincipal.Profile  `json:"after"`
		Sources []string                  `json:"sources"`
	}
	facts := struct {
		Audiences  []Audience      `json:"audiences"`
		Profiles   []profileFact   `json:"profiles"`
		Unchanged  []string        `json:"unchanged"`
		Unmanaged  []string        `json:"unmanaged"`
		Issuers    []string        `json:"issuers"`
		Principals []principalFact `json:"principals"`
	}{Audiences: plan.Audiences, Unchanged: plan.Unchanged, Unmanaged: plan.Unmanaged, Issuers: plan.Issuers}
	for _, change := range plan.Profiles {
		facts.Profiles = append(facts.Profiles, profileFact{Name: change.Name, Kind: change.Kind, Before: change.Before, After: change.After, Sources: change.Sources})
	}
	for _, principal := range principals {
		facts.Principals = append(facts.Principals, principalFact{
			Name: principal.Name, Resource: principal.Resource, Audience: principal.Audience,
			Scopes: principal.Scopes, Issuers: principal.Issuers, Sources: principal.Sources, Config: principal.Config,
			Credential: principal.Credential, Action: principal.Action,
		})
	}
	encoded, _ := json.Marshal(facts)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// principalStates lists every declared principal with its credential state and
// the action an apply would take, plus any configured principal the operator
// asked to rotate.
func principalStates(store CredentialStore, cfg *Config, plan Plan, declared []Declared, rotate []string) ([]PrincipalState, error) {
	changes := map[string]string{}
	for _, c := range plan.Profiles {
		changes[c.Name] = c.Kind
	}
	rotating := map[string]bool{}
	for _, name := range rotate {
		rotating[strings.TrimSpace(name)] = true
	}
	var states []PrincipalState
	seen := map[string]bool{}
	add := func(name, resource, audience string, scopes, issuers, sources []string, config string) {
		seen[name] = true
		state := PrincipalState{Name: name, Resource: resource, Audience: audience, Scopes: scopes, Issuers: issuers, Sources: sources, Config: config}
		state.Credential, state.Detail = credentialState(store, name, resource)
		switch {
		case rotating[name]:
			state.Action = "rotate"
		case state.Credential == CredentialMissing:
			state.Action = "issue"
		}
		states = append(states, state)
	}
	for _, d := range declared {
		config := changes[d.Name]
		if config == "" {
			config = "unchanged"
		}
		issuers := []string{}
		if index := slices.IndexFunc(cfg.Profiles, func(profile serviceprincipal.Profile) bool { return profile.Name == d.Name }); index >= 0 {
			issuers = slices.Clone(cfg.Profiles[index].Issuers)
		} else if index := slices.IndexFunc(plan.Profiles, func(change ProfileChange) bool { return change.Name == d.Name }); index >= 0 {
			issuers = slices.Clone(plan.Profiles[index].After.Issuers)
		}
		add(d.Name, d.Resource, d.Audience, d.Scopes, issuers, d.Sources, config)
	}
	for _, p := range cfg.Profiles {
		if !seen[p.Name] && rotating[p.Name] {
			add(p.Name, p.Resource, audienceOf(cfg, p.Resource), p.Scopes, p.Issuers, nil, "unmanaged")
		}
	}
	for name := range rotating {
		if !seen[name] {
			return nil, fmt.Errorf("--rotate %s: no such principal is declared or configured (known: %s)", name, strings.Join(knownNames(cfg, declared), ", "))
		}
	}
	return states, nil
}

func audienceOf(cfg *Config, resource string) string {
	for _, a := range cfg.Audiences {
		if a.Resource == resource {
			return a.Audience
		}
	}
	return ""
}

func knownNames(cfg *Config, declared []Declared) []string {
	var names []string
	for _, d := range declared {
		names = append(names, d.Name)
	}
	for _, p := range cfg.Profiles {
		if !slices.Contains(names, p.Name) {
			names = append(names, p.Name)
		}
	}
	slices.Sort(names)
	return names
}

func credentialState(store CredentialStore, name, resource string) (state, detail string) {
	if store == nil {
		return CredentialUnknown, "no credential store"
	}
	issued, err := store.Issued(name, resource)
	switch {
	case err != nil:
		return CredentialUnknown, err.Error()
	case issued:
		return CredentialIssued, ""
	}
	return CredentialMissing, ""
}

// writeIfUnchanged replaces the file only if it still holds what the run read,
// writing through a temporary file in the same directory so a reader never sees
// half a manifest.
func writeIfUnchanged(path, before, after string) error {
	current, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if string(current) != before {
		return fmt.Errorf("%s changed while the sync was running; nothing was written, run it again", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".service-principals-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	if _, err := temporary.WriteString(after); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Chmod(info.Mode().Perm()); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}

// CredentialIdentityFor is where the credential authority keeps a declared
// principal's credential; the dry run shows it so the operator knows what
// "missing" refers to.
func CredentialIdentityFor(name, resource string) string {
	return serviceprincipal.CredentialIdentity(name, resource)
}
