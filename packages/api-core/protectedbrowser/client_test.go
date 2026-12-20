package protectedbrowser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/localhttp"
)

func withProtectedOwner(t *testing.T, handler http.Handler) *Client {
	t.Helper()
	if !localhttp.Supported {
		t.Skip("private sockets unavailable")
	}
	t.Setenv("VROOLI_VARIANT", "protected-"+strings.ToLower(rand.Text()))
	t.Setenv("VROOLI_VARIANT_DEPENDENCIES", "device-control")
	namespace := localhttp.ScenarioNamespace("device-control")
	if namespace == "device-control" {
		t.Fatal("fixture requires an isolated lifecycle variant")
	}
	listener, err := localhttp.Listen(namespace)
	if err != nil {
		t.Fatal(err)
	}
	api := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localhttp.IsOwner(r.Context()) || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("expected private owner authority with no user credentials")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		handler.ServeHTTP(w, r)
	})}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(api, listener) }()
	t.Cleanup(func() {
		_ = api.Close()
		_ = listener.Close()
		if err := <-done; err != http.ErrServerClosed {
			t.Error(err)
		}
		_ = os.Remove(listener.Addr().String() + ".lock")
	})
	return New()
}

func TestProtectedRejectsAmbiguousSessionIDBeforeAnyFollowup(t *testing.T) {
	client := withProtectedOwner(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/browser/protected/session/start" {
			t.Error("unexpected operation on malformed lease")
		}
		_, _ = w.Write([]byte(`{"session_id":"../unrelated","lease_id":"ignored"}`))
	}))
	if _, err := client.Open(t.Context(), time.Now().Add(time.Minute)); !errors.Is(err, ErrProtectedDriverOperation) {
		t.Fatal("accepted a non-segment session ID")
	}
}

