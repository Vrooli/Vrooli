// Package provider exposes Brand Manager's shared ScenarioValidationService
// contract directly for operators and Test Genie troubleshooting.
package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"connectrpc.com/connect"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	scenariovalidationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"

	"github.com/vrooli/cli-core/cliapp"
)

const GroupName = "provider"

const revisionHeader = "X-Brand-Preview-Revision"

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	group, err := cliapp.LoadFromManifest(manifest, GroupName, map[string]func(cliapp.RunContext) error{
		"ScenarioValidationService.ValidateScenario": h.validationCommand().Run,
		"ScenarioValidationService.PreviewFix":       func(ctx cliapp.RunContext) error { return h.fix(ctx, false) },
		"ScenarioValidationService.ApplyFix":         func(ctx cliapp.RunContext) error { return h.fix(ctx, true) },
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("provider: load from manifest: %w", err)
	}
	return group, nil
}

type handlers struct {
	client scenariovalidationconnect.ScenarioValidationServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{client: scenariovalidationconnect.NewScenarioValidationServiceClient(httpClient, baseURL)}
}

func (h *handlers) validationCommand() cliapp.PrimitiveHandler {
	return cliapp.ProtoListOutcome(h.validate, func(ctx cliapp.OperationContext, resp *scenariovalidationv1.ValidateScenarioResponse) cliapp.ListReport {
		return validationReport(resp, ctx.Flag("path"))
	}, validationOutcome)
}

func (h *handlers) validate(ctx cliapp.OperationContext) (*scenariovalidationv1.ValidateScenarioResponse, error) {
	resp, err := h.client.ValidateScenario(context.Background(), connect.NewRequest(&scenariovalidationv1.ValidateScenarioRequest{
		Scenario: ctx.Positional("scenario"),
		Path:     ctx.Flag("path"),
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("validate branding provider scenario", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no provider validation response")
	}
	if resp.Msg.GetScenario() != ctx.Positional("scenario") {
		return nil, fmt.Errorf("expected validation for %q, received results for %q", ctx.Positional("scenario"), resp.Msg.GetScenario())
	}
	return resp.Msg, nil
}

// fix previews (or applies) the provider's deterministic fixers for one
// scenario, optionally restricted to named rules.
func (h *handlers) fix(ctx cliapp.RunContext, apply bool) error {
	scenario := ctx.Positional("scenario")
	rules := splitRuleIDs(ctx.FlagValues("rule"))
	if ctx.FlagProvided("rule") && len(rules) == 0 {
		return fmt.Errorf("--rule requires a branding question")
	}
	req := connect.NewRequest(&scenariovalidationv1.FixRequest{
		Scenario: scenario,
		Path:     ctx.Flag("path"),
		RuleIds:  rules,
	})
	var (
		resp *connect.Response[scenariovalidationv1.FixResponse]
		err  error
		verb = "preview branding fixes"
	)
	if apply {
		if ctx.FlagProvided("revision") {
			revision := strings.TrimSpace(ctx.Flag("revision"))
			if !validRevision.MatchString(revision) {
				return fmt.Errorf("--revision requires the 64-character revision supplied by provider fix")
			}
			req.Header().Set(revisionHeader, revision)
		}
		verb = "apply branding fixes"
		resp, err = h.client.ApplyFix(context.Background(), req)
	} else {
		resp, err = h.client.PreviewFix(context.Background(), req)
	}
	if err != nil {
		return cliapp.WrapAPIError(fmt.Sprintf("%s for %q", verb, scenario), err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no fix response")
	}
	if resp.Msg.GetScenario() != scenario {
		return fmt.Errorf("the repair response names a different app. Inspect %q before continuing", scenario)
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, fixReport(req.Msg, resp, apply))
}

func fixReport(req *scenariovalidationv1.FixRequest, resp *connect.Response[scenariovalidationv1.FixResponse], apply bool) cliapp.MutationReport {
	scenario, rules := req.GetScenario(), req.GetRuleIds()
	changes := make([]string, 0, len(resp.Msg.GetCandidates()))
	for _, c := range resp.Msg.GetCandidates() {
		state := "preview"
		if c.GetApplied() {
			state = "applied"
		}
		changes = append(changes, fmt.Sprintf("[%s] %s → %s — %s", state, c.GetRuleId(), c.GetFilePath(), c.GetDescription()))
	}
	result := append([]string{fmt.Sprintf("%d branding fix candidate(s) for %s.", len(resp.Msg.GetCandidates()), resp.Msg.GetScenario())}, resp.Msg.GetMessages()...)
	next := []string{fmt.Sprintf("`%s` - re-check branding findings", command("validate", scenario, req.GetPath()))}
	if !apply && len(resp.Msg.GetCandidates()) > 0 {
		applyCommand := command("fix-apply", scenario, req.GetPath(), rules...)
		if revision := resp.Header().Get(revisionHeader); validRevision.MatchString(revision) {
			applyCommand += " --revision " + revision
			next = append([]string{fmt.Sprintf("`%s` - apply these fixes", applyCommand)}, next...)
		} else {
			result = append(result, "Preview revision unavailable. Refresh Brand Manager before applying reviewed fixes.")
		}
	}
	return cliapp.MutationReport{Result: result, Changes: changes, NextCommand: next}
}

// Suggested commands must keep the preview target and rule selection intact.
func command(verb, scenario, path string, rules ...string) string {
	args := []string{"brand-manager", "provider", verb, scenario}
	if path != "" {
		args = append(args, "--path", path)
	}
	for _, rule := range rules {
		args = append(args, "--rule", rule)
	}
	for i, arg := range args {
		if !plainArg.MatchString(arg) {
			args[i] = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
		}
	}
	return strings.Join(args, " ")
}

var validRevision = regexp.MustCompile("^[0-9a-f]{64}$")
var plainArg = regexp.MustCompile("^[a-zA-Z0-9_./-]+$")

// splitRuleIDs accepts repeated and comma-separated --rule values.
func splitRuleIDs(values []string) []string {
	var out []string
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}
