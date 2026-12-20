package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/meter"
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
			if r.Header.Get("Idempotency-Key") == "" {
				t.Error("missing reservation key")
			}
			_ = json.NewEncoder(w).Encode(quotaReceipt{ReservationID: "res-1", Status: "pending", Amount: 60, LimitKey: "compute_minutes", ExpiresAt: time.Now().Add(time.Hour)})
			return
		}
		state := "released"
		if r.URL.Path == "/api/v1/usage/reservations/res-1/finalize" {
			state = "finalized"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"reservation_id": "res-1", "status": state, "actual_amount": 42})
	}))
	defer server.Close()
	c := fixtureCredits(server.URL)
	reservation, err := c.ReserveComputeMinutes(context.Background(), "owner", "intent-id", 60, time.Hour)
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
	if _, err := c.ReserveComputeMinutes(t.Context(), "owner", "intent-id", 60, time.Hour); err == nil {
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
		case "/api/v1/usage/check":
			_, _ = w.Write([]byte(`{"limit_key":"compute_minutes","remaining":60,"can_proceed":true}`))
		case "/api/v1/usage/reservations":
			reserves++
			_ = json.NewEncoder(w).Encode(quotaReceipt{ReservationID: "one", Status: "pending", Amount: 60, LimitKey: "compute_minutes", ExpiresAt: time.Now().Add(time.Hour)})
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
		}
	}))
	defer server.Close()
	device := &subscriptionDevice{}
	c := NewLPBSCredits(server.URL, fixtureCredits(server.URL).Bindings, device)
	if err := c.CheckComputeMinutes(t.Context(), "account-a", 60); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReserveComputeMinutes(t.Context(), "owner", "intent-id", 60, time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReserveComputeMinutes(t.Context(), "owner", "intent-id", 60, time.Hour); err == nil {
		t.Fatal("accepted changed session")
	}
	server.Close()
	if refresh != 1 || checks != 3 || reserves != 1 || device.rotated != "rotated" {
		t.Fatalf("refresh %d checks %d reserves %d", refresh, checks, reserves)
	}
}

