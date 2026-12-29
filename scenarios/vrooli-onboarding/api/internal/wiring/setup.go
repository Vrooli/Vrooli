package wiring

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/trustposture"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/controlplane"
	agentinstall "github.com/vrooli/vrooli/packages/harness-lifecycle"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/firstjob"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/neighbours"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

// This file joins the setup and the first jobs to what really holds each answer.

func init() {
	doors.OpenRules = func() doors.Rules { return rules() }
}

// These are variables so that a test can put a small computer here.
var (
	NeighbourAddress = discovery.ResolveScenarioURLDefault
	Helpers          = findHelpers
	OpenClock        = func() firstjob.Clock { return doors.Whole() }
)

func neighbour(id string) neighbours.App { return neighbours.App{ID: id, Address: NeighbourAddress} }

// waking is a neighbour that work may wake.
func waking(id string) neighbours.App {
	app := neighbour(id)
	app.Wake = func(ctx context.Context, id string) error { _, err := doors.Whole().Wake(ctx, id); return err }
	app.Rests = func(ctx context.Context, id string) bool {
		now, err := doors.Whole().App(ctx, id)
		return err == nil && now.State == controlplane.StateAsleep
	}
	return app
}

// pageOf is where a page of another app opens, empty while the app is not running.
func pageOf(ctx context.Context, id, path string) string {
	app, err := doors.Whole().App(ctx, id)
	if err != nil || app.URL == "" {
		return ""
	}
	return strings.TrimRight(app.URL, "/") + path
}

func copiesHere() setup.Copies {
	return neighbours.Copies{App: neighbour(setup.WordsFor("copy").Owner)}
}

func rules() setup.Rules {
	if roots, err := installation.ResolveRoots(); err == nil && roots.RepoRoot == "" {
		// A desktop installation only supplies the on-demand supervisor.
		// Never query a host CLI, clock, user credentials or agent service to
		// describe settings the package cannot honor.
		return setup.Rules{"stays-on": setup.StaysOn{OnDemand: true}}
	}
	agents := neighbours.Agents{App: neighbour(setup.WordsFor("work").Owner)}
	return setup.Rules{
		"stays-on": setup.StaysOn{Watching: supervisorRuns},
		"updates":  setup.Updates{Clock: OpenClock()},
		"copy":     setup.Copy{Copies: copiesHere(), Page: pageOf},
		"work":     setup.Work{Role: agents.Role, Helpers: Helpers, Page: pageOf},
		"alerts":   setup.Alerts{Recipient: StoredRecipient, Store: storeRecipient, Person: personAsking},
		"quiet":    setup.Quiet{Times: neighbours.Bell{App: neighbour(setup.WordsFor("quiet").Owner)}.QuietTimes, Page: pageOf},
		"trust": setup.Trust{Posture: func(context.Context) (string, error) {
			state, err := trustposture.Load("")
			return string(state.Posture), err
		}},
		"heavy-jobs":        setup.Setting{Rule: "heavy-jobs", Value: heavyJobs, Store: setHeavyJobs},
		"ask-before-paying": setup.Setting{Rule: "ask-before-paying", Value: asksBeforePaying, Store: setAskBeforePaying},
	}
}

func Setup(apps *library.Library, changes setup.Planner, unfinished func(context.Context) (bool, error)) *setup.Service {
	return setup.New(setup.Config{
		Library: apps, Planner: changes, Rules: rules(), Look: lookAround, Helpers: Helpers, JobApps: firstjob.RequiredApps,
		Unfinished: unfinished, Copies: copiesHere(), Keys: keyFile{}, Leaving: leaving{}, Page: pageOf, Now: installation.Now,
	})
}

