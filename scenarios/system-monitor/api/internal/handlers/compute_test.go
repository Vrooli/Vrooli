package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	instance "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	setup "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/setup"
	setupconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/setup/setup_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/logx"
)

func computeTestHandler(resolve func(context.Context, string) (string, error)) *ComputeHandler {
	return &ComputeHandler{
		log:     logx.Default(),
		auth:    authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken("fixture")}},
		resolve: resolve,
		client:  &http.Client{},
	}
}

func computeTestRequest(method, path string, body string, proof bool) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:4343"
	if proof {
		req.Header.Set("X-Vrooli-Local-Session", "fixture")
	}
	return req
}

func TestComputeCatalogueIsPublicAndReadinessRequiresSession(t *testing.T) {
	var readinessCalls atomic.Int32
	_, setupHandler := setupconnect.NewSetupServiceHandler(setupFixture{readiness: &readinessCalls})
	cm := httptest.NewServer(setupHandler)
	defer cm.Close()
	handler := computeTestHandler(func(context.Context, string) (string, error) { return cm.URL, nil })

	req := computeTestRequest(http.MethodGet, "/api/v1/compute/providers", "", false)
	res := httptest.NewRecorder()
	handler.HandleCatalogue(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", res.Code, res.Body.String())
	}
	var anonymous computeCatalogueResponse
	if err := json.Unmarshal(res.Body.Bytes(), &anonymous); err != nil {
		t.Fatal(err)
	}
	if len(anonymous.Providers) != 1 || anonymous.Providers[0].Offers[0].ID != "cx23" || anonymous.ProviderActions || anonymous.Reason == "" {
		t.Fatalf("anonymous catalogue = %+v", anonymous)
	}
	if readinessCalls.Load() != 0 {
		t.Fatal("anonymous request reached operator readiness")
	}

	req = computeTestRequest(http.MethodGet, "/api/v1/compute/providers", "", true)
	res = httptest.NewRecorder()
	handler.HandleCatalogue(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", res.Code, res.Body.String())
	}
	var verified computeCatalogueResponse
	if err := json.Unmarshal(res.Body.Bytes(), &verified); err != nil {
		t.Fatal(err)
	}
	if !verified.ProviderActions || verified.Providers[0].Readiness == nil || verified.Providers[0].Readiness.Current != "purchase_enabled" {
		t.Fatalf("verified catalogue = %+v", verified)
	}
	if readinessCalls.Load() == 0 {
		t.Fatal("verified request skipped operator readiness")
	}
}

type setupFixture struct {
	setupconnect.UnimplementedSetupServiceHandler
	readiness *atomic.Int32
}

func (setupFixture) ListProviders(context.Context, *connect.Request[setup.ListProvidersRequest]) (*connect.Response[setup.ListProvidersResponse], error) {
	return connect.NewResponse(&setup.ListProvidersResponse{Providers: []*setup.Provider{{
		Id: "hetzner", Name: "Hetzner Cloud",
		Offers: []*setup.Offer{{Id: "cx23", Label: "CX23", VcpuCount: 2, MemoryGb: 4, Regions: []string{"nbg1", "fsn1"}}},
	}}}), nil
}

func (f setupFixture) GetReadiness(context.Context, *connect.Request[setup.GetReadinessRequest]) (*connect.Response[setup.GetReadinessResponse], error) {
	if f.readiness != nil {
		f.readiness.Add(1)
	}
	return connect.NewResponse(&setup.GetReadinessResponse{Readiness: &setup.ProviderReadiness{
		ProviderId: "hetzner", Current: "purchase_enabled", CredentialStatus: "configured", PurchaseEnabled: true,
		Prices: []*setup.PriceFact{{Provider: "hetzner", OfferId: "cx23", Region: "nbg1", Size: "cx23", Currency: "EUR", TaxBasis: "pre-tax", ServerMinorPerMonth: 400, Ipv4MinorPerMonth: 50}},
	}}), nil
}

