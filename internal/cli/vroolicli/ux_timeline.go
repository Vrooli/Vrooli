package vroolicli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cli/topcli"
)

const timelineScenario = "git-control-tower"
const timelineOperation = "queue-admission"
const timelineOwnerTimeout = 12 * time.Second

var timelineUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

type uxBrowserAttempt struct {
	StartedAt                 int64   `json:"startedAt"`
	DurationMS                *int64  `json:"durationMs"`
	Status                    string  `json:"status"`
	Failure                   string  `json:"failure,omitempty"`
	Step                      string  `json:"step,omitempty"`
	Source                    string  `json:"source"`
	Build                     *string `json:"build"`
	BackendDurationMS         *int64  `json:"backendDurationMs,omitempty"`
	OutsideBackendMS          *int64  `json:"outsideBackendMs,omitempty"`
	ActionToRequestMS         *int64  `json:"actionToRequestMs,omitempty"`
	ActionToAcknowledgementMS *int64  `json:"actionToAcknowledgementMs,omitempty"`
}

type uxBrowserTrace struct {
	Scenario    string             `json:"scenario"`
	SelectionID string             `json:"selectionId"`
	Operation   string             `json:"operation"`
	Attempts    []uxBrowserAttempt `json:"attempts"`
	Malformed   int                `json:"malformed"`
}

type uxQueueReceipt struct {
	SelectionID                 string  `json:"selection_id"`
	EntryID                     string  `json:"entry_id"`
	QueueAcceptedAt             string  `json:"queue_accepted_at"`
	FirstStagedAt               *string `json:"first_staged_at,omitempty"`
	StageApplyStartedAt         *string `json:"stage_apply_started_at,omitempty"`
	StageApplyReturnedAt        *string `json:"stage_apply_returned_at,omitempty"`
	SuggestionAuthorizedAt      *string `json:"suggestion_authorized_at,omitempty"`
	JobID                       *string `json:"job_id,omitempty"`
	JobCreatedAt                *string `json:"job_created_at,omitempty"`
	ProviderStartCallStartedAt  *string `json:"provider_start_call_started_at,omitempty"`
	ProviderStartCallReturnedAt *string `json:"provider_start_call_returned_at,omitempty"`
	ExecutionStarted            *bool   `json:"execution_started,omitempty"`
	JobState                    *string `json:"job_state,omitempty"`
	TerminalJobUpdatedAt        *string `json:"terminal_job_updated_at,omitempty"`
}

type uxQueueInterval struct {
	Name       string `json:"name"`
	State      string `json:"state"`
	DurationMS *int64 `json:"durationMs,omitempty"`
}

type uxTimeline struct {
	Scenario        string            `json:"scenario"`
	SelectionID     string            `json:"selectionId"`
	BrowserState    string            `json:"browserState"`
	ServerState     string            `json:"serverState"`
	Admission       string            `json:"admission"`
	Browser         *uxBrowserTrace   `json:"browser,omitempty"`
	Server          *uxQueueReceipt   `json:"server,omitempty"`
	ProviderCallMS  *int64            `json:"providerStartCallMs,omitempty"`
	ServerIntervals []uxQueueInterval `json:"serverIntervals,omitempty"`
	Correlation     string            `json:"correlation"`
}

