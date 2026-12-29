package teams

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/vrooli/cli-core/cliutil"
	"prompt-manager/cli/internal/appctx"
)

type heartbeatRun struct {
	TeamID    string `json:"teamId"`
	AgentID   string `json:"agentId"`
	TeamName  string `json:"teamName,omitempty"`
	AgentName string `json:"agentName,omitempty"`
	RunID     string `json:"runId"`
	State     string `json:"state,omitempty"`
	StartedAt string `json:"startedAt,omitempty"`
	Duration  string `json:"duration,omitempty"`
	Status    string `json:"status"`
}

func cmdHeartbeatRuns(ctx appctx.Context, args []string) error {
	fs := flag.NewFlagSet("heartbeat-runs", flag.ContinueOnError)
	team := fs.String("team", "", "Filter by team ID")
	agent := fs.String("agent", "", "Filter by agent ID")
	status := fs.String("status", "", "Filter by running or retained (including paused and needs_review)")
	jsonOut := fs.Bool("json", false, "Output matching runs as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 || (*status != "" && *status != "running" && *status != "retained") {
		return fmt.Errorf("usage: team heartbeat-runs [--team ID] [--agent ID] [--status running|retained] [--json]")
	}
	var response struct {
		Count  int            `json:"count"`
		Agents []heartbeatRun `json:"agents"`
	}
	if err := ctx.Get("/heartbeats/running", &response); err != nil {
		return fmt.Errorf("list heartbeat runs: %w", err)
	}
	if response.Agents == nil {
		return fmt.Errorf("heartbeat response is missing agents")
	}
	matches := response.Agents[:0]
	for _, run := range response.Agents {
		if (*team != "" && run.TeamID != *team) || (*agent != "" && run.AgentID != *agent) {
			continue
		}
		// The registry omits state for live execution. Preserve every owner state verbatim.
		run.Status = "running"
		if run.State != "" {
			run.Status = "retained"
		}
		if *status == "" || run.Status == *status {
			matches = append(matches, run)
		}
	}
	if *jsonOut {
		response.Agents = matches
		response.Count = len(matches)
		return json.NewEncoder(os.Stdout).Encode(response)
	}
	if len(matches) == 0 {
		fmt.Println("No matching heartbeat runs")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "TEAM ID\tAGENT ID\tRUN ID\tSTATUS\tSTATE\tSTARTED")
	for _, run := range matches {
		if run.StartedAt == "" {
			run.StartedAt = "unknown"
		}
		if run.State == "" {
			run.State = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", run.TeamID, run.AgentID, run.RunID, run.Status, run.State, run.StartedAt)
	}
	return w.Flush()
}
