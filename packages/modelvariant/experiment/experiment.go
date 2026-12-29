// Package experiment groups several transformation arms that share one base
// model and one held-out evaluation contract, then compares their evidence.
//
// An experiment is not a second job ledger and not a router. It records which
// jobs belong to one controlled comparison, verifies that their base and suite
// are comparable, and ranks only arms whose own gate passed. Promotion remains
// an explicit per-job action.
package experiment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

const (
	// Schema is the experiment manifest schema.
	Schema = "model-variant-experiment/v1"
	// ComparisonSchema is the durable comparison receipt schema.
	ComparisonSchema = "model-variant-experiment-comparison/v1"
)

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

// Arm is one job in a controlled comparison.
type Arm struct {
	JobID   string    `json:"job_id"`
	ArmID   string    `json:"arm_id"`
	AddedAt time.Time `json:"added_at"`
}

// Manifest is the durable experiment definition.
type Manifest struct {
	Schema      string                     `json:"schema"`
	ID          string                     `json:"id"`
	Description string                     `json:"description,omitempty"`
	Base        modelvariant.ArtifactPin   `json:"base"`
	BaseDigest  string                     `json:"base_digest"`
	Role        string                     `json:"role"`
	Dataset     *modelvariant.DatasetPin   `json:"dataset,omitempty"`
	Evaluation  modelvariant.EvaluationPin `json:"evaluation"`
	Arms        []Arm                      `json:"arms"`
	Notes       []string                   `json:"notes,omitempty"`
	CreatedAt   time.Time                  `json:"created_at"`
	UpdatedAt   time.Time                  `json:"updated_at"`
}

// ArmResult is one arm's comparable evidence.
type ArmResult struct {
	JobID           string                    `json:"job_id"`
	ArmID           string                    `json:"arm_id"`
	Recipe          string                    `json:"recipe"`
	Role            string                    `json:"role"`
	State           modelvariant.State        `json:"state"`
	CandidateDigest string                    `json:"candidate_digest,omitempty"`
	CandidateModel  string                    `json:"candidate_model,omitempty"`
	Metrics         map[string]float64        `json:"metrics,omitempty"`
	Cases           []modelvariant.CaseResult `json:"cases,omitempty"`
	Statistics      *PairedStatistics         `json:"statistics,omitempty"`
	Gate            modelvariant.GateDecision `json:"gate"`
	Eligible        bool                      `json:"eligible"`
	Error           string                    `json:"error,omitempty"`
}

// PairedStatistics is a deterministic bootstrap over per-case pass/fail
// deltas. It is advisory evidence for an operator, not a second promotion gate.
type PairedStatistics struct {
	CaseCount         int       `json:"case_count"`
	Wins              int       `json:"wins"`
	Losses            int       `json:"losses"`
	Ties              int       `json:"ties"`
	BasePassRate      float64   `json:"base_pass_rate"`
	CandidatePassRate float64   `json:"candidate_pass_rate"`
	Delta             float64   `json:"delta"`
	DeltaCI95         []float64 `json:"delta_ci95,omitempty"`
	BootstrapSamples  int       `json:"bootstrap_samples,omitempty"`
	Seed              int64     `json:"seed,omitempty"`
}

// Comparison is the durable ranking of one experiment's arms.
type Comparison struct {
	Schema        string      `json:"schema"`
	ExperimentID  string      `json:"experiment_id"`
	GeneratedAt   time.Time   `json:"generated_at"`
	BaseDigest    string      `json:"base_digest"`
	SuiteID       string      `json:"suite_id"`
	SuiteRevision string      `json:"suite_revision"`
	PrimaryMetric string      `json:"primary_metric"`
	LowerIsBetter bool        `json:"lower_is_better"`
	Arms          []ArmResult `json:"arms"`
	Ranking       []string    `json:"ranking"`
	Winner        string      `json:"winner,omitempty"`
	Reasons       []string    `json:"reasons,omitempty"`
	Digest        string      `json:"digest"`
}

// Store is a portable filesystem experiment store.
type Store struct {
	Root string
	Now  func() time.Time
}

