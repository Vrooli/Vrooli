package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"agent-manager/cli/domains"
	"agent-manager/cli/internal/support"
	"agent-manager/internal/goalhome"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	appName        = "agent-manager"
	appVersion     = "0.1.0"
	defaultAPIBase = ""
)

var (
	buildFingerprint = "unknown"
	buildTimestamp   = "unknown"
	buildSourceRoot  = ""
)

type App struct {
	core                 *cliapp.ScenarioApp
	services             *Services
	journeyReceiptReader goalhome.JourneyReceiptReader
}

type subcommandHandler func([]string) error

func dispatchSubcommand(args []string, group string, handlers map[string]subcommandHandler) error {
	if len(args) == 0 {
		return nil
	}
	if args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		return nil
	}
	if handler, ok := handlers[args[0]]; ok {
		return handler(args[1:])
	}
	message := fmt.Sprintf("unknown %s subcommand: %s\n\nRun 'agent-manager %s help' for usage", group, args[0], group)
	options := make([]string, 0, len(handlers))
	for name := range handlers {
		options = append(options, name)
	}
	if nearest := cliutil.NearestString(args[0], options, 2); nearest != "" {
		message += fmt.Sprintf("\nDid you mean 'agent-manager %s %s'?", group, nearest)
	}
	return errors.New(message)
}

func NewApp() (*App, error) {
	app := &App{}
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name:             appName,
		Version:          appVersion,
		Description:      "Agent Manager CLI",
		DefaultAPIBase:   defaultAPIBase,
		ExtraAPIEnvVars:  []string{"API_BASE_URL", "VITE_API_BASE_URL"},
		BuildFingerprint: buildFingerprint,
		BuildTimestamp:   buildTimestamp,
		BuildSourceRoot:  buildSourceRoot,
		AllowAnonymous:   true,
		Preflight: func(_ cliapp.Command, global cliapp.GlobalOptions, _ *cliapp.ScenarioApp) error {
			return rejectUnsupportedNodeTarget(global.Node)
		},
		CommandGroups: func(core *cliapp.ScenarioApp) []cliapp.CommandGroup {
			app.core = core
			return app.customCommandGroups()
		},
		SubcommandGroups: func(core *cliapp.ScenarioApp) []cliapp.SubcommandGroup {
			app.core = core
			return domains.SubcommandGroups(app.dependencies())
		},
	})
	if err != nil {
		return nil, err
	}
	app.core = core
	app.services = NewServices(core.APIClient)
	return app, nil
}

func rejectUnsupportedNodeTarget(node string) error {
	node = strings.TrimSpace(node)
	if node == "" {
		return nil
	}
	return fmt.Errorf("agent-manager does not support remote --node routing for %q; use an addressed scenario command or Web Console", node)
}

func (a *App) Run(args []string) error {
	return a.core.CLI.Run(args)
}

func (a *App) customCommandGroups() []cliapp.CommandGroup {
	return domains.CommandGroups(a.dependencies())
}

func (a *App) commandGroups() []cliapp.CommandGroup {
	return append(a.core.StandardBaseCommandGroups(cliapp.StandardBaseCommandOptions{}), a.customCommandGroups()...)
}

func (a *App) dependencies() support.Dependencies {
	return support.Dependencies{
		Profile:          a.cmdProfile,
		Declarations:     a.cmdDeclarations,
		Workflow:         a.cmdWorkflow,
		Watch:            a.cmdWatch,
		Effort:           a.cmdEffort,
		Investigation:    a.cmdInvestigation,
		Task:             a.cmdTask,
		TaskGet:          a.taskGet,
		TaskCreate:       a.taskCreate,
		Run:              a.cmdRun,
		RunCommands:      a.runCommands(),
		UsageCommands:    a.usageCommands(),
		UsageRunningRuns: a.usageRunningRuns,
		Now:              ambient.Now,
		Runner:           a.cmdRunner,
		Policy:           a.cmdPolicy,
		PermissionPolicy: a.cmdPermissionPolicy,
		Settings:         a.cmdSettings,
		Maintenance:      a.cmdMaintenance,
		Storage:          a.cmdStorage,
		StandingGrants:   a.cmdStandingGrants,
		Health:           a.cmdHealth,
		Events:           a.cmdEvents,
		Subscription:     a.cmdSubscription,
		Conversation:     a.cmdConversation,
		ScenarioSmoke:    a.cmdScenarioSmoke,
	}
}

