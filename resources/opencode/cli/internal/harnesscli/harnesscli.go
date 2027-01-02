// Package harnesscli registers `resource-opencode harness ...`: the executable
// surface over the harness contract. It answers the questions higher layers
// actually ask: is a model admitted, what does this trace do, what does this
// error mean, what will this request cost, and is the projected config honest.
package harnesscli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/harnesscontract"
	"github.com/vrooli/vrooli/resources/opencode/cli/internal/configcli"
	"github.com/vrooli/vrooli/resources/opencode/cli/internal/telemetry"
)

// Handlers owns the I/O seams so the commands are testable.
type Handlers struct {
	GetEnv func(string) string
	Stdout io.Writer
	Stderr io.Writer
	Now    func() time.Time
}

// Default returns handlers wired to the process environment.
func Default() *Handlers {
	return &Handlers{GetEnv: os.Getenv, Stdout: os.Stdout, Stderr: os.Stderr, Now: time.Now}
}

// Commands returns the `harness` subcommand group.
func Commands(h *Handlers) cliapp.SubcommandGroup {
	if h == nil {
		h = Default()
	}
	return cliapp.SubcommandGroup{
		Name:        "harness",
		Description: "Query and verify the executable coding-harness contract",
		Subcommands: []cliapp.Command{
			{Name: "validate", Description: "Validate the contract and its state-machine invariants", Usage: "resource-opencode harness validate [--contract <path>] [--json]", Run: h.Validate},
			{Name: "show", Description: "Print the contract or one section", Usage: "resource-opencode harness show [section] [--contract <path>] [--json]", Run: h.Show},
			{Name: "trace", Description: "Walk events through a declared state machine", Usage: "resource-opencode harness trace --machine <name> --events a,b,c [--contract <path>] [--json]", Run: h.Trace},
			{Name: "classify", Description: "Classify an error into the contract taxonomy", Usage: "resource-opencode harness classify --error <text> [--error-type <type>] [--tool <name>] [--status <n>] [--empty] [--json]", Run: h.Classify},
			{Name: "summarize", Description: "Aggregate a batch of observations into layer and category counts", Usage: "resource-opencode harness summarize --input <jsonl-or-json> [--json]", Run: h.Summarize},
			{Name: "quote", Description: "Plan context and price a request from the behavior model", Usage: "resource-opencode harness quote --context <n> --messages <n> [--tools <n>] [--output <n>] [--cache-read <n>] [--cache-write <n>] [--input-price <usd-per-m>] [--output-price <usd-per-m>] [--json]", Run: h.Quote},
			{Name: "admit", Description: "Decide whether a model may run a role from measured evidence", Usage: "resource-opencode harness admit --role <role> --model <model> [--capabilities tools,code] [--evidence <path>] [--measurements <path>] [--digest <digest>] [--json]", Run: h.Admit},
			{Name: "evaluate", Description: "Combine probe admission with measured production behavior", Usage: "resource-opencode harness evaluate --role <role> --model <model> [--capabilities tools] [--evidence <path>] [--digest <digest>] [--measurements <path>] [--offline] [--db <path>] [--since 30d] [--check] [--json]", Run: h.Evaluate},
			{Name: "control", Description: "Decide whether a control is valid from a state and what it does", Usage: "resource-opencode harness control --operation <id> [--state <state>] [--event <event>] [--capabilities tools,code] [--json]", Run: h.Control},
			{Name: "plan", Description: "Simulate a control sequence from the machines' initial states", Usage: "resource-opencode harness plan --operations submit,message,interrupt[:event] [--capabilities tools,code] [--json]", Run: h.Plan},
			{Name: "apply", Description: "Execute a supported control through the harness transport (dry-run by default)", Usage: "resource-opencode harness apply --operation <id> --state <state> [--session <id>] [--event <event>] [--text <text>] [--model <provider/model>] [--agent <name>] [--capabilities <csv>] [--input key=value,...] [--confirm] [--execute] [--opencode <path>] [--server <url>] [--timeout-seconds 120] [--json]", Run: h.Apply},
			{Name: "permissions", Description: "List pending permission requests for a session", Usage: "resource-opencode harness permissions --session <id> [--opencode <path>] [--server <url>] [--json]", Run: h.Permissions},
			{Name: "wait", Description: "Wait for a session to become idle", Usage: "resource-opencode harness wait --session <id> [--timeout-seconds 600] [--opencode <path>] [--server <url>] [--json]", Run: h.Wait},
			{Name: "sessions", Description: "List live harness sessions", Usage: "resource-opencode harness sessions [--active] [--limit 20] [--json]", Run: h.Sessions},
			{Name: "messages", Description: "List messages for a live session", Usage: "resource-opencode harness messages --session <id> [--limit 20] [--order desc] [--json]", Run: h.Messages},
			{Name: "conformance", Description: "Check the projected OpenCode config against the contract and evidence", Usage: "resource-opencode harness conformance [--config <path>] [--policy <path>] [--identity-policy <path>] [--evidence <path>] [--measurements <path>] [--json]", Run: h.Conformance},
			{Name: "measure", Description: "Aggregate observed session telemetry and calibrate the behavior model", Usage: "resource-opencode harness measure [--db <path>] [--since 30d] [--session <id>] [--by model|agent|provider|tool|tree|all] [--top 10] [--write] [--measurements <path>] [--include-synthetic] [--exclude-provider <p>] [--exclude-model <m>] [--check] [--json]", Run: h.Measure},
			{Name: "audit", Description: "Run contract, projection, conformance, control and measurement checks as one verdict", Usage: "resource-opencode harness audit [--config <path>] [--policy <path>] [--identity-policy <path>] [--evidence <path>] [--measurements <path>] [--since 30d] [--db <path>] [--prices <path>] [--skip-projection] [--strict] [--json]", Run: h.Audit},
			{Name: "coverage", Description: "Compare contract transport bindings with the live harness API", Usage: "resource-opencode harness coverage [--check] [--opencode <path>] [--server <url>] [--json]", Run: h.Coverage},
			{Name: "reconcile", Description: "Compare measured session cost with a reviewed price catalog", Usage: "resource-opencode harness reconcile --prices <path> [--since 30d] [--db <path>] [--tolerance-percent 10] [--check] [--json]", Run: h.Reconcile},
		},
	}
}

// Validate loads and validates a contract. Any validation problem is printed as
// a list so one run is enough to repair the document.
func (h *Handlers) Validate(args []string) error {
	fs := flag.NewFlagSet("harness validate", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		if *asJSON {
			_ = writeJSON(h.Stdout, map[string]any{"valid": false, "error": err.Error()})
			return err
		}
		return err
	}
	summary := map[string]any{
		"valid":               true,
		"schema_version":      contract.SchemaVersion,
		"harness":             contract.Harness.ID,
		"contract_version":    contract.Harness.ContractVersion,
		"machines":            machineNames(contract),
		"required_probes":     contract.RequiredProbes(),
		"stages":              stageNames(contract),
		"controls":            len(contract.Controls.Operations),
		"transport":           contract.Transport.Adapter,
		"transport_supported": transportSupported(contract),
	}
	if *asJSON {
		return writeJSON(h.Stdout, summary)
	}
	fmt.Fprintf(h.Stdout, "contract %s/%s is valid\n", contract.Harness.ID, contract.Harness.ContractVersion)
	fmt.Fprintf(h.Stdout, "  machines: %s\n", strings.Join(machineNames(contract), ", "))
	fmt.Fprintf(h.Stdout, "  stages: %s\n", strings.Join(stageNames(contract), " -> "))
	fmt.Fprintf(h.Stdout, "  required probes: %s\n", strings.Join(contract.RequiredProbes(), ", "))
	fmt.Fprintf(h.Stdout, "  controls: %d\n", len(contract.Controls.Operations))
	fmt.Fprintf(h.Stdout, "  transport: %s (%d/%d operations executable)\n", contract.Transport.Adapter, transportSupported(contract), len(contract.Controls.Operations))
	return nil
}

