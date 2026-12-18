package teams

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	"prompt-manager/cli/internal/appctx"
)

type teamSpendAPIResponse struct {
	TeamID           string     `json:"teamId"`
	WindowStart      time.Time  `json:"windowStart"`
	WindowEnd        time.Time  `json:"windowEnd"`
	KnownRuns        int        `json:"knownRuns"`
	ObservedRuns     int        `json:"observedRuns"`
	UnavailableRuns  int        `json:"unavailableRuns"`
	UnqueriedRuns    int        `json:"unqueriedRuns"`
	EstimatedCostUSD *float64   `json:"estimatedCostUSD"`
	Usage            spendUsage `json:"usage"`
	Coverage         struct {
		Partial bool `json:"partial"`
	} `json:"coverage"`
}

type spendUsage struct {
	Partial bool `json:"partial"`
}

type teamSpendRow struct {
	TeamID           string    `json:"teamId"`
	DisplayName      string    `json:"displayName"`
	WindowStart      time.Time `json:"windowStart"`
	WindowEnd        time.Time `json:"windowEnd"`
	EstimatedCostUSD *float64  `json:"estimatedCostUSD"`
	KnownRuns        int       `json:"knownRuns"`
	ObservedRuns     int       `json:"observedRuns"`
	UnavailableRuns  int       `json:"unavailableRuns"`
	UnqueriedRuns    int       `json:"unqueriedRuns"`
	Partial          bool      `json:"partial"`
}

type teamSpendReport struct {
	Source string         `json:"source"`
	Teams  []teamSpendRow `json:"teams"`
}

func cmdTeamSpend(ctx appctx.Context, args []string) error {
	fs := flag.NewFlagSet("spend", flag.ContinueOnError)
	start := fs.String("start", "", "Window start (RFC3339; defaults to the API's 24-hour window)")
	end := fs.String("end", "", "Window end (RFC3339; defaults to now)")
	jsonOut := fs.Bool("json", false, "Output the complete report as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: team spend [--start RFC3339] [--end RFC3339] [--json]")
	}
	for name, value := range map[string]string{"start": *start, "end": *end} {
		if value == "" {
			continue
		}
		if _, err := time.Parse(time.RFC3339, value); err != nil {
			return fmt.Errorf("--%s must be an RFC3339 timestamp: %w", name, err)
		}
	}

	var teams []Team
	if err := ctx.Get("/teams", &teams); err != nil {
		return fmt.Errorf("list teams for spend report: %w", err)
	}
	report := teamSpendReport{
		Source: "Prompt Manager team declarations joined with bounded Agent Manager run reads",
		Teams:  make([]teamSpendRow, 0, len(teams)),
	}
	for _, team := range teams {
		query := url.Values{
			"accounting": {"true"},
			"team_id":    {team.ID},
		}
		if *start != "" {
			query.Set("start", *start)
		}
		if *end != "" {
			query.Set("end", *end)
		}
		var accounting teamSpendAPIResponse
		if err := ctx.GetWithQuery("/runs", query, &accounting); err != nil {
			return fmt.Errorf("read run accounting for team %s: %w", team.ID, err)
		}
		if accounting.TeamID != team.ID {
			return fmt.Errorf("run accounting returned team %q for requested team %q", accounting.TeamID, team.ID)
		}
		partial := accounting.Coverage.Partial || accounting.Usage.Partial || accounting.UnavailableRuns > 0 || accounting.UnqueriedRuns > 0
		report.Teams = append(report.Teams, teamSpendRow{
			TeamID: team.ID, DisplayName: team.DisplayName,
			WindowStart: accounting.WindowStart, WindowEnd: accounting.WindowEnd,
			EstimatedCostUSD: accounting.EstimatedCostUSD,
			KnownRuns:        accounting.KnownRuns, ObservedRuns: accounting.ObservedRuns,
			UnavailableRuns: accounting.UnavailableRuns, UnqueriedRuns: accounting.UnqueriedRuns,
			Partial: partial,
		})
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}
	fmt.Println("Team run spend (estimated; coverage is bounded):")
	for _, row := range report.Teams {
		cost := "unknown"
		if row.EstimatedCostUSD != nil {
			cost = fmt.Sprintf("$%.4f", *row.EstimatedCostUSD)
		}
		coverage := "complete"
		if row.Partial {
			coverage = "partial"
		}
		fmt.Printf("  %s [%s]: %s across %d known runs (%d observed, %d unavailable, %d unqueried); coverage=%s\n",
			row.DisplayName, row.TeamID, cost, row.KnownRuns, row.ObservedRuns,
			row.UnavailableRuns, row.UnqueriedRuns, coverage)
	}
	return nil
}