// usageRunningRuns reads a complete bounded census of active runs and fresh
// indexed sessions for the usage-capacity estimate. Indexed transcripts are
// included only while their owner reports recent activity; stale historical
// RUNNING labels do not enter the denominator. If more than 10,000 runs are
// active, fail closed rather than compute rates from a partial denominator.
func (a *App) usageRunningRuns() ([]*domainpb.Run, error) {
	const pageSize = 500
	const maxRuns = 10000
	all := make([]*domainpb.Run, 0)
	for _, origin := range []string{"agent_manager", "operator_sessions"} {
		for offset := 0; offset < maxRuns; offset += pageSize {
			body, runs, err := a.services.Runs.List(RunListFilter{Limit: pageSize, Offset: offset, Status: "running", Origin: origin})
			if err != nil {
				return nil, err
			}
			var page apipb.ListRunsResponse
			if err := unmarshalProtoResponse(body, &page); err != nil {
				return nil, fmt.Errorf("decode running %s capacity census: %w", origin, err)
			}
			for _, run := range runs {
				if origin == "operator_sessions" && !freshIndexedSession(run, ambient.Now().UTC()) {
					continue
				}
				all = append(all, run)
			}
			if !page.GetHasMore() {
				break
			}
			if offset+pageSize >= maxRuns {
				return nil, fmt.Errorf("running %s census exceeds %d; refusing a partial capacity denominator", origin, maxRuns)
			}
		}
	}
	return all, nil
}

func freshIndexedSession(run *domainpb.Run, now time.Time) bool {
	if run == nil || run.GetUpdatedAt() == nil {
		return false
	}
	updated := run.GetUpdatedAt().AsTime()
	return !updated.After(now.Add(time.Minute)) && !updated.Before(now.Add(-10*time.Minute))
}

