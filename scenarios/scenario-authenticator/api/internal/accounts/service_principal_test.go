package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	"scenario-authenticator/internal/authcrypto"
	"scenario-authenticator/internal/authorization"
	"scenario-authenticator/internal/redisstate"
	"scenario-authenticator/internal/sessions"
)

type memoryServiceCustody struct{ values map[string]string }

func (m *memoryServiceCustody) key(name, resource string) string { return name + "/" + resource }

func (m *memoryServiceCustody) Put(name, resource, credential string) error {
	m.values[m.key(name, resource)] = credential
	return nil
}

func (m *memoryServiceCustody) Resolve(name, resource string) (string, error) {
	value, ok := m.values[m.key(name, resource)]
	if !ok {
		return "", errors.New("unconfigured")
	}
	return value, nil
}

func (m *memoryServiceCustody) Address(name, resource string) (string, string) {
	return "scenario-authenticator/service-principal/" + name + "/" + resource, "credential"
}

type servicePrincipalFixture struct {
	service *Service
	signer  *authcrypto.Signer
	custody *memoryServiceCustody
	admin   string
	issuer  string
	member  string
}

// Every credential here exists only in a disposable fixture. Never print
// tokens or credentials on failure.
func newServicePrincipalFixture(t *testing.T) servicePrincipalFixture {
	t.Helper()
	ctx := context.Background()
	clock := schedule.NewFake(time.Now().UTC().Truncate(time.Second))
	repo, _ := newRepo(t)
	bindings := repo.(MachineBindingStore)
	hash, err := HashPassword("Passw0rd")
	if err != nil {
		t.Fatal(err)
	}
	link := func(email, principal string, roles []string) string {
		acc, err := repo.Create(ctx, CreateInput{RealmID: "default", Email: email, PasswordHash: hash, Roles: roles})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = bindings.LinkMachineBinding(ctx, MachineBinding{MachineID: "disposable-host", LocalPrincipal: principal, AccountID: acc.ID, RealmID: "default", IsDefault: true, LinkedAt: clock.Now()}); err != nil {
			t.Fatal(err)
		}
		return acc.ID
	}
	link("admin@example.test", "unix:1000", []string{"admin"})
	issuerID := link("operator@example.test", "unix:1001", []string{"user"})
	link("member@example.test", "unix:1002", []string{"user"})
	keys, err := authcrypto.LoadOrGenerate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	signer := authcrypto.NewSigner(keys, authcrypto.SignerConfig{Issuer: "scenario-authenticator", Expiry: time.Hour, Now: clock.Now})
	custody := &memoryServiceCustody{values: map[string]string{}}
	profiles, err := ParseServicePrincipalProfiles(`[{"name":"agent-manager","resource":"web-console","scopes":["web-console:write"],"issuers":["` + issuerID + `"]}]`)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(ServiceConfig{
		Repo: repo, Signer: signer, Sessions: sessions.NewManager(redisstate.NewMemory(), clock.Now), MachineBindings: bindings,
		Authorization: authorization.NewService(repo.(authorization.ScopeStore), nil), Clock: clock,
		ResourceAudiences: map[string]string{"web-console": "scenario-authenticator:web-console"},
		ServicePrincipals: profiles, ServiceCustody: custody,
	})
	tokenFor := func(email string) string {
		res, err := svc.Login(ctx, LoginParams{Email: email, Password: "Passw0rd"}, RequestMeta{})
		if err != nil {
			t.Fatal("fixture sign-in failed")
		}
		return res.AccessToken
	}
	return servicePrincipalFixture{
		service: svc, signer: signer, custody: custody,
		admin: tokenFor("admin@example.test"), issuer: tokenFor("operator@example.test"), member: tokenFor("member@example.test"),
	}
}