// Show prints the whole contract or one named section.
func (h *Handlers) Show(args []string) error {
	fs := flag.NewFlagSet("harness show", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	section := ""
	if fs.NArg() > 0 {
		section = fs.Arg(0)
	}
	var value any = contract
	switch section {
	case "":
	case "harness":
		value = contract.Harness
	case "ladder", "capability_ladder":
		value = contract.CapabilityLadder
	case "probes", "probe_suite":
		value = contract.ProbeSuite
	case "machines":
		value = contract.Machines
	case "agents", "agent_profiles":
		value = contract.AgentProfiles
	case "taxonomy", "error_taxonomy":
		value = contract.ErrorTaxonomy
	case "behavior":
		value = contract.Behavior
	case "observed_values", "vocabulary":
		value = contract.ObservedValues
	case "admission":
		value = contract.Admission
	case "controls", "operations":
		value = contract.Controls
	case "measurement":
		value = contract.Measurement
	default:
		if machine, ok := contract.Machine(section); ok {
			value = machine
		} else {
			return fmt.Errorf("unknown section %q", section)
		}
	}
	if *asJSON || section != "" {
		return writeJSON(h.Stdout, value)
	}
	data, err := json.MarshalIndent(contract, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(h.Stdout, string(data))
	return err
}

// Trace walks a comma-separated event list and prints every applied step.
func (h *Handlers) Trace(args []string) error {
	fs := flag.NewFlagSet("harness trace", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	machineName := fs.String("machine", "run", "State machine name")
	events := fs.String("events", "", "Comma-separated event names, applied in order")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*events) == "" {
		return errors.New("--events is required")
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	machine, ok := contract.Machine(*machineName)
	if !ok {
		return fmt.Errorf("unknown machine %q; declared: %s", *machineName, strings.Join(machineNames(contract), ", "))
	}
	result := machine.Walk(splitEvents(*events))
	result.Machine = *machineName
	if *asJSON {
		if err := writeJSON(h.Stdout, result); err != nil {
			return err
		}
	} else {
		for _, step := range result.Steps {
			fmt.Fprintf(h.Stdout, "%d. %s --%s--> %s\n", step.Index+1, step.From, step.Event, step.To)
		}
		if result.Valid {
			fmt.Fprintf(h.Stdout, "valid; final state %s\n", result.FinalState)
		} else {
			fmt.Fprintf(h.Stdout, "invalid at state %s: %s\n", result.FinalState, result.Error)
		}
	}
	if !result.Valid {
		return errors.New(result.Error)
	}
	return nil
}

// Classify applies the ordered taxonomy to one observation.
func (h *Handlers) Classify(args []string) error {
	fs := flag.NewFlagSet("harness classify", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	message := fs.String("error", "", "Raw error text")
	errorType := fs.String("error-type", "", "Structured harness error type, e.g. permission.rejected")
	tool := fs.String("tool", "", "Tool name, when the observation is a tool result")
	status := fs.Int("status", 0, "HTTP status, when known")
	finish := fs.String("finish", "", "Provider finish reason")
	empty := fs.Bool("empty", false, "The assistant turn had no content and no tool call")
	toolCalls := fs.Bool("tool-calls", false, "The assistant turn contained tool calls")
	cancelled := fs.Bool("cancelled", false, "The run was cancelled")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	got := contract.Classify(harnesscontract.Observation{
		Error: *message, ErrorType: *errorType, Tool: *tool, HTTPStatus: *status,
		FinishReason: *finish, Empty: *empty, HasToolCalls: *toolCalls, Cancelled: *cancelled,
	})
	if *asJSON {
		return writeJSON(h.Stdout, got)
	}
	fmt.Fprintf(h.Stdout, "category=%s owner=%s retryable=%t retry_attempts=%d signal=%s\n", got.Category, got.Owner, got.Retryable, got.RetryAttempts, got.Signal)
	fmt.Fprintf(h.Stdout, "%s\n", got.Remediation)
	return nil
}

// Summarize aggregates a batch of observations so an operator can see which
// layer is failing instead of reading individual errors.
func (h *Handlers) Summarize(args []string) error {
	fs := flag.NewFlagSet("harness summarize", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	inputPath := fs.String("input", "", "JSON array or JSONL observations; - reads stdin")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*inputPath) == "" {
		return errors.New("--input is required (use - for stdin)")
	}
	var data []byte
	var err error
	if *inputPath == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(*inputPath)
	}
	if err != nil {
		return err
	}
	observations, err := parseObservations(data)
	if err != nil {
		return err
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	summary := contract.Summarize(observations)
	if *asJSON {
		return writeJSON(h.Stdout, summary)
	}
	fmt.Fprintf(h.Stdout, "observations=%d retryable=%d retry_budget=%d\n", summary.Total, summary.RetryableCount, summary.RetryBudget)
	for _, category := range summary.Categories {
		fmt.Fprintf(h.Stdout, "%-24s %-10s count=%d retryable=%t\n", category.Category, category.Owner, category.Count, category.Retryable)
	}
	return nil
}

func parseObservations(data []byte) ([]harnesscontract.Observation, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var out []harnesscontract.Observation
		if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
			return nil, fmt.Errorf("parse observations array: %w", err)
		}
		return out, nil
	}
	if strings.HasPrefix(trimmed, "{") && strings.Contains(trimmed, `"observations"`) {
		var wrapper struct {
			Observations []harnesscontract.Observation `json:"observations"`
		}
		if err := json.Unmarshal([]byte(trimmed), &wrapper); err == nil && wrapper.Observations != nil {
			return wrapper.Observations, nil
		}
	}
	var out []harnesscontract.Observation
	for index, line := range strings.Split(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var observation harnesscontract.Observation
		if err := json.Unmarshal([]byte(line), &observation); err != nil {
			return nil, fmt.Errorf("parse observation line %d: %w", index+1, err)
		}
		out = append(out, observation)
	}
	return out, nil
}

// Quote plans context and prices a request. The two answers are deliberately
// separate: one is a capacity decision, the other a billing decision.
func (h *Handlers) Quote(args []string) error {
	fs := flag.NewFlagSet("harness quote", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	contextWindow := fs.Int("context", 0, "Model context window in tokens")
	system := fs.Int("system", 0, "System prompt tokens")
	messages := fs.Int("messages", 0, "Conversation tokens")
	tools := fs.Int("tools", 0, "Number of tool schemas carried in the request")
	output := fs.Int("output", 0, "Output tokens requested")
	cacheRead := fs.Int("cache-read", 0, "Input tokens served from a cache")
	cacheWrite := fs.Int("cache-write", 0, "Input tokens written to a cache")
	inputPrice := fs.Float64("input-price", 0, "Input USD per million tokens")
	outputPrice := fs.Float64("output-price", 0, "Output USD per million tokens")
	cachedPrice := fs.Float64("cached-price", 0, "Cached input USD per million tokens (default: input * cache multiplier)")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	result := map[string]any{}
	if *contextWindow > 0 {
		result["context"] = contract.Behavior.PlanContext(harnesscontract.ContextInput{
			WindowTokens: *contextWindow, SystemTokens: *system, MessageTokens: *messages,
			ToolCount: *tools, OutputTokens: *output,
		})
	}
	if *inputPrice > 0 || *outputPrice > 0 {
		result["cost"] = contract.Behavior.QuoteCost(
			harnesscontract.Price{InputPerMillion: *inputPrice, OutputPerMillion: *outputPrice, CachedInputPerMillion: *cachedPrice},
			harnesscontract.Usage{
				InputTokens:       *system + *messages + *tools*contract.Behavior.Context.DefaultToolSchemaTokens,
				CachedInputTokens: *cacheRead,
				CacheWriteTokens:  *cacheWrite,
				OutputTokens:      *output,
			},
		)
	}
	if len(result) == 0 {
		return errors.New("provide --context for a capacity plan and/or --input-price/--output-price for a cost quote")
	}
	if *asJSON {
		return writeJSON(h.Stdout, result)
	}
	if plan, ok := result["context"].(harnesscontract.ContextPlan); ok {
		fmt.Fprintf(h.Stdout, "context used=%d/%d (%.1f%%) fits=%t compact=%t drop=%d method=%s\n", plan.UsedTokens, plan.UsableTokens, plan.Utilization*100, plan.Fits, plan.NeedsCompaction, plan.TokensToDrop, plan.CompressionMethod)
	}
	if quote, ok := result["cost"].(harnesscontract.CostQuote); ok {
		fmt.Fprintf(h.Stdout, "cost total=$%.4f baseline=$%.4f savings=$%.4f (%.1f%%)\n", quote.Total, quote.Baseline, quote.Savings, quote.SavingsPercent)
	}
	return nil
}

// Admit answers the capability question for one model and role.
func (h *Handlers) Admit(args []string) error {
	fs := flag.NewFlagSet("harness admit", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	role := fs.String("role", "", "Role name")
	model := fs.String("model", "", "Model identity")
	capabilities := fs.String("capabilities", "tools", "Comma-separated required capabilities")
	evidencePath := fs.String("evidence", "", "Evidence document path")
	measurementsPath := fs.String("measurements", "", "Measurement evidence path")
	digest := fs.String("digest", "", "Live model digest, when known")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*role) == "" || strings.TrimSpace(*model) == "" {
		return errors.New("--role and --model are required")
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	path := *evidencePath
	if path == "" {
		path = harnesscontract.EvidencePath(h.GetEnv)
	}
	evidence, err := harnesscontract.LoadEvidence(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var measurements *harnesscontract.MeasurementEvidence
	measurementPath := strings.TrimSpace(*measurementsPath)
	if measurementPath == "" {
		measurementPath = harnesscontract.MeasurementPath(h.GetEnv)
	}
	if measurementPath != "" {
		if loaded, loadErr := harnesscontract.LoadMeasurementEvidence(measurementPath); loadErr == nil {
			measurements = loaded
		} else if !os.IsNotExist(loadErr) {
			return loadErr
		}
	}
	measurement, _ := measurements.ModelFor(*model)
	decision := contract.AdmitMeasured(harnesscontract.Requirement{
		Role: *role, Model: *model, Capabilities: splitEvents(*capabilities), Digest: *digest,
	}, evidence.EvidenceFor(*model), measurement, h.now())
	if !h.isLocalIdentity(*model) {
		decision = harnesscontract.Decision{
			Admitted: true, Stage: "declared", Role: *role, Model: *model,
			Reason: "hosted model; admission is owned by the provider contract",
		}
	}
	if *asJSON {
		if err := writeJSON(h.Stdout, decision); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(h.Stdout, "admitted=%t stage=%s role=%s model=%s\n", decision.Admitted, decision.Stage, decision.Role, decision.Model)
		fmt.Fprintf(h.Stdout, "%s\n", decision.Reason)
		if decision.Warning != "" {
			fmt.Fprintf(h.Stdout, "warning: %s\n", decision.Warning)
		}
	}
	if !decision.Admitted {
		return errors.New(decision.Reason)
	}
	return nil
}

// Evaluate combines deterministic probe admission with measured production
// behavior. It is the bridge a higher layer uses to decide whether a model that
// passed its probes is still behaving acceptably in real sessions.
func (h *Handlers) Evaluate(args []string) error {
	fs := flag.NewFlagSet("harness evaluate", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	role := fs.String("role", "", "Role name")
	model := fs.String("model", "", "Model identity")
	capabilities := fs.String("capabilities", "tools", "Comma-separated required capabilities")
	evidencePath := fs.String("evidence", "", "Evidence document path")
	digest := fs.String("digest", "", "Live model digest, when known")
	measurementsPath := fs.String("measurements", "", "Measurement evidence path")
	offline := fs.Bool("offline", false, "Evaluate from persisted measurement evidence without reading the live store")
	dbPath := fs.String("db", "", "OpenCode session database path")
	rangeText := fs.String("since", "30d", "Measurement window start")
	sessionID := fs.String("session", "", "Limit measurement to one session id")
	includeSynthetic := fs.Bool("include-synthetic", false, "Include debug/test provider records")
	excludeProviders := fs.String("exclude-provider", "", "Comma-separated provider prefixes to exclude")
	excludeModels := fs.String("exclude-model", "", "Comma-separated model prefixes to exclude")
	check := fs.Bool("check", false, "Fail when the model is not fit")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*role) == "" || strings.TrimSpace(*model) == "" {
		return errors.New("--role and --model are required")
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	path := strings.TrimSpace(*evidencePath)
	if path == "" {
		path = harnesscontract.EvidencePath(h.GetEnv)
	}
	evidence, err := harnesscontract.LoadEvidence(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	decision := contract.Admit(harnesscontract.Requirement{
		Role: *role, Model: *model, Capabilities: splitEvents(*capabilities), Digest: *digest,
	}, evidence.EvidenceFor(*model), h.now())
	if !h.isLocalIdentity(*model) {
		decision = harnesscontract.Decision{
			Admitted: true, Stage: "declared", Role: *role, Model: *model,
			Reason: "hosted model; admission is owned by the provider contract",
		}
	}
	var persisted *harnesscontract.MeasurementEvidence
	measurementPathValue := strings.TrimSpace(*measurementsPath)
	if measurementPathValue == "" {
		measurementPathValue = harnesscontract.MeasurementPath(h.GetEnv)
	}
	if measurementPathValue != "" {
		if loaded, loadErr := harnesscontract.LoadMeasurementEvidence(measurementPathValue); loadErr == nil {
			persisted = loaded
		} else if !os.IsNotExist(loadErr) {
			return loadErr
		}
	}
	evaluation := contract.EvaluateModel(harnesscontract.TelemetryReport{}, *model, decision)

	db := strings.TrimSpace(*dbPath)
	if db == "" {
		db = telemetry.DefaultPath(h.GetEnv)
	}
	switch {
	case *offline:
		if persisted == nil {
			return errors.New("measurement evidence not found; run harness measure --write")
		}
		evaluation = contract.EvaluateMeasurement(persisted, *model, decision)
	case fileExists(db):
		since, err := parseWindow(*rangeText, h.now())
		if err != nil {
			return fmt.Errorf("parse --since: %w", err)
		}
		data, err := telemetry.Read(context.Background(), telemetry.Options{
			Path: db, Since: since, SessionID: *sessionID, Limit: telemetry.DefaultLimit,
		})
		if err != nil {
			return err
		}
		data, _ = telemetry.Filter{
			IncludeSynthetic: *includeSynthetic,
			ExcludeProviders: splitEvents(*excludeProviders),
			ExcludeModels:    splitEvents(*excludeModels),
		}.Apply(data)
		evaluation = contract.EvaluateModel(contract.SummarizeTelemetry(data), *model, decision)
	case persisted != nil:
		evaluation = contract.EvaluateMeasurement(persisted, *model, decision)
	}
	if *asJSON {
		if err := writeJSON(h.Stdout, evaluation); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(h.Stdout, "model=%s role=%s admitted=%t measured=%t pass=%t\n",
			evaluation.Model, evaluation.Role, evaluation.Admitted, evaluation.Measured, evaluation.Pass)
		fmt.Fprintln(h.Stdout, evaluation.Explain())
		if evaluation.Measured {
			fmt.Fprintf(h.Stdout, "turns=%d empty=%.1f%% unclassified=%.1f%% cache=%.1f%% avg_ms=%d\n",
				evaluation.Turns, evaluation.EmptyCompletionRate*100, evaluation.UnclassifiedErrorRate*100,
				evaluation.CacheReadShare*100, evaluation.AvgTurnMS)
		}
		for _, finding := range evaluation.Findings {
			fmt.Fprintf(h.Stdout, "  %-7s %-24s %s\n", finding.Severity, finding.Code, finding.Message)
		}
	}
	if *check && !evaluation.Pass {
		return errors.New("model evaluation failed")
	}
	return nil
}

// Control answers whether one operation is valid in a state. It is the
// executable form of the contract's control surface: a higher layer can check an
// operation before it sends a live request.
func (h *Handlers) Control(args []string) error {
	fs := flag.NewFlagSet("harness control", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	operation := fs.String("operation", "", "Operation id")
	state := fs.String("state", "", "Current state (default: the machine's initial state)")
	event := fs.String("event", "", "Event to choose when the operation has more than one outcome")
	capabilities := fs.String("capabilities", "", "Comma-separated capabilities the caller has")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*operation) == "" {
		return errors.New("--operation is required")
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	decision := contract.Control(harnesscontract.ControlRequest{
		Operation: *operation, Event: *event, Capabilities: splitEvents(*capabilities),
	}, *state)
	if *asJSON {
		if err := writeJSON(h.Stdout, decision); err != nil {
			return err
		}
	} else {
		printControlDecision(h.Stdout, decision)
	}
	if !decision.Allowed {
		return errors.New(decision.Reason)
	}
	return nil
}

// Plan simulates a control sequence, propagating state between steps. It lets a
// caller verify an operation order before it touches a live run.
func (h *Handlers) Plan(args []string) error {
	fs := flag.NewFlagSet("harness plan", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	operations := fs.String("operations", "", "Comma-separated operations, each optionally operation:event")
	capabilities := fs.String("capabilities", "", "Comma-separated capabilities the caller has")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	requests, err := parseControlRequests(*operations, splitEvents(*capabilities))
	if err != nil {
		return err
	}
	result := contract.Plan(requests)
	if *asJSON {
		if err := writeJSON(h.Stdout, result); err != nil {
			return err
		}
	} else {
		for index, decision := range result.Steps {
			fmt.Fprintf(h.Stdout, "%d. ", index+1)
			printControlDecision(h.Stdout, decision)
		}
		for _, machine := range sortedKeys(result.States) {
			fmt.Fprintf(h.Stdout, "%s=%s ", machine, result.States[machine])
		}
		fmt.Fprintln(h.Stdout)
	}
	if !result.Valid {
		return errors.New(result.Error)
	}
	return nil
}

// ApplyResult is the dry-run plan or the executed result of one control.
type ApplyResult struct {
	Executed  bool                          `json:"executed"`
	Plan      harnesscontract.TransportPlan `json:"plan"`
	Output    string                        `json:"output,omitempty"`
	SessionID string                        `json:"session_id,omitempty"`
	Create    *ApplyResult                  `json:"create,omitempty"`
	FollowUp  *ApplyResult                  `json:"follow_up,omitempty"`
}

// Apply turns a valid control into the exact harness request, and executes it
// only when --execute is present. Dry-run is the default so an operator or an
// agent can inspect the request before it touches a live session.
func (h *Handlers) Apply(args []string) error {
	fs := flag.NewFlagSet("harness apply", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	operation := fs.String("operation", "", "Operation id")
	event := fs.String("event", "", "Event to choose when the operation has multiple outcomes")
	state := fs.String("state", "", "Current run state (default: the machine's initial state)")
	capabilities := fs.String("capabilities", "", "Comma-separated capabilities the caller has")
	sessionID := fs.String("session", "", "OpenCode session id")
	requestID := fs.String("request-id", "", "Permission request id")
	messageID := fs.String("message-id", "", "Message id for fork or revert staging")
	instructionKey := fs.String("key", "", "Session instruction key (default: vrooli.prompt)")
	mcpServer := fs.String("mcp-server", "", "MCP server name")
	mcpConfig := fs.String("config", "", "Raw JSON config for an MCP server")
	formID := fs.String("form-id", "", "Session form id")
	inboxID := fs.String("inbox-id", "", "Session inbox item id")
	answer := fs.String("answer", "", "Raw JSON form answer")
	variables := fs.String("variables", "", "Raw JSON environment variables")
	skill := fs.String("skill", "", "Skill id")
	resume := fs.String("resume", "", "Resume the session after activating the skill (true/false)")
	action := fs.String("action", "", "Permission action")
	resources := fs.String("resources", "", "Comma-separated permission resources")
	save := fs.String("save", "", "Comma-separated permission save scopes")
	idle := fs.String("idle", "", "Idle timestamp for view_session")
	confirm := fs.Bool("confirm", false, "Confirm a destructive operation")
	text := fs.String("text", "", "Message or prompt text")
	model := fs.String("model", "", "Model identity as provider/model")
	agent := fs.String("agent", "", "Agent name")
	title := fs.String("title", "", "Session title")
	decisionValue := fs.String("decision", "", "Permission decision: once, always or reject")
	directory := fs.String("directory", "", "Session directory for move")
	commandText := fs.String("command", "", "Shell command")
	name := fs.String("name", "", "Named command")
	description := fs.String("description", "", "Synthetic message description")
	files := fs.String("files", "", "Include files in a staged revert (true/false)")
	extraInputs := fs.String("input", "", "Extra comma-separated key=value inputs")
	execute := fs.Bool("execute", false, "Execute the request; without it, print the plan")
	opencodeBinary := fs.String("opencode", "", "Override the harness binary (tests and alternate installs)")
	server := fs.String("server", "", "Harness server URL")
	timeoutSeconds := fs.Int("timeout-seconds", 120, "Execution timeout")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*operation) == "" {
		return errors.New("--operation is required")
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	control := contract.Control(harnesscontract.ControlRequest{
		Operation: *operation, Event: *event, Capabilities: splitEvents(*capabilities),
	}, *state)
	if !control.Allowed {
		return fmt.Errorf("control %q is not valid: %s", *operation, control.Reason)
	}
	definition, ok := contract.Operation(*operation)
	if !ok {
		return fmt.Errorf("unknown operation %q", *operation)
	}
	if definition.Destructive && *execute && !*confirm {
		return fmt.Errorf("operation %q is destructive; pass --confirm to execute", *operation)
	}
	values, err := parseInputValues(*extraInputs)
	if err != nil {
		return err
	}
	input := harnesscontract.TransportInput{
		SessionID: *sessionID, RequestID: *requestID, MessageID: *messageID, Key: *instructionKey,
		ServerName: *mcpServer, Config: *mcpConfig, FormID: *formID, InboxID: *inboxID, Answer: *answer,
		Variables: *variables, Skill: *skill, Resume: *resume, Action: *action,
		Resources: *resources, Save: *save, Idle: *idle, Text: *text,
		Model: *model, Agent: *agent, Title: *title, Decision: *decisionValue,
		Directory: *directory, Command: *commandText, Name: *name, Description: *description,
		Files: *files, Server: *server, Binary: *opencodeBinary, Values: values,
	}
	result := ApplyResult{}
	if definition.Transport.CreateSession && strings.TrimSpace(input.SessionID) == "" {
		createPlan, err := contract.PlanCreateSession(*operation, input)
		if err != nil {
			return err
		}
		result.Create = &ApplyResult{Plan: createPlan}
	}
	if !*execute {
		if result.Create != nil {
			pendingInput := input
			pendingInput.SessionID = "ses_pending"
			pending, err := contract.PlanTransport(*operation, *event, pendingInput)
			if err != nil {
				return err
			}
			pending.Pending = true
			result.Plan = pending
		} else {
			plan, err := contract.PlanTransport(*operation, *event, input)
			if err != nil {
				return err
			}
			result.Plan = plan
		}
		if *asJSON {
			return writeJSON(h.Stdout, result)
		}
		fmt.Fprintf(h.Stdout, "dry-run %s\n", *operation)
		if result.Create != nil {
			fmt.Fprintf(h.Stdout, "  create: %s\n", shellJoin(result.Create.Plan.Command))
			fmt.Fprintf(h.Stdout, "  then:   %s\n", shellJoin(result.Plan.Command))
		} else {
			fmt.Fprintf(h.Stdout, "  %s\n", shellJoin(result.Plan.Command))
		}
		if follow := definition.Transport.FollowUp; follow != nil && strings.TrimSpace(*text) != "" {
			fmt.Fprintf(h.Stdout, "  follow-up: %s on the created session\n", follow.Operation)
		}
		return nil
	}
	var runErr error
	if result.Create != nil {
		created, err := h.executePlan(result.Create.Plan, *timeoutSeconds)
		result.Create = &created
		if err != nil {
			runErr = err
		} else if created.SessionID == "" {
			runErr = errors.New("create session returned no session id")
		} else {
			input.SessionID = created.SessionID
		}
	}
	if runErr == nil {
		plan, err := contract.PlanTransport(*operation, *event, input)
		if err != nil {
			runErr = err
		} else {
			executed, err := h.executePlan(plan, *timeoutSeconds)
			runErr = err
			result.Plan, result.Executed, result.Output = executed.Plan, executed.Executed, executed.Output
			if executed.SessionID != "" {
				result.SessionID = executed.SessionID
			} else if result.Create != nil {
				result.SessionID = result.Create.SessionID
			}
		}
	}
	if runErr == nil {
		if follow := definition.Transport.FollowUp; follow != nil && result.SessionID != "" {
			followText := strings.TrimSpace(*text)
			if follow.RequireInput == "" || followText != "" {
				followInput := input
				followInput.SessionID = result.SessionID
				followInput.Text = followText
				followPlan, planErr := contract.PlanTransport(follow.Operation, "", followInput)
				if planErr != nil {
					runErr = planErr
				} else {
					followResult, followErr := h.executePlan(followPlan, *timeoutSeconds)
					result.FollowUp = &followResult
					runErr = followErr
				}
			}
		}
	}
	if *asJSON {
		_ = writeJSON(h.Stdout, result)
	} else {
		if result.Create != nil && result.Create.Output != "" {
			fmt.Fprintln(h.Stdout, result.Create.Output)
		}
		if result.Output != "" {
			fmt.Fprintln(h.Stdout, result.Output)
		}
		if result.FollowUp != nil && result.FollowUp.Output != "" {
			fmt.Fprintln(h.Stdout, result.FollowUp.Output)
		}
	}
	return runErr
}

// executePlan runs one transport plan and returns its structured result. The
// output is captured so JSON mode stays parseable even on failure.
func (h *Handlers) executePlan(plan harnesscontract.TransportPlan, timeoutSeconds int) (ApplyResult, error) {
	result := ApplyResult{Plan: plan}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSeconds)*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, plan.Command[0], plan.Command[1:]...)
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	runErr := command.Run()
	result.Executed = runErr == nil
	result.Output = strings.TrimSpace(output.String())
	result.SessionID = responseSessionID(result.Output)
	if runErr != nil {
		return result, fmt.Errorf("apply %s: %w: %s", plan.Operation, runErr, result.Output)
	}
	return result, nil
}

// Permissions lists pending permission requests so a caller can feed one into
// the decide_permission control. It is a read-only GET.
func (h *Handlers) Permissions(args []string) error {
	fs := flag.NewFlagSet("harness permissions", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	sessionID := fs.String("session", "", "OpenCode session id")
	opencodeBinary := fs.String("opencode", "", "Override the harness binary")
	server := fs.String("server", "", "Harness server URL")
	timeoutSeconds := fs.Int("timeout-seconds", 30, "Request timeout")
	asJSON := fs.Bool("json", false, "Emit the raw JSON response")
	if err := fs.Parse(args); err != nil {
		return err
	}
	session := strings.TrimSpace(*sessionID)
	if session == "" {
		return errors.New("--session is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*timeoutSeconds)*time.Second)
	defer cancel()
	output, err := runOpenCodeAPI(ctx, *opencodeBinary, *server, "GET", "/api/session/"+url.PathEscape(session)+"/permission")
	if err != nil {
		return fmt.Errorf("list permissions for %s: %w", session, err)
	}
	if *asJSON {
		_, err := io.WriteString(h.Stdout, output)
		return err
	}
	var response struct {
		Data []struct {
			ID        string   `json:"id"`
			Action    string   `json:"action"`
			Resources []string `json:"resources"`
			Message   string   `json:"message"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(output), &response); err != nil {
		return fmt.Errorf("parse permission response: %w", err)
	}
	if len(response.Data) == 0 {
		fmt.Fprintln(h.Stdout, "no pending permission requests")
		return nil
	}
	for _, request := range response.Data {
		fmt.Fprintf(h.Stdout, "%s  %-12s %s", request.ID, request.Action, strings.Join(request.Resources, " "))
		if request.Message != "" {
			fmt.Fprintf(h.Stdout, "  (%s)", request.Message)
		}
		fmt.Fprintln(h.Stdout)
	}
	return nil
}

// Wait blocks until the session is idle. The API returns 204 with no body, so
// the command's success is the answer.
func (h *Handlers) Wait(args []string) error {
	fs := flag.NewFlagSet("harness wait", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	sessionID := fs.String("session", "", "OpenCode session id")
	opencodeBinary := fs.String("opencode", "", "Override the harness binary")
	server := fs.String("server", "", "Harness server URL")
	timeoutSeconds := fs.Int("timeout-seconds", 600, "Wait timeout")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	session := strings.TrimSpace(*sessionID)
	if session == "" {
		return errors.New("--session is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*timeoutSeconds)*time.Second)
	defer cancel()
	for {
		idle, err := sessionIdle(ctx, *opencodeBinary, *server, session)
		if err != nil {
			return fmt.Errorf("wait for %s: %w", session, err)
		}
		if idle {
			break
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for %s: %w", session, ctx.Err())
		case <-time.After(time.Second):
		}
	}
	if *asJSON {
		return writeJSON(h.Stdout, map[string]any{"waited": true, "session_id": session})
	}
	fmt.Fprintf(h.Stdout, "session %s is idle\n", session)
	return nil
}

// sessionIdle uses the stable session projection rather than the experimental
// wait endpoint, which returns 404 for a session that is already idle.
func sessionIdle(ctx context.Context, binary, server, session string) (bool, error) {
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := runOpenCodeAPI(requestCtx, binary, server, "GET", "/api/session/"+url.PathEscape(session))
	if err != nil {
		return false, err
	}
	var response struct {
		Data struct {
			Time struct {
				Busy int64 `json:"busy"`
				Idle int64 `json:"idle"`
			} `json:"time"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(output), &response); err != nil {
		return false, fmt.Errorf("parse session: %w", err)
	}
	return response.Data.Time.Busy <= response.Data.Time.Idle, nil
}

// Sessions lists live sessions or only the currently active ones.
func (h *Handlers) Sessions(args []string) error {
	fs := flag.NewFlagSet("harness sessions", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	active := fs.Bool("active", false, "List only active sessions")
	limit := fs.Int("limit", 20, "Maximum sessions")
	opencodeBinary := fs.String("opencode", "", "Override the harness binary")
	server := fs.String("server", "", "Harness server URL")
	timeoutSeconds := fs.Int("timeout-seconds", 30, "Request timeout")
	asJSON := fs.Bool("json", false, "Emit the raw JSON response")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*timeoutSeconds)*time.Second)
	defer cancel()
	if *active {
		output, err := runOpenCodeAPI(ctx, *opencodeBinary, *server, "GET", "/api/session/active")
		if err != nil {
			return fmt.Errorf("list active sessions: %w", err)
		}
		if *asJSON {
			_, err := io.WriteString(h.Stdout, output)
			return err
		}
		var response struct {
			Data map[string]struct {
				Type string `json:"type"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(output), &response); err != nil {
			return fmt.Errorf("parse active sessions: %w", err)
		}
		if len(response.Data) == 0 {
			fmt.Fprintln(h.Stdout, "no active sessions")
			return nil
		}
		for _, id := range sortedKeys(response.Data) {
			fmt.Fprintf(h.Stdout, "%s  %s\n", id, response.Data[id].Type)
		}
		return nil
	}
	output, err := runOpenCodeAPI(ctx, *opencodeBinary, *server, "GET",
		"/api/session?limit="+strconv.Itoa(*limit)+"&order=desc")
	if err != nil {
		return fmt.Errorf("list sessions: %w", err)
	}
	if *asJSON {
		_, err := io.WriteString(h.Stdout, output)
		return err
	}
	var response struct {
		Data []struct {
			ID    string `json:"id"`
			Agent string `json:"agent"`
			Model struct {
				ID         string `json:"id"`
				ProviderID string `json:"providerID"`
			} `json:"model"`
			Outcome string  `json:"outcome"`
			Cost    float64 `json:"cost"`
			Title   string  `json:"title"`
			Time    struct {
				Updated int64 `json:"updated"`
			} `json:"time"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(output), &response); err != nil {
		return fmt.Errorf("parse sessions: %w", err)
	}
	if len(response.Data) == 0 {
		fmt.Fprintln(h.Stdout, "no sessions")
		return nil
	}
	for _, session := range response.Data {
		fmt.Fprintf(h.Stdout, "%s  %-12s %-40s %-11s $%.4f  %s\n",
			session.ID, session.Agent, modelLabel(session.Model.ProviderID, session.Model.ID),
			session.Outcome, session.Cost, session.Title)
	}
	return nil
}

// Messages lists a session's messages. JSON mode is a pass-through; text mode
// reduces the polymorphic message union to the parts an operator reads.
func (h *Handlers) Messages(args []string) error {
	fs := flag.NewFlagSet("harness messages", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	sessionID := fs.String("session", "", "OpenCode session id")
	limit := fs.Int("limit", 20, "Maximum messages")
	order := fs.String("order", "desc", "Message order: asc or desc")
	opencodeBinary := fs.String("opencode", "", "Override the harness binary")
	server := fs.String("server", "", "Harness server URL")
	timeoutSeconds := fs.Int("timeout-seconds", 30, "Request timeout")
	asJSON := fs.Bool("json", false, "Emit the raw JSON response")
	if err := fs.Parse(args); err != nil {
		return err
	}
	session := strings.TrimSpace(*sessionID)
	if session == "" {
		return errors.New("--session is required")
	}
	orderValue := strings.ToLower(strings.TrimSpace(*order))
	if orderValue != "asc" && orderValue != "desc" {
		return errors.New("--order must be asc or desc")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*timeoutSeconds)*time.Second)
	defer cancel()
	output, err := runOpenCodeAPI(ctx, *opencodeBinary, *server,
		"GET", "/api/session/"+url.PathEscape(session)+"/message?limit="+strconv.Itoa(*limit)+"&order="+orderValue)
	if err != nil {
		return fmt.Errorf("list messages for %s: %w", session, err)
	}
	if *asJSON {
		_, err := io.WriteString(h.Stdout, output)
		return err
	}
	var response struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(output), &response); err != nil {
		return fmt.Errorf("parse messages: %w", err)
	}
	for _, raw := range response.Data {
		printMessage(h.Stdout, raw)
	}
	return nil
}

func printMessage(w io.Writer, raw json.RawMessage) {
	var message struct {
		Type    string  `json:"type"`
		Text    string  `json:"text"`
		Agent   string  `json:"agent"`
		Finish  string  `json:"finish"`
		Outcome string  `json:"outcome"`
		Cost    float64 `json:"cost"`
		Time    struct {
			Created int64 `json:"created"`
		} `json:"time"`
		Model struct {
			ID         string `json:"id"`
			ProviderID string `json:"providerID"`
		} `json:"model"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Content []struct {
			Type  string `json:"type"`
			Text  string `json:"text"`
			Name  string `json:"name"`
			State *struct {
				Status string `json:"status"`
			} `json:"state"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &message); err != nil {
		fmt.Fprintln(w, string(raw))
		return
	}
	stamp := ""
	if message.Time.Created > 0 {
		stamp = time.UnixMilli(message.Time.Created).UTC().Format("15:04:05") + " "
	}
	switch message.Type {
	case "user":
		fmt.Fprintf(w, "%suser: %s\n", stamp, truncateText(message.Text, 500))
	case "system", "synthetic":
		fmt.Fprintf(w, "%s%s: %s\n", stamp, message.Type, truncateText(message.Text, 500))
	case "assistant":
		finish := message.Finish
		if finish == "" {
			finish = "-"
		}
		fmt.Fprintf(w, "%sassistant %s/%s finish=%s cost=$%.4f\n", stamp, message.Agent,
			modelLabel(message.Model.ProviderID, message.Model.ID), finish, message.Cost)
		for _, part := range message.Content {
			switch part.Type {
			case "text":
				fmt.Fprintf(w, "  %s\n", truncateText(part.Text, 500))
			case "tool":
				status := "unknown"
				if part.State != nil {
					status = part.State.Status
				}
				fmt.Fprintf(w, "  tool %s %s\n", part.Name, status)
			}
		}
		if message.Error != nil && message.Error.Message != "" {
			fmt.Fprintf(w, "  error: %s\n", message.Error.Message)
		}
	case "idle":
		fmt.Fprintf(w, "%sidle outcome=%s\n", stamp, message.Outcome)
	case "compaction":
		fmt.Fprintf(w, "%scompaction\n", stamp)
	default:
		fmt.Fprintf(w, "%s%s\n", stamp, message.Type)
	}
}

func modelLabel(provider, id string) string {
	if strings.TrimSpace(id) == "" {
		return "-"
	}
	if strings.TrimSpace(provider) == "" {
		return id
	}
	return provider + "/" + id
}

func truncateText(value string, limit int) string {
	value = strings.Join(strings.Fields(value), " ")
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "…"
}

// runOpenCodeAPI invokes one API request through the harness CLI. Capturing the
// combined output keeps a read-only command parseable and makes the API's own
// error text part of the returned error.
func runOpenCodeAPI(ctx context.Context, binary, server string, args ...string) (string, error) {
	if strings.TrimSpace(binary) == "" {
		binary = "opencode"
	}
	commandArgs := append([]string{"api"}, args...)
	if strings.TrimSpace(server) != "" {
		commandArgs = append(commandArgs, "--server", strings.TrimSpace(server))
	}
	command := exec.CommandContext(ctx, binary, commandArgs...)
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	if err := command.Run(); err != nil {
		return output.String(), fmt.Errorf("%w: %s", err, strings.TrimSpace(output.String()))
	}
	return output.String(), nil
}

// responseSessionID extracts a created session id from the common OpenCode
// response envelopes so a spawn_subagent control is directly usable.
func responseSessionID(output string) string {
	var envelope struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(output), &envelope) == nil && strings.HasPrefix(envelope.Data.ID, "ses") {
		return envelope.Data.ID
	}
	var direct struct {
		ID string `json:"id"`
	}
	if json.Unmarshal([]byte(output), &direct) == nil && strings.HasPrefix(direct.ID, "ses") {
		return direct.ID
	}
	return ""
}

func parseInputValues(text string) (map[string]string, error) {
	values := map[string]string{}
	for _, part := range splitEvents(text) {
		key, value, ok := strings.Cut(part, "=")
		if !ok || strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("invalid --input %q; expected key=value", part)
		}
		values[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return values, nil
}

func shellJoin(command []string) string {
	quoted := make([]string, 0, len(command))
	for _, arg := range command {
		quoted = append(quoted, shellQuote(arg))
	}
	return strings.Join(quoted, " ")
}

func shellQuote(arg string) string {
	if arg != "" && strings.IndexFunc(arg, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			strings.ContainsRune("-_.=/:,{}", r))
	}) < 0 {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

func printControlDecision(w io.Writer, decision harnesscontract.ControlDecision) {
	if !decision.Allowed {
		fmt.Fprintf(w, "blocked operation=%s from=%s: %s\n", decision.Operation, decision.From, decision.Reason)
		return
	}
	fmt.Fprintf(w, "allowed operation=%s %s --%s--> %s\n", decision.Operation, decision.From, decision.Event, decision.To)
}

func parseControlRequests(text string, capabilities []string) ([]harnesscontract.ControlRequest, error) {
	parts := splitEvents(text)
	if len(parts) == 0 {
		return nil, errors.New("--operations is required")
	}
	requests := make([]harnesscontract.ControlRequest, 0, len(parts))
	for _, part := range parts {
		operation, event, _ := strings.Cut(part, ":")
		requests = append(requests, harnesscontract.ControlRequest{
			Operation: strings.TrimSpace(operation), Event: strings.TrimSpace(event),
			Capabilities: capabilities,
		})
	}
	return requests, nil
}

// Conformance reads the projected config and reports whether it expresses the
// contract. It is the executable form of "no patch topology".
func (h *Handlers) Conformance(args []string) error {
	fs := flag.NewFlagSet("harness conformance", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	configPath := fs.String("config", "", "OpenCode config path (default: the operator config)")
	policyPath := fs.String("policy", "", "Runner model policy path")
	identityPath := fs.String("identity-policy", "", "Local model identity policy path (default: the Ollama policy)")
	evidencePath := fs.String("evidence", "", "Evidence document path")
	measurementsPath := fs.String("measurements", "", "Measurement evidence path")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	configPathValue := strings.TrimSpace(*configPath)
	if configPathValue == "" {
		configPathValue = defaultConfigPath(h.GetEnv)
	}
	config, err := readObject(configPathValue)
	if err != nil {
		return err
	}
	policy := (*harnesscontract.RunnerPolicy)(nil)
	policyPathValue := strings.TrimSpace(*policyPath)
	if policyPathValue == "" {
		policyPathValue = defaultPolicyPath(h.GetEnv)
	}
	if policyPathValue != "" {
		if _, statErr := os.Stat(policyPathValue); statErr == nil {
			read, err := readJSON[harnesscontract.RunnerPolicy](policyPathValue)
			if err != nil {
				return err
			}
			policy = &read
		}
	}
	identityPathValue := strings.TrimSpace(*identityPath)
	if identityPathValue == "" {
		identityPathValue = defaultIdentityPolicyPath(h.GetEnv)
	}
	digests := map[string]string{}
	if identityPathValue != "" {
		if identityPolicy, loadErr := harnesscontract.LoadIdentityPolicy(identityPathValue); loadErr == nil {
			digests = identityPolicy.Digests()
		} else if !os.IsNotExist(loadErr) {
			return loadErr
		}
	}
	path := *evidencePath
	if path == "" {
		path = harnesscontract.EvidencePath(h.GetEnv)
	}
	evidence, err := harnesscontract.LoadEvidence(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	measurementsPathValue := strings.TrimSpace(*measurementsPath)
	if measurementsPathValue == "" {
		measurementsPathValue = harnesscontract.MeasurementPath(h.GetEnv)
	}
	var measurements *harnesscontract.MeasurementEvidence
	if measurementsPathValue != "" {
		if loaded, loadErr := harnesscontract.LoadMeasurementEvidence(measurementsPathValue); loadErr == nil {
			measurements = loaded
		} else if !os.IsNotExist(loadErr) {
			return loadErr
		}
	}
	verdict := contract.Conformance(harnesscontract.Topology{
		Config: config, Policy: policy, Evidence: evidence, Measurements: measurements, Digests: digests, Now: h.now(),
	})
	if policy == nil {
		verdict.Findings = append(verdict.Findings, harnesscontract.Finding{
			Code:     "policy_missing",
			Severity: harnesscontract.SeverityWarning,
			Message:  "runner model policy was not found; role-level checks were skipped",
		})
		verdict.Warnings++
	}
	if *asJSON {
		if err := writeJSON(h.Stdout, verdict); err != nil {
			return err
		}
	} else {
		if verdict.Pass {
			fmt.Fprintln(h.Stdout, "conformance passed: no patch agents and every exposed local model is measured")
		}
		for _, finding := range verdict.Findings {
			fmt.Fprintf(h.Stdout, "%-7s %-24s %s\n", finding.Severity, finding.Code, finding.Message)
		}
		fmt.Fprintf(h.Stdout, "%d error(s), %d warning(s)\n", verdict.Errors, verdict.Warnings)
	}
	if !verdict.Pass {
		return errors.New("harness conformance failed")
	}
	return nil
}

// AuditSection is one independently judged part of a harness audit.
type AuditSection struct {
	Name     string `json:"name"`
	Pass     bool   `json:"pass"`
	Skipped  bool   `json:"skipped,omitempty"`
	Errors   int    `json:"errors,omitempty"`
	Warnings int    `json:"warnings,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// AuditReport is the single operational verdict: the contract is valid, the
// control surface is executable, the projection is conformant, and measured
// behavior is inside its declared thresholds.
type AuditReport struct {
	Harness           string         `json:"harness"`
	ContractVersion   string         `json:"contract_version"`
	Pass              bool           `json:"pass"`
	Strict            bool           `json:"strict,omitempty"`
	Sections          []AuditSection `json:"sections"`
	ControlCoverage   int            `json:"control_coverage"`
	ControlTotal      int            `json:"control_total"`
	TransportCoverage int            `json:"transport_coverage"`
	TransportTotal    int            `json:"transport_total"`
	Unsupported       []string       `json:"unsupported,omitempty"`
}

// Audit runs the checks an operator actually asks for as one command. It
// deliberately captures the existing commands rather than reimplementing them,
// so a change to validate, conformance or measure cannot make audit disagree.
func (h *Handlers) Audit(args []string) error {
	fs := flag.NewFlagSet("harness audit", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	configPath := fs.String("config", "", "OpenCode config path")
	policyPath := fs.String("policy", "", "Runner model policy path")
	identityPath := fs.String("identity-policy", "", "Local model identity policy path")
	evidencePath := fs.String("evidence", "", "Evidence document path")
	measurementsPath := fs.String("measurements", "", "Measurement evidence path")
	dbPath := fs.String("db", "", "OpenCode session database path")
	rangeText := fs.String("since", "30d", "Measurement window start")
	sessionID := fs.String("session", "", "Limit measurement to one session id")
	includeSynthetic := fs.Bool("include-synthetic", false, "Include debug/test records in measurement")
	excludeProviders := fs.String("exclude-provider", "", "Comma-separated provider prefixes to exclude")
	excludeModels := fs.String("exclude-model", "", "Comma-separated model prefixes to exclude")
	pricesPath := fs.String("prices", "", "Price catalog path for billing reconciliation")
	tolerance := fs.Float64("tolerance-percent", 10, "Allowed measured/quoted difference for reconciliation")
	strict := fs.Bool("strict", false, "Treat warnings as failures")
	skipProjection := fs.Bool("skip-projection", false, "Skip the projection drift check (the resolver is unavailable)")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	report := AuditReport{
		Harness:         contract.Harness.ID,
		ContractVersion: contract.Harness.ContractVersion,
		Strict:          *strict,
	}

	validateArgs := []string{"--json"}
	contractArgs := appendSelector(validateArgs, "--contract", *contractPath)
	output, validateErr := h.capture((*Handlers).Validate, contractArgs...)
	var validation struct {
		Valid bool   `json:"valid"`
		Error string `json:"error"`
	}
	section := AuditSection{Name: "contract", Pass: validateErr == nil}
	if json.Unmarshal([]byte(output), &validation) == nil {
		section.Pass = validation.Valid
		if !validation.Valid {
			section.Detail = validation.Error
		}
	}
	if validateErr != nil && section.Detail == "" {
		section.Detail = validateErr.Error()
	}
	report.Sections = append(report.Sections, section)

	covered, total, missing := controlCoverage(contract)
	report.ControlCoverage, report.ControlTotal = covered, total
	controlSection := AuditSection{Name: "controls", Pass: covered == total}
	if !controlSection.Pass {
		controlSection.Detail = "unreachable operations: " + strings.Join(missing, ", ")
	}
	report.Sections = append(report.Sections, controlSection)

	supported, transportTotal, unsupported := transportCoverage(contract)
	report.TransportCoverage, report.TransportTotal, report.Unsupported = supported, transportTotal, unsupported
	transportSection := AuditSection{Name: "transport", Pass: true}
	transportSection.Detail = fmt.Sprintf("%d/%d operations executable", supported, transportTotal)
	if len(unsupported) > 0 {
		transportSection.Detail += "; declared unsupported: " + strings.Join(unsupported, ", ")
	}
	report.Sections = append(report.Sections, transportSection)

	// Projection drift is the executable "projected" rung of the capability
	// ladder. It runs the same writer in check mode, so audit cannot disagree
	// with `config ensure` about whether the on-disk topology is current.
	projectionSection := AuditSection{Name: "projection", Pass: true}
	if *skipProjection {
		projectionSection.Skipped = true
		projectionSection.Detail = "projection check skipped"
	} else {
		projection := configcli.Default()
		baseGetEnv := h.GetEnv
		if baseGetEnv == nil {
			baseGetEnv = os.Getenv
		}
		projection.GetEnv = func(key string) string {
			if key == "OPENCODE_CONFIG_DIR" && strings.TrimSpace(*configPath) != "" {
				return filepath.Dir(*configPath)
			}
			return baseGetEnv(key)
		}
		var projectionOutput bytes.Buffer
		projection.Stdout = &projectionOutput
		projection.Stderr = &projectionOutput
		if err := projection.EnsureContext(context.Background(), []string{"--check"}); err != nil {
			projectionSection.Pass = false
			projectionSection.Detail = strings.TrimSpace(err.Error())
			if detail := lastLine(projectionOutput.String()); detail != "" && !strings.Contains(projectionSection.Detail, detail) {
				projectionSection.Detail += ": " + detail
			}
		}
	}
	report.Sections = append(report.Sections, projectionSection)

	conformanceArgs := []string{"--json"}
	for _, pair := range [][2]string{
		{"--contract", *contractPath}, {"--config", *configPath}, {"--policy", *policyPath},
		{"--identity-policy", *identityPath}, {"--evidence", *evidencePath}, {"--measurements", *measurementsPath},
	} {
		conformanceArgs = appendSelector(conformanceArgs, pair[0], pair[1])
	}
	output, conformanceErr := h.capture((*Handlers).Conformance, conformanceArgs...)
	var verdict harnesscontract.ConformanceVerdict
	conformanceSection := AuditSection{Name: "conformance", Pass: conformanceErr == nil}
	if json.Unmarshal([]byte(output), &verdict) == nil {
		conformanceSection.Pass = verdict.Pass
		conformanceSection.Errors = verdict.Errors
		conformanceSection.Warnings = verdict.Warnings
		if verdict.Errors > 0 || verdict.Warnings > 0 {
			conformanceSection.Detail = fmt.Sprintf("%d error(s), %d warning(s)", verdict.Errors, verdict.Warnings)
			for _, severity := range []string{harnesscontract.SeverityError, harnesscontract.SeverityWarning} {
				found := false
				for _, finding := range verdict.Findings {
					if finding.Severity == severity {
						conformanceSection.Detail += ": " + finding.Message
						found = true
						break
					}
				}
				if found {
					break
				}
			}
		}
	}
	if conformanceErr != nil && conformanceSection.Errors == 0 {
		conformanceSection.Detail = conformanceErr.Error()
	}
	report.Sections = append(report.Sections, conformanceSection)

	measurementArgs := []string{"--json", "--since", *rangeText}
	measurementArgs = appendSelector(measurementArgs, "--contract", *contractPath)
	measurementArgs = appendSelector(measurementArgs, "--db", *dbPath)
	measurementArgs = appendSelector(measurementArgs, "--session", *sessionID)
	measurementArgs = appendSelector(measurementArgs, "--exclude-provider", *excludeProviders)
	measurementArgs = appendSelector(measurementArgs, "--exclude-model", *excludeModels)
	if *includeSynthetic {
		measurementArgs = append(measurementArgs, "--include-synthetic")
	}
	db := strings.TrimSpace(*dbPath)
	if db == "" {
		db = telemetry.DefaultPath(h.GetEnv)
	}
	dbAvailable := db != "" && fileExists(db)
	measurementSection := AuditSection{Name: "measurement", Pass: true}
	if !dbAvailable {
		measurementSection.Skipped = true
		measurementSection.Detail = "session store not available"
	} else {
		output, measureErr := h.capture((*Handlers).Measure, measurementArgs...)
		var measurement harnesscontract.TelemetryReport
		if json.Unmarshal([]byte(output), &measurement) != nil {
			measurementSection.Pass = false
			measurementSection.Detail = "measurement output could not be parsed"
			if measureErr != nil {
				measurementSection.Detail = measureErr.Error()
			}
		} else {
			measurementSection.Pass = measurement.Pass
			for _, finding := range measurement.Calibration {
				if finding.Severity == harnesscontract.SeverityError {
					measurementSection.Errors++
				} else {
					measurementSection.Warnings++
				}
			}
			if measurementSection.Errors > 0 || measurementSection.Warnings > 0 {
				measurementSection.Detail = fmt.Sprintf("%d calibration error(s), %d warning(s)", measurementSection.Errors, measurementSection.Warnings)
				for _, severity := range []string{harnesscontract.SeverityError, harnesscontract.SeverityWarning} {
					found := false
					for _, finding := range measurement.Calibration {
						if finding.Severity == severity {
							measurementSection.Detail += ": " + finding.Message
							found = true
							break
						}
					}
					if found {
						break
					}
				}
			}
		}
	}
	report.Sections = append(report.Sections, measurementSection)

	reconciliationSection := AuditSection{Name: "reconciliation", Pass: true}
	if strings.TrimSpace(*pricesPath) == "" || !dbAvailable {
		reconciliationSection.Skipped = true
		if strings.TrimSpace(*pricesPath) == "" {
			reconciliationSection.Detail = "no price catalog"
		} else {
			reconciliationSection.Detail = "session store not available"
		}
	} else {
		reconciliationArgs := []string{"--json", "--prices", *pricesPath, "--since", *rangeText,
			"--tolerance-percent", strconv.FormatFloat(*tolerance, 'f', -1, 64)}
		reconciliationArgs = appendSelector(reconciliationArgs, "--contract", *contractPath)
		reconciliationArgs = appendSelector(reconciliationArgs, "--db", *dbPath)
		reconciliationArgs = appendSelector(reconciliationArgs, "--session", *sessionID)
		reconciliationArgs = appendSelector(reconciliationArgs, "--exclude-provider", *excludeProviders)
		reconciliationArgs = appendSelector(reconciliationArgs, "--exclude-model", *excludeModels)
		if *includeSynthetic {
			reconciliationArgs = append(reconciliationArgs, "--include-synthetic")
		}
		output, reconciliationErr := h.capture((*Handlers).Reconcile, reconciliationArgs...)
		var reconciliation harnesscontract.Reconciliation
		if json.Unmarshal([]byte(output), &reconciliation) != nil || reconciliationErr != nil {
			reconciliationSection.Pass = false
			reconciliationSection.Detail = "reconciliation could not be completed"
			if reconciliationErr != nil {
				reconciliationSection.Detail = reconciliationErr.Error()
			}
		} else {
			reconciliationSection.Pass = reconciliation.Pass
			if reconciliation.Priced == 0 {
				reconciliationSection.Detail = "no priced models matched"
			}
			if !reconciliation.Pass {
				reconciliationSection.Errors = 1
				reconciliationSection.Detail = fmt.Sprintf("measured=$%.4f quoted=$%.4f delta=$%+.4f (%+.1f%%)",
					reconciliation.PricedMeasuredCost, reconciliation.QuotedCost, reconciliation.Delta, reconciliation.DeltaPercent)
			}
		}
	}
	report.Sections = append(report.Sections, reconciliationSection)

	report.Pass = true
	warnings := 0
	for _, section := range report.Sections {
		if section.Skipped {
			continue
		}
		warnings += section.Warnings
		if !section.Pass {
			report.Pass = false
		}
	}
	if *strict && warnings > 0 {
		report.Pass = false
	}
	if *asJSON {
		if err := writeJSON(h.Stdout, report); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(h.Stdout, "audit %s/%s\n", report.Harness, report.ContractVersion)
		for _, section := range report.Sections {
			status := "pass"
			switch {
			case section.Skipped:
				status = "skip"
			case !section.Pass:
				status = "FAIL"
			}
			detail := section.Detail
			if detail == "" && section.Name == "controls" {
				detail = fmt.Sprintf("%d/%d operations executable", report.ControlCoverage, report.ControlTotal)
			}
			if detail != "" {
				fmt.Fprintf(h.Stdout, "  %-13s %-5s %s\n", section.Name, status, detail)
			} else {
				fmt.Fprintf(h.Stdout, "  %-13s %s\n", section.Name, status)
			}
		}
		if report.Pass {
			fmt.Fprintln(h.Stdout, "audit passed")
		} else {
			fmt.Fprintln(h.Stdout, "audit failed")
		}
	}
	if !report.Pass {
		return errors.New("harness audit failed")
	}
	return nil
}

// Coverage compares the contract's transport bindings with the live OpenAPI
// spec. A missing binding is contract drift; an unmodeled mutating endpoint is
// visible coverage debt.
func (h *Handlers) Coverage(args []string) error {
	fs := flag.NewFlagSet("harness coverage", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	opencodeBinary := fs.String("opencode", "", "Override the harness binary")
	server := fs.String("server", "", "Harness server URL")
	timeoutSeconds := fs.Int("timeout-seconds", 30, "Request timeout")
	all := fs.Bool("all", false, "Include every API endpoint, not only the agent-harness scope")
	limit := fs.Int("limit", 30, "Maximum unmodeled endpoints to print")
	check := fs.Bool("check", false, "Fail when a contract binding is absent from the API")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*timeoutSeconds)*time.Second)
	defer cancel()
	output, err := runOpenCodeAPI(ctx, *opencodeBinary, *server, "GET", "/openapi.json")
	if err != nil {
		return fmt.Errorf("read harness OpenAPI: %w", err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal([]byte(output), &spec); err != nil {
		return fmt.Errorf("parse harness OpenAPI: %w", err)
	}
	paths := map[string][]string{}
	for path, methods := range spec.Paths {
		for method := range methods {
			switch strings.ToLower(method) {
			case "get", "post", "put", "patch", "delete":
				paths[path] = append(paths[path], strings.ToUpper(method))
			}
		}
	}
	if !*all {
		bound := boundTransportPaths(contract)
		filtered := map[string][]string{}
		for path, methods := range paths {
			if bound[path] || inAgentHarnessScope(path) {
				filtered[path] = methods
			}
		}
		paths = filtered
	}
	coverage := contract.TransportCoverage(paths)
	if *asJSON {
		if err := writeJSON(h.Stdout, coverage); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(h.Stdout, "modeled=%d missing=%d unmodeled_mutating=%d excluded=%d unmodeled_read_only=%d\n",
			coverage.Modeled, len(coverage.Missing), len(coverage.Unmodeled), len(coverage.Excluded), coverage.UnmodeledReadOnly)
		if len(coverage.Missing) > 0 {
			fmt.Fprintln(h.Stdout, "contract bindings absent from the API:")
			for _, operation := range coverage.Missing {
				fmt.Fprintf(h.Stdout, "  %-6s %s\n", operation.Method, operation.Path)
			}
		}
		if len(coverage.Excluded) > 0 {
			fmt.Fprintln(h.Stdout, "intentionally excluded endpoints:")
			for _, operation := range coverage.Excluded {
				fmt.Fprintf(h.Stdout, "  %-6s %-55s %s\n", operation.Method, operation.Path, operation.Reason)
			}
		}
		if len(coverage.Unmodeled) > 0 {
			fmt.Fprintln(h.Stdout, "mutating endpoints not modeled by the contract:")
			shown := 0
			for _, operation := range coverage.Unmodeled {
				if *limit > 0 && shown >= *limit {
					fmt.Fprintf(h.Stdout, "  … %d more; use --all or --limit to widen\n", len(coverage.Unmodeled)-shown)
					break
				}
				fmt.Fprintf(h.Stdout, "  %-6s %s\n", operation.Method, operation.Path)
				shown++
			}
		}
	}
	if *check && !coverage.Pass {
		return errors.New("harness transport coverage has contract drift")
	}
	return nil
}

// capture runs one command against a private output buffer so audit can parse
// its JSON without reimplementing the command.
func (h *Handlers) capture(run func(*Handlers, []string) error, args ...string) (string, error) {
	buffer := &bytes.Buffer{}
	clone := *h
	clone.Stdout = buffer
	clone.Stderr = buffer
	err := run(&clone, args)
	return buffer.String(), err
}

func appendSelector(args []string, flagName, value string) []string {
	if value = strings.TrimSpace(value); value != "" {
		return append(args, flagName, value)
	}
	return args
}

// lastLine returns the last non-empty line of captured command output, which is
// where a CLI helper usually puts its actionable error detail.
func lastLine(value string) string {
	lines := strings.Split(strings.TrimSpace(value), "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		if line := strings.TrimSpace(lines[index]); line != "" {
			return line
		}
	}
	return ""
}

func controlCoverage(contract *harnesscontract.Contract) (int, int, []string) {
	total := len(contract.Controls.Operations)
	covered := 0
	var missing []string
	for _, operation := range contract.Controls.Operations {
		reachable := false
		events := append([]string{""}, operation.Events...)
		for _, state := range operation.RequiresState {
			for _, event := range events {
				decision := contract.Control(harnesscontract.ControlRequest{
					Operation: operation.ID, Event: event, Capabilities: operation.Capabilities,
				}, state)
				if decision.Allowed {
					reachable = true
					break
				}
			}
			if reachable {
				break
			}
		}
		if reachable {
			covered++
		} else {
			missing = append(missing, operation.ID)
		}
	}
	return covered, total, missing
}

func boundTransportPaths(contract *harnesscontract.Contract) map[string]bool {
	paths := map[string]bool{}
	for _, operation := range contract.Controls.Operations {
		if !operation.Transport.Supported {
			continue
		}
		paths[operation.Transport.Path] = true
		if operation.Transport.CreateSession {
			paths[operation.Transport.CreatePath] = true
		}
	}
	return paths
}

func inAgentHarnessScope(path string) bool {
	for _, prefix := range []string{
		"/api/session", "/api/agent", "/api/model", "/api/permission",
		"/api/experimental/session", "/api/experimental/mcp",
	} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func transportSupported(contract *harnesscontract.Contract) int {
	supported, _, _ := transportCoverage(contract)
	return supported
}

func transportCoverage(contract *harnesscontract.Contract) (int, int, []string) {
	total := len(contract.Controls.Operations)
	supported := 0
	var unsupported []string
	for _, operation := range contract.Controls.Operations {
		if operation.Transport.Supported {
			supported++
		} else {
			unsupported = append(unsupported, operation.ID)
		}
	}
	return supported, total, unsupported
}

func fileExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

// Measure aggregates measured session telemetry and calibrates the contract's
// behavioral assumptions against it. It is the feedback edge: classification,
// billing and compaction are judged from what actually happened.
func (h *Handlers) Measure(args []string) error {
	fs := flag.NewFlagSet("harness measure", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	dbPath := fs.String("db", "", "OpenCode session database path (default: the live store)")
	rangeText := fs.String("since", "30d", "Window start as a duration (7d, 48h) or date (YYYY-MM-DD)")
	rangeEnd := fs.String("until", "", "Window end as a duration, date, or RFC3339 (default: now)")
	sessionID := fs.String("session", "", "Limit to one session id")
	limit := fs.Int("limit", telemetry.DefaultLimit, "Maximum messages to read")
	includeSynthetic := fs.Bool("include-synthetic", false, "Include debug/test provider records in the measurement")
	excludeProviders := fs.String("exclude-provider", "", "Comma-separated provider prefixes to exclude")
	excludeModels := fs.String("exclude-model", "", "Comma-separated model prefixes to exclude")
	by := fs.String("by", "model", "Dimension: model, agent, provider, tool, tree or all")
	top := fs.Int("top", 10, "Maximum rows per dimension")
	write := fs.Bool("write", false, "Write durable measurement evidence")
	measurementsPath := fs.String("measurements", "", "Measurement evidence path")
	check := fs.Bool("check", false, "Fail when calibration reports an error")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	path := strings.TrimSpace(*dbPath)
	if path == "" {
		path = telemetry.DefaultPath(h.GetEnv)
	}
	now := h.now()
	since, err := parseWindow(*rangeText, now)
	if err != nil {
		return fmt.Errorf("parse --since: %w", err)
	}
	until, err := parseWindow(*rangeEnd, now)
	if err != nil {
		return fmt.Errorf("parse --until: %w", err)
	}
	if until.IsZero() {
		until = now
	}
	data, err := telemetry.Read(context.Background(), telemetry.Options{
		Path: path, Since: since, Until: until, SessionID: *sessionID, Limit: *limit,
	})
	if err != nil {
		return err
	}
	data, excluded := telemetry.Filter{
		IncludeSynthetic: *includeSynthetic,
		ExcludeProviders: splitEvents(*excludeProviders),
		ExcludeModels:    splitEvents(*excludeModels),
	}.Apply(data)
	report := contract.SummarizeTelemetry(data)
	report.ExcludedSynthetic = excluded
	if *write {
		path := strings.TrimSpace(*measurementsPath)
		if path == "" {
			path = harnesscontract.MeasurementPath(h.GetEnv)
		}
		if path == "" {
			return errors.New("measurement evidence path is not configured")
		}
		evidence := contract.MeasurementEvidence(report, contract.Harness.ID, h.now(), harnesscontract.MeasurementWindow{Since: since, Until: until})
		if err := harnesscontract.WriteMeasurementEvidence(path, evidence); err != nil {
			return err
		}
		if !*asJSON {
			fmt.Fprintf(h.Stdout, "wrote measurement evidence to %s\n", path)
		}
	}
	if *asJSON {
		if err := writeJSON(h.Stdout, report); err != nil {
			return err
		}
	} else {
		printTelemetryReport(h.Stdout, report, since, until, *by, *top)
	}
	if *check && !report.Pass {
		return errors.New("harness measurement failed calibration")
	}
	return nil
}

// Reconcile compares what the harness billed with what the measured usage costs
// under a reviewed price catalog. It is how the behavior model is checked
// against reality rather than trusted.
func (h *Handlers) Reconcile(args []string) error {
	fs := flag.NewFlagSet("harness reconcile", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	contractPath := fs.String("contract", "", "Contract path (default: embedded)")
	pricesPath := fs.String("prices", "", "Price catalog path (required)")
	dbPath := fs.String("db", "", "OpenCode session database path")
	rangeText := fs.String("since", "30d", "Window start as a duration or date")
	rangeEnd := fs.String("until", "", "Window end")
	sessionID := fs.String("session", "", "Limit to one session id")
	limit := fs.Int("limit", telemetry.DefaultLimit, "Maximum messages to read")
	includeSynthetic := fs.Bool("include-synthetic", false, "Include debug/test provider records")
	excludeProviders := fs.String("exclude-provider", "", "Comma-separated provider prefixes to exclude")
	excludeModels := fs.String("exclude-model", "", "Comma-separated model prefixes to exclude")
	tolerance := fs.Float64("tolerance-percent", 10, "Allowed absolute difference between measured and quoted cost")
	check := fs.Bool("check", false, "Fail when a priced model is outside tolerance")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*pricesPath) == "" {
		return errors.New("--prices is required")
	}
	contract, err := harnesscontract.Load(*contractPath)
	if err != nil {
		return err
	}
	catalog, err := harnesscontract.LoadPriceCatalog(*pricesPath)
	if err != nil {
		return err
	}
	path := strings.TrimSpace(*dbPath)
	if path == "" {
		path = telemetry.DefaultPath(h.GetEnv)
	}
	now := h.now()
	since, err := parseWindow(*rangeText, now)
	if err != nil {
		return fmt.Errorf("parse --since: %w", err)
	}
	until, err := parseWindow(*rangeEnd, now)
	if err != nil {
		return fmt.Errorf("parse --until: %w", err)
	}
	if until.IsZero() {
		until = now
	}
	data, err := telemetry.Read(context.Background(), telemetry.Options{
		Path: path, Since: since, Until: until, SessionID: *sessionID, Limit: *limit,
	})
	if err != nil {
		return err
	}
	data, _ = telemetry.Filter{
		IncludeSynthetic: *includeSynthetic,
		ExcludeProviders: splitEvents(*excludeProviders),
		ExcludeModels:    splitEvents(*excludeModels),
	}.Apply(data)
	report := contract.Reconcile(contract.SummarizeTelemetry(data), *catalog, *tolerance)
	if *asJSON {
		if err := writeJSON(h.Stdout, report); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(h.Stdout, "reconciliation %s priced=%d unpriced=%d measured=$%.4f priced_measured=$%.4f unpriced_measured=$%.4f quoted=$%.4f delta=$%+.4f (%+.1f%%) tolerance=%.1f%%\n",
			report.Currency, report.Priced, report.Unpriced, report.MeasuredCost, report.PricedMeasuredCost,
			report.UnpricedMeasuredCost, report.QuotedCost, report.Delta, report.DeltaPercent, report.TolerancePercent)
		for _, model := range report.Models {
			if !model.Priced {
				fmt.Fprintf(h.Stdout, "  %-44s unpriced measured=$%.4f\n", model.Model, model.MeasuredCost)
				continue
			}
			fmt.Fprintf(h.Stdout, "  %-44s measured=$%.4f quoted=$%.4f delta=$%+.4f (%+.1f%%)\n",
				model.Model, model.MeasuredCost, model.QuotedCost, model.Delta, model.DeltaPercent)
		}
		if report.Priced == 0 {
			fmt.Fprintln(h.Stdout, "no priced models matched; add entries to the price catalog")
		} else if report.Pass {
			fmt.Fprintln(h.Stdout, "reconciliation passed")
		} else {
			fmt.Fprintln(h.Stdout, "reconciliation failed")
		}
	}
	if *check && !report.Pass {
		return errors.New("billing reconciliation failed")
	}
	return nil
}

func printTelemetryReport(w io.Writer, report harnesscontract.TelemetryReport, since, until time.Time, by string, top int) {
	start := "all time"
	if !since.IsZero() {
		start = since.UTC().Format("2006-01-02")
	}
	end := "now"
	if !until.IsZero() {
		end = until.UTC().Format("2006-01-02")
	}
	by = strings.ToLower(strings.TrimSpace(by))
	fmt.Fprintf(w, "window %s .. %s\n", start, end)
	fmt.Fprintf(w, "sessions=%d turns=%d compactions=%d excluded_synthetic=%d\n", report.Sessions, report.Turns, report.Compactions, report.ExcludedSynthetic)
	fmt.Fprintf(w, "totals billed=$%.4f turn=$%.4f input=%d output=%d cache_read=%d (%.1f%%) tool_errors=%d/%d avg_ms=%d max_ms=%d samples=%d outliers=%d\n",
		report.Totals.Cost, report.Totals.TurnCost, report.Totals.Usage.TotalInputTokens(), report.Totals.Usage.OutputTokens,
		report.Totals.Usage.CachedInputTokens, report.Totals.CacheReadShare*100,
		report.Totals.ToolErrors, report.Totals.ToolCalls, report.Totals.AvgTurnMS, report.Totals.MaxTurnMS,
		report.Totals.LatencySamples, report.Totals.OutlierTurns)
	if phases := report.Totals.Phases; phases.Samples > 0 {
		fmt.Fprintf(w, "  phases ttft=%dms generation=%dms tool=%dms settlement=%dms samples=%d\n",
			phases.FirstTokenMS, phases.GenerationMS, phases.ToolMS, phases.SettlementMS, phases.Samples)
	}
	if by == "model" || by == "all" {
		for _, model := range report.Models {
			fmt.Fprintf(w, "  %-44s turns=%d billed=$%.4f turn=$%.4f empty=%d tool_errors=%d/%d compactions=%d/%d avg_ms=%d max_ms=%d samples=%d outliers=%d\n",
				model.Model, model.Turns, model.Cost, model.TurnCost, model.EmptyTurns, model.ToolErrors, model.ToolCalls,
				model.CompactionFailures, model.Compactions, model.AvgTurnMS, model.MaxTurnMS, model.LatencySamples, model.OutlierTurns)
			if phases := model.Phases; phases.Samples > 0 {
				fmt.Fprintf(w, "      phases ttft=%dms generation=%dms tool=%dms settlement=%dms samples=%d\n",
					phases.FirstTokenMS, phases.GenerationMS, phases.ToolMS, phases.SettlementMS, phases.Samples)
			}
		}
	}
	if by == "agent" || by == "all" {
		printDimensions(w, "agents", report.Agents, top)
	}
	if by == "provider" || by == "all" {
		printDimensions(w, "providers", report.Providers, top)
	}
	if by == "tree" || by == "all" {
		printDimensions(w, "trees", report.Trees, top)
	}
	if by == "tool" || by == "all" {
		printTools(w, report.Tools, top)
	}
	if report.Permissions.Denied > 0 && (by == "all" || by == "agent" || by == "tool") {
		fmt.Fprintf(w, "permissions denied=%d by_agent=%s by_tool=%s\n",
			report.Permissions.Denied, formatCounts(report.Permissions.ByAgent), formatCounts(report.Permissions.ByTool))
	}
	if len(report.Errors.Categories) > 0 {
		fmt.Fprintln(w, "error categories:")
		for _, category := range report.Errors.Categories {
			fmt.Fprintf(w, "  %-26s owner=%-10s count=%d\n", category.Category, category.Owner, category.Count)
			for _, sample := range category.Samples {
				fmt.Fprintf(w, "      sample: %s\n", sample)
			}
		}
	}
	if len(report.Unmapped) > 0 {
		fmt.Fprintln(w, "unmapped observed values:")
		for _, entry := range report.Unmapped {
			fmt.Fprintf(w, "  %-20s %-16q count=%d\n", entry.Kind, entry.Value, entry.Count)
			for _, sample := range entry.Samples {
				fmt.Fprintf(w, "      sample: %s\n", sample)
			}
		}
	}
	if len(report.Calibration) > 0 {
		fmt.Fprintln(w, "calibration:")
		for _, finding := range report.Calibration {
			fmt.Fprintf(w, "  %-7s %-24s owner=%-10s %-34s %s\n", finding.Severity, finding.Code, finding.Owner, finding.Model, finding.Message)
		}
	}
	if report.Pass {
		fmt.Fprintln(w, "calibration passed")
	}
}

func printDimensions(w io.Writer, title string, values []harnesscontract.DimensionTelemetry, top int) {
	if len(values) == 0 {
		return
	}
	sorted := append([]harnesscontract.DimensionTelemetry(nil), values...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Turns != sorted[j].Turns {
			return sorted[i].Turns > sorted[j].Turns
		}
		return sorted[i].Name < sorted[j].Name
	})
	fmt.Fprintf(w, "%s:\n", title)
	for index, value := range sorted {
		if top > 0 && index >= top {
			fmt.Fprintf(w, "  … %d more\n", len(sorted)-index)
			break
		}
		fmt.Fprintf(w, "  %-36s sessions=%d turns=%d empty=%d tool_errors=%d/%d compactions=%d/%d cost=$%.4f avg_ms=%d\n",
			value.Name, value.Sessions, value.Turns, value.EmptyTurns, value.ToolErrors, value.ToolCalls,
			value.CompactionFailures, value.Compactions, value.Cost, value.AvgTurnMS)
		if phases := value.Phases; phases.Samples > 0 {
			fmt.Fprintf(w, "      phases ttft=%dms generation=%dms tool=%dms settlement=%dms\n",
				phases.FirstTokenMS, phases.GenerationMS, phases.ToolMS, phases.SettlementMS)
		}
	}
}

func printTools(w io.Writer, values []harnesscontract.ToolTelemetry, top int) {
	if len(values) == 0 {
		return
	}
	fmt.Fprintln(w, "tools:")
	for index, value := range values {
		if top > 0 && index >= top {
			fmt.Fprintf(w, "  … %d more\n", len(values)-index)
			break
		}
		fmt.Fprintf(w, "  %-28s calls=%d errors=%d rate=%.1f%% avg_ms=%d max_ms=%d\n", value.Name, value.Calls, value.Errors, value.ErrorRate*100, value.AvgMS, value.MaxMS)
	}
}

func formatCounts(values map[string]int) string {
	if len(values) == 0 {
		return "-"
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", key, values[key]))
	}
	return strings.Join(parts, ",")
}

// parseWindow accepts a relative duration (7d, 48h, 2w) or an absolute date.
func parseWindow(text string, now time.Time) (time.Time, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return time.Time{}, nil
	}
	lower := strings.ToLower(text)
	if number, ok := strings.CutSuffix(lower, "d"); ok {
		days, err := strconv.Atoi(number)
		if err != nil || days < 0 {
			return time.Time{}, fmt.Errorf("invalid day count %q", text)
		}
		return now.AddDate(0, 0, -days), nil
	}
	if number, ok := strings.CutSuffix(lower, "w"); ok {
		weeks, err := strconv.Atoi(number)
		if err != nil || weeks < 0 {
			return time.Time{}, fmt.Errorf("invalid week count %q", text)
		}
		return now.AddDate(0, 0, -7*weeks), nil
	}
	if duration, err := time.ParseDuration(text); err == nil {
		if duration < 0 {
			return time.Time{}, fmt.Errorf("window duration must be non-negative")
		}
		return now.Add(-duration), nil
	}
	if parsed, err := time.Parse(time.RFC3339, text); err == nil {
		return parsed, nil
	}
	parsed, err := time.Parse("2006-01-02", text)
	if err != nil {
		return time.Time{}, fmt.Errorf("expected 7d, 48h, YYYY-MM-DD or RFC3339")
	}
	return parsed, nil
}

func (h *Handlers) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func defaultConfigPath(getenv func(string) string) string {
	if getenv != nil {
		if dir := strings.TrimSpace(getenv("OPENCODE_CONFIG_DIR")); dir != "" {
			return filepath.Join(dir, "opencode.json")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if getenv != nil {
		if xdg := strings.TrimSpace(getenv("XDG_CONFIG_HOME")); xdg != "" {
			return filepath.Join(xdg, "opencode", "opencode.json")
		}
	}
	return filepath.Join(home, ".config", "opencode", "opencode.json")
}

// isLocalIdentity uses the bound identity policy in addition to the generic
// bare/ollama rule. Ollama model names may contain slashes, so a policy entry
// with a runtime identity is the authoritative local signal for names like
// model-forge/granite-opencode:lora-v2.
func (h *Handlers) isLocalIdentity(model string) bool {
	if _, local := harnesscontract.IsLocalModel(model); local {
		return true
	}
	path := defaultIdentityPolicyPath(h.GetEnv)
	if strings.TrimSpace(path) == "" {
		return false
	}
	policy, err := harnesscontract.LoadIdentityPolicy(path)
	if err != nil {
		return false
	}
	_, ok := policy.Digests()[strings.TrimSpace(model)]
	return ok
}

func defaultPolicyPath(getenv func(string) string) string {
	return defaultRepoPolicyPath(getenv, "opencode")
}

func defaultIdentityPolicyPath(getenv func(string) string) string {
	return defaultRepoPolicyPath(getenv, "ollama")
}

func defaultRepoPolicyPath(getenv func(string) string, resource string) string {
	roots := []string{}
	if getenv != nil {
		for _, key := range []string{"VROOLI_ROOT", "VROOLI_SOURCE_ROOT"} {
			if root := strings.TrimSpace(getenv(key)); root != "" {
				roots = append(roots, root)
			}
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		roots = append(roots, cwd)
	}
	for _, root := range roots {
		candidate := filepath.Join(root, "resources", resource, "model-policy.json")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

func readObject(path string) (map[string]any, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("--config is required (or configure the default operator config)")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return out, nil
}

func readJSON[T any](path string) (T, error) {
	var out T
	data, err := os.ReadFile(path)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, fmt.Errorf("parse %s: %w", path, err)
	}
	return out, nil
}

func writeJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func machineNames(contract *harnesscontract.Contract) []string {
	names := make([]string, 0, len(contract.Machines))
	for name := range contract.Machines {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func sortedKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func stageNames(contract *harnesscontract.Contract) []string {
	out := make([]string, 0, len(contract.CapabilityLadder.Stages))
	for _, stage := range contract.CapabilityLadder.Stages {
		out = append(out, stage.ID)
	}
	return out
}

func splitEvents(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
