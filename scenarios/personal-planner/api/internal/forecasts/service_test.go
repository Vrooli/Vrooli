package forecasts

import (
	"personal-planner/internal/calendar"
	"strings"
	"testing"
	"time"
)

func TestNewServiceWithOptionsUsesInjectedIDGenerator(t *testing.T) {
	service, ok := NewServiceWithOptions(nil, nil, ServiceOptions{IDGenerator: func() string { return "forecast-test-id" }}).(*service)
	if !ok || service.id() != "forecast-test-id" {
		t.Fatalf("service did not retain injected ID generator: %#v", service)
	}
}

func TestBuildKeepsCentralAndCautiousScenariosExplainable(t *testing.T) {
	x, err := Build(testSnapshot("2026-10-01", 10, 600, nil), time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if x.CentralFinish != "2026-10-02" || x.CautiousFinish != "2026-10-02" {
		t.Fatalf("unexpected finishes: %#v", x)
	}
	if x.RiskState != RiskOnTrack || x.ResultState != StateFeasible {
		t.Fatalf("unexpected state: %#v", x)
	}
	if x.InputFingerprint == "" || x.Explanation == "" {
		t.Fatal("forecast must carry fingerprint and explanation")
	}
}

func TestBuildDoesNotInventAHealthyForecastForUnknownWork(t *testing.T) {
	x, err := Build(testSnapshot("2026-10-01", 10, 0, nil, WorkDemand{ID: "unknown-1"}, WorkDemand{ID: "unknown-2"}), time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if x.ResultState != StateNoKnownWork || x.RiskState != RiskUnknown || x.CentralFinish != "" {
		t.Fatalf("unexpected unknown state: %#v", x)
	}
}

func TestBuildReportsUnknownTimingWhenHorizonHasZeroUsableCapacity(t *testing.T) {
	x, err := Build(zeroCapacitySnapshot(), time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if x.AvailableMinutes != 0 || x.ResultState != StateBeyondHorizon || x.RiskState == RiskOnTrack {
		t.Fatalf("zero-capacity horizon must be beyond horizon without an on-track claim: %#v", x)
	}
	if x.CentralFinish != "" || x.CautiousFinish != "" {
		t.Fatalf("zero-capacity horizon must not invent finish dates: %#v", x)
	}
	if x.Explanation == "" || !strings.Contains(x.Explanation, "the 0 usable minutes") || !strings.Contains(x.Explanation, "unknown") {
		t.Fatalf("expected an honest zero-capacity explanation: %q", x.Explanation)
	}
	if len(x.CommitmentOutlooks) != 1 || x.CommitmentOutlooks[0].RiskState != RiskUnknown || x.CommitmentOutlooks[0].ForecastFinish != "" || x.CommitmentOutlooks[0].Explanation == "" {
		t.Fatalf("commitment outlook must preserve unknown timing: %#v", x.CommitmentOutlooks)
	}
}

func TestBuildComparesPromiseBoundaryWithBothScenarios(t *testing.T) {
	x, err := Build(testSnapshot("2026-10-01", 10, 700, []CommitmentInput{{ID: "c-1", Result: "Send brief", PromisedBoundary: "2026-10-01"}, {ID: "c-2", Result: "Publish brief", PromisedBoundary: "2026-10-02"}}), time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(x.CommitmentOutlooks) != 2 {
		t.Fatalf("expected two commitment outlooks, got %d", len(x.CommitmentOutlooks))
	}
	if x.CommitmentOutlooks[0].RiskState != "at_risk" || x.CommitmentOutlooks[1].RiskState != RiskElevated {
		t.Fatalf("unexpected commitment risks: %#v", x.CommitmentOutlooks)
	}
}

func TestCommitmentRiskRespectsDateResolutionOfTimedPromises(t *testing.T) {
	const date = "2026-12-04"
	const previous = "2026-12-03"
	const later = "2026-12-05"
	for _, tt := range []struct {
		name, promise, draft, central, cautious, risk, explanation string
	}{
		{"both finish on timed promise day", date + "T09:00", "", date, date, RiskUnknown, "calculated by date"},
		{"cautious finish on timed promise day", date + " 15:30", "", previous, date, RiskElevated, "exact promised time"},
		{"both finish before timed promise day", date + "T19:00:00-05:00", "", previous, previous, RiskOnTrack, "Both shared workload scenarios fit"},
		{"central finish after timed promise day", date + "T19:00:00Z", "", later, later, "at_risk", "finishes after"},
		{"same day date-only promise", date, "", date, date, RiskOnTrack, "Both shared workload scenarios fit"},
		{"date-only draft preserves original timed promise", date + "T08:00", date, date, date, RiskOnTrack, "Both shared workload scenarios fit"},
		{"unparseable boundary", date + " someday", "", date, date, RiskUnknown, "not a comparable local date"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out := commitmentOutlooks([]CommitmentInput{{PromisedBoundary: tt.promise, ScenarioBoundary: tt.draft}}, tt.central, tt.cautious, true)[0]
			if out.RiskState != tt.risk || !strings.Contains(out.Explanation, tt.explanation) {
				t.Fatalf("got %q with %q, want %q and %q", out.RiskState, out.Explanation, tt.risk, tt.explanation)
			}
			if out.PromisedBoundary != tt.promise || out.ScenarioBoundary != tt.draft || out.ForecastFinish != tt.central {
				t.Fatalf("changed boundary or finish in forecast: %#v", out)
			}
		})
	}
}

func testSnapshot(date string, days int, known int64, commitments []CommitmentInput, work ...WorkDemand) Snapshot {
	start, _ := time.Parse("2006-01-02", date)
	snap := Snapshot{StartDate: date, Timezone: "UTC", Commitments: commitments, Work: work}
	if known > 0 {
		snap.Work = append(snap.Work, WorkDemand{ID: "work-a", Known: true, Remaining: known})
	}
	for i := 0; i < days; i++ {
		snap.Days = append(snap.Days, calendar.ForecastDay{Date: start.AddDate(0, 0, i).Format("2006-01-02"), FreeMinutes: 420, AvailableMinutes: 420, FixedFreeMinutes: 420, ReserveMinutes: 60})
	}
	return snap
}

func zeroCapacitySnapshot() Snapshot {
	snap := testSnapshot("2026-11-01", 2, 600, []CommitmentInput{{ID: "c-1", Result: "Deliver report", PromisedBoundary: "2026-11-02"}})
	for i := range snap.Days {
		snap.Days[i].FreeMinutes = 0
		snap.Days[i].FixedFreeMinutes = 0
	}
	return snap
}
