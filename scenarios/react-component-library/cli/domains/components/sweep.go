package components

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/vrooli/cli-core/cliapp"
	componenttestsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/componenttests"
)

// sweepPollInterval is how often `components sweep` asks the server how far the
// sweep has got. The sweep itself belongs to the server; the command only
// starts it, watches it and reports.
const sweepPollInterval = 5 * time.Second

// sweepReadFailures is how many reads in a row may fail before the command
// stops watching. The sweep keeps running; the error names how to find it.
const sweepReadFailures = 12

const (
	sweepStateRunning     = "running"
	sweepStateInterrupted = "interrupted"
	sweepStateCancelled   = "cancelled"
	sweepStateBlocked     = "blocked"
)

// sweepCall starts (or joins) the sweep and, unless --no-wait, waits for it.
// Ctrl-C stops the waiting, never the sweep.
func (h *handlers) sweepCall(ctx cliapp.OperationContext) (*componenttestsv1.SweepComponentTestsResponse, error) {
	resp, err := h.testClient.SweepComponentTests(context.Background(), connect.NewRequest(&componenttestsv1.SweepComponentTestsRequest{
		Resume: ctx.BoolFlag("resume"), IncludeClosure: ctx.BoolFlag("closure"), ComponentId: ctx.Flag("component-id"),
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("sweep component tests", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetSweep() == nil {
		return nil, fmt.Errorf("server returned no component test sweep")
	}
	msg := resp.Msg
	if ctx.BoolFlag("no-wait") {
		return msg, nil
	}
	if msg.GetJoined() {
		fmt.Fprintf(os.Stderr, "joined sweep %s, already running on the server\n", msg.GetSweep().GetId())
	}
	watch, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	final, err := waitForSweep(watch, func(readCtx context.Context) (*componenttestsv1.ComponentTestSweepStatus, error) {
		out, readErr := h.testClient.GetComponentTestSweep(readCtx, connect.NewRequest(&componenttestsv1.GetComponentTestSweepRequest{SweepId: msg.GetSweep().GetId()}))
		if readErr != nil {
			return nil, readErr
		}
		return out.Msg.GetSweep(), nil
	}, msg.GetSweep(), os.Stderr, sweepPollInterval)
	msg.Sweep = final
	return msg, err
}

// waitForSweep reads the sweep every interval, writes a line when its progress
// changes, and returns the status it ends in: anything but running. A cancelled
// ctx (Ctrl-C) returns the last status read with a note that the sweep goes on.
func waitForSweep(ctx context.Context, read func(context.Context) (*componenttestsv1.ComponentTestSweepStatus, error), first *componenttestsv1.ComponentTestSweepStatus, out io.Writer, interval time.Duration) (*componenttestsv1.ComponentTestSweepStatus, error) {
	last := first
	var printed string
	failures := 0
	say := func(status *componenttestsv1.ComponentTestSweepStatus) {
		if line := sweepProgressLine(status); line != printed {
			printed = line
			fmt.Fprintln(out, line)
		}
	}
	say(last)
	for last.GetState() == sweepStateRunning {
		select {
		case <-ctx.Done():
			fmt.Fprintf(out, "stopped watching; sweep %s keeps running on the server (`components sweep-status %s`)\n", last.GetId(), last.GetId())
			return last, nil
		case <-time.After(interval):
		}
		status, err := read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				continue
			}
			failures++
			if failures >= sweepReadFailures {
				return last, fmt.Errorf("lost sight of sweep %s after %d failed reads (it keeps running on the server; `components sweep-status %s`): %w", last.GetId(), failures, last.GetId(), err)
			}
			continue
		}
		failures = 0
		last = status
		say(last)
	}
	return last, nil
}

func sweepProgressLine(status *componenttestsv1.ComponentTestSweepStatus) string {
	line := fmt.Sprintf("sweep %s: %d/%d done (passed %d, failed %d, blocked %d)", status.GetId(), status.GetDone(), status.GetPlanned(), status.GetPassed(), status.GetFailed(), status.GetBlocked())
	if status.GetState() != sweepStateRunning {
		return line + ", " + status.GetState()
	}
	if status.GetCurrent() != "" {
		line += ", now " + status.GetCurrent()
	}
	return line
}

func (h *handlers) sweepStatusCall(ctx cliapp.OperationContext) (*componenttestsv1.GetComponentTestSweepResponse, error) {
	resp, err := h.testClient.GetComponentTestSweep(context.Background(), connect.NewRequest(&componenttestsv1.GetComponentTestSweepRequest{SweepId: ctx.Positional("sweep-id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("read component test sweep", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetSweep() == nil {
		return nil, fmt.Errorf("server returned no component test sweep")
	}
	return resp.Msg, nil
}

func (h *handlers) sweepCancelCall(ctx cliapp.OperationContext) (*componenttestsv1.CancelComponentTestSweepResponse, error) {
	resp, err := h.testClient.CancelComponentTestSweep(context.Background(), connect.NewRequest(&componenttestsv1.CancelComponentTestSweepRequest{SweepId: ctx.Positional("sweep-id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("cancel component test sweep", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetSweep() == nil {
		return nil, fmt.Errorf("server returned no component test sweep")
	}
	return resp.Msg, nil
}

// sweepListReport is the one rendering of a sweep: a progress line, then every
// version that did not pass cleanly and every error, then what to run next.
func sweepListReport(status *componenttestsv1.ComponentTestSweepStatus, joined bool) cliapp.ListReport {
	summary := []string{sweepProgressLine(status)}
	if joined {
		summary = append(summary, "Joined a sweep that was already running.")
	}
	rows := append([]string{}, status.GetFailures()...)
	rows = append(rows, status.GetErrors()...)
	return cliapp.ListReport{Summary: summary, ResultsHeading: "Needs attention", Results: rows, RetrievalHints: sweepHints(status)}
}

func sweepHints(status *componenttestsv1.ComponentTestSweepStatus) []string {
	id := status.GetId()
	switch status.GetState() {
	case sweepStateRunning:
		return []string{"`components sweep-status " + id + "` — read progress", "`components sweep-cancel " + id + "` — stop after the version in flight"}
	case sweepStateInterrupted, sweepStateCancelled, sweepStateBlocked:
		return []string{"`components sweep --resume` — continue it, retesting only untested or blocked versions"}
	}
	return nil
}

// sweepOutcome is the command's exit status: a sweep that is blocked, was
// interrupted or cancelled, or recorded errors is not a clean answer. Failed
// verdicts are the answer itself and are listed, not an error of the command.
func sweepOutcome(status *componenttestsv1.ComponentTestSweepStatus) error {
	switch status.GetState() {
	case sweepStateInterrupted, sweepStateCancelled, sweepStateBlocked:
		return fmt.Errorf("component sweep %s is %s: %d of %d versions have a verdict, %d blocked, %d error(s)", status.GetId(), status.GetState(), status.GetDone(), status.GetPlanned(), status.GetBlocked(), len(status.GetErrors()))
	}
	if len(status.GetErrors()) > 0 {
		return fmt.Errorf("component sweep %s recorded %d error(s): %s", status.GetId(), len(status.GetErrors()), strings.Join(firstSorted(status.GetErrors(), 3), "; "))
	}
	return nil
}

func firstSorted(values []string, n int) []string {
	out := append([]string{}, values...)
	sort.Strings(out)
	if len(out) > n {
		out = out[:n]
	}
	return out
}
