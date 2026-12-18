package surfaces

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	instance "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	setup "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/setup"
	catalog "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/setup/setup_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type computeFixture struct {
	catalog.UnimplementedSetupServiceHandler
	rpc.UnimplementedInstanceServiceHandler
	t *testing.T
}

const computeProof = "test-desktop-proof"

func (f computeFixture) ListProviders(_ context.Context, r *connect.Request[setup.ListProvidersRequest]) (*connect.Response[setup.ListProvidersResponse], error) {
	if r.Header().Get("X-Vrooli-Local-Session") != "" || r.Header().Get("Cookie") != "" {
		f.t.Error("proof on public listing")
	}
	return connect.NewResponse(&setup.ListProvidersResponse{Providers: []*setup.Provider{{Id: "host", Name: "Cloud", Offers: []*setup.Offer{
		{Id: "general"},
		{Id: "small", Label: "Small", Regions: []string{"east", "west"}, Workloads: []*setup.Workload{{Scenario: "device-control", OfferId: "website-verification", Image: "linux", ExecutionSeconds: 45, LeaseSeconds: 3600, BrowserSlots: 1, ComputeManagerReviewPath: "/request#job?minutes=60"}}},
	}}}}), nil
}

func (f computeFixture) ListInstances(_ context.Context, r *connect.Request[instance.ListInstancesRequest]) (*connect.Response[instance.ListInstancesResponse], error) {
	if r.Header().Get("X-Vrooli-Local-Session") != computeProof {
		f.t.Error("missing owner")
	}
	return connect.NewResponse(&instance.ListInstancesResponse{Instances: []*instance.Instance{
		{Id: "gone", State: instance.InstanceState_INSTANCE_STATE_DESTROYED},
		{Id: "node", Provider: "host", ProviderInstanceId: "cloud-node", Region: "east", Size: "small", State: instance.InstanceState_INSTANCE_STATE_RUNNING, SpendIdempotencyKey: "private-key", Address: "internal-address", Tenant: "private-owner"},
	}}), nil
}

func (f computeFixture) GetSpendReceipt(_ context.Context, r *connect.Request[instance.GetSpendReceiptRequest]) (*connect.Response[instance.GetSpendReceiptResponse], error) {
	if r.Header().Get("X-Vrooli-Local-Session") != computeProof || r.Msg.IdempotencyKey != "private-key" {
		f.t.Error("wrong receipt")
	}
	return connect.NewResponse(&instance.GetSpendReceiptResponse{Receipt: &instance.SpendReceipt{
		Provider: "host", Size: "small", Region: "east", InstanceId: "cloud-node", IdempotencyKey: r.Msg.IdempotencyKey, ObservedAt: timestamppb.Now(), Currency: "EUR", TaxBasis: "pre-tax", TotalMinorPerMonth: 340, ServerMinorPerMonth: 320, Ipv4MinorPerMonth: 20,
	}}), nil
}

func (f computeFixture) PreviewInstance(_ context.Context, r *connect.Request[instance.PreviewInstanceRequest]) (*connect.Response[instance.PreviewInstanceResponse], error) {
	s := r.Msg.GetSelection()
	if r.Header().Get("X-Vrooli-Local-Session") != computeProof || s.Provider != "host" || s.Image != "linux" || s.Size != "small" || s.LifetimeSeconds != 3600 || s.IdempotencyKey == "" || s.Region == "invalid" {
		f.t.Error("unexpected quote")
	}
	expiry := time.Now().Add(time.Minute)
	if s.Region == "west" {
		expiry = time.Now().Add(-time.Minute)
	}
	return connect.NewResponse(&instance.PreviewInstanceResponse{
		Image: s.Image, Provider: s.Provider, Region: s.Region, Size: s.Size, LifetimeSeconds: s.LifetimeSeconds, OfferId: "catalogue", SourceUrl: "https://host.example", SourceVersion: "v1",
		ObservedAt: timestamppb.Now(), ExpiresAt: timestamppb.New(expiry), Currency: "EUR", TaxBasis: "pre-tax", TotalMinorPerMonth: 340, ServerMinorPerMonth: 320, Ipv4MinorPerMonth: 20,
		PurchaseReady: true, WithinCap: true, CapMonthlyMinor: 330, ReviewDigest: "private-review", PayerReference: "private-payer",
	}), nil
}

func TestComputeReadOnlyOwnerReview(t *testing.T) {
	manager := computeFixture{t: t}
	mux := http.NewServeMux()
	mux.Handle(catalog.NewSetupServiceHandler(manager))
	mux.Handle(rpc.NewInstanceServiceHandler(manager))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	auth := authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken(computeProof)}}
	s := &service{compute: computeSource{auth: auth, port: func(context.Context, string, string) (int, error) {
		return server.Listener.Addr().(*net.TCPAddr).Port, nil
	}}}
	req := httptest.NewRequest(http.MethodGet, "/compute?manage=1", nil)
	req.RemoteAddr = "127.0.0.1:8081"
	anonymous := request{Request: req}
	options, err := s.computeOptions(nil, anonymous)
	require.NoError(t, err)
	view := options.(computeView)
	require.Len(t, view.Offers, 1)
	require.Nil(t, view.Rentals)
	require.False(t, view.CanQuote)
	_, err = s.computePrice(nil, anonymous)
	require.ErrorIs(t, err, errUnsupported)

	req.Header.Set("X-Vrooli-Local-Session", computeProof)
	p, err := auth.Authenticate(req.Context(), req)
	require.NoError(t, err)
	q := request{Request: req.WithContext(identity.WithPrincipal(req.Context(), p))}
	options, err = s.computeOptions(nil, q)
	require.NoError(t, err)
	view = options.(computeView)
	require.True(t, view.CanQuote)
	require.NotNil(t, view.Rentals)
	require.Len(t, *view.Rentals, 1)
	require.NotNil(t, (*view.Rentals)[0].Estimate)
	require.Equal(t, int64(340), (*view.Rentals)[0].Estimate.Monthly)

	q.URL.RawQuery = "provider=host&size=small&region=invalid"
	_, err = s.computePrice(nil, q)
	require.ErrorIs(t, err, errInvalid)
	q.URL.RawQuery = "provider=host&size=small&region=west"
	price, err := s.computePrice(nil, q)
	require.NoError(t, err)
	require.Nil(t, price.(priceView).Estimate, "expired rate")
	q.URL.RawQuery = "provider=host&size=small&region=east"
	price, err = s.computePrice(nil, q)
	require.NoError(t, err)
	require.NotNil(t, price.(priceView).Estimate)
	require.False(t, price.(priceView).Ready, "total exceeds cap")
	payload, err := json.Marshal([]any{view, price})
	require.NoError(t, err)
	for _, hidden := range []string{"private-", "internal-address", computeProof} {
		require.False(t, strings.Contains(string(payload), hidden))
	}
}
