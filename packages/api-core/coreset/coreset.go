// Package coreset answers what is kept up on this computer. Two facts decide
// it and nothing else: an app's own file can say Vrooli cannot run without it
// (service.system_required), and a person can choose that an app is always on
// (apps.<id>.mode in the operator state).
package coreset

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"

	"github.com/vrooli/api-core/storage"
)

// Authority names the apps that are kept up for their own sake.
type Authority struct {
	// Seed is every such app: the locked ones and the ones that are always on.
	Seed []string `json:"seed"`
	// TrustedBase is the locked ones.
	TrustedBase []string `json:"trusted_base"`
}

const (
	MemberKindScenario = "scenario"
	MemberKindResource = "resource"

	IntentMustStart = "must_start"
	IntentTryStart  = "try_start"

	// SourceLocked and SourceAlwaysOn are the two reasons an app is kept up for
	// its own sake.
	SourceLocked   = "service.system_required"
	SourceAlwaysOn = "apps.mode"

	modeAlwaysOn   = "always_on"
	modePutAway    = "put_away"
	modeWhenNeeded = "when_needed"
)

// AttributionStep explains one link from a kept-up member back to the app it is
// kept up for. Chains run from the member toward that app, so the final step
// names why the app itself is kept up: SourceLocked or SourceAlwaysOn.
type AttributionStep struct {
	Name              string `json:"name"`
	Kind              string `json:"kind"`
	DeclaredBy        string `json:"declared_by,omitempty"`
	SupervisionIntent string `json:"supervision_intent"`
	Source            string `json:"source"`
}

// Member is one scenario or resource in the computed supervision closure.
type Member struct {
	Name              string            `json:"name"`
	Kind              string            `json:"kind"`
	SupervisionIntent string            `json:"supervision_intent"`
	AttributionChain  []AttributionStep `json:"attribution_chain"`
}

// Report is everything that is kept up: the apps in Seed and what they need.
// TrustedBase is the locked part of Seed.
type Report struct {
	Source                string              `json:"source"`
	ClosureDigest         string              `json:"closure_digest"`
	CoreSet               []string            `json:"core_set"`
	Seed                  []string            `json:"seed"`
	AddedByClosure        []string            `json:"added_by_closure"`
	TrustedBase           []string            `json:"trusted_base"`
	Members               []Member            `json:"members"`
	MemberCounts          map[string]int      `json:"member_counts"`
	LoadErrors            map[string]string   `json:"load_errors,omitempty"`
	TrustedBaseViolations map[string][]string `json:"trusted_base_violations,omitempty"`
}

// Choices is what the operator state says about running things.
type Choices struct {
	modes map[string]string
	off   map[string]bool
}

// Refuses reports whether a person has decided that a member must not run: an
// app that was put away, or an engine that was turned off.
func (c Choices) Refuses(member ComponentID) bool {
	if member.Kind == MemberKindResource {
		return c.off[member.Name]
	}
	return c.modes[member.Name] == modePutAway
}

// Sleeps reports whether a member runs only while something needs it. What
// needs it holds it, so it is not kept up for the sake of an optional wish.
func (c Choices) Sleeps(member ComponentID) bool {
	return member.Kind == MemberKindScenario && c.modes[member.Name] == modeWhenNeeded
}

