// Package catalog renders the shared model and adapter lifecycle. Each domain
// supplies its generated response so JSON output retains the wire contract.
package catalog

import (
	"context"
	"fmt"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"google.golang.org/protobuf/proto"

	"image-tools/cli/internal/jobstate"
)

type Kind string

const (
	Model   Kind = "Model"
	Adapter Kind = "Adapter"
)

func (k Kind) group() string { return strings.ToLower(string(k)) + "s" }

type registration interface {
	proto.Message
	GetAlreadyInstalled() bool
	GetJobId() string
	GetEtaSeconds() int32
}
type installation interface {
	registration
	GetSizeMbApprox() int32
}

func (k Kind) Install(ctx cliapp.RunContext, core *cliapp.ScenarioApp, id string, response installation) error {
	confirm := []string{fmt.Sprintf("`%s get %s` — confirm the install state", k.group(), id)}
	if response.GetAlreadyInstalled() {
		return cliapp.RenderProtoMutation(ctx, response, cliapp.MutationReport{Result: []string{fmt.Sprintf("%s %s is already installed.", k, id)}, Changes: []string{"no download job submitted"}, NextCommand: confirm})
	}
	jobID := response.GetJobId()
	if jobID == "" {
		return fmt.Errorf("server returned no install job for %s", id)
	}
	purpose := "download"
	if k == Model {
		purpose = "model install or runtime-validation job"
	}
	submitted := fmt.Sprintf("Submitted %s for %s as job %s (~%ds, ~%dMB).", purpose, id, jobID, response.GetEtaSeconds(), response.GetSizeMbApprox())
	if !ctx.BoolFlag("wait") {
		return cliapp.RenderProtoMutation(ctx, response, cliapp.MutationReport{Result: []string{submitted}, NextCommand: []string{
			fmt.Sprintf("`jobs wait %s` — block once until the download finishes", jobID),
			fmt.Sprintf("`%s install %s --wait` — submit and block in one step", k.group(), id),
		}})
	}
	job, err := jobstate.WaitSuccess(context.Background(), core, jobID)
	if err != nil {
		return fmt.Errorf("install %w", err)
	}
	return cliapp.RenderProtoMutation(ctx, response, cliapp.MutationReport{Result: []string{fmt.Sprintf("Install of %s %s (job %s).", id, jobstate.DisplayName(job.State), job.Id)}, Changes: []string{submitted}, NextCommand: confirm})
}

func (k Kind) Remove(ctx cliapp.RunContext, id string, response interface {
	proto.Message
	GetRemoved() bool
}) error {
	result := fmt.Sprintf("Removed weights for %s.", id)
	if !response.GetRemoved() {
		result = fmt.Sprintf("%s %s had no installed weights to remove.", k, id)
	}
	return cliapp.RenderProtoMutation(ctx, response, cliapp.MutationReport{Result: []string{result}, NextCommand: []string{fmt.Sprintf("`%s get %s` — confirm the install state", k.group(), id)}})
}

func (k Kind) Import(ctx cliapp.RunContext, id, detail string, response registration) error {
	jobID := response.GetJobId()
	var result string
	var next []string
	switch {
	case response.GetAlreadyInstalled():
		result = fmt.Sprintf("Imported %s; weights already present.", id)
		next = []string{fmt.Sprintf("`%s get %s` — confirm the entry", k.group(), id)}
	case jobID == "":
		result = fmt.Sprintf("Registered %s (no install job submitted).", id)
		next = []string{fmt.Sprintf("`%s install %s` — install the weights", k.group(), id)}
	default:
		result = fmt.Sprintf("Registered %s and submitted install job %s (~%ds).", id, jobID, response.GetEtaSeconds())
		next = []string{fmt.Sprintf("`jobs wait %s` — block once until the download finishes", jobID), fmt.Sprintf("`%s get %s` — confirm the registered entry + install state", k.group(), id)}
	}
	return cliapp.RenderProtoMutation(ctx, response, cliapp.MutationReport{Result: []string{result}, Changes: []string{detail}, NextCommand: next})
}

// Findings counts informational notes separately from actionable issues.
func Findings[T any](ok bool, findings []T, format func(T) string, info func(T) bool) (string, []string) {
	results := make([]string, 0, len(findings))
	notes := 0
	for _, f := range findings {
		results = append(results, format(f))
		if info(f) {
			notes++
		}
	}
	status := "Catalog doctor passed."
	if !ok {
		status = fmt.Sprintf("Catalog doctor found %d issue(s).", len(findings)-notes)
	}
	if notes > 0 {
		status += fmt.Sprintf(" %d informational note(s) need no action for normal use.", notes)
	}
	return status, results
}