func TestServicePrincipalIssueAndExchange(t *testing.T) {
	ctx := context.Background()
	f := newServicePrincipalFixture(t)

	if _, err := f.service.IssueServicePrincipal(ctx, f.member, "agent-manager", RequestMeta{}); !errors.Is(err, ErrAdministrationRefused) {
		t.Fatalf("member issuance: got %v", err)
	}
	if _, err := f.service.IssueServicePrincipal(ctx, "", "agent-manager", RequestMeta{}); !errors.Is(err, ErrServicePrincipalForbidden) {
		t.Fatalf("anonymous issuance: got %v", err)
	}
	if _, err := f.service.IssueServicePrincipal(ctx, f.admin, "swarm-manager", RequestMeta{}); !errors.Is(err, ErrServicePrincipalUnknown) {
		t.Fatalf("unconfigured principal: got %v", err)
	}
	if len(f.custody.values) != 0 {
		t.Fatal("refused issuance stored a credential")
	}

	// A profile naming an account as its issuer does not make it one.
	if _, err := f.service.IssueServicePrincipal(ctx, f.issuer, "agent-manager", RequestMeta{}); !errors.Is(err, ErrAdministrationRefused) {
		t.Fatalf("named issuer issuance: %v", err)
	}
	if _, err := f.service.IssueServicePrincipal(ctx, f.admin, "agent-manager", RequestMeta{}); err != nil {
		t.Fatalf("administrator issuance: %v", err)
	}
	issued, err := f.service.IssueServicePrincipal(ctx, f.admin, "agent-manager", RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if issued.Audience != "scenario-authenticator:web-console" || !slices.Equal(issued.Scopes, []string{"web-console:write"}) ||
		issued.CredentialIdentity != "scenario-authenticator/service-principal/agent-manager/web-console" || issued.CredentialField != "credential" {
		t.Fatalf("unexpected issue metadata: %+v", issued)
	}
	credential := f.custody.values["agent-manager/web-console"]
	if !strings.HasPrefix(credential, serviceCredentialPrefix+"agent-manager.") || len(credential) < 50 {
		t.Fatal("credential not stored in custody with the expected format")
	}

	access, err := f.service.ExchangeServiceCredential(ctx, credential, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := f.signer.Validate(access.AccessToken, "scenario-authenticator:web-console")
	if err != nil {
		t.Fatal("service token failed verification at its audience")
	}
	if claims.ActorKind != ServiceActorKind || claims.Subject != "agent-manager" || claims.UserID != "agent-manager" ||
		!slices.Equal(claims.Scopes, []string{"web-console:write"}) || claims.SessionID != "" || claims.Email != "" || len(claims.Roles) != 0 {
		t.Fatal("service token claims are not the narrow service shape")
	}
	if _, err := f.signer.Validate(access.AccessToken, "scenario-authenticator:default"); err == nil {
		t.Fatal("service token verified at the default realm audience")
	}

	// A service token is never account authority at the authenticator.
	if _, ok, _ := f.service.Validate(ctx, access.AccessToken); ok {
		t.Fatal("service token validated as an account token")
	}
	if _, err := f.service.IssueServicePrincipal(ctx, access.AccessToken, "agent-manager", RequestMeta{}); !errors.Is(err, ErrServicePrincipalForbidden) {
		t.Fatalf("service token issued a principal: %v", err)
	}

	for _, bad := range []string{"", "garbage", serviceCredentialPrefix + "agent-manager.wrong", serviceCredentialPrefix + "swarm-manager.x"} {
		if _, err := f.service.ExchangeServiceCredential(ctx, bad, RequestMeta{}); !errors.Is(err, ErrServiceCredentialRejected) {
			t.Fatalf("bad credential accepted (%d chars): %v", len(bad), err)
		}
	}

	// Rotation invalidates the previous credential immediately.
	if _, err := f.service.IssueServicePrincipal(ctx, f.admin, "agent-manager", RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.ExchangeServiceCredential(ctx, credential, RequestMeta{}); !errors.Is(err, ErrServiceCredentialRejected) {
		t.Fatal("rotated credential still exchanged")
	}
	// Deleting the custody entry revokes the principal.
	rotated := f.custody.values["agent-manager/web-console"]
	delete(f.custody.values, "agent-manager/web-console")
	if _, err := f.service.ExchangeServiceCredential(ctx, rotated, RequestMeta{}); !errors.Is(err, ErrServiceCredentialRejected) {
		t.Fatal("revoked credential still exchanged")
	}
}

// Exercise the deployed profile source, rather than duplicating its scopes in
// a fixture. Existing custody survives profile adoption: exchange uses the
// current operator profile, not scopes frozen into the long-lived credential.
func TestAgentManagerManifestProfileAuthorizesNativeObservationAndControl(t *testing.T) {
	raw, err := os.ReadFile("../../../.vrooli/service.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Environment map[string]string `json:"environment"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	profiles, err := ParseServicePrincipalProfiles(manifest.Environment["VROOLI_AUTH_SERVICE_PRINCIPALS"])
	if err != nil {
		t.Fatal(err)
	}
	f := newServicePrincipalFixture(t)
	ctx := context.Background()
	if _, err := f.service.IssueServicePrincipal(ctx, f.admin, "agent-manager", RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	credential := f.custody.values["agent-manager/web-console"]
	f.service.servicePrincipals = indexServicePrincipals(profiles)
	access, err := f.service.ExchangeServiceCredential(ctx, credential, RequestMeta{})
	if err != nil {
		t.Fatal("existing credential failed exchange after profile adoption")
	}
	claims, err := f.signer.Validate(access.AccessToken, "scenario-authenticator:web-console")
	if err != nil {
		t.Fatal("service token failed verification at Web Console audience")
	}
	if claims.ActorKind != ServiceActorKind || claims.Subject != "agent-manager" ||
		!slices.Equal(claims.Scopes, []string{"web-console:read", "web-console:write"}) {
		t.Fatal("Agent Manager must receive exactly native observation and control capabilities")
	}
	if _, err := f.signer.Validate(access.AccessToken, "scenario-authenticator:agent-manager"); err == nil {
		t.Fatal("Web Console service token verified at another resource audience")
	}
}

func TestAIGatewayProviderDecisionProfileIssueAndExchange(t *testing.T) {
	ctx := context.Background()
	f := newServicePrincipalFixture(t)
	profiles, err := ParseServicePrincipalProfiles(`[{"name":"ai-gateway","resource":"notification-hub-provider-decision","scopes":["notification-hub:provider-decision"]}]`)
	if err != nil {
		t.Fatal("exact local-test profile did not parse")
	}
	f.service.servicePrincipals = indexServicePrincipals(profiles)
	f.service.resourceAudiences["notification-hub-provider-decision"] = "scenario-authenticator:notification-hub-provider-decision"

	issued, err := f.service.IssueServicePrincipal(ctx, f.admin, "ai-gateway", RequestMeta{})
	if err != nil {
		t.Fatal("verified administrator could not issue the configured local-test principal")
	}
	if issued.Name != "ai-gateway" || issued.Audience != "scenario-authenticator:notification-hub-provider-decision" ||
		!slices.Equal(issued.Scopes, []string{"notification-hub:provider-decision"}) ||
		issued.CredentialIdentity != "scenario-authenticator/service-principal/ai-gateway/notification-hub-provider-decision" || issued.CredentialField != "credential" {
		t.Fatal("issued metadata did not match the exact Hub-only profile")
	}
	credential := f.custody.values["ai-gateway/notification-hub-provider-decision"]
	access, err := f.service.ExchangeServiceCredential(ctx, credential, RequestMeta{})
	if err != nil {
		t.Fatal("stored local-test credential did not exchange")
	}
	if access.Subject != "ai-gateway" || access.Audience != "scenario-authenticator:notification-hub-provider-decision" ||
		!slices.Equal(access.Scopes, []string{"notification-hub:provider-decision"}) {
		t.Fatal("exchanged service identity did not match the exact Hub-only profile")
	}
	claims, err := f.signer.Validate(access.AccessToken, "scenario-authenticator:notification-hub-provider-decision")
	if err != nil || claims.UserID != "ai-gateway" || !slices.Equal(claims.Scopes, []string{"notification-hub:provider-decision"}) {
		t.Fatal("exchanged service token claims did not match the Hub-only profile")
	}
}

func TestParseServicePrincipalProfilesRefusesWideOrAmbiguousProfiles(t *testing.T) {
	if profiles, err := ParseServicePrincipalProfiles(""); err != nil || profiles != nil {
		t.Fatal("empty configuration must configure nothing")
	}
	for _, raw := range []string{
		`not json`,
		`[{"name":"agent-manager","resource":"web-console","scopes":["*"]}]`,
		`[{"name":"agent-manager","resource":"web-console","scopes":["web-console:*"]}]`,
		`[{"name":"agent-manager","resource":"","scopes":[]}]`,
		`[{"name":"Agent Manager","resource":"web-console","scopes":[]}]`,
		`[{"name":"agent-manager","resource":"web-console"},{"name":"agent-manager","resource":"other"}]`,
		`[{"name":"agent-manager","resource":"web-console","issuers":[" "]}]`,
	} {
		if _, err := ParseServicePrincipalProfiles(raw); err == nil {
			t.Fatalf("accepted invalid profile configuration %q", raw)
		}
	}
}
