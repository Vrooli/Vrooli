package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"agent-manager/internal/domain"
	runidentity "agent-manager/internal/identity"
	"agent-manager/internal/orchestration"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	coreidentity "github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type verificationServiceFake struct {
	runID uuid.UUID
	refs  []orchestration.ArtifactVerificationRef
	out   []orchestration.ArtifactVerificationResult
	err   error
}

func (f *verificationServiceFake) VerifyRunArtifacts(_ context.Context, runID uuid.UUID, refs []orchestration.ArtifactVerificationRef) ([]orchestration.ArtifactVerificationResult, error) {
	f.runID = runID
	f.refs = refs
	return f.out, f.err
}

func (f *verificationServiceFake) StoreRunArtifact(_ context.Context, runID uuid.UUID, input orchestration.StoreRunArtifactInput) (*orchestration.StoredRunArtifact, error) {
	f.runID = runID
	h := sha256.Sum256(input.Content)
	return &orchestration.StoredRunArtifact{ArtifactID: uuid.New(), SHA256: hex.EncodeToString(h[:]), ContentSize: int64(len(input.Content))}, f.err
}

type artifactIdentityFake struct {
	result *orchestration.IdentityVerifyResult
}

func (f artifactIdentityFake) VerifyIdentityToken(context.Context, string) (*orchestration.IdentityVerifyResult, error) {
	return f.result, nil
}

func TestVerifyRunArtifactsConnectMapsExactRefsAndKeepsResponseMetadataNarrow(t *testing.T) {
	runID, artifactID := uuid.New(), uuid.New()
	fake := &verificationServiceFake{out: []orchestration.ArtifactVerificationResult{{
		ArtifactID: artifactID, Status: orchestration.ArtifactVerificationMismatch,
		ActualSHA256: strings.Repeat("a", 64), ContentSize: 19,
	}}}
	h := NewAgentManagerConnectHandler(&Handler{svc: orchestration.HandlerServices{RunArtifactService: fake}})
	req := connect.NewRequest(&apipb.VerifyRunArtifactsRequest{
		RunId:     runID.String(),
		Artifacts: []*apipb.ArtifactChecksumRef{{ArtifactId: artifactID.String(), Sha256: strings.Repeat("b", 64)}},
	})
	response, err := h.VerifyRunArtifacts(t.Context(), req)
	if err != nil {
		t.Fatalf("VerifyRunArtifacts: %v", err)
	}
	if fake.runID != runID || len(fake.refs) != 1 || fake.refs[0].ArtifactID != artifactID {
		t.Fatalf("service request run=%s refs=%+v", fake.runID, fake.refs)
	}
	if len(response.Msg.GetResults()) != 1 {
		t.Fatalf("response=%+v", response.Msg)
	}
	result := response.Msg.GetResults()[0]
	if result.GetStatus() != apipb.ArtifactVerificationStatus_ARTIFACT_VERIFICATION_STATUS_MISMATCH || result.GetActualSha256() != strings.Repeat("a", 64) || result.GetContentSize() != 19 {
		t.Fatalf("result=%+v", result)
	}
	encoded, err := protojson.Marshal(response.Msg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "storage_path") || strings.Contains(string(encoded), "storagePath") || strings.Contains(string(encoded), "content\"") {
		t.Fatalf("response leaked path or bytes: %s", encoded)
	}
}

func TestStoreRunArtifactDerivesRunFromVerifiedOrdinaryIdentityAndReturnsOnlyIntegrityFacts(t *testing.T) {
	runID := uuid.New()
	service := &verificationServiceFake{}
	h := NewAgentManagerConnectHandler(&Handler{svc: orchestration.HandlerServices{
		RunArtifactService: service,
		IdentityService:    artifactIdentityFake{result: &orchestration.IdentityVerifyResult{Valid: true, Claims: &runidentity.Claims{RunID: runID}}},
	}})
	req := connect.NewRequest(&apipb.StoreRunArtifactRequest{Type: "validation", Name: "result.json", Content: []byte("exact bytes\x00")})
	req.Header().Set(cliutil.HeaderAgentIdentityToken, "verified-token")
	ctx := coreidentity.WithPrincipal(t.Context(), coreidentity.Principal{Kind: coreidentity.ActorAgent, Subject: runID.String(), Verified: true})
	ctx = provenance.NewContext(ctx, provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: runID.String()})
	response, err := h.StoreRunArtifact(ctx, req)
	if err != nil {
		t.Fatalf("StoreRunArtifact: %v", err)
	}
	want := sha256.Sum256(req.Msg.GetContent())
	if service.runID != runID || response.Msg.GetSha256() != hex.EncodeToString(want[:]) || response.Msg.GetContentSize() != int64(len(req.Msg.GetContent())) {
		t.Fatalf("derived run=%s response=%+v", service.runID, response.Msg)
	}
	encoded, err := protojson.Marshal(response.Msg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "exact bytes") || strings.Contains(string(encoded), "storage_path") || strings.Contains(string(encoded), "metadata") {
		t.Fatalf("response leaked private artifact details: %s", encoded)
	}
}

