// Package harnesscli registers `resource-opencode harness ...`: the executable
// surface over the harness contract. It answers the questions higher layers
// actually ask: is a model admitted, what does this trace do, what does this
// error mean, what will this request cost, and is the projected config honest.
package harnesscli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/harnesscontract"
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
			{Name: "admit", Description: "Decide whether a model may run a role from measured evidence", Usage: "resource-opencode harness admit --role <role> --model <model> [--capabilities tools,code] [--evidence <path>] [--digest <digest>] [--json]", Run: h.Admit},
			{Name: "control", Description: "Decide whether a control is valid from a state and what it does", Usage: "resource-opencode harness control --operation <id> [--state <state>] [--event <event>] [--capabilities tools,code] [--json]", Run: h.Control},
			{Name: "plan", Description: "Simulate a control sequence from the machines' initial states", Usage: "resource-opencode harness plan --operations submit,message,interrupt[:event] [--capabilities tools,code] [--json]", Run: h.Plan},
			{Name: "conformance", Description: "Check the projected OpenCode config against the contract and evidence", Usage: "resource-opencode harness conformance [--config <path>] [--policy <path>] [--evidence <path>] [--json]", Run: h.Conformance},
			{Name: "measure", Description: "Aggregate observed session telemetry and calibrate the behavior model", Usage: "resource-opencode harness measure [--db <path>] [--since 30d] [--session <id>] [--check] [--json]", Run: h.Measure},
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
		"valid":            true,
		"schema_version":   contract.SchemaVersion,
		"harness":          contract.Harness.ID,
		"contract_version": contract.Harness.ContractVersion,
		"machines":         machineNames(contract),
		"required_probes":  contract.RequiredProbes(),
		"stages":           stageNames(contract),
		"controls":         len(contract.Controls.Operations),
	}
	if *asJSON {
		return writeJSON(h.Stdout, summary)
	}
	fmt.Fprintf(h.Stdout, "contract %s/%s is valid\n", contract.Harness.ID, contract.Harness.ContractVersion)
	fmt.Fprintf(h.Stdout, "  machines: %s\n", strings.Join(machineNames(contract), ", "))
	fmt.Fprintf(h.Stdout, "  stages: %s\n", strings.Join(stageNames(contract), " -> "))
	fmt.Fprintf(h.Stdout, "  required probes: %s\n", strings.Join(contract.RequiredProbes(), ", "))
	fmt.Fprintf(h.Stdout, "  controls: %d\n", len(contract.Controls.Operations))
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
	decision := contract.Admit(harnesscontract.Requirement{
		Role: *role, Model: *model, Capabilities: splitEvents(*capabilities), Digest: *digest,
	}, evidence.EvidenceFor(*model), h.now())
	if *asJSON {
		if err := writeJSON(h.Stdout, decision); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(h.Stdout, "admitted=%t stage=%s role=%s model=%s\n", decision.Admitted, decision.Stage, decision.Role, decision.Model)
		fmt.Fprintf(h.Stdout, "%s\n", decision.Reason)
	}
	if !decision.Admitted {
		return errors.New(decision.Reason)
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
	evidencePath := fs.String("evidence", "", "Evidence document path")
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
	path := *evidencePath
	if path == "" {
		path = harnesscontract.EvidencePath(h.GetEnv)
	}
	evidence, err := harnesscontract.LoadEvidence(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	verdict := contract.Conformance(harnesscontract.Topology{Config: config, Policy: policy, Evidence: evidence, Now: h.now()})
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
	data, err := telemetry.Read(context.Background(), telemetry.Options{
		Path: path, Since: since, Until: until, SessionID: *sessionID, Limit: *limit,
	})
	if err != nil {
		return err
	}
	report := contract.SummarizeTelemetry(data)
	if *asJSON {
		if err := writeJSON(h.Stdout, report); err != nil {
			return err
		}
	} else {
		printTelemetryReport(h.Stdout, report, since, until)
	}
	if *check && !report.Pass {
		return errors.New("harness measurement failed calibration")
	}
	return nil
}

func printTelemetryReport(w io.Writer, report harnesscontract.TelemetryReport, since, until time.Time) {
	start := "all time"
	if !since.IsZero() {
		start = since.UTC().Format("2006-01-02")
	}
	end := "now"
	if !until.IsZero() {
		end = until.UTC().Format("2006-01-02")
	}
	fmt.Fprintf(w, "window %s .. %s\n", start, end)
	fmt.Fprintf(w, "sessions=%d turns=%d compactions=%d\n", report.Sessions, report.Turns, report.Compactions)
	fmt.Fprintf(w, "totals billed=$%.4f turn=$%.4f input=%d output=%d cache_read=%d (%.1f%%) tool_errors=%d/%d avg_ms=%d max_ms=%d samples=%d outliers=%d\n",
		report.Totals.Cost, report.Totals.TurnCost, report.Totals.Usage.TotalInputTokens(), report.Totals.Usage.OutputTokens,
		report.Totals.Usage.CachedInputTokens, report.Totals.CacheReadShare*100,
		report.Totals.ToolErrors, report.Totals.ToolCalls, report.Totals.AvgTurnMS, report.Totals.MaxTurnMS,
		report.Totals.LatencySamples, report.Totals.OutlierTurns)
	for _, model := range report.Models {
		fmt.Fprintf(w, "  %-44s turns=%d billed=$%.4f turn=$%.4f empty=%d tool_errors=%d/%d compactions=%d/%d avg_ms=%d max_ms=%d samples=%d outliers=%d\n",
			model.Model, model.Turns, model.Cost, model.TurnCost, model.EmptyTurns, model.ToolErrors, model.ToolCalls,
			model.CompactionFailures, model.Compactions, model.AvgTurnMS, model.MaxTurnMS, model.LatencySamples, model.OutlierTurns)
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

func defaultPolicyPath(getenv func(string) string) string {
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
		candidate := filepath.Join(root, "resources", "opencode", "model-policy.json")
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

func sortedKeys(values map[string]string) []string {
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