// LoadChoices reads the operator state. A computer without one has made no
// choices yet.
func LoadChoices() (Choices, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return Choices{}, fmt.Errorf("create operator-state storage resolver: %w", err)
	}
	paths, err := resolver.Resolve(storage.Options{ScenarioID: "vrooli-onboarding"})
	if err != nil {
		return Choices{}, fmt.Errorf("resolve operator-state storage: %w", err)
	}
	raw, err := os.ReadFile(filepath.Join(paths.StateDir, "operator-state.json")) // #nosec G304 -- the path comes from the storage contract.
	if errors.Is(err, fs.ErrNotExist) {
		return Choices{}, nil
	}
	if err != nil {
		return Choices{}, fmt.Errorf("read operator state: %w", err)
	}
	var state struct {
		Apps map[string]struct {
			Mode string `json:"mode"`
		} `json:"apps"`
		Resources map[string]struct {
			Enabled *bool `json:"enabled"`
		} `json:"resources"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return Choices{}, fmt.Errorf("decode operator state: %w", err)
	}
	older, isOlder, err := ReadOlderSettings(raw)
	if err != nil {
		return Choices{}, err
	}
	choices := Choices{modes: make(map[string]string, len(state.Apps)), off: map[string]bool{}}
	if isOlder {
		choices.modes = older.Modes()
	}
	for name, choice := range state.Apps {
		choices.modes[normalizeName(name)] = choice.Mode
	}
	for name, choice := range state.Resources {
		if choice.Enabled != nil && !*choice.Enabled {
			choices.off[normalizeName(name)] = true
		}
	}
	return choices, nil
}

// AuthorityFor combines the locked apps with the ones a person keeps on.
func AuthorityFor(locked []string, choices Choices) Authority {
	seed := slices.Clone(locked)
	for name, mode := range choices.modes {
		if mode == modeAlwaysOn {
			seed = append(seed, name)
		}
	}
	return Authority{Seed: normalizeSorted(seed), TrustedBase: normalizeSorted(locked)}
}

// Load reads what is kept up for its own sake. An empty repoRoot means the root
// this process belongs to.
func Load(repoRoot string) (Authority, error) {
	if strings.TrimSpace(repoRoot) == "" {
		root, err := repocontract.ResolveRepoRoot()
		if err != nil {
			return Authority{}, fmt.Errorf("find Vrooli's own files: %w", err)
		}
		repoRoot = root
	}
	locked, err := LockedScenarios(repoRoot)
	if err != nil {
		return Authority{}, err
	}
	choices, err := LoadChoices()
	if err != nil {
		return Authority{}, err
	}
	return AuthorityFor(locked, choices), nil
}

// declaredCacheTTL bounds how long a changed file goes unseen. Every health
// check asks, and the answer is spread over a few hundred files.
const declaredCacheTTL = time.Minute

// declared is what Vrooli's own files say about being kept up.
type declared struct {
	locked []string
	first  map[ComponentID]bool
	until  time.Time
}

var (
	declaredMu    sync.Mutex
	declaredCache = map[string]declared{}
)

// LockedScenarios lists the apps Vrooli cannot run without. Only an app in
// Vrooli's own files can say so of itself; one that was added later cannot.
func LockedScenarios(repoRoot string) ([]string, error) {
	facts, err := declaredIn(repoRoot)
	return slices.Clone(facts.locked), err
}

// RestoresFirst reports whether a member comes back before the others and is
// given up last when memory runs out: every locked app, and what says so of
// itself with restore_first. When Vrooli's files cannot be read nothing does.
func RestoresFirst(member ComponentID) bool {
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return false
	}
	facts, err := declaredIn(root)
	return err == nil && facts.first[ComponentID{Kind: member.Kind, Name: normalizeName(member.Name)}]
}

func declaredIn(repoRoot string) (declared, error) {
	repoRoot = filepath.Clean(repoRoot)
	declaredMu.Lock()
	defer declaredMu.Unlock()
	if facts, ok := declaredCache[repoRoot]; ok && time.Now().Before(facts.until) {
		return facts, nil
	}
	facts, err := readDeclared(repoRoot)
	if err != nil {
		return declared{}, err
	}
	facts.until = time.Now().Add(declaredCacheTTL)
	declaredCache[repoRoot] = facts
	return facts, nil
}

func readDeclared(repoRoot string) (declared, error) {
	facts := declared{first: map[ComponentID]bool{}}
	err := eachFile(filepath.Join(repoRoot, "scenarios", "*", ".vrooli", "service.json"), func(file string, raw []byte) {
		var app struct {
			Service struct {
				SystemRequired bool `json:"system_required"`
				RestoreFirst   bool `json:"restore_first"`
			} `json:"service"`
		}
		// A broken file cannot make its app a locked one, and must not hide the
		// others. Whoever loads that app reports what is wrong with it.
		if json.Unmarshal(raw, &app) != nil {
			return
		}
		name := normalizeName(filepath.Base(filepath.Dir(filepath.Dir(file))))
		if app.Service.SystemRequired {
			facts.locked = append(facts.locked, name)
		}
		if app.Service.SystemRequired || app.Service.RestoreFirst {
			facts.first[ComponentID{Kind: MemberKindScenario, Name: name}] = true
		}
	})
	if err != nil {
		return declared{}, err
	}
	err = eachFile(filepath.Join(repoRoot, "resources", "*", "resource.json"), func(file string, raw []byte) {
		var engine struct {
			RestoreFirst bool `json:"restore_first"`
		}
		if json.Unmarshal(raw, &engine) == nil && engine.RestoreFirst {
			facts.first[ComponentID{Kind: MemberKindResource, Name: normalizeName(filepath.Base(filepath.Dir(file)))}] = true
		}
	})
	if err != nil {
		return declared{}, err
	}
	facts.locked = normalizeSorted(facts.locked)
	return facts, nil
}

func eachFile(pattern string, visit func(file string, raw []byte)) error {
	files, err := filepath.Glob(pattern)
	if err != nil {
		return fmt.Errorf("list %s: %w", pattern, err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file) // #nosec G304 -- listed under Vrooli's own files.
		if errors.Is(err, fs.ErrNotExist) {
			continue // removed since the listing
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", file, err)
		}
		visit(file, raw)
	}
	return nil
}

func currentAuthority() Authority {
	if authority, err := Load(""); err == nil {
		return authority
	}
	return Authority{}
}

// CoreSeedScenarios lists the apps that are kept up for their own sake.
func CoreSeedScenarios() []string { return currentAuthority().Seed }

// TrustedBaseScenarios lists the locked apps.
func TrustedBaseScenarios() []string { return currentAuthority().TrustedBase }

// IsCoreSeed reports whether an app is kept up for its own sake.
func IsCoreSeed(name string) bool {
	return slices.Contains(currentAuthority().Seed, normalizeName(name))
}

func normalizeName(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func normalizeSorted(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value = normalizeName(value); value != "" {
			result = append(result, value)
		}
	}
	slices.Sort(result)
	return slices.Compact(result)
}