func TestSettlementRequiresMatchingReceipt(t *testing.T) {
	for _, response := range []string{"", `{"reservation_id":"other","status":"finalized"}`, `{"reservation_id":"one","status":"pending"}`, `{"reservation_id":"one","status":"finalized"}`, `{"reservation_id":"one","status":"finalized","actual_amount":41}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(response)) }))
		c := fixtureCredits(server.URL)
		if err := c.FinalizeReservation(t.Context(), "one", 42); err == nil {
			t.Errorf("unverified settlement accepted: %s", response)
		}
		server.Close()
	}
}

func TestLPBSReservationRecoversOnlyTheExactUnexpiredHold(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	valid := quotaReceipt{ReservationID: "one", Status: "pending", LimitKey: "compute_minutes", Amount: 1, ExpiresAt: now.Add(55 * time.Second)}
	for _, test := range []struct {
		name   string
		mutate func(*quotaReceipt)
	}{
		{name: "recover"},
		{name: "expired", mutate: func(r *quotaReceipt) { r.ExpiresAt = now }},
		{name: "longer", mutate: func(r *quotaReceipt) { r.ExpiresAt = now.Add(time.Hour) }},
		{name: "amount", mutate: func(r *quotaReceipt) { r.Amount++ }},
		{name: "meter", mutate: func(r *quotaReceipt) { r.LimitKey = "ai_credits" }},
		{name: "state", mutate: func(r *quotaReceipt) { r.Status = "released" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			var key string
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/auth/me" {
					_, _ = w.Write([]byte(`{"user":{"id":"account-a"}}`))
					return
				}
				calls++
				if calls == 1 {
					key = r.Header.Get("Idempotency-Key")
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				if strings.TrimSpace(key) == "" || r.Header.Get("Idempotency-Key") != key {
					t.Error("retry lost reservation key")
				}
				reply := valid
				if test.mutate != nil {
					test.mutate(&reply)
				}
				_ = json.NewEncoder(w).Encode(reply)
			}))
			defer server.Close()
			c := fixtureCredits(server.URL)
			c.Now = func() time.Time { return now }
			got, err := c.ReserveComputeMinutes(t.Context(), "owner", "intent-id", 1, time.Minute)
			if calls != 2 {
				t.Errorf("expected one recovery attempt, got %d", calls)
			}
			if test.mutate == nil {
				if err != nil || got.ID != valid.ReservationID || !got.ExpiresAt.Equal(valid.ExpiresAt) {
					t.Fatalf("hold=%+v err=%v", got, err)
				}
			} else if err == nil || got.ID != "" {
				t.Fatal("accepted changed hold")
			}
		})
	}
}

func TestLPBSPreviewRejectsInsufficientOrUnverifiableSubscriptionCapacity(t *testing.T) {
	for _, tc := range []struct {
		body             string
		enough, shortage bool
	}{
		{`{"limit_key":"compute_minutes","remaining":1,"can_proceed":true}`, false, true},
		{`{"limit_key":"compute_minutes","remaining":0,"can_proceed":false}`, false, true},
		{`{"limit_key":"compute_minutes","remaining":2,"can_proceed":true}`, true, false},
		{`{"limit_key":"compute_minutes","remaining":-1,"can_proceed":true}`, true, false},
		{`{"limit_key":"compute_minutes","remaining":-2,"can_proceed":true}`, false, false},
		{`{"limit_key":"compute_minutes","remaining":60,"can_proceed":false}`, false, false},
		{`{"limit_key":"ai_credits","remaining":60,"can_proceed":true}`, false, false},
		{`{}`, false, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer fixture" {
				t.Error("preview attempted a mutation or lost authenticated identity")
			}
			switch r.URL.RequestURI() {
			case "/api/v1/auth/me":
				_, _ = w.Write([]byte(`{"user":{"id":"account-a"}}`))
			case "/api/v1/usage/check?limit_key=compute_minutes":
				_, _ = w.Write([]byte(tc.body))
			default:
				t.Error("unexpected subscription call")
			}
		}))
		err := fixtureCredits(server.URL).CheckComputeMinutes(t.Context(), "account-a", 2)
		server.Close()
		if (err == nil) != tc.enough || errors.Is(err, meter.ErrInsufficientCredits) != tc.shortage {
			t.Fatalf("preview %s: %v", tc.body, err)
		}
	}
}

func TestLPBSRefreshRejectsChangedOwnershipDeadlineOrAmount(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	previous := meter.Reservation{ID: "one", ExpiresAt: now.Add(20 * time.Minute)}
	for _, test := range []string{"same", "changed id", "changed amount", "shortened", "other account"} {
		t.Run(test, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/auth/me" {
					account := "account-a"
					if test == "other account" {
						account = "account-b"
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]string{"id": account}})
					return
				}
				if test == "other account" || r.Method != "POST" || r.URL.Path != "/api/v1/usage/reservations/one/refresh" || r.Header.Get("Idempotency-Key") == "" {
					t.Error("unexpected refresh request")
				}
				var request map[string]any
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request["expected_user_id"] != "account-a" || request["previous_expiry"] != previous.ExpiresAt.Format(time.RFC3339) || request["window_seconds"] != float64(3600) || request["amount"] != float64(60) {
					t.Error("wrong subscription proof")
				}
				result := quotaReceipt{ReservationID: "one", Status: "pending", Amount: 60, LimitKey: "compute_minutes", ExpiresAt: previous.ExpiresAt.Add(time.Hour / 2)}
				switch test {
				case "changed id":
					result.ReservationID = "other"
				case "changed amount":
					result.Amount = 61
				case "shortened":
					result.ExpiresAt = result.ExpiresAt.Add(-time.Minute)
				}
				_ = json.NewEncoder(w).Encode(result)
			}))
			defer srv.Close()
			c := fixtureCredits(srv.URL)
			c.Now = func() time.Time { return now }
			hold, err := c.RefreshReservation(t.Context(), "owner", previous, 60, time.Hour)
			if (err == nil) != (test == "same") || err == nil && hold.ID != previous.ID {
				t.Fatalf("hold=%v err=%v", hold, err)
			}
		})
	}
}

func TestLPBSReservationUsesPersistedIntentAcrossClientRestart(t *testing.T) {
	keys := make(chan string, 3)
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/me" {
			_, _ = w.Write([]byte(`{"user":{"id":"account-a"}}`))
			return
		}
		keys <- r.Header.Get("Idempotency-Key")
		_ = json.NewEncoder(w).Encode(quotaReceipt{ReservationID: "reservation", Status: "pending", Amount: 2, LimitKey: "compute_minutes", ExpiresAt: now.Add(time.Hour)})
	}))
	defer server.Close()
	for _, id := range []string{"persisted-intent", "persisted-intent", "second-intent"} {
		client := fixtureCredits(server.URL)
		client.Now = func() time.Time { return now }
		if _, err := client.ReserveComputeMinutes(t.Context(), "owner", id, 2, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	first, replayed, next := <-keys, <-keys, <-keys
	if first == "" || first != replayed || first == next {
		t.Fatal("reservation identity did not follow the durable intent")
	}
	for _, id := range []string{"", "intent ", "invalid\nheader"} {
		if _, err := fixtureCredits(server.URL).ReserveComputeMinutes(t.Context(), "owner", id, 2, time.Hour); err == nil {
			t.Fatalf("accepted invalid intent %q", id)
		}
	}
}
