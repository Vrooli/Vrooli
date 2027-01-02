package access

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/connectx"
	connectxtest "github.com/vrooli/api-core/connectxtest"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"

	internalaccess "tunnel-manager/internal/access"
	internalconfig "tunnel-manager/internal/config"
	"tunnel-manager/internal/manifest"

	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access"
	accessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access/access_v1connect"
)

type routes struct {
	list []manifest.Route
	err  error
}

func (r routes) List(context.Context, manifest.Tier) ([]manifest.Route, error) { return r.list, r.err }

type tunnel struct {
	entries []internalconfig.IngressEntry
	public  []internalconfig.AccessHostState
	err     error
}

func (c tunnel) GetDrift(context.Context) (internalconfig.DriftReport, error) {
	return internalconfig.DriftReport{Entries: c.entries}, c.err
}

func (c tunnel) GetAccessStatus(context.Context) (internalconfig.AccessStatus, error) {
	return internalconfig.AccessStatus{Hosts: c.public}, c.err
}

func TestTheAddressBookMissesNoDoor(t *testing.T) {
	logger, _ := connectxtest.NewLogger(t)
	known := routes{list: []manifest.Route{
		{Subdomain: "on", Domain: "example.com", Scenario: "on", LocalPort: 4000, Enabled: true, HealthPath: "/health"},
		{Subdomain: "off", Domain: "example.com", Scenario: "off", LocalPort: 4001},
		{Subdomain: "left", Domain: "example.com", Scenario: "left", Source: manifest.SourceExternal, ServiceTarget: "http://nas"},
	}}
	book := addressBook{routes: known, logger: logger, config: tunnel{
		entries: []internalconfig.IngressEntry{
			{Hostname: "on.example.com", State: internalconfig.StateMissing},
			{Live: true, Hostname: "left.example.com", State: internalconfig.StateOrphaned},
			{Live: true, Hostname: "strange.example.com", ServiceTarget: "http://localhost:9", State: internalconfig.StateUnmanaged},
			{Live: true, Hostname: "ignored.example.com", State: internalconfig.StateIgnored},
		},
		public: []internalconfig.AccessHostState{{Host: "on.example.com", EffectiveBypass: true}},
	}}
	got, err := book.Addresses(context.Background())
	require.NoError(t, err)
	require.Equal(t, []internalaccess.Address{
		{Host: "on.example.com", Scenario: "on", Target: "http://localhost:4000", HealthPath: "/health", InManifest: true, PublicOpen: true, Enabled: true},
		{Host: "off.example.com", Scenario: "off", Target: "http://localhost:4001", InManifest: true},
		{Host: "left.example.com", Scenario: "left", Target: "http://nas", Published: true, InManifest: true, OnTunnel: true},
		{Host: "strange.example.com", Target: "http://localhost:9", Published: true, OnTunnel: true},
		{Host: "ignored.example.com", Published: true, OnTunnel: true},
	}, got, "switched off, but still on the tunnel, is published; so is what has no route")

	book.config = tunnel{err: errors.New("Cloudflare refused")}
	got, err = book.Addresses(context.Background())
	require.ErrorContains(t, err, "verify live tunnel addresses")
	require.Nil(t, got)

	book.routes = routes{err: errors.New("disk")}
	_, err = book.Addresses(context.Background())
	require.Error(t, err)
}

type audit struct {
	internalaccess.Service
	report internalaccess.Report
	err    error
}

func (a audit) Audit(context.Context) (internalaccess.Report, error) { return a.report, a.err }

func client(t *testing.T, svc internalaccess.Service) accessconnect.AccessServiceClient {
	t.Helper()
	logger, _ := connectxtest.NewLogger(t)
	path, handler := accessconnect.NewAccessServiceHandler(NewConnectHandler(Deps{Service: svc, Logger: logger}))
	server := connectxtest.StartTestServer(t, connectx.ServiceMount{Path: path, Handler: handler})
	return accessconnect.NewAccessServiceClient(server.Client(), server.URL)
}

func TestAuditAccessCarriesBothSignals(t *testing.T) {
	own := internalaccess.AppliedApplication{ID: "1", Name: "demo", Address: "a.example.com", Own: true}
	resp, err := client(t, audit{report: internalaccess.Report{Findings: []internalaccess.Finding{
		{
			Address: internalaccess.Address{Host: "a.example.com", Published: true, InManifest: true},
			State:   internalaccess.Open, Detail: "why",
			Setup: internalaccess.SetupSignal{State: internalaccess.Open, Application: &own,
				OpenPaths: []internalaccess.OpenPath{{Path: "/api", Application: own, Reason: "bypass"}}},
			Outside: &internalaccess.OutsideSignal{State: internalaccess.NotKnown,
				Checks: []internalaccess.Check{{Path: "/", State: internalaccess.NotKnown, Detail: "no answer"}}},
			Public: &internalaccess.Check{Path: "/public/", State: internalaccess.Open},
		},
		{Address: internalaccess.Address{Host: "b.example.com"}, State: internalaccess.Asks},
	}}}).AuditAccess(context.Background(), connect.NewRequest(&accessv1.AuditAccessRequest{}))
	require.NoError(t, err)
	require.EqualValues(t, 1, resp.Msg.OpenCount)
	require.Zero(t, resp.Msg.AsksCount, "a switched-off route isn't counted as asking")
	first := resp.Msg.Findings[0]
	require.Equal(t, accessv1.SignInState_SIGN_IN_STATE_OPEN, first.State)
	require.True(t, first.Setup.Application.Own)
	require.Equal(t, "/api", first.Setup.OpenPaths[0].Path)
	require.Equal(t, accessv1.SignInState_SIGN_IN_STATE_NOT_KNOWN, first.Outside.Checks[0].State)
	require.Equal(t, accessv1.SignInState_SIGN_IN_STATE_OPEN, first.PublicPath.State)
	require.Nil(t, resp.Msg.Findings[1].Outside)
}

