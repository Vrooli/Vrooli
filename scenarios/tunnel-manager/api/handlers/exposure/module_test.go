package exposure

import (
	"context"
	"io"
	"testing"
	"time"

	internalconfig "tunnel-manager/internal/config"
	localdb "tunnel-manager/internal/database"
	internalexposure "tunnel-manager/internal/exposure"
	internalroutes "tunnel-manager/internal/routes"
	internaltunnel "tunnel-manager/internal/tunnel"

	"github.com/vrooli/api-core/apihttptest"

	db "github.com/vrooli/api-core/databasetest"

	"github.com/vrooli/api-core/scheduletest"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
)

type testCredentialStore struct{}

func (testCredentialStore) Status(context.Context) (internalconfig.CredentialStatus, error) {
	return internalconfig.CredentialStatus{Ready: true}, nil
}

func (testCredentialStore) Resolve(context.Context) (internalconfig.CFConfig, error) {
	return internalconfig.CFConfig{AccountID: "acct", TunnelID: "tun", APIToken: "tok"}, nil
}

func (testCredentialStore) Save(context.Context, internalconfig.CredentialUpdate) (internalconfig.CredentialStatus, error) {
	return internalconfig.CredentialStatus{Ready: true}, nil
}

func (testCredentialStore) Delete(context.Context, []string) (internalconfig.CredentialStatus, error) {
	return internalconfig.CredentialStatus{Ready: true}, nil
}

func TestGrantChecksSignInAndReadsBackRemoteIngress(t *testing.T) {
	t.Setenv("VROOLI_TUNNEL_DOMAIN", "example.invalid")
	ctx := context.Background()
	d := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(ctx, d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(internaltunnel.Schema),
		apidb.SchemaProviderFunc(internalexposure.Schema),
		apidb.SchemaProviderFunc(internalroutes.Schema),
	))
	clk := scheduletest.New(time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC))

	cfgRepo := internalconfig.NewSQLiteRepository(d)
	_, err := cfgRepo.Upsert(ctx, internalconfig.TunnelConfig{Mode: internalconfig.ModeRemote})
	require.NoError(t, err)
	routesSvc := internalroutes.NewService(internalroutes.NewSQLiteRepository(d, clk))
	_, err = routesSvc.Create(ctx, internalroutes.CreateInput{
		Subdomain: "agent-manager",
		Scenario:  "agent-manager",
		LocalPort: 21100,
	})
	require.NoError(t, err)

	doer := &apihttptest.FakeDoer{}
	doer.AddResponse(200, []byte(`{"success":true,"result":{"config":{"ingress":[{"service":"http_status:404"}]}}}`)) // read ingress
	// Ensure the proxied CNAME before publication on the
	// remote path: resolve zone, look up, create.
	doer.AddResponse(200, []byte(`{"success":true,"result":[{"id":"zone1"}]}`)) // zone lookup
	doer.AddResponse(200, []byte(`{"success":true,"result":[]}`))               // find record (none)
	doer.AddResponse(200, []byte(`{"success":true,"result":{"id":"rec1"}}`))    // create CNAME
	doer.AddResponse(200, []byte(`{"success":true,"result":{}}`))
	doer.AddResponse(200, []byte(`{"success":true,"result":{"config":{"ingress":[{"hostname":"agent-manager.example.invalid","service":"http://localhost:21100"},{"service":"http_status:404"}]}}}`))
	cfgSvc := internalconfig.NewProductionService(d, clk, internalconfig.ProductionOptions{
		Doer:            doer,
		HomeDir:         t.TempDir(),
		Routes:          routesSvc,
		CredentialStore: testCredentialStore{},
	})

	guard := new(testGuard)
	cfgSvc.(internalconfig.Guarded).SetAccessGuard(guard)
	err = cfgSvc.ApplyGrant(ctx, "agent-manager.example.invalid", "agent-manager", true)
	require.NoError(t, err)
	require.Equal(t, 2, guard.calls)
	require.Equal(t, int64(6), doer.Calls.Load(), "verify ingress after publication")
	require.Equal(t, "GET", doer.Requests[0].Method)
	require.Equal(t, "PUT", doer.Requests[4].Method)
	body, err := io.ReadAll(doer.Requests[4].Body)
	require.NoError(t, err)
	require.Contains(t, string(body), "agent-manager.example.invalid")
	require.Contains(t, string(body), "http://localhost:21100")
	require.Equal(t, "POST", doer.Requests[3].Method, "creates the CNAME before publication")
}

type testGuard struct{ calls int }

func (g *testGuard) Changed()                                          {}
func (g *testGuard) Closed(context.Context) (map[string]string, error) { return nil, nil }
func (g *testGuard) Refuse(context.Context, []string, bool) (map[string]string, error) {
	g.calls++
	return map[string]string{}, nil
}
