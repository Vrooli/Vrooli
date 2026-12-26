package driver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizeObservationModalities(t *testing.T) {
	got, err := NormalizeObservationModalities([]string{"Console, network", "console"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != ObservationModalityConsole || got[1] != ObservationModalityNetwork {
		t.Fatalf("normalized = %#v", got)
	}
	for _, bad := range [][]string{nil, {}, {"cdp"}, {"console", "raw"}} {
		if _, err := NormalizeObservationModalities(bad); err == nil {
			t.Fatalf("selection %#v should be rejected", bad)
		}
	}
}

func TestStreamSessionObservationsConsumesNDJSONWithLeaseHeaders(t *testing.T) {
	var gotPath, gotContentType string
	var gotModalities []string
	var gotExecution, gotLease string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/session/session-1/observations/stream" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		gotPath = r.URL.Path
		gotModalities = r.URL.Query()["modality"]
		gotExecution = r.Header.Get(SessionExecutionHeader)
		gotLease = r.Header.Get(SessionLeaseHeader)
		gotContentType = "application/x-ndjson"
		w.Header().Set("Content-Type", gotContentType)
		_, _ = fmt.Fprintln(w, `{"modality":"console","kind":"console","data":{"type":"log","values":["hello"]}}`)
		_, _ = fmt.Fprintln(w, `{"modality":"network","kind":"request","data":{"method":"GET","url":"https://a.test/"}}`)
	}))
	t.Cleanup(server.Close)
	client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
	if err != nil {
		t.Fatal(err)
	}
	var events []SessionObservation
	err = client.StreamSessionObservations(context.Background(), "session-1", "execution-1", "lease-1", []string{"console", "network"}, func(observation SessionObservation) error {
		events = append(events, observation)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath == "" || gotExecution != "execution-1" || gotLease != "lease-1" {
		t.Fatalf("lease headers path=%q execution=%q lease=%q", gotPath, gotExecution, gotLease)
	}
	if len(gotModalities) != 2 || gotModalities[0] != "console" || gotModalities[1] != "network" {
		t.Fatalf("modalities = %#v", gotModalities)
	}
	if len(events) != 2 || events[0].Modality != "console" || events[1].Kind != "request" {
		t.Fatalf("events = %#v", events)
	}
	if !strings.Contains(string(events[0].Data), "hello") {
		t.Fatalf("first event data = %s", events[0].Data)
	}
}

func TestStreamSessionObservationsFailsClosedOnBadResponses(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"wrong content type": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		},
		"malformed event": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/x-ndjson")
			_, _ = fmt.Fprintln(w, `{not-json`)
		},
		"missing modality": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/x-ndjson")
			_, _ = fmt.Fprintln(w, `{"kind":"console"}`)
		},
		"driver error": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"error":{"code":"BROWSER_PERMISSION_DENIED","message":"viewing is disabled"}}`, http.StatusForbidden)
		},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(handler)
			defer server.Close()
			client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
			if err != nil {
				t.Fatal(err)
			}
			err = client.StreamSessionObservations(context.Background(), "session-1", "execution-1", "lease-1", []string{"console"}, func(SessionObservation) error {
				return nil
			})
			if err == nil {
				t.Fatalf("%s should fail closed", name)
			}
		})
	}
}

func TestStreamSessionObservationsStopsOnConsumerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = fmt.Fprintln(w, `{"modality":"console","kind":"console","data":{"type":"log","values":["stop"]}}`)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
	}))
	defer server.Close()
	client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
	if err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stop observing")
	err = client.StreamSessionObservations(context.Background(), "session-1", "execution-1", "lease-1", []string{"console"}, func(SessionObservation) error {
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatalf("stream error = %v, want consumer stop", err)
	}
}
