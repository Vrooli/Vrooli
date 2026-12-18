// Package verify checks a Lean proof term against a registered Lean proposition.
package verify

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxSourceBytes = 1 << 20
	checkTimeout   = 2 * time.Minute
	candidateFile  = "import MathResearchHarness\n\n#math_research_proof\n"
)

//go:embed Harness.lean
var harness string

//go:embed Audit.lean
var audit string

//go:embed verify.go
var verifySource string

//go:embed worker.go
var workerSource string

type Receipt struct {
	Verdict         string   `json:"verdict"`
	TargetSHA256    string   `json:"target_sha256"`
	CandidateSHA256 string   `json:"candidate_sha256"`
	LeanToolchain   string   `json:"lean_toolchain"`
	MathlibCommit   string   `json:"mathlib_commit"`
	CheckerSHA256   string   `json:"checker_sha256"`
	Axioms          []string `json:"axioms"`
	Diagnostics     string   `json:"diagnostics"`
}

type Verifier struct {
	resourceCommand string
}

func New(resourceCommand string) *Verifier {
	if resourceCommand == "" {
		resourceCommand = "resource-mathlib"
	}
	return &Verifier{resourceCommand: resourceCommand}
}

func (v *Verifier) Check(ctx context.Context, target, candidate []byte) (Receipt, error) {
	if err := validateSource("target", target); err != nil {
		return Receipt{}, err
	}
	if err := validateSource("candidate", candidate); err != nil {
		return Receipt{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()

	env, err := v.environment(ctx)
	if err != nil {
		return Receipt{}, err
	}
	worker, err := newWorker(env)
	if err != nil {
		return Receipt{}, err
	}
	defer worker.close()

	receipt := Receipt{
		Verdict: "rejected", TargetSHA256: digest(target), CandidateSHA256: digest(candidate),
		LeanToolchain: env.Toolchain, MathlibCommit: env.MathlibCommit,
		CheckerSHA256: digest([]byte(verifySource + workerSource + harness + audit + candidateFile)),
		Axioms:        []string{},
	}
	if err := worker.stage(target, candidate); err != nil {
		return Receipt{}, err
	}
	if err := worker.prepareTarget(ctx); err != nil {
		return Receipt{}, err
	}
	axioms, diagnostics, err := worker.checkCandidate(ctx)
	if err != nil {
		return Receipt{}, err
	}
	receipt.Diagnostics = diagnostics
	if axioms != nil {
		receipt.Axioms = axioms
		receipt.Verdict = "verified"
	}
	return receipt, nil
}

func validateSource(label string, source []byte) error {
	if len(source) == 0 || len(source) > maxSourceBytes || !utf8.Valid(source) {
		return fmt.Errorf("%s must be non-empty UTF-8 and at most %d bytes", label, maxSourceBytes)
	}
	return nil
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type environment struct {
	Ready         bool     `json:"ready"`
	Toolchain     string   `json:"lean_toolchain"`
	MathlibCommit string   `json:"mathlib_commit"`
	Workspace     string   `json:"workspace"`
	Lean          string   `json:"lean"`
	LeanChecker   string   `json:"leanchecker"`
	LeanPath      []string `json:"lean_path"`
}

func (v *Verifier) environment(ctx context.Context) (environment, error) {
	var env environment
	var stdout, stderr limitedOutput
	cmd := exec.CommandContext(ctx, v.resourceCommand, "profile", "inspect", "--json")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return env, fmt.Errorf("inspect Mathlib profile: %w: %s", err, stderr.String())
	}
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		return env, fmt.Errorf("decode Mathlib profile: %w", err)
	}
	commit, err := hex.DecodeString(env.MathlibCommit)
	if !env.Ready || env.Toolchain == "" || err != nil || len(commit) != 20 {
		return env, errors.New("pinned Mathlib profile is not ready")
	}
	for _, file := range []string{env.Workspace, env.Lean, env.LeanChecker} {
		if !filepath.IsAbs(file) {
			return env, errors.New("Mathlib profile did not provide absolute worker paths")
		}
	}
	return env, nil
}

func allowedAxioms(output string) ([]string, error) {
	const theorem = "'MathResearchAudit.result'"
	var found bool
	var axioms []string
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasSuffix(line, theorem+" does not depend on any axioms"):
			if found {
				return nil, errors.New("ambiguous axiom audit")
			}
			found = true
		case strings.Contains(line, theorem+" depends on axioms:"):
			if found {
				return nil, errors.New("ambiguous axiom audit")
			}
			found = true
			_, list, _ := strings.Cut(line, " depends on axioms: ")
			if len(list) < 3 || list[0] != '[' || list[len(list)-1] != ']' {
				return nil, errors.New("unrecognized axiom audit")
			}
			for _, axiom := range strings.Split(list[1:len(list)-1], ",") {
				axiom = strings.TrimSpace(axiom)
				switch axiom {
				case "propext", "Classical.choice", "Quot.sound":
					axioms = append(axioms, axiom)
				default:
					return nil, fmt.Errorf("disallowed axiom %q", axiom)
				}
			}
		}
	}
	if !found {
		return nil, errors.New("axiom audit missing")
	}
	sort.Strings(axioms)
	return append([]string{}, axioms...), nil
}