func (app *App) runUXTimeline(ctx *AppContext, args []string) error {
	options := flag.NewFlagSet("ux timeline", flag.ContinueOnError)
	out := commandStdout(ctx)
	options.SetOutput(out)
	selection := options.String("selection", "", "Opaque queue selection UUID")
	repository := options.String("repo-id", "", "Rigel repository ID")
	sessions := options.String("sessions", "", "Optional explicit local browser evidence directory")
	automated := options.Bool("include-automation", false, "Include browser fixture and other automated sessions")
	asJSON := options.Bool("json", ctx.Globals.JSON, "Write the selection correlation as JSON")
	if err := options.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if options.NArg() != 0 || !timelineUUID.MatchString(*selection) || strings.TrimSpace(*repository) == "" {
		return rootcli.UsageErrorf("ux timeline", "provide --selection <UUID> and --repo-id <repository>")
	}
	report := uxTimeline{
		Scenario: timelineScenario, SelectionID: *selection, BrowserState: "unavailable", ServerState: "unavailable",
		Correlation: "selection_only",
	}
	browserArgs := []string{"--scenario", timelineScenario, "--operation", timelineOperation, "--selection", *selection}
	if *sessions != "" {
		browserArgs = append(browserArgs, "--sessions", *sessions)
	}
	if *automated {
		browserArgs = append(browserArgs, "--include-automation")
	}
	var browserJSON, serverJSON, browserDiagnostics, serverDiagnostics bytes.Buffer
	browserCtx, serverCtx := *ctx, *ctx
	browserCtx.Stdout, serverCtx.Stdout = &browserJSON, &serverJSON
	browserCtx.Stderr, serverCtx.Stderr = &browserDiagnostics, &serverDiagnostics
	browserCtx.Stdin, serverCtx.Stdin = strings.NewReader(""), strings.NewReader("")
	ownerContext, cancel := context.WithTimeout(ctx.OperationContext(), timelineOwnerTimeout)
	defer cancel()
	browserCtx.SetOperationContext(ownerContext)
	serverCtx.SetOperationContext(ownerContext)
	var browserErr, serverErr error
	var reads sync.WaitGroup
	reads.Go(func() {
		browserErr = app.runUXEvidence(&browserCtx, "trace", browserArgs)
	})
	reads.Go(func() {
		route := topcli.UXOwnerRoute{Verb: "timeline", Command: timelineScenario, Owner: []string{"message", "timeline"}}
		serverErr = app.runUXOwner(&serverCtx, route, []string{*selection, "--repo-id", *repository, "--json"})
	})
	reads.Wait()
	if ctx.Stderr != nil {
		_, _ = browserDiagnostics.WriteTo(ctx.Stderr)
		_, _ = serverDiagnostics.WriteTo(ctx.Stderr)
	}
	if errors.Is(ownerContext.Err(), context.DeadlineExceeded) {
		if browserErr != nil {
			report.BrowserState = "timed_out"
		}
		if serverErr != nil {
			report.ServerState = "timed_out"
		}
	}
	if browserErr == nil {
		var trace uxBrowserTrace
		report.BrowserState = "invalid_receipt"
		if json.Unmarshal(browserJSON.Bytes(), &trace) == nil && trace.Scenario == timelineScenario &&
			trace.SelectionID == *selection && trace.Operation == timelineOperation {
			for i := range trace.Attempts {
				attempt := &trace.Attempts[i]
				attempt.ActionToAcknowledgementMS = actionToAcknowledgement(*attempt)
			}
			report.Browser = &trace
			report.BrowserState = "available"
			if len(trace.Attempts) == 0 {
				report.BrowserState = "no_matching_attempts"
			}
		}
	}
	if serverErr == nil {
		var receipt uxQueueReceipt
		report.ServerState = "invalid_receipt"
		if json.Unmarshal(serverJSON.Bytes(), &receipt) == nil && receipt.SelectionID == *selection &&
			receipt.EntryID != "" && validQueueAcceptance(receipt.QueueAcceptedAt) {
			report.Server = &receipt
			report.ServerState = "available"
			report.ServerIntervals = queueReceiptIntervals(receipt)
			report.ProviderCallMS = queueInterval("provider_start_call", receipt.ProviderStartCallStartedAt, receipt.ProviderStartCallReturnedAt).DurationMS
		}
	}
	report.Admission = queueAdmissionEvidence(report.Server, report.Browser)
	if *asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)
	}
	return printUXTimeline(out, report)
}

func actionToAcknowledgement(attempt uxBrowserAttempt) *int64 {
	if attempt.Status != "succeeded" || attempt.Step != "" || attempt.ActionToRequestMS == nil || attempt.DurationMS == nil {
		return nil
	}
	before, request := *attempt.ActionToRequestMS, *attempt.DurationMS
	if before < 0 || before > 300_000 || request < 0 || request > math.MaxInt64-before {
		return nil
	}
	total := before + request
	return &total
}

func validQueueAcceptance(stamp string) bool {
	_, err := time.Parse(time.RFC3339Nano, stamp)
	return err == nil
}

func queueAdmissionEvidence(receipt *uxQueueReceipt, trace *uxBrowserTrace) string {
	if receipt != nil {
		return "server_confirmed"
	}
	if trace == nil {
		return "unobserved"
	}
	uncertain, overlap := false, false
	for _, attempt := range trace.Attempts {
		switch {
		case attempt.Status == "succeeded":
			return "browser_acknowledged"
		case attempt.Failure == "outcome_unknown",
			attempt.Status == "incomplete" && attempt.Step != "receipt_lookup":
			uncertain = true
		case attempt.Failure == "overlap":
			overlap = true
		}
	}
	if uncertain {
		return "uncertain"
	}
	if overlap {
		return "overlap_rejected"
	}
	return "unobserved"
}

func queueReceiptIntervals(receipt uxQueueReceipt) []uxQueueInterval {
	return []uxQueueInterval{
		queueInterval("queue_to_first_stage", &receipt.QueueAcceptedAt, receipt.FirstStagedAt),
		queueInterval("queue_to_successful_stage_apply", &receipt.QueueAcceptedAt, receipt.StageApplyStartedAt),
		queueInterval("successful_stage_apply", receipt.StageApplyStartedAt, receipt.StageApplyReturnedAt),
		queueInterval("queue_to_job", &receipt.QueueAcceptedAt, receipt.JobCreatedAt),
		queueInterval("authorization_to_job", receipt.SuggestionAuthorizedAt, receipt.JobCreatedAt),
		queueInterval("job_to_provider_start_call", receipt.JobCreatedAt, receipt.ProviderStartCallStartedAt),
		queueInterval("provider_start_call", receipt.ProviderStartCallStartedAt, receipt.ProviderStartCallReturnedAt),
		queueInterval("job_to_terminal_update", receipt.JobCreatedAt, receipt.TerminalJobUpdatedAt),
	}
}