func (a *App) runCommands() []cliapp.Command {
	type entry struct {
		name, description, usage string
		run                      func([]string) error
	}
	entries := []entry{
		{"activity", "Observe physical executing work and coverage", "agent-manager run activity [--json]", a.runActivity},
		{"queue", "Summarize run status and execution modes", "agent-manager run queue [--json]", a.runQueue},
		{"list", "List runs", "agent-manager run list [options]", a.runList},
		{"get", "Get a run", "agent-manager run get <id> [--json]", a.runGet},
		{"identity", "Show the current Agent Manager run identity", "agent-manager run identity [--json]", a.runIdentity},
		{"import-identity", "Resolve imported harness session provenance", "agent-manager run import-identity --harness kind --session-id id [--json]", a.runImportIdentity},
		{"report", "Show bounded investigation diagnostics and the run's weighted token spend (--facts: invocation facts)", "agent-manager run report <id> [--children] [--weights sol=10,luna=1] [--facts] [--json]", a.runReport},
		{"attach", "Attach an operator-started harness session", "agent-manager run attach --harness-kind kind --harness-session-id id [options]", a.runAttach},
		{"detach", "Close an attached harness session", "agent-manager run detach <id> [--reason text]", a.runDetach},
		{"recent", "Show recent work and evidence-bounded durability", "agent-manager run recent [--limit n] [--json]", a.runRecent},
		{"result", "Show final-output and structured-result provenance", "agent-manager run result <id>", a.runResult},
		{"artifact", "Store exact bytes as an artifact for the current active run", "agent-manager run artifact <file> --type <log|validation|summary|other> [--name <basename>] [--json]", a.runArtifact},
		{"ledger", "Show cross-scenario receipt ledger", "agent-manager run ledger <id> [--with-projections] [--json]", a.runLedger},
		{"import-transcript", "Adopt an external harness transcript as a read-only run", "agent-manager run import-transcript <path> [--runner type] [--label value] [--local-owner] [--json]", a.runImportTranscript},
		{"assign-workload", "Assign explicit workload attribution to an existing run", "agent-manager run assign-workload <id> --kind kind --key key [--instance value] [--local-owner] [--json]", a.runAssignWorkload},
		{"import-session-corpus", "Import a bounded, reproducible governed runner-session corpus", "agent-manager run import-session-corpus [--runners codex,claude-code] [--from RFC3339] [--to RFC3339] [--per-month n] [--limit n] [--json]", a.runImportSessionCorpus},
		{"import-sweep", "Run one Transcript Indexer pass over every transcript root now", "agent-manager run import-sweep [--json]", a.runImportSweep},
		{"tools", "Show tool calls and failures", "agent-manager run tools <id> [--failed] [--json]", a.runTools},
		{"messages", "Inspect messages in one known run", "agent-manager run messages <id> [--all] [--range start:end] [--grep text]", a.runMessages},
		{"receipts", "Show observed receipt state and evidence", "agent-manager run receipts <id> [--json]", a.runReceipts},
		{"get-by-tag", "Get a run by tag", "agent-manager run get-by-tag <tag>", a.runGetByTag},
		{"create", "Create and start a run", "agent-manager run create [options]", a.runCreate},
		{"delete", "Delete a run", "agent-manager run delete <id>", a.runDelete},
		{"stop", "Stop a run", "agent-manager run stop <id>", a.runStop},
		{"stop-by-tag", "Stop runs by tag", "agent-manager run stop-by-tag <tag>", a.runStopByTag},
		{"stop-all", "Stop all matching runs", "agent-manager run stop-all [options]", a.runStopAll},
		{"quiesce", "Drain in-flight scenario runs", "agent-manager run quiesce --scenario <scenario>", a.runQuiesce},
		{"continue", "Continue a run, or type into its running interactive session", "agent-manager run continue <id> --message <message> [--idempotency-key <key>] [--reinstall-goal]", a.runContinue},
		{"park", "Park a run", "agent-manager run park <id> --producer <p> --key <k> [--timeout 15m]\n  For a supervisor review, use --producer review-timer --key <RFC3339-time> and a timeout later than that time; requires the owning managed run's identity.", a.runPark},
		{"wake", "Wake a parked run", "agent-manager run wake (<id> | --key <key> [--producer children]) [--result <r>]", a.runWake},
		{"await-result", "Read a run's awaited result", "agent-manager run await-result <id>", a.runAwaitResult},
		{"review-access", "Review pending run permissions as the local owner", "agent-manager run review-access <id> --local-owner", a.runReviewAccess},
		{"resume-from-failed", "Create a recovery run from a failed or cancelled run", "agent-manager run resume-from-failed <id> [--context text] [--json]", a.runResumeFromFailed},
		{"recover", "Reconcile execution or retry failed sandbox finalization", "agent-manager run recover <id>", a.runRecover},
		{"apply-investigation", "Apply investigation recommendations", "agent-manager run apply-investigation <id>", a.runApplyInvestigation},
		{"sandbox-sync", "Sync run state from sandbox", "agent-manager run sandbox-sync <id>", a.runSandboxSync},
		{"approve", "Approve run changes", "agent-manager run approve <id>", a.runApprove},
		{"reject", "Reject run changes", "agent-manager run reject <id>", a.runReject},
		{"diff", "Show sandbox diff", "agent-manager run diff <id> [--stat]", a.runDiff},
		{"events", "Show or follow run events", "agent-manager run events <id> [--follow] [--stats] [--failed] [--after-sequence N] [--limit N] [--json]", a.runEvents},
		{"wait", "Block until a run settles, or until a direct child of a parent settles", "agent-manager run wait <run-id> | --children <parent-run-id> [--since RFC3339] [--timeout 30m] [--json]", a.runWait},
		{"tree", "Show a run and its descendants: depth, status, runner/model, goal delivery, elapsed, weighted tokens, orphans", "agent-manager run tree <run-id> [--json]", a.runTree},
	}
	commands := make([]cliapp.Command, 0, len(entries))
	for _, item := range entries {
		// cliapp dispatches registered subcommands directly, bypassing cmdRun.
		// Keep the run-identity boundary here as well as in cmdRun so both the
		// legacy dispatcher and the discoverable command tree enforce it.
		name, run := item.name, item.run
		command := support.Command(name, item.description, func(args []string) error {
			if err := rejectRunIdentityLifecycleCommand(name); err != nil {
				return err
			}
			return run(args)
		})
		command.Usage = item.usage
		if item.name == "list" || item.name == "create" || item.name == "wait" {
			command.HelpText = support.FlagHelp(item.run)
		}
		if item.name == "wait" {
			// The wait reports an unreachable Agent Manager itself (exit 6) so a
			// caller can fall back to native sub-agents; the generic API
			// preflight would end it with exit 1 instead.
			offline := false
			command.NeedsAPIOverride = &offline
			command.HelpText += "\n\nSettled means terminal, or needs_review with the worker exited. --children reports children that settled at or after --since (default: now) and the ones still live; pass the printed observed_at as --since next time. Exit codes: 0 condition held; 5 --timeout elapsed with work still live; 6 Agent Manager unreachable (continue with native sub-agents); 1 any other error."
		}
		if item.name == "list" || item.name == "get" {
			command.HelpText += "\n\nSnapshot only: this command does not wait for progress, so do not repeat it as a heartbeat. To wait, block once: `agent-manager run wait <run-id>` until a run settles, or `agent-manager run wait --children <parent-run-id>` until one of its children does. To watch an effort's runs, read `agent-manager run tree <root-run-id>` or `agent-manager effort compact`."
		}
		if item.name == "tools" {
			command.HelpText = "Shows the bounded tool-call summary and tool events for one known run. Use --failed to show failed tool results only.\n\nOptions:\n  --failed                       Show failed tool events only\n  --json                         Print the summary and events as JSON: project_owned_tool_calls, external_tool_calls, tools[] (name, calls, successes, failures, unresolved, returned, unknown_outcome), events[] (sequence, kind call|result, tool, outcome, error)\n\nThis is a diagnostic read; use run report first for a compact overview."
		}
		if item.name == "events" {
			command.HelpText = strings.Join([]string{
				"Shows or follows the event stream for one run. Use --failed to filter failed tool results.",
				"",
				"Options:",
				"  --follow                       Stream events in real time",
				"  --stats                        Show retained event counts without payloads",
				"  --failed                       Show failed tool-result events only",
				"  --after-sequence <n>           Return events after this sequence",
				"  --limit <n>                    Maximum number of events",
				"  --json                         Print complete event payloads, including tool output",
				"",
				"To inspect shell or other tool output without reading Agent Manager state files, run `agent-manager run events <id> --json` and read `.events[].tool_result.output`.",
			}, "\n")
		}
		commands = append(commands, command)
	}
	// Keep the richer local `run events` view for statistics, failed-result filtering,
	// and WebSocket following. This separate typed page is the governed bounded
	// Connect surface for workflow consumers.
	commands = append(commands, runEventPageCommand(), runAccountingCommand())
	return commands
}

