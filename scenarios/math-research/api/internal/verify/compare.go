package verify

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const comparatorProfile = "v4.36.0"
const comparatorTimeout = 10 * time.Minute

//go:embed Export.lean
var exportLean string

//go:embed compare.go
var compareSource string

const challengeFile = `import MathResearchTarget

theorem MathResearchProof.result : MathResearchTarget.Goal := by sorry
`

type Comparison struct {
	Verdict         string `json:"verdict"`
	TargetSHA256    string `json:"target_sha256"`
	CandidateSHA256 string `json:"candidate_sha256"`
	CheckerSHA256   string `json:"checker_sha256"`
	LeanToolchain   string `json:"lean_toolchain"`
	MathlibCommit   string `json:"mathlib_commit"`
	Mode            string `json:"mode"`
	Diagnostics     string `json:"diagnostics"`
}

type comparisonConfig struct {
	ChallengeModule string   `json:"challenge_module"`
	SolutionModule  string   `json:"solution_module"`
	TheoremNames    []string `json:"theorem_names"`
	PermittedAxioms []string `json:"permitted_axioms"`
}

// Compare checks a candidate against a separately exported, reviewed target.
// The Lean sources execute only in the restricted worker, including during export.
func (v *Verifier) Compare(ctx context.Context, target, candidate []byte) (Comparison, error) {
	if err := validateSource("target", target); err != nil {
		return Comparison{}, err
	}
	if err := validateSource("candidate", candidate); err != nil {
		return Comparison{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, comparatorTimeout)
	defer cancel()

	env, err := v.comparisonEnvironment(ctx)
	if err != nil {
		return Comparison{}, err
	}
	w, err := newWorker(env)
	if err != nil {
		return Comparison{}, err
	}
	defer w.close()
	if err := w.stage(target, candidate); err != nil {
		return Comparison{}, err
	}
	if err := w.stageComparison(); err != nil {
		return Comparison{}, err
	}

	result := Comparison{
		Verdict: "rejected", Mode: "lake-comparator-paranoid",
		TargetSHA256: digest(target), CandidateSHA256: digest(candidate),
		CheckerSHA256: digest([]byte(compareSource + verifySource + workerSource + harness + exportLean + challengeFile + candidateFile)),
		LeanToolchain: env.Toolchain, MathlibCommit: env.MathlibCommit,
	}
	if err := w.prepareTarget(ctx); err != nil {
		return Comparison{}, err
	}
	if err := w.exportChallenge(ctx); err != nil {
		return Comparison{}, err
	}
	if out, err := w.exportSolution(ctx); err != nil {
		if ctx.Err() != nil {
			return Comparison{}, ctx.Err()
		}
		result.Diagnostics = fmt.Sprintf("candidate export: %v\n%s", err, out)
		return result, nil
	}
	out, err := w.runComparator(ctx)
	result.Diagnostics = out
	if err == nil {
		result.Verdict = "verified"
		return result, nil
	}
	if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
		return result, nil
	}
	return Comparison{}, fmt.Errorf("run independent comparison: %w: %s", err, out)
}

func (v *Verifier) comparisonEnvironment(ctx context.Context) (environment, error) {
	cmd := exec.CommandContext(ctx, v.resourceCommand, "profile", "inspect", "--profile", comparatorProfile, "--json")
	var stdout, stderr limitedOutput
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return environment{}, fmt.Errorf("inspect comparator profile: %w: %s", err, stderr.String())
	}
	var env environment
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		return environment{}, fmt.Errorf("decode comparator profile: %w", err)
	}
	if !env.Ready || env.Toolchain != "leanprover/lean4:"+comparatorProfile ||
		env.MathlibCommit != "fc4f59e577feb1a4956671bc04ac18aaaf8cd842" ||
		!filepath.IsAbs(env.Workspace) || !filepath.IsAbs(env.Lean) || !filepath.IsAbs(env.LeanChecker) {
		return environment{}, fmt.Errorf("install the pinned Mathlib comparator profile with resource-mathlib profile install --profile %s", comparatorProfile)
	}
	return env, nil
}

