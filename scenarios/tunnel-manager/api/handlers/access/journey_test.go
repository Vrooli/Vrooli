package access

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access"
	accessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access/access_v1connect"
	configconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config/config_v1connect"
	exposurev1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	exposureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"
	recoveryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/recovery/recovery_v1connect"
	routesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes"
	routesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes/routes_v1connect"

	configH "tunnel-manager/handlers/config"
	exposureH "tunnel-manager/handlers/exposure"
	recoveryH "tunnel-manager/handlers/recovery"
	routesH "tunnel-manager/handlers/routes"
	"tunnel-manager/internal/access"
	"tunnel-manager/internal/config"
	"tunnel-manager/internal/exposure"
	"tunnel-manager/internal/recovery"
	routeStore "tunnel-manager/internal/routes"
	"tunnel-manager/internal/scenarioroot"
	tunnelStore "tunnel-manager/internal/tunnel"
)

var browserJourney = flag.Bool("browser-journey", false, "serve the isolated grant journey to a local browser instead of the Go client")

type localConsole struct{}

func (localConsole) Do(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(http.NoBody)}, nil
}

// Exercise the same grant, ingress, history, sign-in verifier and storage
// paths from both the automated suite and the optional browser recording.
func TestGrantJourney(t *testing.T) {
	ctx := t.Context()
	p := &journeyProvider{}
	p.desktop(t)
	db := database.NewFromPrimary(databasetest.NewSQLite(t))
	for _, schema := range []func() string{tunnelStore.Schema, routeStore.Schema, exposure.Schema, access.Schema, recovery.Schema} {
		require.NoError(t, database.EnsureSchemas(ctx, db.Primary(), database.SchemaProviderFunc(schema)))
	}
	clk := schedule.System()
	catalog := scenarioroot.New()
	saved := routeStore.NewService(routeStore.NewSQLiteRepository(db, clk))
	cfg := config.NewService(config.Deps{
		Repo: config.NewSQLiteRepository(db), Clock: clk, Ingress: p, DNS: p, AccessMetadata: p, Scenarios: catalog, Routes: saved,
		Ledger: config.NewSQLiteLedger(db, clk), DNSLedger: config.NewSQLiteDNSLedger(db, clk),
	})
	setup := access.NewCloudflare(access.CloudflareOptions{Doer: p, BaseURL: "https://api.invalid", Credentials: func(context.Context) (access.Credentials, error) {
		return access.Credentials{AccountID: "fixture", Token: "fixture"}, nil
	}})
	domain, err := newDomain(db, clk, saved, cfg, nil, setup, p.edge(t), localConsole{})
	require.NoError(t, err)
	broker := exposureH.NewProductionService(db, clk, saved, cfg)
	mux := http.NewServeMux()
	mux.Handle(routesconnect.NewRoutesServiceHandler(routesH.NewConnectHandler(routesH.Deps{Service: saved, Catalog: catalog})))
	mux.Handle(exposureconnect.NewExposureServiceHandler(exposureH.NewConnectHandler(exposureH.Deps{Service: broker})))
	mux.Handle(accessconnect.NewAccessServiceHandler(NewConnectHandler(Deps{Service: domain.Service})))
	mux.Handle(configconnect.NewConfigServiceHandler(configH.NewConnectHandler(configH.Deps{Service: cfg})))
	mux.Handle(recoveryconnect.NewRecoveryServiceHandler(recoveryH.NewConnectHandler(recoveryH.Deps{Service: recovery.NewDesktopService(recovery.NewSQLiteRepository(db, clk), clk)})))
	if *browserJourney {
		serveBrowser(t, mux, p)
	} else {
		exerciseGrant(t, mux, p)
	}
	records, err := saved.List(ctx, "")
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.False(t, records[0].Enabled)
	require.Empty(t, records[0].LeaseID)
	leases, err := broker.ListLeases(ctx, exposure.LeaseRevoked)
	require.NoError(t, err)
	require.Len(t, leases, 1)
	require.InDelta(t, 8*time.Hour, leases[0].ExpiresAt.Sub(leases[0].CreatedAt), float64(time.Second))
	require.Equal(t, []string{"published", "withdrawn"}, p.writes)
	history, err := domain.Service.History(ctx, 20)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(history.Events), 2)
	t.Logf("SQLite confirmed eight-hour lease %s revoked, route disabled and ownership cleared", leases[0].ID)
}