func queueInterval(name string, start, finish *string) uxQueueInterval {
	interval := uxQueueInterval{Name: name, State: "missing_stamp"}
	if start == nil || finish == nil {
		return interval
	}
	beganAt, startErr := time.Parse(time.RFC3339Nano, *start)
	endedAt, finishErr := time.Parse(time.RFC3339Nano, *finish)
	if startErr != nil || finishErr != nil || endedAt.Before(beganAt) {
		interval.State = "invalid_stamp"
		return interval
	}
	ms := endedAt.Sub(beganAt).Milliseconds()
	interval.State, interval.DurationMS = "observed", &ms
	return interval
}

func printUXTimeline(out io.Writer, report uxTimeline) error {
	var lines strings.Builder
	fmt.Fprintf(&lines, "Rigel queue selection %s\nAdmission evidence: %s\nBrowser attempts: %s\n",
		report.SelectionID, strings.ReplaceAll(report.Admission, "_", " "), report.BrowserState)
	if report.Browser != nil {
		if report.Browser.Malformed > 0 {
			fmt.Fprintf(&lines, "  Browser source skipped %d malformed records.\n", report.Browser.Malformed)
		}
		for i, attempt := range report.Browser.Attempts {
			duration := "duration unavailable"
			if attempt.DurationMS != nil {
				duration = fmt.Sprintf("%d ms", *attempt.DurationMS)
			}
			if attempt.BackendDurationMS != nil && attempt.OutsideBackendMS != nil {
				duration += fmt.Sprintf(" (%d ms handler, %d ms outside handler)", *attempt.BackendDurationMS, *attempt.OutsideBackendMS)
			}
			if attempt.ActionToRequestMS != nil {
				duration += fmt.Sprintf(", %d ms from action to request", *attempt.ActionToRequestMS)
			}
			if attempt.ActionToAcknowledgementMS != nil {
				duration += fmt.Sprintf(", %d ms from action to browser acknowledgement", *attempt.ActionToAcknowledgementMS)
			}
			status := attempt.Status
			switch attempt.Failure {
			case "outcome_unknown":
				status = "acknowledgement uncertain"
			case "overlap":
				status = "rejected for overlapping files"
			}
			if attempt.Step == "receipt_lookup" {
				switch attempt.Status {
				case "succeeded":
					status = "queue receipt confirmed"
				case "failed":
					status = "queue receipt unconfirmed"
				default:
					status = "queue receipt lookup incomplete"
				}
			}
			fmt.Fprintf(&lines, "  %d. %s · %s · %s\n", i+1, status, duration, attempt.Source)
		}
	}
	fmt.Fprintf(&lines, "Server receipt: %s\n", report.ServerState)
	if receipt := report.Server; receipt != nil {
		fmt.Fprintf(&lines, "  Queue accepted: %s\n", receipt.QueueAcceptedAt)
		for _, stamp := range []struct {
			label string
			value *string
		}{
			{"First confirmed stage", receipt.FirstStagedAt}, {"Suggestion authorized", receipt.SuggestionAuthorizedAt},
			{"Job created", receipt.JobCreatedAt}, {"Provider start call began", receipt.ProviderStartCallStartedAt},
			{"Provider start call returned", receipt.ProviderStartCallReturnedAt}, {"Job state", receipt.JobState},
			{"Terminal job last updated", receipt.TerminalJobUpdatedAt},
		} {
			value := "unavailable"
			if stamp.value != nil {
				value = *stamp.value
			}
			fmt.Fprintf(&lines, "  %s: %s\n", stamp.label, value)
		}
		lines.WriteString("  Server intervals (receipt clock):\n")
		for _, interval := range report.ServerIntervals {
			label := strings.ReplaceAll(interval.Name, "_", " ")
			if interval.DurationMS != nil {
				fmt.Fprintf(&lines, "    %s: %d ms\n", label, *interval.DurationMS)
			} else {
				fmt.Fprintf(&lines, "    %s: %s\n", label, strings.ReplaceAll(interval.State, "_", " "))
			}
		}
		execution := "unknown"
		if receipt.ExecutionStarted != nil {
			execution = "confirmed no start"
			if *receipt.ExecutionStarted {
				execution = "confirmed started"
			}
		}
		fmt.Fprintf(&lines, "  Execution start evidence: %s\n", execution)
	}
	lines.WriteString("Correlation uses selection identity. Browser retries and server transitions have independent clocks and receipt identities.\n")
	_, err := io.WriteString(out, lines.String())
	return err
}