func FirstJobs() *firstjob.Service {
	agents, copies := firstjob.Apps()
	words := setup.WordsFor("work")
	roots, _ := installation.ResolveRoots()
	giver := neighbours.Agents{App: waking(agents), Profile: words.Profile, Defaults: func() (*domainv1.AgentProfile, error) {
		return neighbours.ReadProfile(filepath.Join(roots.RepoRoot, "scenarios", installation.ScenarioName, ".vrooli", "agent-manager", "first-job.json"))
	}}
	home, _ := config.HomeDir()
	return firstjob.New(firstjob.Config{
		Projects: firstjob.Projects{Home: home, Skip: []string{roots.RepoRoot}},
		Agents:   giver, Copies: neighbours.Boxes{App: waking(copies)}, Clock: OpenClock(), Helpers: Helpers,
		Preferred: func(ctx context.Context) string {
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			role, _ := neighbours.Agents{App: neighbour(agents)}.Role(ctx, words.Profile)
			return role
		},
		Page:  func(ctx context.Context, run string) string { return pageOf(ctx, agents, "/runs/"+run) },
		Store: &firstjob.Store{Dir: installation.StateDir}, Now: installation.Now,
	})
}

// supervisorRuns asks the part of Vrooli that keeps apps on.
func supervisorRuns(ctx context.Context) (bool, error) {
	output, err := doors.Command(ctx, "vrooli", "runtime", "supervisor", "status", "--json").Output()
	var said struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(output, &said) != nil || said.Status == "" {
		return false, errors.Join(errors.New("the supervisor does not say how it is"), err)
	}
	return said.Status == "running", nil
}

// agentTasks is the word of the capacity broker for whether agents may send heavy
// jobs. The installed vrooli keeps it: a version that has no such word fails, and
// then the rule is not shown.
const agentTasks = "agent_tasks"

func heavyJobs(ctx context.Context) (string, error) {
	output, err := doors.Command(ctx, "vrooli", "capacity", "policy", "get", agentTasks, "--json").Output()
	if err != nil {
		return "", fmt.Errorf("who may send heavy jobs is not known: %w", err)
	}
	var policy struct {
		Entries []struct{ Key, Value string } `json:"entries"`
	}
	if err := json.Unmarshal(output, &policy); err != nil {
		return "", fmt.Errorf("who may send heavy jobs is not known: %w", err)
	}
	for _, entry := range policy.Entries {
		if entry.Key == agentTasks {
			return entry.Value, nil
		}
	}
	return "", errors.New("vrooli does not say who may send heavy jobs")
}

func setHeavyJobs(ctx context.Context, value string) error {
	if output, err := doors.Command(ctx, "vrooli", "capacity", "policy", "set", agentTasks, value, "--json").CombinedOutput(); err != nil {
		slog.WarnContext(ctx, "who may send heavy jobs was not stored", "error", err, "output", string(output))
		return errors.New("Vrooli did not store who may send heavy jobs")
	}
	return nil
}

// moneyGuard is the stop for commands of coding agents that look like a payment.
// Only Vrooli itself keeps whether it is on: a person may change it in a terminal.
const moneyGuard = "agent-guard:money"

type guardState struct {
	Check string `json:"check"`
	On    *bool  `json:"on"`
	// LogOnlyUntil is set while the guard only writes down what it sees.
	LogOnlyUntil *time.Time `json:"log_only_until"`
}

// readMoneyGuard asks the program that applies the guards, because only that one
// knows how each is delivered. An older one lists no guards: then it is not known.
func readMoneyGuard(ctx context.Context) (guardState, error) {
	output, err := doors.Command(ctx, "vrooli-policy-runner", "guard-mode", "list").Output()
	if err != nil {
		return guardState{}, fmt.Errorf("whether coding agents ask before they pay is not known: %w", err)
	}
	var list struct {
		Guards []guardState `json:"guards"`
	}
	if err := json.Unmarshal(output, &list); err != nil {
		return guardState{}, fmt.Errorf("whether coding agents ask before they pay is not known: %w", err)
	}
	var found *guardState
	for _, guard := range list.Guards {
		if guard.Check != moneyGuard {
			continue
		}
		if found != nil || guard.On == nil {
			return guardState{}, errors.New("Vrooli did not give a single answer for the payment guard")
		}
		found = &guard
	}
	if found == nil {
		return guardState{}, errors.New("Vrooli does not say whether coding agents ask before they pay")
	}
	return *found, nil
}