func exerciseGrant(t *testing.T, mux *http.ServeMux, p *journeyProvider) {
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ctx := t.Context()
	catalog := routesconnect.NewRoutesServiceClient(srv.Client(), srv.URL)
	apps, err := catalog.ListRoutes(ctx, connect.NewRequest(&routesv1.ListRoutesRequest{IncludeAvailableApps: true}))
	require.NoError(t, err)
	require.Len(t, apps.Msg.AvailableApps, 1)
	app := apps.Msg.AvailableApps[0]
	require.Equal(t, "Web Console", app.Name)
	off := false
	saved, err := catalog.CreateRoute(ctx, connect.NewRequest(&routesv1.CreateRouteRequest{Scenario: app.Scenario, Subdomain: app.Scenario, LocalPort: app.LocalPort, Enabled: &off, Tier: routesv1.Tier_TIER_LEASED, PublicExposure: routesv1.PublicExposure_PUBLIC_EXPOSURE_DISABLED}))
	require.NoError(t, err)
	require.False(t, saved.Msg.Route.Enabled)
	client := exposureconnect.NewExposureServiceClient(srv.Client(), srv.URL)
	grant, err := client.Expose(ctx, connect.NewRequest(&exposurev1.ExposeRequest{Scenario: app.Scenario, TtlSeconds: 28800, RequestedBy: "tunnel-manager"}))
	require.NoError(t, err)
	require.Equal(t, "https://"+journeyHost, grant.Msg.PublicUrl)
	audit := accessconnect.NewAccessServiceClient(srv.Client(), srv.URL)
	for _, down := range []bool{false, true, false} {
		p.unreachable.Store(down)
		report, err := audit.AuditAccess(ctx, connect.NewRequest(&accessv1.AuditAccessRequest{}))
		require.NoError(t, err)
		require.Len(t, report.Msg.Findings, 1)
		finding := report.Msg.Findings[0]
		require.True(t, finding.Published)
		require.Equal(t, journeyHost, finding.Hostname)
		require.Equal(t, accessv1.SignInState_SIGN_IN_STATE_ASKS, finding.Setup.State)
		if down {
			require.Equal(t, accessv1.SignInState_SIGN_IN_STATE_NOT_KNOWN, finding.GetOutside().GetState())
		} else {
			require.Equal(t, accessv1.SignInState_SIGN_IN_STATE_ASKS, finding.GetOutside().GetState())
		}
	}
	revoked, err := client.RevokeLease(ctx, connect.NewRequest(&exposurev1.RevokeLeaseRequest{LeaseId: grant.Msg.Lease.Id}))
	require.NoError(t, err)
	require.True(t, revoked.Msg.Retracted)
}

func serveBrowser(t *testing.T, mux *http.ServeMux, p *journeyProvider) {
	done := make(chan struct{})
	var once sync.Once
	mux.HandleFunc("POST /offline", func(http.ResponseWriter, *http.Request) { p.unreachable.Store(true) })
	mux.HandleFunc("POST /online", func(http.ResponseWriter, *http.Request) { p.unreachable.Store(false) })
	mux.HandleFunc("POST /done", func(http.ResponseWriter, *http.Request) { once.Do(func() { close(done) }) })
	server := httptest.NewServer(mux)
	defer server.Close()
	fmt.Println("JOURNEY", server.URL)
	select {
	case <-done:
	case <-time.After(90 * time.Second):
		t.Fatal("browser did not complete the grant journey")
	}
}