// orders notes what reaches the service.
type orders struct {
	internalaccess.Service
	repaired internalaccess.Order
	declared internalaccess.Declaration
	restored string
	err      error
}

func (o *orders) Repair(_ context.Context, order internalaccess.Order) (internalaccess.Round, error) {
	o.repaired = order
	return internalaccess.Round{}, o.err
}

func (o *orders) Restore(_ context.Context, id string) (internalaccess.Saved, *internalaccess.Finding, error) {
	o.restored = id
	return internalaccess.Saved{}, nil, o.err
}

func (o *orders) DeclarePublic(_ context.Context, d internalaccess.Declaration) (*internalaccess.Declaration, error) {
	o.declared = d
	return &d, o.err
}

func as(kind identity.ActorKind) context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{Kind: kind, Subject: "me", Verified: true, Source: identity.SourceCloudflareAccess})
}

func TestOnlyAPersonCanOpenAnAddress(t *testing.T) {
	open := &accessv1.DeclarePublicRequest{Hostname: "a.example.com", OpenToEveryone: true, Reason: "a shop"}
	claims := func(p provenance.Provenance) context.Context {
		return provenance.NewContext(as(identity.ActorHuman), p)
	}
	for name, ctx := range map[string]context.Context{
		"an agent": as(identity.ActorAgent),
		"an app":   as(identity.ActorService),
		"nobody":   context.Background(),
		"a token for this computer": identity.WithPrincipal(context.Background(), identity.Principal{
			Kind: identity.ActorHuman, Subject: "me", Verified: true, Roles: []string{"owner"}, Source: identity.SourceScenarioAuthenticator}),
		"an agent at this computer":  claims(provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "run-1"}),
		"an agent nobody can verify": claims(provenance.Provenance{VerificationStatus: provenance.VerificationUnavailable}),
	} {
		t.Log(name)
		o := &orders{}
		h := NewConnectHandler(Deps{Service: o})
		_, err := h.DeclarePublic(ctx, connect.NewRequest(open))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		_, err = h.RestoreAccess(ctx, connect.NewRequest(&accessv1.RestoreAccessRequest{SavedId: "s"}))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		require.Equal(t, orders{}, *o, "nothing reached the service")

		_, err = h.RepairAccess(ctx, connect.NewRequest(&accessv1.RepairAccessRequest{Hostname: "a.example.com"}))
		require.NoError(t, err, "a repair only closes")
		require.False(t, o.repaired.ByPerson)
		require.Equal(t, map[string]string{"an agent": "me (agent)", "an app": "me (service)", "a token for this computer": "me (human)",
			"an agent at this computer": "an agent (run run-1)"}[name], o.repaired.By, "only a verified caller has a name")
	}

	o := &orders{}
	h := NewConnectHandler(Deps{Service: o})
	person := as(identity.ActorHuman)
	_, err := h.DeclarePublic(person, connect.NewRequest(open))
	require.NoError(t, err)
	require.Equal(t, internalaccess.Declaration{Host: "a.example.com", Reason: "a shop", DeclaredBy: "me"}, o.declared)
	_, err = h.RestoreAccess(person, connect.NewRequest(&accessv1.RestoreAccessRequest{SavedId: "s"}))
	require.NoError(t, err)
	require.Equal(t, "s", o.restored)
	_, err = h.RepairAccess(person, connect.NewRequest(&accessv1.RepairAccessRequest{Hostname: "a.example.com"}))
	require.NoError(t, err)
	require.True(t, o.repaired.ByPerson)
	require.Equal(t, "a person (me)", o.repaired.By)

	open.Reason = " "
	_, err = h.DeclarePublic(person, connect.NewRequest(open))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestRefusalsKeepTheirReason(t *testing.T) {
	for want, err := range map[connect.Code]error{
		connect.CodeNotFound:           internalaccess.ErrNotSaved{ID: "s"},
		connect.CodeFailedPrecondition: internalaccess.ErrRefused{Reason: "it would open a.example.com"},
		connect.CodeUnauthenticated:    internalaccess.ErrNotVerified{Host: "a.example.com"},
		connect.CodePermissionDenied:   internalaccess.ErrNeedsPerson{Reason: "a rule for one network"},
	} {
		_, got := NewConnectHandler(Deps{Service: &orders{err: err}}).RestoreAccess(as(identity.ActorHuman), connect.NewRequest(&accessv1.RestoreAccessRequest{}))
		require.Equal(t, want, connect.CodeOf(got))
		require.ErrorContains(t, got, err.Error())
	}
}

func TestAuditAccessFailsWithoutAddresses(t *testing.T) {
	_, err := client(t, audit{err: errors.New("manifest")}).AuditAccess(context.Background(), connect.NewRequest(&accessv1.AuditAccessRequest{}))
	require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
}