func asksBeforePaying(ctx context.Context) (string, error) {
	guard, err := readMoneyGuard(ctx)
	if err != nil {
		return "", err
	}
	if !*guard.On {
		return "off", nil
	}
	if guard.LogOnlyUntil != nil {
		return "paused", nil
	}
	return "on", nil
}

// setAskBeforePaying changes the guard and looks whether it is so. That a person
// asks for it was checked before: vrooli sees this program, not who asked it.
func setAskBeforePaying(ctx context.Context, value string) error {
	if value != "on" && value != "off" {
		return errors.New("choose on or off for the payment guard")
	}
	const reason = "Chosen in the house rules"
	steps := [][]string{{"set", "--check", moneyGuard, "--state", value, "--reason", reason}}
	if guard, err := readMoneyGuard(ctx); err != nil {
		return err
	} else if value == "on" && guard.LogOnlyUntil != nil {
		steps = append(steps, []string{"disable", "--check", moneyGuard, "--reason", reason})
	}
	for _, step := range steps {
		if err := doors.Command(ctx, "vrooli", append([]string{"guard-mode"}, step...)...).Run(); err != nil {
			slog.WarnContext(ctx, "whether coding agents ask before they pay was not stored", "error", err)
			return fmt.Errorf("Vrooli could not finish changing the payment guard. Check it with vrooli guard-mode list, then retry vrooli guard-mode %s \"My choice\"", strings.Join(step[:len(step)-1], " "))
		}
	}
	if now, err := asksBeforePaying(ctx); err != nil || now != value {
		return errors.Join(errors.New("Vrooli did not keep whether coding agents ask before they pay"), err)
	}
	return nil
}

func StoredRecipient(ctx context.Context) (string, error) {
	state, err := installation.LoadSettings(ctx)
	if err != nil || state.Notifications == nil {
		return "", err
	}
	return state.Notifications.Recipient, nil
}

func storeRecipient(ctx context.Context, recipient string) error {
	patch, err := json.Marshal(map[string]any{"notifications": map[string]any{"recipient": recipient}})
	if err != nil {
		return err
	}
	_, err = installation.SettingsStore().Apply(ctx, patch)
	return err
}

func personAsking(ctx context.Context) string {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsHuman() || !principal.IsVerified() {
		return ""
	}
	return principal.Subject
}

// eyes are how the setup looks at the coding agents of this computer.
var eyes = setup.Eyes{SignedIn: signedIn, HasKey: hasKey, Page: pageOf, Room: localRoom}

// findHelpers looks which coding agents work on this computer. Each is asked with
// its own local check, which costs nothing. Of a key only its presence is read.
func findHelpers(ctx context.Context) []setup.Helper {
	roots, err := installation.ResolveRoots()
	if err != nil {
		return nil
	}
	agents, err := setup.Agents(roots.CatalogRoot)
	if err != nil {
		slog.WarnContext(ctx, "the coding agents are not known", "error", err)
		return nil
	}
	return eyes.Helpers(ctx, agents)
}

func signedIn(ctx context.Context, agent setup.Agent) (*bool, bool) {
	state, here := agentinstall.SignIn(ctx, agent.Descriptor)
	if !here || state == agentinstall.SignInUnknown {
		return nil, here
	}
	in := state == agentinstall.SignedIn
	return &in, true
}

func hasKey(ctx context.Context, key setup.AgentKey) (has, seen bool) {
	stored, err := keystore.Store{}.Look(ctx, key.LogicalID, key.Field)
	return stored.Here, err == nil
}

var systemNames = map[string]string{"linux": "Linux", "darwin": "macOS", "windows": "Windows"}

func computerFacts(ctx context.Context) setup.Seen {
	seen := setup.Seen{System: systemNames[runtime.GOOS]}
	if facts := hostcheck.Facts(ctx); facts.Available {
		read := func(value *uint64) uint64 {
			if value == nil {
				return 0
			}
			return *value
		}
		seen.MemoryBytes, seen.FreeMemoryBytes, seen.FreeDisk = read(facts.MemoryTotalBytes), read(facts.MemoryAvailableBytes), read(facts.DiskFreeBytes)
		seen.Graphics, seen.GraphicsKnown = facts.GPUs, true
	}
	return seen
}

