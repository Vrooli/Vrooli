package monetization

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
)

type sessionClient struct{ value string }

func (c *sessionClient) Provision(_ context.Context, request credentialclient.ProvisionRequest) (credentialclient.ProvisionResponse, error) {
	c.value = request.Value
	return credentialclient.ProvisionResponse{Identity: request.Identity, Field: request.Field}, nil
}
func (c *sessionClient) Resolve(context.Context, string, string) (string, error) { return c.value, nil }
func (c *sessionClient) Delete(context.Context, string, string) error            { c.value = ""; return nil }
func (c *sessionClient) Status(context.Context, string, string) (credentialclient.CredentialStatus, error) {
	return credentialclient.CredentialStatus{Configured: c.value != ""}, nil
}

func (c *sessionClient) List(context.Context) ([]credentialclient.CredentialRef, error) {
	return nil, nil
}

func (c *sessionClient) Doctor(context.Context) (credentialclient.DoctorResponse, error) {
	return credentialclient.DoctorResponse{}, nil
}

func (c *sessionClient) KeyringInspect(context.Context, string) (credentialclient.KeyringReport, error) {
	return credentialclient.KeyringReport{}, nil
}

func (c *sessionClient) KeyringRepair(context.Context, string) (credentialclient.KeyringReport, error) {
	return credentialclient.KeyringReport{}, nil
}

func (c *sessionClient) RecoveryExport(context.Context, credentialclient.RecoveryExportRequest) (credentialclient.RecoveryExportResponse, error) {
	return credentialclient.RecoveryExportResponse{}, nil
}

func (c *sessionClient) RecoveryVerify(context.Context, credentialclient.RecoveryVerifyRequest) (credentialclient.RecoveryVerifyResponse, error) {
	return credentialclient.RecoveryVerifyResponse{}, nil
}

func (c *sessionClient) RecoveryRestore(context.Context, credentialclient.RecoveryRestoreRequest) error {
	return nil
}

func (c *sessionClient) StoreStatus(context.Context) (credentialclient.StoreStatus, error) {
	return credentialclient.StoreStatus{}, nil
}

func TestSessionModuleStoresRefreshTokenWithoutReturningIt(t *testing.T) {
	module := NewSessionModule(&sessionClient{}, "vrooli/account", "refresh-token")
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"refresh_token":"secret"}`))
	req.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	module.Provision(rec, req)
	body, _ := io.ReadAll(rec.Result().Body)
	if rec.Code != http.StatusCreated || strings.Contains(string(body), "secret") {
		t.Fatalf("status=%d body=%s", rec.Code, body)
	}
}

func TestSessionModuleRemoveRunsCleanupAfterCredentialDeletion(t *testing.T) {
	client := &sessionClient{value: "refresh"}
	module := NewSessionModule(client, "vrooli/account", "refresh-token")
	called := false
	module.OnDelete = func(context.Context) error {
		called = true
		if client.value != "" {
			t.Fatal("cleanup ran before the refresh credential was deleted")
		}
		return nil
	}
	if err := module.Remove(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("cleanup callback was not called")
	}
}

func TestSessionConnectNeverReplacesExistingAccount(t *testing.T) {
	module := NewSessionModule(&sessionClient{}, credentialclient.SubscriptionIdentity, credentialclient.SubscriptionField)
	module.Resolver = &credentialclient.ConsumerSessionResolver{Credentials: module.Client}
	ctx := context.Background()
	results := make(chan error, 2)
	for _, token := range []string{"first", "second"} {
		go func() { results <- module.Connect(ctx, token) }()
	}
	a, b := <-results, <-results
	if (a == nil && b != ErrSessionConfigured) || (b == nil && a != ErrSessionConfigured) || a == b {
		t.Fatalf("concurrent sign-ins got %v and %v", a, b)
	}
	if err := module.Remove(ctx); err != nil {
		t.Fatal(err)
	}
	if err := module.Connect(ctx, "replacement"); err != nil {
		t.Fatal(err)
	}
}