func (w *worker) stageComparison() error {
	for _, dir := range []string{"challenge", "challenge-export", "candidate-export"} {
		if err := os.Mkdir(filepath.Join(w.root, dir), 0700); err != nil {
			return err
		}
	}
	config, err := json.Marshal(comparisonConfig{
		ChallengeModule: "MathResearchChallenge", SolutionModule: "MathResearchCandidate",
		TheoremNames: []string{"MathResearchProof.result"}, PermittedAxioms: []string{"propext", "Classical.choice", "Quot.sound"},
	})
	if err != nil {
		return err
	}
	for name, source := range map[string][]byte{
		"checker/MathResearchChallenge.lean": []byte(challengeFile),
		"checker/Export.lean":                []byte(exportLean),
		"comparator.json":                    config,
		"lakefile.toml":                      []byte("name = \"math_research_comparison\"\n"),
	} {
		if err := os.WriteFile(filepath.Join(w.root, name), source, 0600); err != nil {
			return err
		}
	}
	return nil
}

func (w *worker) exportChallenge(ctx context.Context) error {
	const module = "MathResearchChallenge"
	mounts := []mount{{"checker", "/checker", false}, {"trusted", "/trusted", false}, {"challenge", "/challenge", true}}
	out, err := w.run(ctx, "/trusted", mounts, "lean", "-M", "4096", "-j", "2",
		"--root=/checker", "-o", "/challenge/"+module+".olean", "/checker/"+module+".lean")
	if err != nil {
		return fmt.Errorf("compile reviewed challenge: %w: %s", err, out)
	}
	_, err = w.exportModule(ctx, "challenge", module)
	return err
}

func (w *worker) exportSolution(ctx context.Context) (string, error) {
	const module = "MathResearchCandidate"
	mounts := []mount{
		{"checker", "/checker", false}, {"trusted", "/trusted", false},
		{"candidate-input", "/candidate-input", false}, {"candidate", "/candidate", true},
	}
	out, err := w.run(ctx, "/trusted", mounts, "lean", "-M", "4096", "-j", "2",
		"--root=/checker", "-o", "/candidate/"+module+".olean", "/checker/"+module+".lean")
	if err != nil {
		return out, err
	}
	return w.exportModule(ctx, "candidate", module)
}

func (w *worker) exportModule(ctx context.Context, dir, module string) (string, error) {
	mounts := []mount{
		{"checker", "/checker", false}, {"trusted", "/trusted", false},
		{dir, "/module", false}, {dir + "-export", "/exports", true},
	}
	out, err := w.run(ctx, "/trusted:/module", mounts, "lean", "--run", "/checker/Export.lean", module, "/exports/proof.ndjson")
	if err != nil {
		return out, fmt.Errorf("export %s: %w", module, err)
	}
	return out, nil
}

func (w *worker) runComparator(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, filepath.Join(w.toolchain, "bin", "lake"), "comparator", "--paranoid",
		"--challenge-from-export", filepath.Join(w.root, "challenge-export/proof.ndjson"),
		"--solution-from-export", filepath.Join(w.root, "candidate-export/proof.ndjson"))
	cmd.Dir = w.root
	cmd.Env = []string{"HOME=" + w.root, "PATH=" + filepath.Join(w.toolchain, "bin") + ":/usr/bin:/bin",
		"LEAN_SYSROOT=" + w.toolchain, "COMPARATOR_BWRAP=" + w.bwrap}
	var output limitedOutput
	cmd.Stdout, cmd.Stderr = &output, &output
	err := cmd.Run()
	if ctx.Err() != nil {
		return output.String(), ctx.Err()
	}
	if output.truncated {
		return output.String(), fmt.Errorf("comparator exceeded its diagnostic output limit")
	}
	return output.String(), err
}
