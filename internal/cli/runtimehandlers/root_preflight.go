package runtimehandlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	runtimeapp "github.com/vrooli/vrooli/internal/app/runtime"
	"github.com/vrooli/vrooli/internal/cli/scenariocli"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// These are observations, never authority to run a transition. Admission
// checks again after the administrator prompt.
type upgradePreflight struct {
	ObservedAt     time.Time          `json:"observed_at"`
	QuietUntil     time.Time          `json:"queue_checked_through"`
	RegistryTarget int                `json:"registry_target"`
	Modes          *controlplane.Move `json:"modes,omitempty"`
	Blockers       []string           `json:"blockers"`
	Tasks          []conflict         `json:"tasks"`
	BeforeUpgrade  string             `json:"before_upgrade"`
}

type conflict struct {
	ID       string     `json:"id"`
	Owner    string     `json:"owner"`
	Running  bool       `json:"running"`
	Earliest *time.Time `json:"not_before,omitempty"`
}

func inspectUpgrade(ctx context.Context, root, home string, now time.Time) upgradePreflight {
	r := upgradePreflight{
		ObservedAt: now, QuietUntil: now.Add(taskWindow), RegistryTarget: scenarioruntime.SchemaVersion,
		Blockers:      []string{},
		BeforeUpgrade: "Verify a current restore of the settings and runtime database. Use the same tested build and keep new tasks out of the queue during maintenance.",
	}
	if _, pending, err := cliinstall.PendingRebaselineCandidate(home); err != nil {
		r.Blockers = append(r.Blockers, err.Error())
	} else if pending {
		r.Blockers = append(r.Blockers, "A previous transition is unfinished. Check vrooli runtime update status before continuing.")
	}
	if _, err := apiOf(root, home); err != nil {
		r.Blockers = append(r.Blockers, "Cannot prepare the project API before installation: "+err.Error())
	}
	if plan, err := movesOf(root, home).PlanMove(ctx); err != nil {
		r.Blockers = append(r.Blockers, "Cannot preview app preferences. "+err.Error())
	} else {
		r.Modes = &plan
	}
	tasks, err := openTasks(ctx, home, r.QuietUntil)
	if err != nil {
		r.Blockers = append(r.Blockers, "Cannot read the task queue. "+err.Error())
	} else {
		r.Tasks = make([]conflict, 0, len(tasks))
		if len(tasks) > 0 {
			r.Blockers = append(r.Blockers, "Wait for running tasks to finish and defer work due within the next hour.")
		}
		for _, t := range tasks {
			row := conflict{ID: t.ID, Owner: t.Owner, Running: t.Running}
			if !t.Running {
				row.Earliest = &t.NotBefore
			}
			r.Tasks = append(r.Tasks, row)
		}
	}
	return r
}

func (r upgradePreflight) write(w io.Writer, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(r)
	}
	if m := r.Modes; m != nil {
		if m.Current {
			fmt.Fprintln(w, "No older app settings to move.")
		} else if m.MovedAt != "" {
			fmt.Fprintf(w, "App preferences were moved on %s.\n", m.MovedAt)
		} else {
			fmt.Fprintf(w, "App preferences before upgrade · settings %s · registry %d → %d\n\n", m.Settings, m.Registry, r.RegistryTarget)
			if err := scenariocli.RenderMoveChanges(w, *m); err != nil {
				return err
			}
			if len(m.Review) > 0 {
				fmt.Fprintln(w, "During the upgrade, you can type keep followed by app names or keep all before confirming.")
			}
		}
	}
	if r.Tasks != nil {
		fmt.Fprintf(w, "\nRunning or due through %s — %d.\n", r.QuietUntil.Format(time.RFC3339), len(r.Tasks))
	}
	for _, t := range r.Tasks {
		when := "running"
		if t.Earliest != nil {
			when = "due from " + t.Earliest.Format(time.RFC3339)
		}
		fmt.Fprintf(w, "  %s (%s) %s\n", t.ID, t.Owner, when)
	}
	for _, b := range r.Blockers {
		fmt.Fprintf(w, "Hold the upgrade. %s\n", b)
	}
	_, err := fmt.Fprintln(w, r.BeforeUpgrade)
	return err
}

func runUpgradePreflight(home string, asJSON bool, stdout, stderr io.Writer) int {
	root, err := repoRootFromWorkingDirectory()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	r := inspectUpgrade(context.Background(), root, home, time.Now().UTC())
	if err := r.write(stdout, asJSON); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if len(r.Blockers) > 0 {
		return 1
	}
	return 0
}

// Keep qualifying the images even with a busy queue so the operator can fix
// build problems before arranging a maintenance window.
func previewRootRebaseline(ctx context.Context, home string, request runtimeapp.RebaselineRequest, stdout, stderr io.Writer) int {
	report := inspectUpgrade(ctx, request.Source, home, time.Now().UTC())
	if err := report.write(stdout, false); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "Rehearsing bundle %s.\n", request.BundleSHA)
	request.Preview = func(plan runtimeapp.RebaselinePlan) { writeRebaselinePlan(stdout, plan, true) }
	_, err := rebaselineRootFn(ctx, home, request)
	if errors.Is(err, runtimeapp.ErrRebaselineNotRequired) {
		fmt.Fprintln(stdout, "The contracts are compatible. Checking the normal installer.")
		var bin string
		bin, err = repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
		if err == nil {
			err = checkPreparedSameContractBundleFn(filepath.Dir(request.Candidate), bin, request.BundleSHA, request.Source, nil)
		}
	} else if err == nil {
		var needed bool
		needed, err = helperOf(request.Candidate, request.Source, stderr).Needed()
		if needed {
			fmt.Fprintln(stdout, "The operator will need to renew the administrator helper.")
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if len(report.Blockers) > 0 {
		return 1
	}
	fmt.Fprintln(stdout, "Rebaseline dry run passed. No activation, helper renewal or service restart was attempted.")
	return 0
}
