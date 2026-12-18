//go:build linux

package orchestration

import (
	"agent-manager/internal/domain"
	"agent-manager/internal/identity"
	"context"
	"github.com/vrooli/cli-core/cliutil"
	"os/exec"
	"testing"
)

func TestNativeAuthorizationRequiresExactLeaseAndBaseline(t *testing.T) {
	o, ctx, owner, run, token := newCredentialPairFixture(t)
	run.ExecutionMode = domain.ExecutionModeInteractive
	run.RunnerPID = 0
	run.HarnessSessionID = ""
	run.HarnessKind = ""
	run.WebConsoleSessionID = "console"
	run.SessionID = "thread"
	run.ResolvedConfig.Admission = &domain.RunAdmission{FrozenIdentityScopes: &run.OwnerScopes}
	claims, err := identity.VerifyToken(token, []byte(pairTestSecret))
	if err != nil {
		t.Fatal(err)
	}
	claims.Meta = map[string]string{"web_console_session_id": run.WebConsoleSessionID}
	token, err = identity.GenerateToken(claims, []byte(pairTestSecret))
	if err != nil {
		t.Fatal(err)
	}
	run.IdentityTokenHash = identity.HashToken(token)
	if err := o.runs.Update(ctx, run); err != nil {
		t.Fatal(err)
	}
	proc := exec.CommandContext(t.Context(), "sleep", "60")
	proc.Env = []string{"VROOLI_AGENT_IDENTITY_TOKEN=" + token}
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { proc.Process.Kill(); proc.Wait() }()
	binding, err := cliutil.ObserveProcessBinding(proc.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	kind := "unknown"
	o.sessionBindingProofReader = SessionBindingProofReaderFunc(func(_ context.Context, r SessionBindingRequest) (SessionBindingProof, error) {
		return SessionBindingProof{ProofVersion: sessionBindingProofVersion, RunID: run.ID.String(), HarnessSessionID: r.HarnessSessionID, LeaseSessionID: r.HarnessSessionID, HarnessKind: "codex", OwnerKind: kind, Binding: binding}, nil
	})
	g, err := o.RequestAuthorization(ctx, AuthorizationRequest{RunID: run.ID, PID: binding.PID, HarnessKind: "codex", HarnessSession: "lease", Policy: "swarm-bookkeeping", Targets: []string{"swarm-manager:backlog/execute/obsolete"}, DurationSeconds: 3600})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = o.ApproveAuthorization(owner, g.ID); err == nil {
		t.Fatal("accepted unknown lease")
	}
	kind = "agent-manager-run"
	wrong := *run
	wrong.IdentityTokenHash = identity.HashToken("wrong")
	if nativeGrantProcess(&wrong, g) {
		t.Fatal("accepted a different baseline")
	}
	if _, err = o.ApproveAuthorization(owner, g.ID); err != nil {
		t.Fatal(err)
	}
	pair, err := o.ResolveAuthorizationCredentials(ctx, binding.PID, token)
	if err != nil || pair.OperationToken == "" {
		t.Fatalf("broker error %v refusal %s", err, pair.OperationRefusal)
	}
	result, err := o.VerifyIdentityPair(ctx, token, pair.OperationToken)
	if err != nil || !result.Valid {
		t.Fatalf("pair rejected %v %v", err, result.Error)
	}
}
