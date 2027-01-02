package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"agent-manager/cli/internal/support"
	"github.com/vrooli/cli-core/cliutil"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/encoding/protojson"
)

func (a *App) runReport(args []string) error {
	fs := flag.NewFlagSet("run report", flag.ContinueOnError)
	jsonOutput := cliutil.JSONFlag(fs)
	children := fs.Bool("children", false, "Include the run's direct child runs in the token spend")
	facts := fs.Bool("facts", false, "Print the run's redacted normalized invocation facts instead of the report")
	rawWeights := fs.String("weights", "", "Tier weights by model-name substring for the token spend, e.g. sol=10,luna=1 (defaults shown)")
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("usage: agent-manager run report <id> [--children] [--weights sol=10,luna=1] [--facts] [--json]")
	}
	id := args[0]
	if err := cliutil.ParseInterspersed(fs, args[1:]); err != nil {
		return err
	}
	if *facts {
		body, err := a.services.Runs.InvocationFacts(id)
		if err != nil {
			return err
		}
		if *jsonOutput {
			cliutil.PrintJSON(body)
		} else {
			fmt.Println(string(body))
		}
		return nil
	}
	weights, err := parseTierWeights(*rawWeights)
	if err != nil {
		return err
	}
	body, err := a.services.Runs.GetReport(id)
	if err != nil {
		return err
	}
	ids := []string{id}
	if *children {
		_, kids, err := a.services.Runs.ListChildren(id, 1000)
		if err != nil {
			return err
		}
		for _, kid := range kids {
			ids = append(ids, kid.GetId())
		}
	}
	spend, err := a.weightedTokens(ids, weights)
	if err != nil {
		return err
	}
	if *jsonOutput {
		var merged map[string]json.RawMessage
		if err := json.Unmarshal(body, &merged); err != nil {
			return fmt.Errorf("decode run report: %w", err)
		}
		if merged["usage_spend"], err = json.Marshal(spend); err != nil {
			return err
		}
		encoded, err := json.Marshal(merged)
		if err != nil {
			return err
		}
		cliutil.PrintJSON(encoded)
		return nil
	}
	var r struct {
		Goal      json.RawMessage `json:"goal_progress"`
		RunID     string          `json:"run_id"`
		Status    string          `json:"status"`
		Error     string          `json:"error"`
		Turns     int             `json:"turns"`
		Tokens    json.Number     `json:"tokens"`
		Cost      float64         `json:"cost_usd"`
		Project   int             `json:"project_owned_tool_calls"`
		External  int             `json:"external_tool_calls"`
		Fallbacks int             `json:"fallback_count"`
		Repeated  int             `json:"repeated_tool_calls"`
		Rereads   int             `json:"files_read_more_than_once"`
		Longest   int64           `json:"longest_event_gap_ms,string"`
		Requested string          `json:"requested_model"`
		Actual    string          `json:"actual_model"`
		Result    struct {
			Selection   string   `json:"selection_status"`
			Rule        string   `json:"selection_rule"`
			Candidates  int      `json:"candidate_count"`
			Structured  string   `json:"structured_status"`
			Method      string   `json:"structured_method"`
			Diagnostics []string `json:"diagnostic_codes"`
		} `json:"result"`
		Tools []struct {
			Name           string `json:"name"`
			Calls          int    `json:"calls"`
			Successes      int    `json:"successes"`
			Failures       int    `json:"failures"`
			Unresolved     int    `json:"unresolved"`
			Returned       int    `json:"returned"`
			UnknownOutcome int    `json:"unknown_outcome"`
		} `json:"tools"`
		Events       map[string]int `json:"event_counts"`
		ReceiptCount int            `json:"receipt_count"`
		Receipts     struct {
			State string `json:"state"`
		} `json:"receipts_availability"`
		Diff struct {
			Files int `json:"files"`
			// Proto JSON encodes int64 fields as decimal strings. Keep this
			// decoder aligned with the report endpoint rather than relying on
			// the historical numeric-only test fixture.
			Bytes     int64 `json:"bytes,string"`
			Available struct {
				State string `json:"state"`
			} `json:"available"`
		} `json:"diff"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return fmt.Errorf("decode run report: %w", err)
	}
	tokens := int64(0)
	if r.Tokens != "" {
		tokens, err = r.Tokens.Int64()
		if err != nil {
			return fmt.Errorf("decode run report tokens: %w", err)
		}
	}
	fmt.Printf("Run %s\nStatus: %s\n", r.RunID, r.Status)
	if r.Error != "" {
		fmt.Printf("Error: %s\n", r.Error)
	}
	fmt.Printf("Turns: %d | tokens: %d | cost: $%.4f\nFinal output: %s (%s), candidates=%d\n", r.Turns, tokens, r.Cost, r.Result.Selection, r.Result.Rule, r.Result.Candidates)
	if len(r.Goal) > 0 && string(r.Goal) != "null" {
		var goal apipb.RunGoalProgress
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(r.Goal, &goal); err != nil {
			return fmt.Errorf("decode goal progress: %w", err)
		}
		printGoalProgress(&goal)
	}
	if r.Result.Structured != "" {
		fmt.Printf("Structured result: %s (%s) diagnostics=%s\n", r.Result.Structured, r.Result.Method, strings.Join(r.Result.Diagnostics, ","))
	}
	fmt.Printf("Tools: project-owned=%d external=%d | model: requested=%s actual=%s fallbacks=%d\n", r.Project, r.External, r.Requested, r.Actual, r.Fallbacks)
	fmt.Printf("Efficiency: recognized command retries=%d files reread=%d longest event gap=%s\n", r.Repeated, r.Rereads, (time.Duration(r.Longest) * time.Millisecond).Round(time.Millisecond))
	for _, tool := range r.Tools {
		fmt.Printf("  %s: calls=%d returned=%d success=%d failed=%d unknown=%d unresolved=%d\n", tool.Name, tool.Calls, tool.Returned, tool.Successes, tool.Failures, tool.UnknownOutcome, tool.Unresolved)
	}
	keys := make([]string, 0, len(r.Events))
	for key := range r.Events {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	fmt.Print("Events:")
	for _, key := range keys {
		fmt.Printf(" %s=%d", key, r.Events[key])
	}
	fmt.Println()
	fmt.Printf("Diff: files=%d bytes=%d (%s)\n", r.Diff.Files, r.Diff.Bytes, r.Diff.Available.State)
	fmt.Printf("Receipts: %s (%d)\n", r.Receipts.State, r.ReceiptCount)
	printSpend(spend)
	support.NextSteps(fmt.Sprintf("agent-manager run result %s", id), fmt.Sprintf("agent-manager run events %s", id), fmt.Sprintf("agent-manager run tools %s --failed", id), fmt.Sprintf("agent-manager run diff %s", id), fmt.Sprintf("agent-manager run receipts %s", id))
	return nil
}

func (a *App) runRecent(args []string) error {
	fs := flag.NewFlagSet("run recent", flag.ContinueOnError)
	jsonOutput := cliutil.JSONFlag(fs)
	limit := fs.Int("limit", 10, "Maximum recent runs")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if *limit < 1 || *limit > 100 {
		return fmt.Errorf("limit must be between 1 and 100")
	}
	_, runs, err := a.services.Runs.List(RunListFilter{Limit: *limit})
	if err != nil {
		return err
	}
	type item struct {
		ID         string         `json:"id"`
		Label      string         `json:"label,omitempty"`
		Subject    []string       `json:"subject,omitempty"`
		Durability map[string]any `json:"durability"`
		Lane       string         `json:"lane"`
	}
	items := make([]item, 0, len(runs))
	for _, run := range runs {
		if run == nil || run.GetId() == "" {
			continue
		}
		body, err := a.services.Runs.Durability(run.GetId())
		if err != nil {
			return err
		}
		var projection map[string]any
		if err := json.Unmarshal(body, &projection); err != nil {
			return fmt.Errorf("decode durability for %s: %w", run.GetId(), err)
		}
		// The work's own attribution lane comes from the projection. It is not
		// the same question as coverage, which counts the lanes of individual
		// evidence items: work with no evidence at all still has a lane.
		lane, _ := projection["lane"].(string)
		if lane == "" {
			lane = "unlinked"
		}
		items = append(items, item{ID: run.GetId(), Label: run.GetLabel(), Subject: append([]string(nil), run.GetSubject()...), Durability: projection, Lane: lane})
	}
	out := map[string]any{"sampleSize": len(items), "items": items}
	if *jsonOutput {
		encoded, _ := json.Marshal(out)
		cliutil.PrintJSON(encoded)
		return nil
	}
	fmt.Printf("Recent work (sample size=%d)\n", len(items))
	for _, current := range items {
		verdict, _ := current.Durability["verdict"].(string)
		if reason, _ := current.Durability["unknownReason"].(string); reason != "" {
			verdict += "(" + reason + ")"
		}
		if state, _ := current.Durability["boundaryState"].(string); state != "" {
			verdict = state
		}
		fmt.Printf("- %s %s lane=%s verdict=%s subject=%s\n", current.ID, current.Label, current.Lane, verdict, strings.Join(current.Subject, ","))
	}
	return nil
}

func (a *App) runResult(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: agent-manager run result <id>")
	}
	_, run, err := a.services.Runs.Get(args[0])
	if err != nil {
		return err
	}
	if run == nil || run.Result == nil {
		fmt.Println("No final result is available")
		support.NextSteps(fmt.Sprintf("agent-manager run messages %s", args[0]), fmt.Sprintf("agent-manager run report %s", args[0]))
		return nil
	}
	if run.EndedAt == nil && !isTerminalRunStatus(run.Status) {
		fmt.Printf("Current run status: %s; current execution has no terminal result yet.\n", formatEnumValue(run.Status, "RUN_STATUS_", " "))
		fmt.Println("The stored result below is retained from an earlier invocation and does not report the current execution.")
	}
	selection := run.Result.Selection
	nextMessageCommand := fmt.Sprintf("agent-manager run messages %s", args[0])
	fmt.Printf("Selection: %s (%s) candidates=%d\n", selection.GetStatus(), selection.GetRule(), len(run.Result.Candidates))
	if selection.GetStatus() == domainpb.FinalOutputSelectionStatus_FINAL_OUTPUT_SELECTION_STATUS_SELECTED && selection.GetSelectedCandidateId() != "" {
		fmt.Printf("Selected candidate: %s\n", selection.GetSelectedCandidateId())
		for _, candidate := range run.Result.Candidates {
			if candidate.GetId() == selection.GetSelectedCandidateId() && candidate.GetSequence() >= 0 {
				nextMessageCommand = fmt.Sprintf("agent-manager run messages %s --range %d:%d", args[0], candidate.GetSequence(), candidate.GetSequence())
				break
			}
		}
	}
	if run.Result.GetTerminalReason() != "" {
		fmt.Printf("Terminal reason: %s\n", run.Result.GetTerminalReason())
	}
	for _, candidate := range run.Result.Candidates {
		selected := ""
		if candidate.GetId() == selection.GetSelectedCandidateId() {
			selected = " selected"
		}
		fmt.Printf("Candidate %s%s: sequence=%d terminal=%t completion=%s evidence-tier=%d\n", candidate.GetId(), selected, candidate.GetSequence(), candidate.GetTerminal(), candidate.GetCompletionReason(), candidate.GetEvidenceTier())
	}
	if run.Result.Structured != nil {
		structured := run.Result.Structured
		fmt.Printf("Structured result: %s (%s)\n", structured.GetStatus(), structured.GetMethod())
		for _, diagnostic := range structured.GetDiagnostics() {
			fmt.Printf("Diagnostic %s", diagnostic.GetCode())
			if diagnostic.GetPath() != "" {
				fmt.Printf(" path=%s", diagnostic.GetPath())
			}
			fmt.Printf(": %s\n", diagnostic.GetMessage())
		}
	}
	support.NextSteps(nextMessageCommand, fmt.Sprintf("agent-manager run report %s", args[0]))
	return nil
}

// runToolsReport is the `run tools --json` shape: the run report's tool
// summary and the tool events that pass the filter.
type runToolsReport struct {
	ProjectOwnedToolCalls int             `json:"project_owned_tool_calls"`
	ExternalToolCalls     int             `json:"external_tool_calls"`
	Tools                 []runToolCounts `json:"tools"`
	Events                []runToolEvent  `json:"events"`
}

type runToolCounts struct {
	Name           string `json:"name"`
	Calls          int    `json:"calls"`
	Successes      int    `json:"successes"`
	Failures       int    `json:"failures"`
	Unresolved     int    `json:"unresolved"`
	Returned       int    `json:"returned"`
	UnknownOutcome int    `json:"unknown_outcome"`
}

type runToolEvent struct {
	Sequence int64  `json:"sequence"`
	Kind     string `json:"kind"` // call | result
	Tool     string `json:"tool"`
	Outcome  string `json:"outcome,omitempty"`
	Error    string `json:"error,omitempty"`
}

func (a *App) runTools(args []string) error {
	fs := flag.NewFlagSet("run tools", flag.ContinueOnError)
	failed := fs.Bool("failed", false, "Show failed tool events only")
	jsonOut := cliutil.JSONFlag(fs)
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("usage: agent-manager run tools <id> [--failed] [--json]")
	}
	id := args[0]
	if err := cliutil.ParseInterspersed(fs, args[1:]); err != nil {
		return err
	}
	reportBody, err := a.services.Runs.GetReport(id)
	if err != nil {
		return err
	}
	var report runToolsReport
	if err := json.Unmarshal(reportBody, &report); err != nil {
		return fmt.Errorf("decode run tool summary: %w", err)
	}
	report.Events = []runToolEvent{}
	body, events, err := a.services.Runs.GetEvents(id, 0, nil)
	if err != nil {
		return err
	}
	for _, event := range events {
		if event.GetEventType() != domainpb.RunEventType_RUN_EVENT_TYPE_TOOL_CALL && event.GetEventType() != domainpb.RunEventType_RUN_EVENT_TYPE_TOOL_RESULT {
			continue
		}
		result := event.GetToolResult()
		if *failed && toolResultOutcome(result) != "failure" {
			continue
		}
		if result != nil {
			report.Events = append(report.Events, runToolEvent{Sequence: event.GetSequence(), Kind: "result", Tool: result.GetToolName(), Outcome: toolResultOutcome(result), Error: result.GetError()})
		} else if call := event.GetToolCall(); call != nil {
			report.Events = append(report.Events, runToolEvent{Sequence: event.GetSequence(), Kind: "call", Tool: call.GetToolName()})
		}
	}
	if *jsonOut {
		data, err := json.Marshal(report)
		if err != nil {
			return err
		}
		cliutil.PrintJSON(data)
		return nil
	}
	fmt.Printf("Tool calls: project-owned=%d external=%d\n", report.ProjectOwnedToolCalls, report.ExternalToolCalls)
	for _, tool := range report.Tools {
		fmt.Printf("%s: calls=%d returned=%d success=%d failed=%d unknown=%d unresolved=%d\n", tool.Name, tool.Calls, tool.Returned, tool.Successes, tool.Failures, tool.UnknownOutcome, tool.Unresolved)
	}
	for _, event := range report.Events {
		if event.Kind == "result" {
			fmt.Printf("%d result %s outcome=%s error=%s\n", event.Sequence, event.Tool, event.Outcome, event.Error)
		} else {
			fmt.Printf("%d call %s\n", event.Sequence, event.Tool)
		}
	}
	if len(report.Events) == 0 && len(events) == 0 {
		fmt.Print(string(body))
	}
	support.NextSteps(fmt.Sprintf("agent-manager run events %s", id), fmt.Sprintf("agent-manager run report %s", id))
	return nil
}

func (a *App) runMessages(args []string) error {
	fs := flag.NewFlagSet("run messages", flag.ContinueOnError)
	all := fs.Bool("all", false, "Include evidence-only messages")
	rangeValue := fs.String("range", "", "Inclusive event sequence range, for example 10:25")
	grep := fs.String("grep", "", "Only messages containing text")
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("usage: agent-manager run messages <id> [--all] [--grep text]")
	}
	id := args[0]
	if err := cliutil.ParseInterspersed(fs, args[1:]); err != nil {
		return err
	}
	start, end, err := parseSequenceRange(*rangeValue)
	if err != nil {
		return err
	}
	var events []*domainpb.RunEvent
	if strings.TrimSpace(*rangeValue) == "" {
		_, events, err = a.services.Runs.GetEvents(id, 0, nil)
	} else {
		events, err = a.messageEventsInRange(id, start, end)
	}
	if err != nil {
		return err
	}
	_, run, err := a.services.Runs.Get(id)
	if err != nil {
		return err
	}
	selectedSequence := int64(-1)
	if run != nil && run.Result != nil {
		selectedID := run.Result.Selection.GetSelectedCandidateId()
		for _, candidate := range run.Result.Candidates {
			if candidate.GetId() == selectedID {
				selectedSequence = candidate.GetSequence()
				break
			}
		}
	}
	total, shown := 0, 0
	for _, event := range events {
		if event.GetSequence() < start || (end > 0 && event.GetSequence() > end) {
			continue
		}
		if msg := event.GetMessage(); msg != nil {
			total++
			if !(*all || !msg.GetEvidenceOnly()) || (*grep != "" && !strings.Contains(strings.ToLower(msg.GetContent()), strings.ToLower(*grep))) {
				continue
			}
			label := ""
			if event.GetSequence() == selectedSequence {
				label = " [selected final output]"
			}
			fmt.Printf("%d %s%s: %s\n", event.GetSequence(), msg.GetRole(), label, msg.GetContent())
			shown++
		}
	}
	fmt.Printf("Messages: shown=%d total=%d\n", shown, total)
	support.NextSteps(fmt.Sprintf("agent-manager run result %s", id), fmt.Sprintf("agent-manager run report %s", id))
	return nil
}

func (a *App) messageEventsInRange(id string, start, end int64) ([]*domainpb.RunEvent, error) {
	const maxPageSize = 1000
	var after *int64
	if start > 0 {
		firstSequence := start - 1
		after = &firstSequence
	}
	cursor := int64(-1)
	if after != nil {
		cursor = *after
	}
	var events []*domainpb.RunEvent
	for {
		// Bound transport by the remaining sequence interval as well as the
		// API page ceiling. Compare before adding one so [0, MaxInt64] cannot
		// overflow while calculating its inclusive width.
		nextSequence := cursor + 1
		if cursor < start-1 {
			nextSequence = start
		}
		remainingWidth := end - nextSequence
		pageSize := maxPageSize
		if remainingWidth < maxPageSize-1 {
			pageSize = int(remainingWidth + 1)
		}
		page, err := a.services.Runs.GetEventPage(id, pageSize, after)
		if err != nil {
			return nil, err
		}
		if len(page.GetEvents()) == 0 {
			if page.GetHasMore() {
				return nil, fmt.Errorf("run event page is empty while more events are available")
			}
			return events, nil
		}
		lastSequence := cursor
		for _, event := range page.GetEvents() {
			if event.GetSequence() <= lastSequence {
				return nil, fmt.Errorf("run event page is not strictly ordered after sequence %d", lastSequence)
			}
			lastSequence = event.GetSequence()
			if event.GetSequence() >= start && event.GetSequence() <= end {
				events = append(events, event)
			}
		}
		if lastSequence >= end || !page.GetHasMore() {
			return events, nil
		}
		nextAfter := lastSequence
		after = &nextAfter
		cursor = lastSequence
	}
}

func parseSequenceRange(value string) (int64, int64, error) {
	if strings.TrimSpace(value) == "" {
		return 0, 0, nil
	}
	parts := strings.Split(value, ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("--range must be start:end")
	}
	start, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 {
		return 0, 0, fmt.Errorf("--range start must be a non-negative sequence")
	}
	end, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || end < start {
		return 0, 0, fmt.Errorf("--range end must be at least start")
	}
	return start, end, nil
}

func (a *App) runReceipts(args []string) error {
	fs := flag.NewFlagSet("run receipts", flag.ContinueOnError)
	jsonOutput := cliutil.JSONFlag(fs)
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("usage: agent-manager run receipts <id> [--json]")
	}
	id := args[0]
	if err := cliutil.ParseInterspersed(fs, args[1:]); err != nil {
		return err
	}
	body, err := a.services.Runs.GetReceipts(id)
	if err != nil {
		return err
	}
	if *jsonOutput {
		cliutil.PrintJSON(body)
		return nil
	}
	var receipt struct {
		Status       string            `json:"status"`
		Message      string            `json:"message"`
		Observations []json.RawMessage `json:"observations"`
	}
	if err := json.Unmarshal(body, &receipt); err != nil {
		return fmt.Errorf("decode receipt observations: %w", err)
	}
	fmt.Printf("Receipt observations: %s (%d)\n", receipt.Status, len(receipt.Observations))
	if receipt.Message != "" {
		fmt.Printf("Detail: %s\n", receipt.Message)
	}
	support.NextSteps(fmt.Sprintf("agent-manager run report %s", id), fmt.Sprintf("agent-manager run events %s", id))
	return nil
}

// toolResultOutcome projects the public wire facts without treating an observed
// return with explicitly unknown outcome as a failed invocation.
func toolResultOutcome(result *domainpb.ToolResultEventData) string {
	if result == nil {
		return "unknown"
	}
	if result.ExitCode != nil {
		if *result.ExitCode == 0 {
			return "success"
		}
		return "failure"
	}
	if result.OutcomeKnown != nil && !*result.OutcomeKnown {
		return "unknown"
	}
	if result.Success && strings.TrimSpace(result.Error) == "" {
		return "success"
	}
	return "failure"
}

func printGoalProgress(g *apipb.RunGoalProgress) {
	if g.FirstMetEventIndex != nil {
		fmt.Printf("Harness reported completion at event %d", g.GetFirstMetEventIndex())
		if g.TimeToFirstMetMs != nil {
			fmt.Printf(" after %s", time.Duration(g.GetTimeToFirstMetMs())*time.Millisecond)
		}
		if g.TokensToFirstMet != nil {
			fmt.Printf(" with %d observed tokens", g.GetTokensToFirstMet())
		}
		fmt.Println()
	} else {
		fmt.Println("No recorded harness completion")
	}
	if l := g.GetLoop(); l != nil {
		fmt.Printf("Managed goal decisions=%d measured=%d at-or-above-threshold=%d", l.Decisions, l.Measured, l.Pressure)
		if l.Measured > 0 && l.WindowTokens > 0 {
			fmt.Printf(" | last context %.1f%% (%d/%d), threshold %d%%", 100*float64(l.ContextTokens)/float64(l.WindowTokens), l.ContextTokens, l.WindowTokens, l.CompactPercent)
		}
		if l.StopReason != "" {
			fmt.Printf(" | stop=%s", l.StopReason)
		}
		fmt.Println()
	}
}
