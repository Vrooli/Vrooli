package orchestration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/domain"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
)

type researchApproverStub struct {
	request  ResearchDispatchRequest
	response ResearchDispatchApproval
	err      error
	calls    int
}

func (s *researchApproverStub) CheckResearchDispatch(_ context.Context, request ResearchDispatchRequest) (ResearchDispatchApproval, error) {
	s.request = request
	s.calls++
	return s.response, s.err
}

func researchDispatchFixture(t *testing.T) (ResearchDispatchConfig, ResearchDispatchRequest, identity.Principal, *researchApproverStub, func() time.Time) {
	t.Helper()
	cfg := ResearchDispatchConfig{ResearchHome: t.TempDir(), ProjectRoot: t.TempDir(), ProfileKey: "research-desk/commission-manager"}
	request := ResearchDispatchRequest{CommissionID: "commission-1", Revision: strings.Repeat("ab", 32)}
	principal := identity.Principal{
		Kind: identity.ActorService, Subject: researchDispatchSubject, Source: identity.SourceScenarioAuthenticator,
		Audience: researchDispatchAudience, Scopes: []string{"agent-manager:write"}, Verified: true,
	}
	now := time.Date(2026, 12, 7, 11, 10, 0, 0, time.UTC)
	principal.ExpiresAt = now.Add(time.Hour)
	approval := ResearchDispatchApproval{
		ResearchDispatchRequest: request, ManagerRuntime: "agent-manager", Operation: "research.launch", Target: "research-desk:commission/commission-1",
		Source:    identity.SourceAgentProvenance,
		ActorKind: identity.ActorAgent, ActorID: uuid.NewString(), OwnerSubject: "verified-operator", GrantID: uuid.NewString(),
		CheckedAt: now.Add(-time.Second), ExpiresAt: now.Add(time.Minute), Stance: "Read the exact owner scope.",
		Kernel: "Work the plan in " + filepath.Join(cfg.ResearchHome, "cohorts", request.CommissionID, "README.md") + ": verify the release.",
	}
	contractBytes := []byte("{\"target\":\"exact source contract\"}\n ")
	approval.AdmissionContracts = []ResearchDispatchContractSnapshot{{ContractID: "research:topic:workstream", JSONSnapshotBase64: base64.StdEncoding.EncodeToString(contractBytes), SHA256: fmt.Sprintf("%x", sha256.Sum256(contractBytes))}}
	return cfg, request, principal, &researchApproverStub{response: approval}, func() time.Time { return now }
}

func TestResearchDispatchBuilderBindsFixedOwnerInputsWithoutCreatingRun(t *testing.T) {
	cfg, request, principal, approver, now := researchDispatchFixture(t)
	ctx := identity.WithPrincipal(t.Context(), principal)
	out, err := cfg.Prepare(ctx, request, approver, now)
	if err != nil {
		t.Fatal(err)
	}
	if approver.calls != 1 || approver.request != request || !reflect.DeepEqual(out.Approval, approver.response) {
		t.Fatalf("builder lost exact owner approval: request=%+v approval=%+v", approver.request, out.Approval)
	}
	if out.Run.AgentProfileID != nil ||
		out.Run.ExecutionMode != domain.ExecutionModeInteractive || out.Run.PreferredRunner != string(domain.RunnerTypeCodex) ||
		out.Run.CharterPath != filepath.Join(cfg.ResearchHome, "cohorts", request.CommissionID, "README.md") ||
		out.Run.Until != approver.response.Kernel || !strings.HasPrefix(out.Run.Prompt, approver.response.Stance) ||
		out.Task.ProjectRoot != cfg.ProjectRoot || out.Run.IdempotencyKey != "research-desk/commission/"+request.CommissionID {
		t.Fatalf("builder allowed unexpected execution inputs: task=%+v run=%+v", out.Task, out.Run)
	}
	if len(out.Run.AdmissionContracts) != 1 || !bytes.Equal(out.Run.AdmissionContracts[0].JSONSnapshot, []byte("{\"target\":\"exact source contract\"}\n ")) {
		t.Fatalf("callback contract bytes changed before admission: %+v", out.Run.AdmissionContracts)
	}
	if out.Run.OwnerToken != "" || out.Run.RunIdentityToken != "" || out.Run.OwnerSubject != "" ||
		len(out.Run.OwnerScopes) != 0 || out.Run.TaskID != uuid.Nil || out.Task.ID != uuid.Nil {
		t.Fatalf("construction minted credentials or identities: task=%+v run=%+v", out.Task, out.Run)
	}

	approver.response.ActorKind = identity.ActorHuman
	approver.response.Source = identity.SourceScenarioAuthenticator
	approver.response.ActorID = approver.response.OwnerSubject
	approver.response.GrantID = ""
	if _, err := cfg.Prepare(ctx, request, approver, now); err != nil {
		t.Fatalf("verified human callback should not require an agent grant: %v", err)
	}
}

