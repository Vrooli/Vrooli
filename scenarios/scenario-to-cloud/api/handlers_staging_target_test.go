package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"scenario-to-cloud/authz"
	"scenario-to-cloud/computemanager"
	"scenario-to-cloud/domain"
	"scenario-to-cloud/identity"
	"scenario-to-cloud/reach/bridge"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	actor "github.com/vrooli/api-core/identity"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	releasesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases/releasesv1connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Exercise the real Connect client and both independent owner checks without
// opening a listener or resolving a live service.
type stagingTransport struct {
	endpoint http.Handler
	proof    stagingCaller
}

func (s stagingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "127.0.0.1:4444" || r.URL.Path != releasesconnect.ReleasesServiceResolveStagingTargetProcedure {
		return nil, errors.New("unexpected inventory request")
	}
	if !s.proof.onlyProof(r) {
		return nil, errors.New("staging request did not use the operator's exact proof")
	}
	w := httptest.NewRecorder()
	s.endpoint.ServeHTTP(w, r)
	return w.Result(), nil
}

type stagingOwnerFixture struct {
	releasesconnect.UnimplementedReleasesServiceHandler
	proof    stagingCaller
	server   *instancev1.Instance
	reads    int
	checks   int
	change   string
	manifest json.RawMessage
}

func (s *stagingOwnerFixture) ResolveStagingTarget(_ context.Context, req *connect.Request[releasesv1.ResolveStagingTargetRequest]) (*connect.Response[releasesv1.ResolveStagingTargetResponse], error) {
	s.reads++
	want := &releasesv1.ResolveStagingTargetRequest{OperationId: "release-op", InstanceId: "rental", TargetId: "machine:node", ManifestSha256: fmt.Sprintf("sha256:%x", sha256.Sum256(s.manifest)), CandidateReleaseDigest: "candidate", CandidateSourceRevision: "revision", BundleSha256: "bundle"}
	if !proto.Equal(want, req.Msg) || s.change == "owner refusal" {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("private"))
	}
	reply := &releasesv1.ResolveStagingTargetResponse{OperationId: req.Msg.OperationId, Instance: proto.CloneOf(s.server)}
	if s.reads == 2 {
		switch s.change {
		case "operation":
			reply.OperationId = "different"
		case "instance":
			reply.Instance.Id = "different"
		case "server":
			reply.Instance.ProviderInstanceId = "different"
		case "machine":
			reply.Instance.BridgeMachineId = "different"
		case "expired":
			reply.Instance.ExpiresAt = timestamppb.New(time.Now().Add(-time.Minute))
		}
	}
	return connect.NewResponse(reply), nil
}

func (s *stagingOwnerFixture) ReadBinding(_ context.Context, machine string) (bridge.BindingSnapshot, error) {
	s.checks++
	return bridge.BindingSnapshot{Ready: true, Active: machine == "node" && s.change != "inactive", ExclusiveIP: "192.0.2.5", EnrollmentGeneration: 3, CurrentNodeID: "current", SSHHostKey: "SHA256:+xnpm5VjUOcN6iaLLxLwQNy49Q7ufxeCSeZthq5WvBw"}, nil
}

func (s *stagingOwnerFixture) handler(t *testing.T, check func(identity.TargetRef, error)) http.Handler {
	t.Helper()
	client := computemanager.NewWithResolver(&http.Client{}, func(context.Context) (string, error) {
		t.Error("attempted private inventory fallback")
		return "", errors.New("no personal inventory")
	})
	client.Bindings = s
	service := &Server{computeManager: client, resolveStagingOwner: func(_ context.Context, name string) (string, error) {
		if name != "deployment-manager" {
			return "", errors.New("wrong owner")
		}
		if s.change == "remote" {
			return "http://192.0.2.12:4444", nil
		}
		return "http://127.0.0.1:4444", nil
	}}
	cfg := s.proof.config()
	boundary, err := authz.New(authz.Config{Authn: cfg, Mode: authz.ModePersonalLocal, BindLoopback: true, AllowedHosts: []string{"127.0.0.1"}, Policy: authz.NewStaticPolicy(authz.PolicyDocument{})}, authz.TargetResolverFunc(func(context.Context, string) (authz.Target, bool, error) { return authz.Target{}, false, nil }))
	if err != nil {
		t.Fatal(err)
	}
	service.authz = boundary
	routes := mux.NewRouter()
	routes.Use(boundary.Middleware)
	routes.HandleFunc("/api/v1/deployments", func(w http.ResponseWriter, r *http.Request) {
		manifest := domain.CloudManifest{Environment: "staging", Scenario: domain.ManifestScenario{ID: "web-console"}, Edge: domain.ManifestEdge{Domain: "staging.vrooli.com"}, Target: domain.ManifestTarget{Type: "vps", VPS: &domain.ManifestVPS{ComputeManagerInstanceID: "rental"}}}
		s.manifest, _ = json.Marshal(manifest)
		req := domain.CreateDeploymentRequest{StagingOperationID: "release-op", StagingTargetID: "machine:node", CandidateReleaseDigest: "candidate", CandidateSourceRevision: "revision", BundleSHA256: "bundle", Manifest: s.manifest}
		if s.change == "partial" {
			req.StagingTargetID = ""
		}
		check(service.deploymentTarget(r, req, manifest))
		w.WriteHeader(http.StatusNoContent)
	}).Methods(http.MethodPost)
	return authn.Middleware(cfg)(routes)
}