// NewStore returns an experiment store rooted at a data root. Manifests live in
// <root>/experiments.
func NewStore(root string) (*Store, error) {
	root = strings.TrimSpace(root)
	if root == "" || !filepath.IsAbs(root) {
		return nil, errors.New("experiment root must be absolute")
	}
	return &Store{Root: filepath.Clean(root), Now: time.Now}, nil
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Store) dir() string { return filepath.Join(s.Root, "experiments") }

func (s *Store) manifestPath(id string) (string, error) {
	if !idPattern.MatchString(id) {
		return "", fmt.Errorf("experiment id %q is invalid", id)
	}
	return filepath.Join(s.dir(), id+".json"), nil
}

// Create starts an experiment from the first arm's job.
func (s *Store) Create(ctx context.Context, job modelvariant.JobRecord, id, description string, notes []string) (Manifest, error) {
	if err := ctx.Err(); err != nil {
		return Manifest{}, err
	}
	plan := job.Plan
	experimentID := strings.TrimSpace(id)
	if experimentID == "" {
		experimentID = strings.TrimSpace(plan.ExperimentID)
	}
	if experimentID != plan.ExperimentID {
		return Manifest{}, fmt.Errorf("job %s belongs to experiment %q, not %q", job.JobID, plan.ExperimentID, experimentID)
	}
	manifest := Manifest{
		Schema: Schema, ID: experimentID, Description: strings.TrimSpace(description),
		Base: plan.Base, BaseDigest: baseDigest(plan), Role: plan.Role, Dataset: plan.Dataset, Evaluation: plan.Evaluation,
		Arms:  []Arm{{JobID: job.JobID, ArmID: plan.ArmID, AddedAt: s.now()}},
		Notes: append([]string(nil), notes...), CreatedAt: s.now(), UpdatedAt: s.now(),
	}
	if err := validateManifest(manifest); err != nil {
		return Manifest{}, err
	}
	err := s.withLock(func() error {
		path, err := s.manifestPath(manifest.ID)
		if err != nil {
			return err
		}
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("experiment %q already exists", manifest.ID)
		} else if !os.IsNotExist(err) {
			return err
		}
		return writeJSON(path, manifest)
	})
	return manifest, err
}

// AddArm attaches another job after proving it is comparable with the first.
func (s *Store) AddArm(ctx context.Context, id string, job modelvariant.JobRecord) (Manifest, error) {
	if err := ctx.Err(); err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	err := s.withLock(func() error {
		loaded, err := s.loadUnlocked(id)
		if err != nil {
			return err
		}
		manifest = loaded
		if err := checkComparable(manifest, job); err != nil {
			return err
		}
		for _, arm := range manifest.Arms {
			if arm.JobID == job.JobID || arm.ArmID == job.Plan.ArmID {
				return fmt.Errorf("arm %q or job %q is already attached", job.Plan.ArmID, job.JobID)
			}
		}
		manifest.Arms = append(manifest.Arms, Arm{JobID: job.JobID, ArmID: job.Plan.ArmID, AddedAt: s.now()})
		manifest.UpdatedAt = s.now()
		path, err := s.manifestPath(manifest.ID)
		if err != nil {
			return err
		}
		return writeJSON(path, manifest)
	})
	return manifest, err
}

// Load reads one experiment manifest.
func (s *Store) Load(ctx context.Context, id string) (Manifest, error) {
	if err := ctx.Err(); err != nil {
		return Manifest{}, err
	}
	return s.loadUnlocked(id)
}

