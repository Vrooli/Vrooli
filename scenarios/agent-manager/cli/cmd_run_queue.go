package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"sort"

	"github.com/vrooli/cli-core/cliutil"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

type runQueueGroup struct {
	Status        string `json:"status"`
	ExecutionMode string `json:"execution_mode"`
	Count         int    `json:"count"`
}

type runQueueRow struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	Phase         string `json:"phase"`
	ExecutionMode string `json:"execution_mode"`
	Progress      int    `json:"progress_percent"`
	UpdatedAt     string `json:"updated_at,omitempty"`
}

type runQueueResult struct {
	Total  int             `json:"total"`
	Groups []runQueueGroup `json:"groups"`
	Active []runQueueRow   `json:"active"`
}

// runQueue reads only queued/running populations, so historical runs never
// turn a live queue inspection into an unbounded census.
func (a *App) runQueue(args []string) error {
	fs := flag.NewFlagSet("run queue", flag.ContinueOnError)
	jsonOutput := cliutil.JSONFlag(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: agent-manager run queue [--json]")
	}
	const pageSize = 5000
	var runs []*domainpb.Run
	seen := make(map[string]bool)
	for _, status := range []string{"pending", "running"} {
		wantedStatus := domainpb.RunStatus_RUN_STATUS_PENDING
		if status == "running" {
			wantedStatus = domainpb.RunStatus_RUN_STATUS_RUNNING
		}
		for offset := 0; ; {
			body, pageRuns, err := a.services.Runs.List(RunListFilter{Limit: pageSize, Offset: offset, Status: status})
			if err != nil {
				return err
			}
			var page apipb.ListRunsResponse
			if err := unmarshalProtoResponse(body, &page); err != nil {
				return fmt.Errorf("decode Agent Manager run queue response: %w", err)
			}
			for _, run := range pageRuns {
				if run != nil && run.GetStatus() == wantedStatus && !seen[run.GetId()] {
					seen[run.GetId()] = true
					runs = append(runs, run)
				}
			}
			if !page.GetHasMore() {
				break
			}
			if len(pageRuns) == 0 {
				return fmt.Errorf("run queue page at offset %d was empty while more rows were reported", offset)
			}
			offset += len(pageRuns)
		}
	}

	type groupKey struct{ status, mode string }
	counts := make(map[groupKey]int)
	active := make([]runQueueRow, 0)
	for _, run := range runs {
		if run == nil {
			continue
		}
		status := formatEnumValue(run.GetStatus(), "RUN_STATUS_", "_")
		mode := formatEnumValue(run.GetExecutionMode(), "EXECUTION_MODE_", "_")
		counts[groupKey{status: status, mode: mode}]++
		if run.GetStatus() == domainpb.RunStatus_RUN_STATUS_PENDING || run.GetStatus() == domainpb.RunStatus_RUN_STATUS_RUNNING {
			row := runQueueRow{ID: run.GetId(), Status: status, Phase: formatEnumValue(run.GetPhase(), "RUN_PHASE_", "_"), ExecutionMode: mode, Progress: int(run.GetProgressPercent())}
			if run.GetUpdatedAt() != nil {
				row.UpdatedAt = run.GetUpdatedAt().AsTime().Format("2006-01-02T15:04:05Z07:00")
			}
			active = append(active, row)
		}
	}
	groups := make([]runQueueGroup, 0, len(counts))
	for key, count := range counts {
		groups = append(groups, runQueueGroup{Status: key.status, ExecutionMode: key.mode, Count: count})
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Status != groups[j].Status {
			return groups[i].Status < groups[j].Status
		}
		return groups[i].ExecutionMode < groups[j].ExecutionMode
	})
	result := runQueueResult{Total: len(runs), Groups: groups, Active: active}
	if *jsonOutput {
		encoded, err := json.Marshal(result)
		if err != nil {
			return fmt.Errorf("encode run queue: %w", err)
		}
		cliutil.PrintJSON(encoded)
		return nil
	}
	fmt.Printf("Runs: %d\n", result.Total)
	for _, group := range result.Groups {
		fmt.Printf("%-12s %-16s %d\n", group.Status, group.ExecutionMode, group.Count)
	}
	fmt.Printf("Queued or running: %d\n", len(result.Active))
	for _, row := range result.Active {
		fmt.Printf("%s  %-10s %-16s %-18s %3d%%\n", row.ID, row.Status, row.ExecutionMode, row.Phase, row.Progress)
	}
	return nil
}