func TestProtectedSessionTransportKeepsLeaseAndBindingPrivate(t *testing.T) {
	var execution string
	var calls []string
	deadline := time.Now().UTC().Add(time.Minute)
	client := withProtectedOwner(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.URL.Path {
		case "/api/v1/browser/protected/session/start":
			var input struct {
				ExecutionID string    `json:"execution_id"`
				ExpiresAt   time.Time `json:"protected_expires_at"`
				Options     struct {
					BrowserBackend string `json:"browser_backend"`
					ReuseMode      string `json:"reuse_mode"`
				} `json:"session_options"`
			}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil ||
				input.Options.BrowserBackend != "managed" || input.Options.ReuseMode != "fresh" || !input.ExpiresAt.Equal(deadline) {
				http.Error(w, "invalid protected start", http.StatusBadRequest)
				return
			}
			execution = input.ExecutionID
			_, _ = w.Write([]byte(`{"session_id":"private","lease_id":"private-lease"}`))
		case "/api/v1/browser/protected/session/private/fill", "/api/v1/browser/protected/session/private/clear":
			if r.Header.Get(executionHeader) != execution || r.Header.Get(leaseHeader) != "private-lease" {
				http.Error(w, "invalid lease", http.StatusForbidden)
				return
			}
			var input struct {
				Origin     string  `json:"expected_origin"`
				DocumentID string  `json:"expected_document_id"`
				Fields     []Field `json:"fields"`
			}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.DocumentID != "document-1" ||
				input.Origin != "https://login.example.test" || len(input.Fields) != 1 {
				http.Error(w, "invalid binding", http.StatusBadRequest)
				return
			}
			if r.URL.Path == "/api/v1/browser/protected/session/private/clear" {
				if input.Fields[0].Value != "" {
					http.Error(w, "clear carried a credential", http.StatusBadRequest)
					return
				}
				_, _ = w.Write([]byte(`{"status":"ok","operation_class":"protected_clear","affected_count":1,"fields":["password"],"origin":"https://login.example.test","document_id":"document-1"}`))
				return
			}
			// A redirect could replay the POST body elsewhere.
			http.Redirect(w, r, "/redirect-target", http.StatusTemporaryRedirect)
		case "/api/v1/browser/protected/session/private/close":
			_, _ = w.Write([]byte(`{"success":true}`))
		default:
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	ctx := context.Background()
	session, err := client.Open(ctx, deadline)
	if err != nil {
		t.Fatal(err)
	}
	document := Document{Origin: "https://login.example.test", DocumentID: "document-1"}
	fields := []Field{{Name: "password", Selector: "#password", Value: "synthetic-fixture"}}
	if err := client.Fill(ctx, session, document, fields); !errors.Is(err, ErrProtectedDriverOperation) {
		t.Fatalf("redirected fill returned %v", err)
	}
	if err := client.Clear(ctx, session, document, fields); err != nil {
		t.Fatal(err)
	}
	if err := client.Close(ctx, session); err != nil {
		t.Fatal(err)
	}
	expected := []string{
		"POST /api/v1/browser/protected/session/start", "POST /api/v1/browser/protected/session/private/fill",
		"POST /api/v1/browser/protected/session/private/clear", "POST /api/v1/browser/protected/session/private/close",
	}
	if !slices.Equal(calls, expected) {
		t.Fatalf("protected transport requests = %v, want %v", calls, expected)
	}
}

func TestProtectedFillPreservesExplicitEmptyValueAndClearOmitsValue(t *testing.T) {
	client := withProtectedOwner(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Fields []map[string]json.RawMessage `json:"fields"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Fields) != 1 {
			t.Errorf("decode protected fields request: fields=%d err=%v", len(request.Fields), err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, present := request.Fields[0]["value"]
		switch r.URL.Path {
		case "/api/v1/browser/protected/session/session/fill":
			if !present || string(value) != `""` {
				t.Errorf("fill value = %s, present=%v; want explicit empty string", value, present)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"status":"ok","operation_class":"protected_fill","affected_count":1,"fields":["password"],"origin":"https://login.example.test","document_id":"document-1"}`))
		case "/api/v1/browser/protected/session/session/clear":
			if present {
				t.Errorf("clear unexpectedly carried value %s", value)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"status":"ok","operation_class":"protected_clear","affected_count":1,"fields":["password"],"origin":"https://login.example.test","document_id":"document-1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	session := Session{"session", "execution", "lease"}
	document := Document{Origin: "https://login.example.test", DocumentID: "document-1"}
	fields := []Field{{Name: "password", Selector: "#password", Value: ""}}
	if err := client.Fill(t.Context(), session, document, fields); err != nil {
		t.Fatalf("fill empty credential: %v", err)
	}
	if err := client.Clear(t.Context(), session, document, fields); err != nil {
		t.Fatalf("clear credential: %v", err)
	}
}

func TestConfirmationDoesNotInferAnObservationFromTheTransportStatus(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
		want Confirmation
	}{
		{"matched", `{"status":"observed","operation_class":"protected_confirm","matched":true}`, ConfirmationMatched},
		{"absent", `{"status":"observed","operation_class":"protected_confirm","matched":false}`, ConfirmationAbsent},
		{"missing_boolean", `{"status":"observed","operation_class":"protected_confirm"}`, ConfirmationUncertain},
		{"wrong_operation", `{"status":"observed","operation_class":"protected_submit","matched":true}`, ConfirmationUncertain},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := withProtectedOwner(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/browser/protected/session/private/confirm" || r.Header.Get(leaseHeader) != "private-lease" {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				_, _ = w.Write([]byte(test.body))
			}))
			session := Session{sessionID: "private", executionID: "execution", leaseID: "private-lease"}
			if got := client.Confirm(context.Background(), session, "https://login.example.test", "#signed-in"); got != test.want {
				t.Fatalf("confirmation = %q, want %q", got, test.want)
			}
		})
	}
}

func TestProtectedFillRequiresReceiptForExactDocumentAndFields(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"empty acknowledgement", http.StatusNoContent, ""},
		{"different document", http.StatusOK, `{"status":"ok","operation_class":"protected_fill","affected_count":1,"fields":["password"],"origin":"https://login.example.test","document_id":"different"}`},
		{"wrong fields", http.StatusOK, `{"status":"ok","operation_class":"protected_fill","affected_count":1,"fields":["other"],"origin":"https://login.example.test","document_id":"document-1"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := withProtectedOwner(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			err := client.Fill(t.Context(), Session{"session", "execution", "lease"},
				Document{Origin: "https://login.example.test", DocumentID: "document-1"},
				[]Field{{Name: "password", Selector: "#password", Value: "synthetic"}})
			if !errors.Is(err, ErrProtectedDriverOperation) {
				t.Fatalf("received %v; expected failed protected operation", err)
			}
		})
	}
}

func TestCloseRequiresDriverEvidenceForMissingLease(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		wantError  bool
	}{
		{"explicit success", `{"success":true}`, http.StatusOK, false},
		{"lease gone", `{"error":{"code":"SESSION_NOT_FOUND"}}`, http.StatusNotFound, false},
		{"route missing", `{"error":{"code":"NOT_FOUND"}}`, http.StatusNotFound, true},
		{"untyped response", "not found", http.StatusNotFound, true},
		{"queued close", `{"success":true}`, http.StatusAccepted, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := withProtectedOwner(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			err := client.Close(t.Context(), Session{"session", "execution", "lease"})
			if (err != nil) != tc.wantError {
				t.Fatalf("close error %v, want error %v", err, tc.wantError)
			}
		})
	}
}