func (s *Store) loadUnlocked(id string) (Manifest, error) {
	path, err := s.manifestPath(id)
	if err != nil {
		return Manifest{}, err
	}
	body, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Manifest{}, fmt.Errorf("experiment %q not found", id)
	}
	if err != nil {
		return Manifest{}, fmt.Errorf("read experiment: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("decode experiment: %w", err)
	}
	if err := validateManifest(manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

// List returns every experiment in creation order.
func (s *Store) List(ctx context.Context) ([]Manifest, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(s.dir())
	if os.IsNotExist(err) {
		return []Manifest{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list experiments: %w", err)
	}
	out := make([]Manifest, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") || strings.HasSuffix(entry.Name(), ".comparison.json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		manifest, err := s.Load(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, manifest)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

// Compare loads every arm's job and ranks only arms whose own gate passed.
func (s *Store) Compare(ctx context.Context, id string, jobs modelvariant.Store, now time.Time) (Comparison, error) {
	manifest, err := s.Load(ctx, id)
	if err != nil {
		return Comparison{}, err
	}
	if now.IsZero() {
		now = s.now()
	}
	comparison := Comparison{
		Schema: ComparisonSchema, ExperimentID: manifest.ID, GeneratedAt: now.UTC(),
		BaseDigest: manifest.BaseDigest, SuiteID: manifest.Evaluation.SuiteID,
		SuiteRevision: manifest.Evaluation.SuiteRevision, PrimaryMetric: manifest.Evaluation.PrimaryMetric,
		LowerIsBetter: modelvariant.IsLowerBetterMetric(manifest.Evaluation.PrimaryMetric),
		Arms:          make([]ArmResult, 0, len(manifest.Arms)),
	}
	for _, arm := range manifest.Arms {
		record, err := jobs.Get(ctx, arm.JobID)
		if err == nil {
			err = checkComparable(manifest, record)
		}
		if err != nil {
			comparison.Arms = append(comparison.Arms, ArmResult{
				JobID: arm.JobID, ArmID: arm.ArmID, State: "", Error: err.Error(),
			})
			continue
		}
		result := ArmResult{
			JobID: record.JobID, ArmID: record.Plan.ArmID, Recipe: record.Plan.Recipe.ID,
			Role: record.Plan.Role, State: record.State,
		}
		if result.ArmID == "" {
			result.ArmID = arm.ArmID
		}
		if record.Result != nil && record.Result.Artifact != nil {
			if len(record.Result.Artifact.Files) > 0 {
				result.CandidateDigest = record.Result.Artifact.Files[0].SHA256
			}
			result.CandidateModel = record.Result.Artifact.ModelID
		}
		if record.Result == nil || record.Result.Evaluation == nil {
			result.Error = "no held-out evaluation result yet"
			comparison.Arms = append(comparison.Arms, result)
			continue
		}
		evaluation := *record.Result.Evaluation
		if evaluation.SuiteID != manifest.Evaluation.SuiteID || evaluation.SuiteRevision != manifest.Evaluation.SuiteRevision ||
			evaluation.CaseManifestSHA != manifest.Evaluation.CaseManifestSHA || evaluation.GraderRevision != manifest.Evaluation.GraderRevision ||
			evaluation.Split != manifest.Evaluation.Split {
			result.Error = "evaluation suite identity does not match the experiment"
			comparison.Arms = append(comparison.Arms, result)
			continue
		}
		if evaluation.BaseDigest != manifest.BaseDigest {
			result.Error = "evaluation base digest does not match the experiment"
			comparison.Arms = append(comparison.Arms, result)
			continue
		}
		result.Metrics = copyMetrics(evaluation.CandidateMetrics)
		result.Cases = append([]modelvariant.CaseResult(nil), evaluation.Cases...)
		result.Statistics = pairedStatistics(evaluation.Cases, 0x5eed5eed)
		gate, err := modelvariant.Gate(evaluation, record.Plan, modelvariant.GatePolicyFor(record.Plan))
		if err != nil {
			result.Error = err.Error()
			comparison.Arms = append(comparison.Arms, result)
			continue
		}
		result.Gate = gate
		result.Eligible = gate.Pass && evaluation.Decision == "pass" &&
			(record.State == modelvariant.StateEvaluated || record.State == modelvariant.StateQualified)
		comparison.Arms = append(comparison.Arms, result)
	}
	rankComparison(&comparison)
	comparison.Digest = comparisonDigest(comparison)
	return comparison, nil
}

// SaveComparison writes the comparison atomically next to its manifest.
func (s *Store) SaveComparison(ctx context.Context, comparison Comparison) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	path := s.ComparisonPath(comparison.ExperimentID)
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		return "", err
	}
	if err := writeJSON(path, comparison); err != nil {
		return "", err
	}
	return path, nil
}

// ComparisonPath is the conventional comparison receipt path for an experiment.
func (s *Store) ComparisonPath(id string) string {
	return filepath.Join(s.dir(), id+".comparison.json")
}

// LoadComparison reads the last saved comparison, if one exists.
func (s *Store) LoadComparison(ctx context.Context, id string) (Comparison, error) {
	if err := ctx.Err(); err != nil {
		return Comparison{}, err
	}
	body, err := os.ReadFile(s.ComparisonPath(id))
	if os.IsNotExist(err) {
		return Comparison{}, os.ErrNotExist
	}
	if err != nil {
		return Comparison{}, err
	}
	var comparison Comparison
	if err := json.Unmarshal(body, &comparison); err != nil {
		return Comparison{}, fmt.Errorf("decode comparison: %w", err)
	}
	return comparison, nil
}

func rankComparison(comparison *Comparison) {
	lower := comparison.LowerIsBetter
	eligible := make([]ArmResult, 0)
	ineligible := make([]ArmResult, 0)
	for _, arm := range comparison.Arms {
		if arm.Eligible {
			eligible = append(eligible, arm)
			continue
		}
		ineligible = append(ineligible, arm)
		if arm.Error != "" {
			comparison.Reasons = append(comparison.Reasons, fmt.Sprintf("%s: %s", arm.JobID, arm.Error))
		} else if !arm.Gate.Pass {
			comparison.Reasons = append(comparison.Reasons, fmt.Sprintf("%s: %s", arm.JobID, modelvariant.GateReasonSummary(arm.Gate)))
		}
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		left := eligible[i].Metrics[comparison.PrimaryMetric]
		right := eligible[j].Metrics[comparison.PrimaryMetric]
		if left == right {
			return eligible[i].ArmID < eligible[j].ArmID
		}
		if lower {
			return left < right
		}
		return left > right
	})
	sort.SliceStable(ineligible, func(i, j int) bool { return ineligible[i].JobID < ineligible[j].JobID })
	comparison.Arms = append(eligible, ineligible...)
	for _, arm := range eligible {
		comparison.Ranking = append(comparison.Ranking, arm.JobID)
	}
	if len(eligible) > 0 {
		comparison.Winner = eligible[0].JobID
	} else {
		comparison.Reasons = append(comparison.Reasons, "no arm passed its own promotion gate")
	}
}

func comparisonDigest(comparison Comparison) string {
	payload := struct {
		ExperimentID  string      `json:"experiment_id"`
		BaseDigest    string      `json:"base_digest"`
		SuiteID       string      `json:"suite_id"`
		SuiteRevision string      `json:"suite_revision"`
		PrimaryMetric string      `json:"primary_metric"`
		LowerIsBetter bool        `json:"lower_is_better"`
		Arms          []ArmResult `json:"arms"`
		Ranking       []string    `json:"ranking"`
		Winner        string      `json:"winner"`
		Reasons       []string    `json:"reasons"`
	}{
		ExperimentID: comparison.ExperimentID, BaseDigest: comparison.BaseDigest,
		SuiteID: comparison.SuiteID, SuiteRevision: comparison.SuiteRevision,
		PrimaryMetric: comparison.PrimaryMetric, LowerIsBetter: comparison.LowerIsBetter,
		Arms: comparison.Arms, Ranking: comparison.Ranking, Winner: comparison.Winner,
		Reasons: comparison.Reasons,
	}
	body, err := modelvariant.MarshalCanonical(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func checkComparable(manifest Manifest, job modelvariant.JobRecord) error {
	plan := job.Plan
	if plan.ExperimentID != manifest.ID {
		return fmt.Errorf("job %s belongs to experiment %q, not %q", job.JobID, plan.ExperimentID, manifest.ID)
	}
	if got := baseDigest(plan); got != manifest.BaseDigest {
		return fmt.Errorf("job %s has base digest %s, experiment expects %s", job.JobID, got, manifest.BaseDigest)
	}
	if plan.Role != manifest.Role {
		return fmt.Errorf("job %s serves role %q, experiment expects %q", job.JobID, plan.Role, manifest.Role)
	}
	expected := manifest.Evaluation
	got := plan.Evaluation
	if got.SuiteID != expected.SuiteID || got.SuiteRevision != expected.SuiteRevision ||
		got.CaseManifestSHA != expected.CaseManifestSHA || got.GraderRevision != expected.GraderRevision ||
		got.Split != expected.Split || got.PrimaryMetric != expected.PrimaryMetric {
		return errors.New("job evaluation suite or primary metric does not match the experiment")
	}
	if err := modelvariant.RequireSpeechLimits(expected.Guardrails, expected.SpeechRateCeilings, modelvariant.GatePolicyFor(plan)); err != nil {
		return err
	}
	if plan.ArmID == "" {
		return errors.New("job has no arm id")
	}
	return nil
}

func baseDigest(plan modelvariant.Plan) string {
	if plan.BaseRuntimeIdentity != nil && plan.BaseRuntimeIdentity.ArtifactSHA != "" {
		return plan.BaseRuntimeIdentity.ArtifactSHA
	}
	return plan.PrimaryInputSHA()
}

func validateManifest(manifest Manifest) error {
	if manifest.Schema != Schema {
		return fmt.Errorf("experiment schema must be %q", Schema)
	}
	if !idPattern.MatchString(manifest.ID) {
		return errors.New("experiment id is invalid")
	}
	if manifest.BaseDigest == "" || strings.TrimSpace(manifest.Role) == "" {
		return errors.New("experiment base digest and role are required")
	}
	if err := modelvariant.ValidateArtifactPin(manifest.Base); err != nil {
		return fmt.Errorf("experiment base: %w", err)
	}
	if len(manifest.Arms) == 0 {
		return errors.New("experiment has no arms")
	}
	seenJobs := map[string]bool{}
	seenArms := map[string]bool{}
	for _, arm := range manifest.Arms {
		if arm.JobID == "" || arm.ArmID == "" || seenJobs[arm.JobID] || seenArms[arm.ArmID] {
			return errors.New("experiment arms need unique job and arm ids")
		}
		seenJobs[arm.JobID] = true
		seenArms[arm.ArmID] = true
	}
	if manifest.Evaluation.SuiteID == "" || manifest.Evaluation.PrimaryMetric == "" {
		return errors.New("experiment evaluation contract is incomplete")
	}
	return nil
}

func copyMetrics(in map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func (s *Store) withLock(fn func() error) error {
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		return fmt.Errorf("create experiment directory: %w", err)
	}
	lockPath := filepath.Join(s.dir(), ".lock")
	deadline := time.Now().Add(10 * time.Second)
	for {
		file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = file.Close()
			defer os.Remove(lockPath)
			return fn()
		}
		if !os.IsExist(err) {
			return fmt.Errorf("acquire experiment lock: %w", err)
		}
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > 30*time.Second {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return errors.New("experiment lock timeout")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func writeJSON(path string, value any) error {
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	return writeAtomic(path, body)
}

func writeAtomic(path string, body []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".experiment-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(body); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

func pairedStatistics(cases []modelvariant.CaseResult, seed int64) *PairedStatistics {
	if len(cases) == 0 {
		return nil
	}
	stats := &PairedStatistics{CaseCount: len(cases), Seed: seed, BootstrapSamples: 2000}
	deltas := make([]float64, 0, len(cases))
	var basePass, candidatePass float64
	for _, evalCase := range cases {
		candidate := 0.0
		if evalCase.Passed {
			candidate = 1
			candidatePass++
		}
		base := 0.0
		if evalCase.BasePassed {
			base = 1
			basePass++
		}
		switch {
		case candidate > base:
			stats.Wins++
		case candidate < base:
			stats.Losses++
		default:
			stats.Ties++
		}
		deltas = append(deltas, candidate-base)
	}
	n := float64(len(cases))
	stats.BasePassRate = basePass / n
	stats.CandidatePassRate = candidatePass / n
	stats.Delta = stats.CandidatePassRate - stats.BasePassRate
	if len(deltas) == 1 {
		stats.DeltaCI95 = []float64{stats.Delta, stats.Delta}
		return stats
	}
	rng := rand.New(rand.NewSource(seed))
	samples := make([]float64, 0, stats.BootstrapSamples)
	for sample := 0; sample < stats.BootstrapSamples; sample++ {
		total := 0.0
		for index := 0; index < len(deltas); index++ {
			total += deltas[rng.Intn(len(deltas))]
		}
		samples = append(samples, total/n)
	}
	sort.Float64s(samples)
	low := samples[int(0.025*float64(len(samples)))]
	high := samples[int(0.975*float64(len(samples)))-1]
	stats.DeltaCI95 = []float64{low, high}
	return stats
}
