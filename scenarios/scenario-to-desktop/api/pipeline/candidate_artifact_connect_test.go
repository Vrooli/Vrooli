package pipeline

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
)

func TestMaterializeCandidateArtifactRequiresDeploymentManagerServiceIdentity(t *testing.T) {
	service := NewConnectService(nil)
	call := func(ctx context.Context) error {
		_, err := service.MaterializeCandidateArtifact(ctx, connect.NewRequest(&pipelinev1.MaterializeCandidateArtifactRequest{}))
		return err
	}
	if err := call(context.Background()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("missing identity error = %v, want permission denied", err)
	}
	wrong := identity.Principal{Kind: identity.ActorService, Subject: "other-service", Verified: true, Audience: CandidateArtifactAudience, Scopes: []string{CandidateArtifactWriteCapability}}
	if err := call(identity.WithPrincipal(context.Background(), wrong)); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("wrong service error = %v, want permission denied", err)
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: CandidateArtifactCallerSubject, Verified: true, Audience: CandidateArtifactAudience, Scopes: []string{CandidateArtifactWriteCapability}}
	if err := call(identity.WithPrincipal(context.Background(), agent)); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("agent error = %v, want permission denied", err)
	}
	wrongScope := identity.Principal{Kind: identity.ActorService, Subject: CandidateArtifactCallerSubject, Verified: true, Audience: CandidateArtifactAudience, Scopes: []string{"scenario-to-desktop:write"}}
	if err := call(identity.WithPrincipal(context.Background(), wrongScope)); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("coarse write grant error = %v, want permission denied", err)
	}
	allowed := identity.Principal{Kind: identity.ActorService, Subject: CandidateArtifactCallerSubject, Verified: true, Audience: CandidateArtifactAudience, Scopes: []string{"scenario-to-desktop:candidate-artifacts:write"}}
	wrongAudience := allowed
	wrongAudience.Audience = "scenario-authenticator:default"
	if err := call(identity.WithPrincipal(context.Background(), wrongAudience)); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("wrong audience error = %v, want permission denied", err)
	}
	if err := call(identity.WithPrincipal(context.Background(), allowed)); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("authorized service with unavailable owner error = %v, want unavailable", err)
	}
}