func TestResearchDispatchBuilderRefusesBeforeCallingOwnerForInvalidIntents(t *testing.T) {
	for _, name := range []string{"different verified service", "unverified service", "missing write scope", "wrong audience", "expired service", "invalid commission", "invalid revision"} {
		t.Run(name, func(t *testing.T) {
			cfg, request, principal, approver, now := researchDispatchFixture(t)
			switch name {
			case "different verified service":
				principal.Subject = "foreign-service"
			case "unverified service":
				principal.Verified = false
			case "missing write scope":
				principal.Scopes = []string{"agent-manager:read"}
			case "wrong audience":
				principal.Audience = "scenario-authenticator:web-console"
			case "expired service":
				principal.ExpiresAt = now()
			case "invalid commission":
				request.CommissionID = "../other"
			case "invalid revision":
				request.Revision = "deadbeef"
			}
			if _, err := cfg.Prepare(identity.WithPrincipal(t.Context(), principal), request, approver, now); err == nil || approver.calls != 0 {
				t.Fatalf("invalid request reached the owner callback: calls=%d err=%v", approver.calls, err)
			}
		})
	}
}

func TestResearchDispatchBuilderRejectsInvalidCurrentOwnerResponse(t *testing.T) {
	for _, name := range []string{"changed revision", "foreign commission", "wrong runtime", "foreign target", "wrong operation", "expired", "stale", "revoked at owner", "unknown local actor", "agent missing grant", "human impersonation", "foreign charter", "oversized kernel"} {
		t.Run(name, func(t *testing.T) {
			cfg, request, principal, approver, now := researchDispatchFixture(t)
			switch name {
			case "changed revision":
				approver.response.Revision = strings.Repeat("aa", 32)
			case "foreign commission":
				approver.response.CommissionID = "commission-2"
			case "wrong runtime":
				approver.response.ManagerRuntime = "web-console"
			case "foreign target":
				approver.response.Target = "research-desk:commission/*"
			case "wrong operation":
				approver.response.Operation = "research.control"
			case "expired":
				approver.response.ExpiresAt = now()
			case "stale":
				approver.response.CheckedAt = now().Add(-2 * time.Minute)
			case "revoked at owner":
				approver.err = errors.New("grant revoked during owner recheck")
			case "unknown local actor":
				approver.response.ActorKind = identity.ActorUnknown
			case "agent missing grant":
				approver.response.GrantID = ""
			case "human impersonation":
				approver.response.ActorKind = identity.ActorHuman
				approver.response.GrantID = ""
			case "foreign charter":
				approver.response.Kernel = strings.Replace(approver.response.Kernel, "README.md:", "README.md-other:", 1)
			case "oversized kernel":
				approver.response.Kernel += strings.Repeat("字", 600)
			}
			out, err := cfg.Prepare(identity.WithPrincipal(t.Context(), principal), request, approver, now)
			if err == nil || approver.calls != 1 || out.Run.AgentProfileID != nil || out.Run.IdempotencyKey != "" {
				t.Fatalf("invalid approval produced a launch plan: out=%+v calls=%d err=%v", out, approver.calls, err)
			}
		})
	}
}

func TestResearchDispatchRequiresPacketWindowForOpenCode(t *testing.T) {
	cfg, request, principal, approver, now := researchDispatchFixture(t)
	cfg.Runner = "opencode"
	cfg.ProfileKey += "-opencode"
	request.Runner = cfg.Runner
	approver.response.ResearchDispatchRequest = request
	for _, hours := range []int{-1, 0, 1, 72, 73} {
		approver.response.AllowanceHours = hours
		_, err := cfg.Prepare(identity.WithPrincipal(t.Context(), principal), request, approver, now)
		if (err == nil) != (hours >= 1 && hours <= 72) {
			t.Fatalf("hours %d: %v", hours, err)
		}
	}
}