func TestManagedStagingVerifiesTheOwnerOnBothSidesOfBridge(t *testing.T) {
	for _, tc := range []struct {
		change        string
		reads, checks int
	}{
		{"active", 2, 1}, {"tunnel", 2, 1}, {"native", 2, 1}, {"unscoped", 0, 0}, {"mixed", 0, 0}, {"owner refusal", 1, 0}, {"partial", 0, 0}, {"remote", 0, 0}, {"forged", 0, 0},
		{"inactive", 1, 1}, {"operation", 2, 1}, {"instance", 2, 1}, {"server", 2, 1}, {"machine", 2, 1}, {"expired", 2, 1},
	} {
		t.Run(tc.change, func(t *testing.T) {
			owner := &stagingOwnerFixture{change: tc.change, proof: stagingOperator(tc.change), server: &instancev1.Instance{Id: "rental", Provider: "hetzner", ProviderInstanceId: "server", Address: "192.0.2.5", BridgeMachineId: "node", State: instancev1.InstanceState_INSTANCE_STATE_RUNNING, ExpiresAt: timestamppb.New(time.Now().Add(time.Hour))}}
			_, endpoint := releasesconnect.NewReleasesServiceHandler(owner)
			previous := http.DefaultClient
			http.DefaultClient = &http.Client{Transport: stagingTransport{endpoint, owner.proof}}
			t.Cleanup(func() { http.DefaultClient = previous })
			request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/deployments", nil)
			request.RemoteAddr = "127.0.0.1:9099"
			request.Header.Set(owner.proof.header, owner.proof.value)
			if tc.change == "mixed" {
				request.Header.Set("X-Vrooli-Local-Session", "fixture-session")
			}
			request.Header.Set("Cookie", "private=not-for-dm")
			if tc.change == "forged" {
				request.Header.Set("X-Vrooli-Local-Session", "forged")
			}
			w := httptest.NewRecorder()
			owner.handler(t, func(target identity.TargetRef, err error) { owner.assertResult(t, target, err) }).ServeHTTP(w, request)
			status := http.StatusNoContent
			if tc.change == "forged" {
				status = http.StatusUnauthorized
			}
			if w.Code != status || owner.reads != tc.reads || owner.checks != tc.checks {
				t.Fatalf("status=%d owner reads=%d bridge checks=%d body=%s", w.Code, owner.reads, owner.checks, w.Body.String())
			}
		})
	}
}

func (s *stagingOwnerFixture) assertResult(t *testing.T, target identity.TargetRef, err error) {
	t.Helper()
	switch s.change {
	case "active", "native", "tunnel":
		if err != nil || target.Key() != "machine:node" || target.NodeID != "current" || target.EnrollmentGeneration != 3 {
			t.Fatalf("verified target=%v err=%v", target, err)
		}
	default:
		if err == nil {
			t.Error("unsafe handoff accepted")
		}
	}
}

// Shared providers verify the presented fixture header. The real authn client
// still selects and forwards the proof and enforces the recipient capability.
type stagingCaller struct {
	header, value string
	source        actor.AuthSource
	grant         bool
}

func stagingOperator(mode string) stagingCaller {
	switch mode {
	case "native":
		return stagingCaller{"Authorization", "Bearer native-fixture", actor.SourceScenarioAuthenticator, true}
	case "tunnel", "mixed", "unscoped":
		return stagingCaller{"Cf-Access-Jwt-Assertion", "tunnel-fixture", actor.SourceCloudflareAccess, mode != "unscoped"}
	default:
		return stagingCaller{"X-Vrooli-Local-Session", "fixture-session", actor.SourcePersonalLocal, true}
	}
}

func (p stagingCaller) config() authn.Config {
	if p.source == actor.SourcePersonalLocal {
		return authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken(p.value, authz.Scopes()...)}}
	}
	return authn.Config{Providers: []authn.Provider{p, &FakePrincipalProvider{Anonymous: true}}}
}

func (p stagingCaller) onlyProof(r *http.Request) bool {
	headers := r.Header.Clone()
	if headers.Get(p.header) != p.value {
		return false
	}
	headers.Del(p.header)
	return headers.Get("Authorization") == "" && headers.Get("X-Vrooli-Local-Session") == "" && headers.Get("Cf-Access-Jwt-Assertion") == "" && headers.Get("Cookie") == ""
}

func (p stagingCaller) Source() actor.AuthSource { return p.source }
func (p stagingCaller) VerifyRequest(_ context.Context, r *http.Request) (actor.Principal, error) {
	if r.Header.Get(p.header) != p.value {
		return actor.Principal{}, actor.NewFailure(actor.FailureInvalid, p.source)
	}
	user := actor.Principal{Subject: "operator", CanonicalSubject: "operator", Source: p.source, Kind: actor.ActorHuman, Verified: true, Scopes: authz.Scopes()}
	if p.grant {
		user.Scopes = append(user.Scopes, "deployment-manager:write")
	}
	return user, nil
}