func TestComputePreviewRequiresVerifiedSessionAndForwardsProof(t *testing.T) {
	var calls atomic.Int32
	path := instanceconnect.InstanceServicePreviewInstanceProcedure
	cm := httptest.NewServer(connect.NewUnaryHandler(path, func(ctx context.Context, req *connect.Request[instance.PreviewInstanceRequest]) (*connect.Response[instance.PreviewInstanceResponse], error) {
		calls.Add(1)
		if req.Header().Get("X-Vrooli-Local-Session") != "fixture" || req.Header().Get("Authorization") != "" || req.Header().Get("Cookie") != "" {
			t.Error("wrong caller proof forwarded")
		}
		selection := req.Msg.GetSelection()
		if selection.GetProvider() != "hetzner" || selection.GetRegion() != "nbg1" || selection.GetSize() != "cx23" || selection.GetImage() != "ubuntu-24.04" || selection.GetLifetimeSeconds() != 21600 || len(selection.GetIdempotencyKey()) < 16 {
			t.Errorf("selection = %+v", selection)
		}
		return connect.NewResponse(&instance.PreviewInstanceResponse{
			ReviewDigest: "review-1", Provider: "hetzner", Region: "nbg1", Size: "cx23", Image: "ubuntu-24.04",
			LifetimeSeconds: 21600, Currency: "EUR", TaxBasis: "pre-tax", ServerMinorPerMonth: 400,
			Ipv4MinorPerMonth: 50, TotalMinorPerMonth: 450, CapMonthlyMinor: 709, WithinCap: true,
			OfferId: "cx23", PurchaseReady: true, PayerReference: "payer:1",
			ObservedAt: timestamppb.Now(), ExpiresAt: timestamppb.New(timestamppb.Now().AsTime()),
		}), nil
	}))
	defer cm.Close()
	handler := computeTestHandler(func(context.Context, string) (string, error) { return cm.URL, nil })
	body := `{"provider":"hetzner","region":"nbg1","size":"cx23","image":"ubuntu-24.04","lifetime_seconds":21600,"idempotency_key":"quote-fixture-123456"}`

	req := computeTestRequest(http.MethodPost, "/api/v1/compute/preview", body, false)
	res := httptest.NewRecorder()
	handler.HandlePreview(res, req)
	if res.Code != http.StatusUnauthorized || calls.Load() != 0 {
		t.Fatalf("anonymous preview status=%d calls=%d body=%s", res.Code, calls.Load(), res.Body.String())
	}

	req = computeTestRequest(http.MethodPost, "/api/v1/compute/preview", body, true)
	res = httptest.NewRecorder()
	handler.HandlePreview(res, req)
	if res.Code != http.StatusOK || calls.Load() != 1 {
		t.Fatalf("preview status=%d calls=%d body=%s", res.Code, calls.Load(), res.Body.String())
	}
	var quote computeQuoteResponse
	if err := json.Unmarshal(res.Body.Bytes(), &quote); err != nil {
		t.Fatal(err)
	}
	if quote.ReviewDigest != "review-1" || quote.TotalMinor != 450 || quote.CapMonthlyMinor != 709 || !quote.PurchaseReady || quote.PayerReference != "payer:1" {
		t.Fatalf("quote = %+v", quote)
	}
}

func TestComputeMutationsValidateInputAndMapRefusal(t *testing.T) {
	path := instanceconnect.InstanceServiceDestroyInstanceProcedure
	refused := false
	cm := httptest.NewServer(connect.NewUnaryHandler(path, func(context.Context, *connect.Request[instance.DestroyInstanceRequest]) (*connect.Response[instance.DestroyInstanceResponse], error) {
		refused = true
		return nil, connect.NewError(connect.CodeFailedPrecondition, errorString("release target changed, review the current instance"))
	}))
	defer cm.Close()
	handler := computeTestHandler(func(context.Context, string) (string, error) { return cm.URL, nil })
	router := http.NewServeMux()
	router.HandleFunc("POST /api/v1/compute/instances/{id}/release", handler.HandleRelease)
	req := computeTestRequest(http.MethodPost, "/api/v1/compute/instances/inst-1/release", `{"idempotency_key":"short"}`, true)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest || refused {
		t.Fatalf("short key status=%d refused=%v", res.Code, refused)
	}
	req = computeTestRequest(http.MethodPost, "/api/v1/compute/instances/inst-1/release", `{"idempotency_key":"release-fixture-123456","release_review":"review"}`, true)
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusConflict || !refused || !strings.Contains(res.Body.String(), "release target changed") {
		t.Fatalf("refusal status=%d refused=%v body=%s", res.Code, refused, res.Body.String())
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }
