package verify

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const comparatorProfile = "v4.36.0"
const comparatorTimeout = 30 * time.Minute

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
	if err := w.checkComparisonTools(); err != nil {
		return Comparison{}, err
	}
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
		if strings.HasPrefix(out, "bwrap:") {
			return Comparison{}, fmt.Errorf("launch offline comparator worker: %w: %s", err, out)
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
	if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 && !strings.HasPrefix(out, "bwrap:") {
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
	var report struct {
		environment
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		return environment{}, fmt.Errorf("decode comparator profile: %w", err)
	}
	env := report.environment
	if !env.Ready || env.Toolchain != "leanprover/lean4:"+comparatorProfile ||
		env.MathlibCommit != "fc4f59e577feb1a4956671bc04ac18aaaf8cd842" ||
		!filepath.IsAbs(env.Workspace) || !filepath.IsAbs(env.Lean) || !filepath.IsAbs(env.LeanChecker) {
		return environment{}, fmt.Errorf("pinned Mathlib comparator profile is unavailable (run resource-mathlib profile install --profile %s): %s", comparatorProfile, report.Reason)
	}
	return env, nil
}

func (w *worker) checkComparisonTools() error {
	for _, name := range []string{"lake", "leanexport", "leanchecker-paranoid", "lean4lean", "nanoda_bin", "con-leche", "con-ron"} {
		if _, err := exec.LookPath(filepath.Join(w.toolchain, "bin", name)); err != nil {
			return fmt.Errorf("locate %s in pinned comparator toolchain: %w", name, err)
		}
	}
	return nil
}

func (w *worker) stageComparison() error {
	for _, dir := range []string{"challenge", "challenge-export", "candidate-export", "comparison"} {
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
		"comparison/comparator.json":         config,
		"comparison/lakefile.toml":           []byte("name = \"math_research_comparison\"\n"),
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
	modules, err := w.exportModuleMounts(dir, module)
	if err != nil {
		return "", err
	}
	mounts := []mount{
		{"checker", "/checker", false}, {"trusted", "/trusted", false},
		{dir + "-export", "/exports", true},
	}
	out, err := w.run(ctx, "/trusted:/module", append(mounts, modules...), "lean",
		"--run", "/checker/Export.lean", module, "/exports/proof.ndjson")
	if err != nil {
		return out, fmt.Errorf("export %s: %w", module, err)
	}
	return out, nil
}

// Only the expected module and optional sidecars cross out of elaboration.
func (w *worker) exportModuleMounts(dir, module string) ([]mount, error) {
	var mounts []mount
	for _, suffix := range []string{".olean", ".olean.private", ".olean.server"} {
		name := module + suffix
		host := filepath.Join(dir, name)
		info, err := os.Lstat(filepath.Join(w.root, host))
		if errors.Is(err, os.ErrNotExist) && suffix != ".olean" {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected a regular Lean module file %s", name)
		}
		mounts = append(mounts, mount{host, "/module/" + name, false})
	}
	return mounts, nil
}

func (w *worker) runComparator(ctx context.Context) (string, error) {
	// Lake parses the exports before it launches its kernel sandboxes. Keep that
	// parser in the offline worker as well, with no access to the staged sources.
	args := []string{
		"--unshare-all", "--die-with-parent", "--new-session", "--clearenv",
		"--ro-bind-try", "/lib", "/lib", "--ro-bind-try", "/lib64", "/lib64",
		"--ro-bind-try", "/usr/lib", "/usr/lib", "--ro-bind-try", "/usr/lib64", "/usr/lib64",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp",
		"--dir", "/home/checker", "--setenv", "HOME", "/home/checker", "--setenv", "TMPDIR", "/tmp",
		"--ro-bind", w.toolchain, "/toolchain",
		"--setenv", "PATH", "/toolchain/bin:/usr/bin:/bin",
		"--setenv", "LEAN_SYSROOT", "/toolchain",
		"--setenv", "COMPARATOR_BWRAP", "/usr/bin/bwrap",
		"--dir", "/root", "--dir", "/run/user", "--dir", "/var",
		"--ro-bind", w.bwrap, "/usr/bin/bwrap",
		"--ro-bind", filepath.Join(w.root, "comparison"), "/comparison",
	}
	// Lake uses which and env to launch each kernel and checks for git on PATH.
	for _, guest := range []string{"/bin/sh", "/usr/bin/which", "/usr/bin/env", "/usr/bin/git"} {
		host, err := filepath.EvalSymlinks(guest)
		if err != nil {
			return "", fmt.Errorf("locate comparator dependency %s: %w", guest, err)
		}
		args = append(args, "--ro-bind", host, guest)
	}
	for _, dir := range []string{"challenge-export", "candidate-export"} {
		file := filepath.Join(w.root, dir, "proof.ndjson")
		info, err := os.Lstat(file)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return "", fmt.Errorf("expected a nonempty regular %s file", dir)
		}
		args = append(args, "--ro-bind", file, "/"+dir+"/proof.ndjson")
	}
	args = append(args, "--chdir", "/comparison", "--",
		"/toolchain/bin/lake", "comparator", "--paranoid",
		"--challenge-from-export", "/challenge-export/proof.ndjson",
		"--solution-from-export", "/candidate-export/proof.ndjson")
	cmd := exec.CommandContext(ctx, w.bwrap, args...)
	cmd.Env = []string{}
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