func runAccountingCommand() cliapp.Command {
	command := cliapp.Command{
		Name: "accounting", Description: "Read one run's authoritative metered accounting", NeedsAPI: true,
		Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "run_id", Required: true, Description: "Run UUID"}}},
	}
	return command.WithPrimitive(cliapp.ProtoList(
		func(op cliapp.OperationContext) (*apipb.RunAccounting, error) {
			h, base := cliapp.NewConnectHTTPClient(op.Core())
			response, err := apiconnect.NewAgentManagerServiceClient(h, base).GetRunAccounting(context.Background(), connect.NewRequest(&apipb.GetRunAccountingRequest{RunId: op.Positional("run_id")}))
			if err != nil {
				return nil, err
			}
			return response.Msg, nil
		},
		func(_ cliapp.OperationContext, row *apipb.RunAccounting) cliapp.ListReport {
			return cliapp.ListReport{Summary: []string{fmt.Sprintf("Run accounting: tokens_known=%t non_cache=%d cache_read=%d charge_measured=%t", row.GetTokensKnown(), row.GetNonCacheTokens(), row.GetCacheReadTokens(), row.GetChargeMeasured())}}
		},
	))
}

func runEventPageCommand() cliapp.Command {
	command := cliapp.Command{
		Name:        "event-page",
		Description: "Read one bounded typed page from a run event stream",
		NeedsAPI:    true,
		Args: cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "run_id", Required: true, Description: "Run UUID"}},
			Flags: []cliapp.Flag{
				{Name: "limit", Default: "100", Description: "Maximum events (1-1000)"},
				{Name: "after-sequence", Description: "Resume after this event sequence", Bind: cliapp.FlagBind{Field: "after_sequence"}},
				{Name: "summary-only", Bool: true, Description: "Return page counts and latest sequence without event payloads", Bind: cliapp.FlagBind{Field: "summary_only"}},
			},
		},
	}
	return command.WithPrimitive(cliapp.ProtoList(
		func(op cliapp.OperationContext) (*apipb.GetRunEventsResponse, error) {
			limitValue, err := strconv.ParseInt(op.Flag("limit"), 10, 32)
			if err != nil || limitValue < 1 || limitValue > 1000 {
				return nil, fmt.Errorf("limit must be between 1 and 1000")
			}
			request := &apipb.GetRunEventsRequest{RunId: op.Positional("run_id"), Limit: proto.Int32(int32(limitValue)), SummaryOnly: op.BoolFlag("summary-only")}
			if op.FlagProvided("after-sequence") {
				sequence, parseErr := strconv.ParseInt(op.Flag("after-sequence"), 10, 64)
				if parseErr != nil || sequence < 0 {
					return nil, fmt.Errorf("after-sequence must be a non-negative integer")
				}
				request.AfterSequence = proto.Int64(sequence)
			}
			h, base := cliapp.NewConnectHTTPClient(op.Core())
			response, err := apiconnect.NewAgentManagerServiceClient(h, base).GetRunEvents(context.Background(), connect.NewRequest(request))
			if err != nil {
				return nil, err
			}
			if request.SummaryOnly && (response.Msg.GetSummary() == nil || len(response.Msg.GetEvents()) != 0) {
				return nil, fmt.Errorf("agent-manager API did not return the requested payload-free event summary")
			}
			return response.Msg, nil
		},
		func(_ cliapp.OperationContext, response *apipb.GetRunEventsResponse) cliapp.ListReport {
			if summary := response.GetSummary(); summary != nil {
				return cliapp.ListReport{Summary: []string{fmt.Sprintf("Run event summary: latest_sequence=%d (has_more=%t)", summary.GetLatestSequence(), response.GetHasMore())}}
			}
			return cliapp.ListReport{Summary: []string{fmt.Sprintf("Run event page: %d events (has_more=%t)", len(response.GetEvents()), response.GetHasMore())}}
		},
	))
}

