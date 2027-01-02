package teams

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

type spendTestContext struct {
	fakeContext
	teams        []Team
	accounting   teamSpendAPIResponse
	accountPath  string
	accountQuery url.Values
	accountErr   error
}

func (f *spendTestContext) Get(path string, result interface{}) error {
	if path != "/teams" {
		return errors.New("unexpected GET " + path)
	}
	raw, err := json.Marshal(f.teams)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, result)
}

func (f *spendTestContext) GetWithQuery(path string, query url.Values, result interface{}) error {
	f.accountPath = path
	f.accountQuery = query
	if f.accountErr != nil {
		return f.accountErr
	}
	raw, err := json.Marshal(f.accounting)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, result)
}

func TestCmdTeamSpendReportsBoundedCoverageAndRequestedWindow(t *testing.T) {
	cost := 0.625
	ctx := &spendTestContext{
		teams: []Team{{ID: "team-a", DisplayName: "Team A"}},
		accounting: teamSpendAPIResponse{
			TeamID: "team-a", WindowStart: time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC),
			WindowEnd: time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC),
			KnownRuns: 2, ObservedRuns: 1, UnavailableRuns: 1,
			EstimatedCostUSD: &cost,
			Usage:            spendUsage{Partial: true},
		},
	}
	ctx.accounting.Coverage.Partial = true
	start, end := "2026-12-12T14:00:00Z", "2026-12-12T15:00:00Z"
	output, err := captureTeamStdout(t, func() error {
		return cmdTeamSpend(ctx, []string{"--start", start, "--end", end, "--json"})
	})
	if err != nil {
		t.Fatal(err)
	}
	var report teamSpendReport
	if err := json.Unmarshal([]byte(output), &report); err != nil {
		t.Fatalf("decode report: %v\n%s", err, output)
	}
	if ctx.accountPath != "/runs" || ctx.accountQuery.Get("accounting") != "true" || ctx.accountQuery.Get("team_id") != "team-a" || ctx.accountQuery.Get("start") != start || ctx.accountQuery.Get("end") != end {
		t.Fatalf("accounting request = %s?%v", ctx.accountPath, ctx.accountQuery)
	}
	if len(report.Teams) != 1 {
		t.Fatalf("team rows = %d, want 1: %+v", len(report.Teams), report.Teams)
	}
	row := report.Teams[0]
	if row.TeamID != "team-a" || row.DisplayName != "Team A" || row.EstimatedCostUSD == nil || *row.EstimatedCostUSD != cost {
		t.Fatalf("team spend row lost identity or reported cost: %+v", row)
	}
	if row.KnownRuns != 2 || row.ObservedRuns != 1 || row.UnavailableRuns != 1 || row.UnqueriedRuns != 0 || !row.Partial {
		t.Fatalf("team spend row hid incomplete owner coverage: %+v", row)
	}
}

func TestCmdTeamSpendRejectsMismatchedTeamAccounting(t *testing.T) {
	ctx := &spendTestContext{
		teams:      []Team{{ID: "team-a"}},
		accounting: teamSpendAPIResponse{TeamID: "team-b"},
	}
	err := cmdTeamSpend(ctx, nil)
	if err == nil || !strings.Contains(err.Error(), `returned team "team-b" for requested team "team-a"`) {
		t.Fatalf("mismatched accounting error = %v", err)
	}
}

func TestCmdTeamSpendValidatesRFC3339WindowBeforeReading(t *testing.T) {
	ctx := &spendTestContext{}
	err := cmdTeamSpend(ctx, []string{"--start", "tomorrow"})
	if err == nil || !strings.Contains(err.Error(), "RFC3339") {
		t.Fatalf("invalid timestamp error = %v", err)
	}
	if ctx.accountPath != "" {
		t.Fatalf("accounting read occurred before timestamp validation: %s", ctx.accountPath)
	}
}
