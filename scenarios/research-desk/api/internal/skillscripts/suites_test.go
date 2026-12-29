package skillscripts

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Report completed cases while Lean proof suites run so the outer runner
// can distinguish progress from a stalled subprocess.
type caseOutput struct{ t *testing.T }

func (w caseOutput) Write(p []byte) (int, error) {
	w.t.Logf("%s", p)
	return len(p), nil
}

// The research skills' scripts are what agents run when every service is
// down, so their own test suites are part of this scenario's gate: a script
// suite nobody runs stops describing the script.
func TestSkillScriptSuitesPass(t *testing.T) {
	suites, err := filepath.Glob(filepath.Join(skillsDir, "*", "scripts", "test_*.py"))
	if err != nil {
		t.Fatal(err)
	}
	if len(suites) == 0 {
		t.Fatalf("no skill script suites under %s", skillsDir)
	}
	for _, suite := range suites {
		t.Run(filepath.Base(filepath.Dir(filepath.Dir(suite)))+"/"+filepath.Base(suite), func(t *testing.T) {
			t.Parallel()
			timeout := 2 * time.Minute
			// Each proof suite launches many independent Lean processes. Keep
			// per-proof verification intact while bounding their aggregate time.
			proofSuite := false
			switch filepath.Base(suite) {
			case "test_supervision.py", "test_model.py", "test_model_verify.py", "test_supervision_verify.py":
				proofSuite = true
				timeout = 8 * time.Minute
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			cmd := exec.CommandContext(ctx, "python3", "-I", filepath.Base(suite))
			cmd.Dir = filepath.Dir(suite)
			if proofSuite {
				// Avoid multiplying host-wide Lean parallelism by parallel suites.
				cmd.Env = append(cmd.Environ(), "LEAN_NUM_THREADS=2")
				cmd.Args = append(cmd.Args, "-v")
				cmd.Stdout = caseOutput{t}
				cmd.Stderr = cmd.Stdout
				if err := cmd.Run(); err != nil {
					t.Fatalf("%s failed: %v", suite, err)
				}
				return
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s failed: %v\n%s", suite, err, out)
			}
		})
	}
}