func formatEnumValue(value fmt.Stringer, prefix, separator string) string {
	if value == nil {
		return ""
	}
	name := strings.TrimPrefix(value.String(), prefix)
	name = strings.ToLower(name)
	if separator != "_" {
		name = strings.ReplaceAll(name, "_", separator)
	}
	return name
}

func formatTimestamp(timestamp *timestamppb.Timestamp) string {
	if timestamp == nil {
		return ""
	}
	return timestamp.AsTime().UTC().Format(time.RFC3339)
}

func trimTimestamp(value string) string {
	if len(value) > 19 {
		return value[:19]
	}
	return value
}

func formatDuration(duration *durationpb.Duration) string {
	if duration == nil {
		return ""
	}
	return duration.AsDuration().String()
}

func parseRunMode(value string) domainpb.RunMode {
	switch strings.ToLower(value) {
	case "sandboxed":
		return domainpb.RunMode_RUN_MODE_SANDBOXED
	case "in_place", "in-place":
		return domainpb.RunMode_RUN_MODE_IN_PLACE
	default:
		return domainpb.RunMode_RUN_MODE_UNSPECIFIED
	}
}

// apiError enriches a failed API call's error with the human-readable message
// (and recovery hint) the agent-manager API returns in the JSON error body.
// The shared cliutil client parses the legacy `error` key, but agent-manager's
// proto error envelope carries the message under `message` (+ a hint under
// details.fields.hint), so a validation rejection would otherwise surface only
// as "api error (400): HTTP 400". The full body is preserved on the typed
// cliutil.APIError (RawResponse); when it has no usable message the original
// transport error is returned unchanged. The optional body argument (returned
// by service wrappers) is used as a fallback source.
func apiError(body []byte, err error) error {
	if err == nil {
		return nil
	}
	raw := body
	var apiErr *cliutil.APIError
	if errors.As(err, &apiErr) && len(apiErr.RawResponse) > 0 {
		raw = apiErr.RawResponse
	}
	var parsed struct {
		Message string `json:"message"`
		Details struct {
			Fields struct {
				Hint struct {
					StringValue string `json:"string_value"`
				} `json:"hint"`
			} `json:"fields"`
		} `json:"details"`
	}
	if jsonErr := json.Unmarshal(raw, &parsed); jsonErr == nil && strings.TrimSpace(parsed.Message) != "" {
		msg := strings.TrimSpace(parsed.Message)
		if hint := strings.TrimSpace(parsed.Details.Fields.Hint.StringValue); hint != "" && !strings.Contains(msg, hint) {
			msg = msg + "\nhint: " + hint
		}
		return errors.New(msg)
	}
	return err
}

