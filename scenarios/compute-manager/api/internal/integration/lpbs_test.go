package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
)

func TestLPBSCreditsUsesReservationLifecycle(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("X-Vrooli-Identity") != "" {
			t.Error("incorrect account proof")
		}
		if r.URL.Path == "/api/v1/auth/me" {
			_, _ = w.Write([]byte(`{"user":{"id":"account-a"}}`))
			return
		}
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/usage/reservations" {
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["expected_user_id"] != "account-a" {
				t.Error("missing expected payer")
			}
			_, _ = w.Write([]byte(`{"reservation_id":"res-1","status":"pending"}`))
			return
		}
		state := "released"
		if r.URL.Path == "/api/v1/usage/reservations/res-1/finalize" {
			state = "finalized"
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"reservation_id": "res-1", "status": state})
	}))
	defer server.Close()
	c := fixtureCredits(server.URL)
	reservation, err := c.ReserveCredits(context.Background(), "owner", "compute_minutes", 60, time.Hour)
	if err != nil || reservation.ID != "res-1" {
		t.Fatalf("reserve = %+v, %v", reservation, err)
	}
	if err := c.FinalizeReservation(context.Background(), reservation.ID, 42); err != nil {
		t.Fatal(err)
	}
	if err := c.ReleaseReservation(context.Background(), reservation.ID); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 3 || paths[1] != "/api/v1/usage/reservations/res-1/finalize" || paths[2] != "/api/v1/usage/reservations/res-1/release" {
		t.Fatalf("paths = %#v", paths)
	}
}

func fixtureCredits(url string) *LPBSCredits {
	return &LPBSCredits{BaseURL: url, Bindings: []authn.OwnerBinding{{Source: identity.SourceConsumerAccessToken, Subject: "account-a", CanonicalSubject: "owner"}}, Token: func(context.Context) (string, error) { return "fixture", nil }}
}

func TestPayerMismatchStopsBeforeReservation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/auth/me" {
			t.Error("unexpected reservation")
		}
		_, _ = w.Write([]byte(`{"user":{"id":"account-b"}}`))
	}))
	defer server.Close()
	c := fixtureCredits(server.URL)
	if _, err := c.ReserveCredits(t.Context(), "owner", "compute_minutes", 60, time.Hour); err == nil {
		t.Fatal("charged a different user")
	}
	for _, b := range []authn.OwnerBinding{
		{Source: identity.SourceConsumerAccessToken, Subject: "account-b", CanonicalSubject: "owner"},
		{Source: identity.SourceConsumerAccessToken, Subject: "account-a", CanonicalSubject: "someone-else"},
	} {
		c := fixtureCredits(server.URL)
		c.Bindings = append(c.Bindings, b)
		if _, err := c.Payer("owner"); err == nil {
			t.Fatal("ambiguous account accepted")
		}
	}
	if _, err := c.Payer("unbound"); err == nil {
		t.Fatal("unbound tenant accepted")
	}
}

type subscriptionDevice struct {
	credentialclient.Client
	rotated string
}

func (*subscriptionDevice) Status(context.Context, string, string) (credentialclient.CredentialStatus, error) {
	return credentialclient.CredentialStatus{Configured: true, ProviderState: "available"}, nil
}
func (*subscriptionDevice) Resolve(context.Context, string, string) (string, error) {
	return "fixture-refresh", nil
}
func (s *subscriptionDevice) Provision(_ context.Context, r credentialclient.ProvisionRequest) (credentialclient.ProvisionResponse, error) {
	s.rotated = r.Value
	return credentialclient.ProvisionResponse{Status: "provisioned"}, nil
}

func TestSubscriptionSessionRechecksPayerOnReservation(t *testing.T) {
	var refresh, checks, reserves int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/refresh" {
			refresh++
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "fixture", "refresh_token": "rotated", "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
			return
		}
		if r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("wrong subscription credential")
		}
		switch r.URL.Path {
		case "/api/v1/auth/me":
			checks++
			id := "account-a"
			if checks > 2 {
				id = "account-b"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]string{"id": id}})
		case "/api/v1/usage/reservations":
			reserves++
			_, _ = w.Write([]byte(`{"reservation_id":"one","status":"pending"}`))
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
		}
	}))
	defer server.Close()
	device := &subscriptionDevice{}
	c := NewLPBSCredits(server.URL, fixtureCredits(server.URL).Bindings, device)
	if err := c.VerifyPayer(t.Context(), "account-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReserveCredits(t.Context(), "owner", "compute_minutes", 60, time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReserveCredits(t.Context(), "owner", "compute_minutes", 60, time.Hour); err == nil {
		t.Fatal("accepted changed session")
	}
	server.Close()
	if refresh != 1 || checks != 3 || reserves != 1 || device.rotated != "rotated" {
		t.Fatalf("refresh %d checks %d reserves %d", refresh, checks, reserves)
	}
}

func TestSettlementRequiresMatchingReceipt(t *testing.T) {
	for _, response := range []string{"", `{"reservation_id":"other","status":"finalized"}`, `{"reservation_id":"one","status":"pending"}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(response)) }))
		c := fixtureCredits(server.URL)
		if err := c.FinalizeReservation(t.Context(), "one", 42); err == nil {
			t.Errorf("unverified settlement accepted: %s", response)
		}
		server.Close()
	}
}
