// Package handoff does on this computer what another computer decided for it.
package handoff

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"vrooli-onboarding/cli/domains/library"
	"vrooli-onboarding/cli/internal/support"
)

const (
	planProcedure = "/vrooli.vrooli_onboarding.v1.library.LibraryService/PlanChange"
	// selectionForm is the form of a selection document that this command reads.
	selectionForm = "v1"
	// planTries is how often a plan is made again when something moved before it began.
	planTries = 3
)

// lookAgain is how often the change is asked how far it is.
var lookAgain = time.Second

// groupNames stand for what a computer has already, so they ask for nothing.
var groupNames = []string{"all", "enabled", "none"}

// ManifestHandlers binds the handoff commands of cli/manifest.json.
func ManifestHandlers(*cliapp.ScenarioApp) map[string]cliapp.PrimitiveHandler {
	return map[string]cliapp.PrimitiveHandler{"handoff.apply": cliapp.ContentAction(apply)}
}

// apply makes the apps and shared parts of a selection document so. The person said
// yes on the computer that sent it. What is set up here already stays as it is.
func apply(ctx cliapp.RunContext) error {
	wishes, err := read(ctx.Flag("selection"))
	if err != nil {
		return err
	}
	ended := &libraryv1.GetChangeResponse{Finished: true}
	if len(wishes) > 0 {
		if ended, err = do(ctx, wishes); err != nil {
			return err
		}
	}
	if err := print(ctx, ended); err != nil {
		return err
	}
	return outcome(ended)
}

// selection is what this command does from a selection document (setup.v1.Selection).
// The tools and rules of the computer itself come along with the apps that need them.
type selection struct {
	Version string            `json:"schema_version"`
	Apps    []string          `json:"scenarios"`
	Parts   []string          `json:"optional_resources"`
	Modes   map[string]string `json:"operating_mode"`
}

func read(path string) ([]*libraryv1.Wish, error) {
	text, err := support.ReadJSONFile(path)
	if err != nil {
		return nil, err
	}
	var asked selection
	if err := json.Unmarshal(text, &asked); err != nil {
		return nil, fmt.Errorf("read the selection: %w", err)
	}
	if asked.Version != "" && asked.Version != selectionForm {
		return nil, fmt.Errorf("this selection has form %q, and this computer knows %q. Update Vrooli here first", asked.Version, selectionForm)
	}
	modes := asked.Modes
	var wishes []*libraryv1.Wish
	for _, id := range named(append(slices.Clone(asked.Apps), slices.Collect(maps.Keys(modes))...)) {
		if modes[id] == "" {
			wishes = append(wishes, &libraryv1.Wish{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: id}}})
			continue
		}
		mode, err := library.ModeNamed(modes[id])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
		wishes = append(wishes, &libraryv1.Wish{Wish: &libraryv1.Wish_SetMode{SetMode: &libraryv1.SetMode{AppId: id, Mode: mode}}})
	}
	for _, id := range named(asked.Parts) {
		wishes = append(wishes, &libraryv1.Wish{Wish: &libraryv1.Wish_SetPart{SetPart: &libraryv1.SetPart{PartId: id, On: true}}})
	}
	return wishes, nil
}

// named are the names in a list, each once.
func named(list []string) []string {
	list = slices.DeleteFunc(slices.Clone(list), func(id string) bool { return id == "" || slices.Contains(groupNames, id) })
	slices.Sort(list)
	return slices.Compact(list)
}

func do(ctx cliapp.RunContext, wishes []*libraryv1.Wish) (*libraryv1.GetChangeResponse, error) {
	for try := 1; ; try++ {
		plan, err := library.Ask(ctx, planProcedure, &libraryv1.PlanChangeRequest{Target: library.Target(ctx), Wishes: wishes}, &libraryv1.PlanChangeResponse{})
		if err != nil {
			return nil, err
		}
		if len(plan.GetBlockers()) > 0 {
			return nil, errors.New("nothing was changed: " + strings.Join(plan.GetBlockers(), " "))
		}
		if len(plan.GetChanges()) == 0 {
			return &libraryv1.GetChangeResponse{Finished: true}, nil
		}
		if err := library.Approval(plan); err != nil {
			return nil, err
		}
		started, err := library.SayYes(ctx, plan.GetPlanId(), plan.GetPlanDigest())
		if library.Moved(err) && try < planTries {
			continue
		}
		if err != nil {
			return nil, err
		}
		return library.Follow(ctx, started.GetChangeId(), lookAgain, nil)
	}
}

// item is one step, in the words Vrooli Bridge keeps with the computer.
type item struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Disposition string `json:"disposition"`
	Error       string `json:"error,omitempty"`
	Remediation string `json:"remediation,omitempty"`
}

func print(ctx cliapp.RunContext, ended *libraryv1.GetChangeResponse) error {
	items := []item{}
	for _, step := range ended.GetSteps() {
		change := step.GetChange()
		items = append(items, item{
			ID: change.GetId(), Kind: plain(change.GetKind().String(), "CHANGE_KIND_"), Name: change.GetSubjectId(),
			Disposition: plain(step.GetState().String(), "STEP_STATE_"), Error: step.GetError(), Remediation: step.GetNextAction(),
		})
	}
	if ctx.JSON() {
		// One line: Bridge reads the output of a remote command line by line.
		return json.NewEncoder(ctx.Stdout()).Encode(map[string]any{"items": items})
	}
	if len(items) == 0 {
		_, err := io.WriteString(ctx.Stdout(), "It is already so. Nothing changed.\n")
		return err
	}
	for _, one := range items {
		if _, err := fmt.Fprintln(ctx.Stdout(), strings.TrimSpace(strings.Join([]string{one.Disposition + ":", one.Name, one.Error, one.Remediation}, " "))); err != nil {
			return err
		}
	}
	return nil
}

func plain(value, prefix string) string {
	return strings.ToLower(strings.TrimPrefix(value, prefix))
}

// outcome fails when a step was not done. Code 2 is kept for a computer that has
// everything and still waits for a person, which readiness answers.
func outcome(ended *libraryv1.GetChangeResponse) error {
	if failed := library.ChangeOutcome(ended); failed != nil {
		return errors.New(failed.Error())
	}
	return nil
}
