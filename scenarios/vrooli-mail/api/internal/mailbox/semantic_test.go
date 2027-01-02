package mailbox

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
)

type semanticFixture struct {
	texts  []string
	revoke func()
}

func (f *semanticFixture) Embed(_ context.Context, texts []string) ([][]float64, error) {
	f.texts = append([]string(nil), texts...)
	if f.revoke != nil {
		f.revoke()
	}
	return [][]float64{{1, 0}, {0, 1}, {1, 0}}, nil
}

type semanticReadGrant struct{ allowed bool }

func (g *semanticReadGrant) CanRead(_ context.Context, _ identity.Principal, account string) (bool, error) {
	return g.allowed && account == "a", nil
}
func TestSemanticSearchRanksAuthorizedPageAndRechecksGrant(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{accounts.Schema(), Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','pa','ba','a','a@example.test'),('b','gmail','pb','bb','b','b@example.test')`); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ account, id, text string }{{"a", "one", "unrelated"}, {"a", "two", "relevant"}, {"b", "other", "secret from other account"}} {
		msg := gmail.Message{ID: item.id, ThreadID: "thread", Payload: &gmail.MessagePart{MimeType: "text/plain", Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString([]byte(item.text))}}}
		raw, _ := json.Marshal(msg)
		if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES (?,?,?,?,?,?,?)`, item.account, item.id, "thread", "history", raw, 100, 1); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	grant := &semanticReadGrant{allowed: true}
	embed := &semanticFixture{}
	s := SemanticSearch{Messages: ReadService{DB: db, Grants: grant, Now: func() time.Time { return now }}, Embedder: embed}
	result, err := s.Search(ctx, "a", "find relevant", 2, nil)
	if err != nil || len(result.Hits) != 2 || result.Hits[0].Message.Message.ID != "two" || len(embed.texts) != 3 || strings.Contains(strings.Join(embed.texts, " "), "other account") {
		t.Fatalf("ranking %+v %v", result, err)
	}
	if _, err = s.Search(ctx, "b", "find relevant", 2, nil); !errors.Is(err, ErrMessageDenied) {
		t.Fatalf("cross account %v", err)
	}
	embed.revoke = func() { grant.allowed = false }
	if _, err = s.Search(ctx, "a", "find relevant", 2, nil); !errors.Is(err, ErrMessageDenied) {
		t.Fatalf("revocation %v", err)
	}
}

type semanticGatewayFixture struct {
	request  *inferencev1.EmbedRequest
	response *inferencev1.EmbedResponse
}

func (f *semanticGatewayFixture) Embed(_ context.Context, req *connect.Request[inferencev1.EmbedRequest]) (*connect.Response[inferencev1.EmbedResponse], error) {
	f.request = req.Msg
	return connect.NewResponse(f.response), nil
}
func TestGatewaySemanticEmbeddingRequiresLocalSecretAndValidVectors(t *testing.T) {
	f := &semanticGatewayFixture{response: &inferencev1.EmbedResponse{Model: "model", Dimension: 2, Vectors: []*inferencev1.EmbeddingVector{{Values: []float64{1, 0}}, {Values: []float64{0, 1}}}}}
	gateway := GatewaySemanticEmbedder{Client: f}
	if _, err := gateway.Embed(context.Background(), []string{"query", "private content"}); err != nil {
		t.Fatal(err)
	}
	if f.request.GetProfile() != sharedv1.Profile_PROFILE_LOCAL_ONLY || f.request.GetPrivacyClass() != sharedv1.PrivacyClass_PRIVACY_CLASS_SECRET || f.request.GetPrivacyProvenance() == "" {
		t.Fatalf("contract %+v", f.request)
	}
	f.response.Vectors[1].Values[0] = math.NaN()
	if _, err := gateway.Embed(context.Background(), []string{"query", "private content"}); !errors.Is(err, ErrSemanticUnavailable) {
		t.Fatalf("nonfinite %v", err)
	}
}

func TestGatewaySemanticOnlyAcceptsLocalOriginAndDisablesTestMode(t *testing.T) {
	for _, address := range []string{"https://example.test:1234", "http://example.test:1234", "http://127.0.0.1:42/redirect", "http://user@127.0.0.1:42", "http://127.0.0.1:42/?q=secret", "http://127.0.0.1"} {
		g := GatewaySemanticEmbedder{ResolveURL: func(context.Context) (string, error) { return address, nil }}
		if _, err := g.client(context.Background()); !errors.Is(err, ErrSemanticUnavailable) {
			t.Fatalf("accepted %s: %v", address, err)
		}
	}
	f := &semanticGatewayFixture{response: &inferencev1.EmbedResponse{}}
	g := GatewaySemanticEmbedder{Client: f}
	if _, err := g.Embed(database.WithTestMode(context.Background()), []string{"sensitive"}); !errors.Is(err, ErrSemanticUnavailable) || f.request != nil {
		t.Fatal("test mode reached gateway")
	}
}

type semanticTransport func(*http.Request) (*http.Response, error)

func (f semanticTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type wireGatewayFixture struct {
	inferenceconnect.UnimplementedInferenceServiceHandler
	request       *inferencev1.EmbedRequest
	identityToken string
}

func (f *wireGatewayFixture) Embed(_ context.Context, req *connect.Request[inferencev1.EmbedRequest]) (*connect.Response[inferencev1.EmbedResponse], error) {
	f.request = req.Msg
	f.identityToken = req.Header().Get(cliutil.HeaderAgentIdentityToken)
	return connect.NewResponse(&inferencev1.EmbedResponse{Model: "synthetic-model", Dimension: 2, Vectors: []*inferencev1.EmbeddingVector{{Values: []float64{1, 0}}, {Values: []float64{0, 1}}}}), nil
}

func TestGatewaySemanticForwardsVerifiedAgentIdentity(t *testing.T) {
	fixture := &wireGatewayFixture{}
	_, gatewayHandler := inferenceconnect.NewInferenceServiceHandler(fixture)
	transport := semanticTransport(func(req *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		gatewayHandler.ServeHTTP(w, req)
		return w.Result(), nil
	})
	g := GatewaySemanticEmbedder{ResolveURL: func(context.Context) (string, error) { return "http://127.0.0.1:19894", nil }, HTTPClient: &http.Client{Transport: transport}}
	verifier := provenance.VerifierFunc(func(token string) (*cliutil.VerifyResult, error) {
		return &cliutil.VerifyResult{Valid: token == "verified-run", Claims: &cliutil.VerifiedClaims{RunID: "run", Subject: "owner", ExpiresAt: time.Now().Add(time.Hour).Unix()}}, nil
	})
	handler := provenance.Middleware(verifier)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := g.Embed(r.Context(), []string{"query", "synthetic message"}); err != nil {
			t.Errorf("embedding: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	req := httptest.NewRequest(http.MethodGet, "http://localhost/", nil)
	req.Header.Set(cliutil.HeaderAgentIdentityToken, "verified-run")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK || fixture.identityToken != "verified-run" {
		t.Fatalf("verified identity not forwarded: status=%d token=%q", w.Code, fixture.identityToken)
	}
}
func TestGatewaySemanticTransportUsesTypedContract(t *testing.T) {
	fixture := &wireGatewayFixture{}
	_, handler := inferenceconnect.NewInferenceServiceHandler(fixture)
	transport := semanticTransport(func(req *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w.Result(), nil
	})
	g := GatewaySemanticEmbedder{ResolveURL: func(context.Context) (string, error) { return "http://127.0.0.1:19894", nil }, HTTPClient: &http.Client{Transport: transport}}
	result, err := g.Embed(context.Background(), []string{"synthetic question", "synthetic message"})
	if err != nil || len(result) != 2 || fixture.request.GetRole() != "embedding.default" || fixture.request.GetPrivacyClass() != sharedv1.PrivacyClass_PRIVACY_CLASS_SECRET || fixture.request.GetProfile() != sharedv1.Profile_PROFILE_LOCAL_ONLY {
		t.Fatalf("typed gateway: vectors=%d request=%+v err=%v", len(result), fixture.request, err)
	}
}
