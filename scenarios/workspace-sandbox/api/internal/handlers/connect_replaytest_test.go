package handlers

import (
	"testing"

	"workspace-sandbox/internal/replaytest"
	"workspace-sandbox/internal/types"
)

func TestReplayExecutionOnlyCountsExplicitAssertionFailuresAsRed(t *testing.T) {
	cases := []struct {
		name     string
		exit     int
		timedOut bool
		stdout   string
		stderr   string
		want     replaytest.Outcome
	}{
		{name: "pass", exit: 0, stdout: `BOUNTY_RESULT:{"total":1,"passed":1,"failed":0,"tests":[{"status":"pass"}]}`, want: replaytest.Passed},
		{name: "node assertion", exit: 1, stdout: `BOUNTY_RESULT:{"total":1,"passed":0,"failed":1,"tests":[{"status":"fail","errorName":"AssertionError"}]}`, want: replaytest.AssertionFailed},
		{name: "generic test error", exit: 1, stdout: `BOUNTY_RESULT:{"total":1,"passed":0,"failed":1,"tests":[{"status":"fail","errorName":"Error"}]}`, want: replaytest.InfrastructureFailed},
		{name: "module loader failure", exit: 1, stderr: "Error: Cannot find module 'fixture'", want: replaytest.InfrastructureFailed},
		{name: "timeout", exit: 124, timedOut: true, stdout: `BOUNTY_RESULT:{"total":1,"passed":0,"failed":1,"tests":[{"status":"fail","errorName":"AssertionError"}]}`, want: replaytest.InfrastructureFailed},
		{name: "python pass", exit: 0, stdout: "RESULT 5/5 qualification assertions passed", want: replaytest.Passed},
		{name: "python expected red", exit: 1, stdout: "FAIL one\nRESULT 4/5 qualification assertions passed", want: replaytest.AssertionFailed},
		{name: "python syntax error", exit: 1, stderr: "SyntaxError: invalid syntax", want: replaytest.InfrastructureFailed},
		{name: "python incomplete summary", exit: 0, stdout: "RESULT 4/5 qualification assertions passed", want: replaytest.InfrastructureFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyReplayExecution(tc.exit, tc.timedOut, tc.stdout, tc.stderr); got != tc.want {
				t.Fatalf("classification=%s want %s", got, tc.want)
			}
		})
	}
}

func TestReplayEvaluatorCommandPinsPythonInterpreterAndKeepsNodeHarness(t *testing.T) {
	python := replaytest.Toolchain{PythonBinary: "/owner/python3", PythonBinaryHash: "python-digest"}
	command, args, env, files, err := replayEvaluatorCommand(python, "acceptance.py", "evaluator/acceptance.py", "tools")
	if err != nil {
		t.Fatal(err)
	}
	if command != "/opt/f9-replay-toolchain/python3" || len(args) != 2 || args[0] != "/workspace/evaluator/acceptance.py" || args[1] != "/workspace" || env["PYTHONDONTWRITEBYTECODE"] != "1" || env["PYTHONNOUSERSITE"] != "1" || len(env) != 2 {
		t.Fatalf("Python command=%q args=%v env=%v", command, args, env)
	}
	if len(files) != 1 || files[0] != (types.PolicyFile{Source: "/owner/python3", Target: command, SHA256: "python-digest"}) {
		t.Fatalf("Python interpreter is not content pinned: %+v", files)
	}

	node := replaytest.Toolchain{EsbuildAPI: "/owner/esbuild.js", EsbuildAPIHash: "api-digest", EsbuildBinary: "/owner/esbuild", EsbuildBinaryHash: "binary-digest"}
	command, args, env, files, err = replayEvaluatorCommand(node, "acceptance.cjs", "evaluator/acceptance.cjs", "tools")
	if err != nil {
		t.Fatal(err)
	}
	if command != "node" || len(args) != 1 || len(files) != 2 || env["REPLAY_SOURCE"] != "/workspace" || env["REPLAY_KIT"] != "/workspace/tools" {
		t.Fatalf("Node command=%q args=%v env=%v files=%v", command, args, env, files)
	}
	if _, _, _, _, err := replayEvaluatorCommand(replaytest.Toolchain{}, "acceptance.py", "evaluator/acceptance.py", "tools"); err == nil {
		t.Fatal("Python evaluator was accepted without a pinned interpreter")
	}
}
