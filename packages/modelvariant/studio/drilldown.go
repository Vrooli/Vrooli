package studio

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/experiment"
)

// DrilldownSchema is the schema for a per-case experiment comparison.
const DrilldownSchema = "model-variant-experiment-drilldown/v1"

// Drilldown is the operator's view of one experiment at case granularity. The
// base model is shared by every comparable arm, so the base output is stored
// once and each arm contributes its candidate output.
type Drilldown struct {
	Schema           string          `json:"schema"`
	ExperimentID     string          `json:"experiment_id"`
	GeneratedAt      time.Time       `json:"generated_at"`
	PrimaryMetric    string          `json:"primary_metric"`
	LowerIsBetter    bool            `json:"lower_is_better"`
	ComparisonDigest string          `json:"comparison_digest,omitempty"`
	Arms             []DrilldownArm  `json:"arms"`
	Cases            []DrilldownCase `json:"cases"`
	Reasons          []string        `json:"reasons,omitempty"`
}

// DrilldownArm is one arm's summary.
type DrilldownArm struct {
	ArmID           string                       `json:"arm_id"`
	JobID           string                       `json:"job_id"`
	Recipe          string                       `json:"recipe"`
	Role            string                       `json:"role"`
	State           string                       `json:"state"`
	CandidateModel  string                       `json:"candidate_model,omitempty"`
	CandidateDigest string                       `json:"candidate_digest,omitempty"`
	Metrics         map[string]float64           `json:"metrics,omitempty"`
	Statistics      *experiment.PairedStatistics `json:"statistics,omitempty"`
	Gate            modelvariant.GateDecision    `json:"gate"`
	Eligible        bool                         `json:"eligible"`
	Error           string                       `json:"error,omitempty"`
}

// DrilldownCase aligns one held-out case across arms.
type DrilldownCase struct {
	CaseID     string             `json:"case_id"`
	BasePassed bool               `json:"base_passed"`
	BaseOutput string             `json:"base_output,omitempty"`
	Arms       []DrilldownCaseArm `json:"arms"`
}

// DrilldownCaseArm is one arm's result for a case.
type DrilldownCaseArm struct {
	ArmID           string             `json:"arm_id"`
	JobID           string             `json:"job_id"`
	Passed          bool               `json:"passed"`
	CandidateOutput string             `json:"candidate_output,omitempty"`
	Metrics         map[string]float64 `json:"metrics,omitempty"`
	Notes           string             `json:"notes,omitempty"`
}

// LoadDrilldown reads the experiment, re-ranks its arms, and returns the
// per-case aligned view. It writes nothing.
func LoadDrilldown(ctx context.Context, root, experimentID string, now time.Time) (Drilldown, error) {
	if strings.TrimSpace(experimentID) == "" {
		return Drilldown{}, fmt.Errorf("experiment id is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	journal, err := modelvariant.NewFileStore(joinRoot(root, "ledger"))
	if err != nil {
		return Drilldown{}, err
	}
	journal.Now = func() time.Time { return now.UTC() }
	expStore, err := experiment.NewStore(root)
	if err != nil {
		return Drilldown{}, err
	}
	expStore.Now = func() time.Time { return now.UTC() }
	comparison, err := expStore.Compare(ctx, experimentID, journal, now)
	if err != nil {
		return Drilldown{}, err
	}
	return BuildDrilldown(comparison), nil
}

// BuildDrilldown turns a comparison into a case-aligned drilldown. It is a
// pure projection so it can be tested without a ledger.
func BuildDrilldown(comparison experiment.Comparison) Drilldown {
	out := Drilldown{
		Schema: DrilldownSchema, ExperimentID: comparison.ExperimentID,
		GeneratedAt: comparison.GeneratedAt, PrimaryMetric: comparison.PrimaryMetric,
		LowerIsBetter: comparison.LowerIsBetter, ComparisonDigest: comparison.Digest,
		Arms: make([]DrilldownArm, 0, len(comparison.Arms)), Cases: []DrilldownCase{},
		Reasons: append([]string(nil), comparison.Reasons...),
	}
	cases := map[string]*DrilldownCase{}
	for _, arm := range comparison.Arms {
		out.Arms = append(out.Arms, DrilldownArm{
			ArmID: arm.ArmID, JobID: arm.JobID, Recipe: arm.Recipe, Role: arm.Role,
			State: string(arm.State), CandidateModel: arm.CandidateModel,
			CandidateDigest: arm.CandidateDigest, Metrics: arm.Metrics, Statistics: arm.Statistics,
			Gate: arm.Gate, Eligible: arm.Eligible, Error: arm.Error,
		})
		for _, evalCase := range arm.Cases {
			entry, ok := cases[evalCase.CaseID]
			if !ok {
				entry = &DrilldownCase{CaseID: evalCase.CaseID}
				cases[evalCase.CaseID] = entry
			}
			if entry.BaseOutput == "" && evalCase.BaseOutput != "" {
				entry.BaseOutput = evalCase.BaseOutput
				entry.BasePassed = evalCase.BasePassed
			}
			entry.Arms = append(entry.Arms, DrilldownCaseArm{
				ArmID: arm.ArmID, JobID: arm.JobID, Passed: evalCase.Passed,
				CandidateOutput: evalCase.CandidateOutput, Metrics: evalCase.Metrics,
				Notes: evalCase.Notes,
			})
		}
	}
	out.Cases = make([]DrilldownCase, 0, len(cases))
	for _, entry := range cases {
		sort.SliceStable(entry.Arms, func(i, j int) bool { return entry.Arms[i].ArmID < entry.Arms[j].ArmID })
		out.Cases = append(out.Cases, *entry)
	}
	sort.Slice(out.Cases, func(i, j int) bool { return out.Cases[i].CaseID < out.Cases[j].CaseID })
	return out
}

func joinRoot(root, sub string) string {
	return filepath.Join(root, sub)
}