func lookAround(ctx context.Context) setup.Seen {
	seen := computerFacts(ctx)
	if roots, err := installation.ResolveRoots(); err == nil && roots.RepoRoot == "" {
		return seen
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	watching, err := supervisorRuns(ctx)
	seen.Watching, seen.WatchingKnown = watching, err == nil
	return seen
}

// leaving reads what Vrooli wrote down when it was installed. The full plan reads
// every file to compare it, which takes minutes, so it is left to the command.
type leaving struct{}

func (leaving) Command() string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		name = "<name of this computer>"
	}
	return "vrooli uninstall --plan --scope all --confirm-target " + name
}

func (leaving) Installed(context.Context) (setup.Installed, error) {
	home, err := config.HomeDir()
	if err != nil {
		return setup.Installed{}, err
	}
	folder, err := config.VrooliHome()
	if err != nil {
		return setup.Installed{}, err
	}
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		return setup.Installed{}, err
	}
	there := setup.Installed{DataFolder: folder}
	for _, entry := range record.Entries {
		switch entry.Kind {
		case cliinstall.EntryBinary:
			there.Programs++
		case cliinstall.EntryFile:
			there.Files++
		case cliinstall.EntryDirectory:
			there.Folders++
		case cliinstall.EntryService:
			there.Services++
		default:
			name := entry.Provenance.PackageName
			if name == "" {
				name = filepath.Base(entry.Path)
			}
			// The command removes only what Vrooli itself put on an empty place.
			if from := entry.Provenance; from.Attributable && !from.Shared && from.Action == cliinstall.ActionInstalled && from.ObservedBefore == cliinstall.ObservedAbsent {
				there.Packages = append(there.Packages, name)
			} else {
				there.Kept = append(there.Kept, name)
			}
		}
	}
	slices.Sort(there.Packages)
	slices.Sort(there.Kept)
	there.Packages, there.Kept = slices.Compact(there.Packages), slices.Compact(there.Kept)
	return there, nil
}

// lookTime is how long the checks of this computer's settings may take together.
const lookTime = 6 * time.Second

// HostChanges lists the settings of this computer that Vrooli changed. None of
// them has a way back of its own.
func (leaving) HostChanges(ctx context.Context) ([]setup.HostChange, error) {
	root, err := installation.Catalog()
	if err != nil {
		return nil, err
	}
	state, err := installation.LoadSettings(ctx)
	if err != nil {
		return nil, err
	}
	models, err := installation.AppsFor(root, state)
	if err != nil {
		return nil, err
	}
	closure, err := installation.ClosureOf(root, models, state)
	if err != nil {
		return nil, err
	}
	asked, err := hostcheck.For(root, state, closure)
	if err != nil {
		return nil, err
	}
	type answer struct {
		index  int
		status string
	}
	answers := make(chan answer, len(asked.Safeguards))
	var changes []setup.HostChange
	for _, item := range asked.Safeguards {
		if (item.Status != "required" && item.Status != "opted_in") || !hostcheck.RunsHere(item.Platforms) {
			continue
		}
		index := len(changes)
		changes = append(changes, setup.HostChange{Name: strings.ReplaceAll(item.Name, "_", " "), Description: item.Description})
		go func() { answers <- answer{index, hostcheck.InspectSafeguard(root, item).Status} }()
	}
	// What does not answer in time stays in the list, as not checked.
	ctx, cancel := context.WithTimeout(ctx, lookTime)
	defer cancel()
	notMade := map[int]bool{}
	for range changes {
		select {
		case got := <-answers:
			made := got.status == "ready" || got.status == "degraded"
			changes[got.index].Known = made
			notMade[got.index] = !made && got.status != hostcheck.NotKnown
		case <-ctx.Done():
		}
	}
	var kept []setup.HostChange
	for index, change := range changes {
		if !notMade[index] {
			kept = append(kept, change)
		}
	}
	return kept, nil
}