func parseExecutionMode(value string) domainpb.ExecutionMode {
	switch strings.ToLower(value) {
	case "codec_pipe", "codec-pipe":
		return domainpb.ExecutionMode_EXECUTION_MODE_CODEC_PIPE
	case "interactive":
		return domainpb.ExecutionMode_EXECUTION_MODE_INTERACTIVE
	case "attached":
		return domainpb.ExecutionMode_EXECUTION_MODE_ATTACHED
	default:
		return domainpb.ExecutionMode_EXECUTION_MODE_UNSPECIFIED
	}
}

func protoString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

var cliProtoMarshalOptions = protojson.MarshalOptions{
	UseProtoNames:   true,
	EmitUnpopulated: false,
}

func marshalProtoJSON(msg proto.Message) string {
	if msg == nil {
		return ""
	}
	data, err := cliProtoMarshalOptions.Marshal(msg)
	if err != nil {
		return ""
	}
	return string(data)
}

func parseSandboxConfig(value, filePath string) (*domainpb.SandboxConfig, error) {
	value = strings.TrimSpace(value)
	filePath = strings.TrimSpace(filePath)
	if value == "" && filePath == "" {
		return nil, nil
	}
	var data []byte
	if filePath != "" {
		loaded, err := os.ReadFile(filePath)
		if err != nil {
			return nil, fmt.Errorf("read sandbox config file: %w", err)
		}
		data = loaded
	} else {
		data = []byte(value)
	}
	var cfg domainpb.SandboxConfig
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("invalid sandbox config JSON: %w", err)
	}
	return &cfg, nil
}

