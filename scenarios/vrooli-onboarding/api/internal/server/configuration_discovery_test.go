package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	searchregister "github.com/vrooli/searchregister-go"
	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/eval"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	glossaryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/glossary"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"
	"google.golang.org/protobuf/encoding/protojson"
)

// Capture what Onboarding actually publishes at boot, before a running Search Hub
// is available. The deployment test independently checks the live registration.
type discoveryRegistration struct {
	provider *registryv1.ProviderDescriptor
	suite    *evalv1.EvalSuite
}

func (r *discoveryRegistration) RegisterProvider(_ context.Context, req *connect.Request[registryv1.RegisterProviderRequest]) (*connect.Response[registryv1.RegisterProviderResponse], error) {
	r.provider = req.Msg.GetDescriptor_()
	return connect.NewResponse(&registryv1.RegisterProviderResponse{Descriptor_: r.provider}), nil
}

func (r *discoveryRegistration) RegisterSuite(_ context.Context, req *connect.Request[evalv1.RegisterSuiteRequest]) (*connect.Response[evalv1.RegisterSuiteResponse], error) {
	r.suite = req.Msg.GetSuite()
	return connect.NewResponse(&evalv1.RegisterSuiteResponse{Suite: r.suite}), nil
}

// [REQ:ONB-CONFIG-DISCOVERY]
func TestPublishedSearchQuestionsReachTheServedScreens(t *testing.T) {
	var hub discoveryRegistration
	results := searchregister.Register(context.Background(), searchregister.Config{
		ScenarioID:     "vrooli-onboarding",
		SearchFilePath: filepath.Join("..", "..", "..", ".vrooli", "search.json"),
		ResolveBaseURL: func(context.Context) (string, error) { return "http://search.invalid", nil },
		NewClient:      func(string) searchregister.RegistryClient { return &hub },
		NewEvalClient:  func(string) searchregister.EvalClient { return &hub },
	})
	if len(results) != 1 || results[0].Err != nil || !results[0].CorpusRegistered {
		t.Fatalf("expected one provider and its question set, got %+v", results)
	}
	p := hub.provider
	if p.GetProviderId() != "vrooli-onboarding.configuration" || p.GetLifecycle() != registryv1.Lifecycle_LIFECYCLE_PRODUCTION || hub.suite.GetProviderId() != p.GetProviderId() {
		t.Fatal("configuration discovery needs a production provider with its own questions")
	}
	ep := p.GetEndpoint().GetHttpJson()
	if ep.GetScenarioId() != "vrooli-onboarding" || ep.GetMethod() != registryv1.HttpMethod_HTTP_METHOD_POST || p.GetStatusEndpoint().GetHttpJson().GetPath() != "/health" {
		t.Fatal("invalid configuration search endpoint or probe")
	}
	handler := New(fakecomputer.Auth()).Handler()
	positive, negative := 0, 0
	for _, example := range hub.suite.GetCases() {
		t.Run(example.GetCaseId(), func(t *testing.T) {
			question, err := json.Marshal(example.GetQuery())
			if err != nil {
				t.Fatal(err)
			}
			body := strings.NewReplacer(`"{{query}}"`, string(question), "{{scope_value}}", "local").Replace(ep.GetBodyTemplate())
			req := httptest.NewRequest(http.MethodPost, "http://localhost"+ep.GetPath(), bytes.NewBufferString(body))
			req.RemoteAddr = "127.0.0.1:14000"
			for k, v := range ep.GetHeaders() {
				req.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Fatalf("query returned HTTP %d", w.Code)
			}
			var got glossaryv1.SearchConfigurationResponse
			if err := protojson.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.GetQuery() != strings.ToLower(example.GetQuery()) || got.GetTarget() != "local" {
				t.Fatal("request did not preserve the query and target")
			}
			if example.GetExpectNoStrongHit() {
				negative++
				for _, hit := range got.GetResults() {
					if float64(hit.GetScore()) > example.GetExpectMaxScore() {
						t.Errorf("unexpected strong match %q", hit.GetId())
					}
				}
				return
			}
			positive++
			k := int(example.GetExpectWithinTopK())
			for _, hit := range got.GetResults()[:min(k, len(got.GetResults()))] {
				if slices.Contains(example.GetExpectIds(), hit.GetId()) && hit.GetRoute() != "" {
					return
				}
			}
			t.Errorf("none of %q led to a screen in the first %d results", example.GetExpectIds(), k)
		})
	}
	if positive < 2 || negative < 1 {
		t.Errorf("expected two reviewed questions and a negative, got %d and %d", positive, negative)
	}
}