func TestStoreRunArtifactRejectsHumanAndMismatchedPrincipalOrProvenance(t *testing.T) {
	runID, otherID := uuid.New(), uuid.New()
	for _, tc := range []struct {
		name       string
		kind       coreidentity.ActorKind
		subject    string
		provenance string
	}{
		{name: "human principal", kind: coreidentity.ActorHuman, subject: runID.String(), provenance: runID.String()},
		{name: "principal subject mismatch", kind: coreidentity.ActorAgent, subject: otherID.String(), provenance: runID.String()},
		{name: "provenance run mismatch", kind: coreidentity.ActorAgent, subject: runID.String(), provenance: otherID.String()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &verificationServiceFake{}
			h := NewAgentManagerConnectHandler(&Handler{svc: orchestration.HandlerServices{
				RunArtifactService: service,
				IdentityService:    artifactIdentityFake{result: &orchestration.IdentityVerifyResult{Valid: true, Claims: &runidentity.Claims{RunID: runID}}},
			}})
			req := connect.NewRequest(&apipb.StoreRunArtifactRequest{Type: "log", Name: "run.log", Content: []byte("x")})
			req.Header().Set(cliutil.HeaderAgentIdentityToken, "verified-token")
			ctx := coreidentity.WithPrincipal(t.Context(), coreidentity.Principal{Kind: tc.kind, Subject: tc.subject, Verified: true})
			ctx = provenance.NewContext(ctx, provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: tc.provenance})
			_, err := h.StoreRunArtifact(ctx, req)
			if connect.CodeOf(err) != connect.CodePermissionDenied || service.runID != uuid.Nil {
				t.Fatalf("error=%v code=%v owner_run=%s", err, connect.CodeOf(err), service.runID)
			}
		})
	}
}

func TestStoreRunArtifactRequiresCurrentOrdinaryRunIdentity(t *testing.T) {
	for _, tc := range []struct {
		name   string
		token  string
		result *orchestration.IdentityVerifyResult
	}{
		{name: "anonymous"},
		{name: "expired or revoked token", token: "token", result: &orchestration.IdentityVerifyResult{Valid: false}},
		{name: "missing run claim", token: "token", result: &orchestration.IdentityVerifyResult{Valid: true, Claims: &runidentity.Claims{}}},
		{name: "non-run credential", token: "token", result: &orchestration.IdentityVerifyResult{Valid: true, Claims: &runidentity.Claims{RunID: uuid.New(), Purpose: "dispatcher"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &verificationServiceFake{}
			h := NewAgentManagerConnectHandler(&Handler{svc: orchestration.HandlerServices{
				RunArtifactService: service,
				IdentityService:    artifactIdentityFake{result: tc.result},
			}})
			req := connect.NewRequest(&apipb.StoreRunArtifactRequest{Type: "log", Name: "run.log", Content: []byte("x")})
			if tc.token != "" {
				req.Header().Set(cliutil.HeaderAgentIdentityToken, tc.token)
			}
			_, err := h.StoreRunArtifact(t.Context(), req)
			if connect.CodeOf(err) != connect.CodeUnauthenticated {
				t.Fatalf("error=%v code=%v", err, connect.CodeOf(err))
			}
			if service.runID != uuid.Nil {
				t.Fatalf("unverified caller reached storage owner: %s", service.runID)
			}
		})
	}
}

func TestStoreRunArtifactProtoHasNoCallerRunIDOrPrivateResponseFields(t *testing.T) {
	requestFields := (&apipb.StoreRunArtifactRequest{}).ProtoReflect().Descriptor().Fields()
	if requestFields.ByName("run_id") != nil || requestFields.ByName("artifact_id") != nil {
		t.Fatal("store request must not allow caller-selected run or artifact IDs")
	}
	responseFields := (&apipb.StoreRunArtifactResponse{}).ProtoReflect().Descriptor().Fields()
	for _, forbidden := range []string{"run_id", "name", "type", "content", "storage_path", "metadata"} {
		if responseFields.ByName(protoreflect.Name(forbidden)) != nil {
			t.Fatalf("store response exposes forbidden field %q", forbidden)
		}
	}
	for _, expected := range []string{"artifact_id", "sha256", "content_size"} {
		if responseFields.ByName(protoreflect.Name(expected)) == nil {
			t.Fatalf("store response missing field %q", expected)
		}
	}
}

func TestVerifyRunArtifactsRequiresCanonicalRunIdentityAndFailsClosed(t *testing.T) {
	fake := &verificationServiceFake{err: domain.NewNotFoundError("Run", uuid.Nil)}
	h := NewAgentManagerConnectHandler(&Handler{svc: orchestration.HandlerServices{RunArtifactService: fake}})
	badRunID := strings.ToUpper(uuid.NewString())
	_, err := h.VerifyRunArtifacts(t.Context(), connect.NewRequest(&apipb.VerifyRunArtifactsRequest{
		RunId:     badRunID,
		Artifacts: []*apipb.ArtifactChecksumRef{{ArtifactId: uuid.NewString(), Sha256: strings.Repeat("c", 64)}},
	}))
	if err == nil {
		t.Fatalf("run %q accepted", badRunID)
	}
	if fake.runID != uuid.Nil {
		t.Fatalf("noncanonical run reached owner service: %s", fake.runID)
	}
	_, err = h.VerifyRunArtifacts(t.Context(), connect.NewRequest(&apipb.VerifyRunArtifactsRequest{
		RunId:     uuid.NewString(),
		Artifacts: []*apipb.ArtifactChecksumRef{{ArtifactId: uuid.NewString(), Sha256: strings.Repeat("c", 64)}},
	}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("missing run error=%v code=%v", err, connect.CodeOf(err))
	}
}

func TestVerifyRunArtifactsProtoExposesOnlyVerificationEvidence(t *testing.T) {
	fields := (&apipb.ArtifactVerificationResult{}).ProtoReflect().Descriptor().Fields()
	for _, forbidden := range []string{"storage_path", "content", "metadata"} {
		if fields.ByName(protoreflect.Name(forbidden)) != nil {
			t.Fatalf("verification result exposes forbidden field %q", forbidden)
		}
	}
	for _, expected := range []string{"artifact_id", "status", "reason", "actual_sha256", "content_size"} {
		if fields.ByName(protoreflect.Name(expected)) == nil {
			t.Fatalf("verification result missing field %q", expected)
		}
	}
}