// applySandboxModeOverride parses --sandbox-mode and applies it to cfg.
// Empty input is a no-op (preserves the existing mode); non-empty input
// must match one of: off, tracking, protected (case-insensitive). When
// cfg is nil and a non-empty mode is requested the caller is expected
// to construct a SandboxConfig before calling — see profileUpdate's
// "build one if missing" branch.
func applySandboxModeOverride(cfg *domainpb.SandboxConfig, mode string) (*domainpb.SandboxConfig, error) {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		return cfg, nil
	}
	if cfg == nil {
		cfg = &domainpb.SandboxConfig{}
	}
	switch strings.ToLower(mode) {
	case "off":
		cfg.Mode = domainpb.SandboxMode_SANDBOX_MODE_OFF
	case "tracking":
		cfg.Mode = domainpb.SandboxMode_SANDBOX_MODE_TRACKING
	case "protected":
		cfg.Mode = domainpb.SandboxMode_SANDBOX_MODE_PROTECTED
	default:
		return nil, fmt.Errorf("invalid sandbox mode %q: expected one of off, tracking, protected", mode)
	}
	return cfg, nil
}

// profileSandboxMode renders the sandbox mode for human display.
// Returns "off"/"tracking"/"protected"/"-"; "-" means the profile has
// no SandboxConfig set, in which case the run-time default applies.
func profileSandboxMode(p *domainpb.AgentProfile) string {
	if p == nil || p.SandboxConfig == nil {
		return "-"
	}
	switch p.SandboxConfig.Mode {
	case domainpb.SandboxMode_SANDBOX_MODE_OFF:
		return "off"
	case domainpb.SandboxMode_SANDBOX_MODE_TRACKING:
		return "tracking"
	case domainpb.SandboxMode_SANDBOX_MODE_PROTECTED:
		return "protected"
	default:
		return "default"
	}
}

func applySandboxRetention(cfg *domainpb.SandboxConfig, mode, ttl string) (*domainpb.SandboxConfig, error) {
	mode = strings.TrimSpace(mode)
	ttl = strings.TrimSpace(ttl)
	if mode == "" && ttl == "" {
		return cfg, nil
	}
	if cfg == nil {
		cfg = &domainpb.SandboxConfig{}
	}
	if cfg.Lifecycle == nil {
		cfg.Lifecycle = &domainpb.SandboxLifecycleConfig{}
	}

	if mode != "" {
		switch strings.ToLower(mode) {
		case "keep_active":
			cfg.Lifecycle.StopOn = nil
			cfg.Lifecycle.DeleteOn = nil
		case "stop_on_terminal":
			cfg.Lifecycle.StopOn = []domainpb.SandboxLifecycleEvent{
				domainpb.SandboxLifecycleEvent_SANDBOX_LIFECYCLE_EVENT_TERMINAL,
			}
			cfg.Lifecycle.DeleteOn = nil
		case "delete_on_terminal":
			cfg.Lifecycle.StopOn = []domainpb.SandboxLifecycleEvent{
				domainpb.SandboxLifecycleEvent_SANDBOX_LIFECYCLE_EVENT_TERMINAL,
			}
			cfg.Lifecycle.DeleteOn = []domainpb.SandboxLifecycleEvent{
				domainpb.SandboxLifecycleEvent_SANDBOX_LIFECYCLE_EVENT_TERMINAL,
			}
		default:
			return nil, fmt.Errorf("invalid sandbox retention mode: %s", mode)
		}
	}

	if ttl != "" {
		parsed, err := time.ParseDuration(ttl)
		if err != nil {
			if fallback, fallbackErr := time.ParseDuration(ttl + "s"); fallbackErr == nil {
				parsed = fallback
			} else {
				return nil, fmt.Errorf("invalid sandbox retention ttl: %w", err)
			}
		}
		cfg.Lifecycle.Ttl = durationpb.New(parsed)
	}

	return cfg, nil
}
