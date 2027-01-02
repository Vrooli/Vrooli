package teams

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"

	"prompt-manager/cli/internal/appctx"

	"github.com/vrooli/cli-core/cliutil"
)

// These are the seven standing objective teams named by the standing-teams
// mission. Finite delivery teams are intentionally outside this scorecard.
var standingScorecardTeams = []string{
	"director-swarm", "effort-supervision", "infra-health", "marketing-crew",
	"meta-optimization", "monetization", "scenario-qa",
}

type scorecardInstrument struct {
	Status          string   `json:"status"`
	Scenario        string   `json:"scenario,omitempty"`
	Archetype       string   `json:"archetype,omitempty"`
	CoversScenarios []string `json:"coversScenarios,omitempty"`
	GapMarker       string   `json:"gapMarker,omitempty"`
}

type scorecardInstrumentReading struct {
	TeamID      string               `json:"teamId"`
	Declared    bool                 `json:"declared"`
	Instrument  *scorecardInstrument `json:"instrument,omitempty"`
	Findings    []string             `json:"findings,omitempty"`
	GapOpenedOn string               `json:"gapOpenedOn,omitempty"`
	Reachable   *bool                `json:"reachable,omitempty"`
}

type scorecardInstrumentResponse struct {
	Teams []scorecardInstrumentReading `json:"teams"`
}

type StandingScorecardRow struct {
	TeamID           string   `json:"teamId"`
	Metric           string   `json:"metric"`
	Value            string   `json:"value"`
	InstrumentStatus string   `json:"instrumentStatus,omitempty"`
	Source           string   `json:"source"`
	Coverage         string   `json:"coverage"`
	Unknowns         []string `json:"unknowns"`
	GapMarker        string   `json:"gapMarker,omitempty"`
	Findings         []string `json:"findings,omitempty"`
	Reachable        *bool    `json:"reachable"`
}

type StandingScorecardReport struct {
	MetricDefinition string                 `json:"metricDefinition"`
	Source           string                 `json:"source"`
	Rows             []StandingScorecardRow `json:"rows"`
	Coverage         struct {
		Declared int `json:"declared"`
		Missing  int `json:"missing"`
	} `json:"coverage"`
}

func cmdStandingScorecard(ctx appctx.Context, args []string) error {
	fs := flag.NewFlagSet("scorecard", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "Output the complete report as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: team scorecard [--json]")
	}

	var response scorecardInstrumentResponse
	if err := ctx.GetWithQuery("/instruments", url.Values{}, &response); err != nil {
		return fmt.Errorf("read standing-team instrument declarations: %w", err)
	}
	byTeam := make(map[string]scorecardInstrumentReading, len(response.Teams))
	for _, reading := range response.Teams {
		byTeam[reading.TeamID] = reading
	}
	report := StandingScorecardReport{
		MetricDefinition: "instrument reachability (live GET /health probe of each declared instrument scenario); domain metrics remain separate",
		Source:           "Prompt Manager GET /instruments (team.json declaration plus scenario health reachability probe)",
		Rows:             make([]StandingScorecardRow, 0, len(standingScorecardTeams)),
	}
	for _, id := range standingScorecardTeams {
		reading, exists := byTeam[id]
		row := StandingScorecardRow{
			TeamID: id, Metric: "instrument-reachable", Value: "unknown",
			Source: "Prompt Manager GET /instruments", Coverage: "unknown",
			Unknowns: []string{"domain metric value is not exposed by the reachability endpoint"},
		}
		if !exists {
			row.Unknowns = append(row.Unknowns, "team declaration missing from endpoint response")
			report.Coverage.Missing++
			report.Rows = append(report.Rows, row)
			continue
		}
		row.Findings = reading.Findings
		row.GapMarker = reading.GapOpenedOn
		row.Reachable = reading.Reachable
		if reading.Instrument == nil || !reading.Declared {
			row.Value = "undeclared"
			row.Coverage = "missing declaration"
			row.Unknowns = append(row.Unknowns, "no instrument declaration")
			report.Coverage.Missing++
		} else {
			row.InstrumentStatus = reading.Instrument.Status
			if reading.Reachable == nil {
				row.Unknowns = append(row.Unknowns, "scenario health reachability was not returned")
				row.Coverage = "declaration only"
			} else if *reading.Reachable {
				row.Value = "true"
				row.Coverage = "live scenario health probe"
			} else {
				row.Value = "false"
				row.Coverage = "live scenario health probe"
			}
			if reading.Instrument.Scenario != "" {
				row.Source += "; declared scenario " + reading.Instrument.Scenario
			} else {
				row.Unknowns = append(row.Unknowns, "no scenario is declared")
			}
			if reading.Instrument.GapMarker != "" {
				row.GapMarker = reading.Instrument.GapMarker
			}
			report.Coverage.Declared++
		}
		report.Rows = append(report.Rows, row)
	}
	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}
	fmt.Printf("Standing-team scorecard: %s\nSource: %s\n", report.MetricDefinition, report.Source)
	for _, row := range report.Rows {
		fmt.Printf("%s: %s; coverage=%s; source=%s\n", row.TeamID, row.Value, row.Coverage, row.Source)
		for _, unknown := range row.Unknowns {
			fmt.Printf("  unknown: %s\n", unknown)
		}
	}
	fmt.Printf("Coverage: %d declarations present, %d missing; domain metric readings remain unknown.\n", report.Coverage.Declared, report.Coverage.Missing)
	return nil
}
