package contentaccess

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	internal "document-manager/internal/contentaccess"
	"document-manager/internal/intake"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/cli-core/cliutil"
	contentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/contentaccess"
	contentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/contentaccess/contentaccess_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
	_ "modernc.org/sqlite"
)

type fixtureProvider struct{}

func (fixtureProvider) Source() identity.AuthSource { return identity.SourceScenarioAuthenticator }
func (fixtureProvider) VerifyRequest(_ context.Context, req *http.Request) (identity.Principal, error) {
	var subject string
	switch req.Header.Get("Authorization") {
	case "Bearer owner":
		subject = "owner"
	case "Bearer other":
		subject = "other"
	case "":
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, identity.SourceScenarioAuthenticator)
	default:
		return identity.Principal{}, identity.NewFailure(identity.FailureInvalid, identity.SourceScenarioAuthenticator)
	}
	return identity.Principal{Kind: identity.ActorHuman, Subject: subject, Issuer: "fixture", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"document-manager:read", "document-manager:write"}, ExpiresAt: time.Now().Add(time.Hour)}, nil
}

type agentVerifier struct{ documentID string }

func (v *agentVerifier) Verify(token string) (*cliutil.VerifyResult, error) {
	run := "run-1"
	target := "document-manager:document/" + v.documentID
	switch token {
	case "agent":
	case "wrong-run":
		run = "run-2"
	case "wrong-target":
		target = "document-manager:document/other"
	case "no-grant":
	default:
		return &cliutil.VerifyResult{Valid: false}, nil
	}
	expires := time.Now().Add(time.Hour)
	grant := identity.OperationGrant{ID: "fixture", Approver: "owner", Operations: []string{"document.original.read"}, Targets: []string{target}, ExpiresAt: expires}
	raw, _ := json.Marshal(grant)
	meta := map[string]string{"operation_grant": string(raw)}
	if token == "no-grant" {
		meta = nil
	}
	return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: run, Subject: "owner", Scopes: []string{"document-manager:read"}, ExpiresAt: expires.Unix(), Meta: meta}}, nil
}

func TestHTTPContentAccessRequiresOwnerGrant(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "documents.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(intake.Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(internal.Schema()); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	roots := filerouting.New(storage.Paths{DataDir: root})
	service := intake.NewService(intake.NewSQLiteRepository(db), intake.RoutedFileStore{Roots: roots}, nil)
	grants := internal.SQLGrants{DB: db, Now: time.Now}
	h := Handler{Ingest: internal.OwnedIngest{Intake: service, Grants: grants, Now: time.Now}, Content: internal.Service{Documents: internal.IntakeMetadata{Intake: service}, Originals: internal.RoutedOriginals{Directory: func(context.Context) (string, error) { return filepath.Join(root, "documents"), nil }}, Grants: grants, Now: time.Now}}
	_, handler := contentconnect.NewContentAccessServiceHandler(h)
	verifier := &agentVerifier{}
	server := httptest.NewServer(provenance.Middleware(verifier)(authn.Middleware(authn.Config{Providers: []authn.Provider{fixtureProvider{}}})(handler)))
	defer server.Close()
	client := contentconnect.NewContentAccessServiceClient(server.Client(), server.URL)
	input := &contentv1.IngestOwnedRequest{Content: []byte("synthetic evidence"), SourceName: "evidence.txt", GrantExpiresAt: timestamppb.New(time.Now().Add(time.Hour))}
	if _, err = client.IngestOwned(ctx, connect.NewRequest(input)); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("anonymous ingest: %v", err)
	}
	request := connect.NewRequest(input)
	request.Header().Set("Authorization", "Bearer owner")
	created, err := client.IngestOwned(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	verifier.documentID = created.Msg.DocumentId
	agentRead := func(token string) (*connect.Response[contentv1.ReadOriginalResponse], error) {
		req := connect.NewRequest(&contentv1.ReadOriginalRequest{DocumentId: created.Msg.DocumentId})
		req.Header().Set(cliutil.HeaderAgentIdentityToken, token)
		return client.ReadOriginal(ctx, req)
	}
	if _, err = agentRead("agent"); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("ungranted agent read: %v", err)
	}
	read := func(token string) (*connect.Response[contentv1.ReadOriginalResponse], error) {
		req := connect.NewRequest(&contentv1.ReadOriginalRequest{DocumentId: created.Msg.DocumentId})
		if token != "" {
			req.Header().Set("Authorization", "Bearer "+token)
		}
		return client.ReadOriginal(ctx, req)
	}
	for _, token := range []string{"", "other", "invalid"} {
		if _, err := read(token); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("%q read: %v", token, err)
		}
	}
	got, err := read("owner")
	if err != nil || string(got.Msg.Content) != "synthetic evidence" || got.Msg.ContentSha256 != created.Msg.ContentSha256 {
		t.Fatalf("owner read: %v %+v", err, got)
	}
	delegation := &contentv1.DelegateReadRequest{DocumentId: created.Msg.DocumentId, AgentRunId: "run-1", ExpiresAt: timestamppb.New(time.Now().Add(10 * time.Minute))}
	denied := connect.NewRequest(delegation)
	denied.Header().Set("Authorization", "Bearer other")
	if _, err = client.DelegateRead(ctx, denied); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("other owner delegation: %v", err)
	}
	allowed := connect.NewRequest(delegation)
	allowed.Header().Set("Authorization", "Bearer owner")
	if _, err = client.DelegateRead(ctx, allowed); err != nil {
		t.Fatalf("owner delegation: %v", err)
	}
	for _, token := range []string{"wrong-run", "invalid-agent"} {
		if _, err = agentRead(token); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("%s agent read: %v", token, err)
		}
	}
	if response, e := agentRead("agent"); e != nil || string(response.Msg.Content) != "synthetic evidence" {
		t.Fatalf("delegated read: %v", e)
	}
	if response, e := agentRead("no-grant"); e != nil || string(response.Msg.Content) != "synthetic evidence" {
		t.Fatalf("baseline capability and exact delegation should suffice: %v", e)
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run-1", Owner: "owner", Source: identity.SourceAgentProvenance, Verified: true}
	if ok, err := grants.CanRead(ctx, agent, created.Msg.DocumentId); err != nil || !ok {
		t.Fatalf("delegation missing: %v %v", ok, err)
	}
	revoke := connect.NewRequest(&contentv1.RevokeReadRequest{DocumentId: created.Msg.DocumentId, AgentRunId: "run-1"})
	revoke.Header().Set("Authorization", "Bearer owner")
	if _, err = client.RevokeRead(ctx, revoke); err != nil {
		t.Fatalf("owner revoke: %v", err)
	}
	if ok, err := grants.CanRead(ctx, agent, created.Msg.DocumentId); err != nil || ok {
		t.Fatalf("delegation remains: %v %v", ok, err)
	}
	if _, err = agentRead("agent"); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("revoked agent read: %v", err)
	}
	if _, err = db.Exec(`DELETE FROM document_content_grants`); err != nil {
		t.Fatal(err)
	}
	if _, err = read("owner"); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("revoked read: %v", err)
	}
}
