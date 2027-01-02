package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWebhookManagerShutdownStopsWorkers(t *testing.T) {
	manager := newWebhookManager(context.Background(), nil, time.Now, calculateBackoffAt)
	done := make(chan error, 1)
	go func() { done <- manager.Shutdown(context.Background()) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("webhook workers did not stop after shutdown")
	}
}

func TestWebhookRetrySchedulingUsesInjectedClockAndBackoff(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	const retryDelay = 7 * time.Second
	manager := &WebhookManager{
		logger:  log.Default(),
		now:     func() time.Time { return now },
		backoff: func(int, time.Time) time.Duration { return retryDelay },
		retryCh: make(chan WebhookDelivery, 1),
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "temporary failure", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	manager.client = localWebhookClient(server)
	manager.attemptDelivery(WebhookDelivery{
		WebhookID: "sub-1", WebhookURL: "https://callback.example",
		Event:      WebhookEvent{ID: "event-1", Event: "api.updated", Timestamp: now},
		MaxRetries: 5,
	})

	var scheduled WebhookDelivery
	select {
	case scheduled = <-manager.retryCh:
	default:
		t.Fatal("failed response did not enqueue a retry")
	}
	if scheduled.RetryCount != 1 {
		t.Fatalf("retry count = %d, want 1", scheduled.RetryCount)
	}
	if got, want := scheduled.NextRetryAt, now.Add(retryDelay); !got.Equal(want) {
		t.Fatalf("next retry = %s, want %s", got, want)
	}
}

func TestProcessRetryQueueWaitsUntilAfterDeadline(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	requests := make(chan struct{}, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests <- struct{}{}
		http.Error(w, "temporary failure", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	manager := &WebhookManager{
		logger:  log.Default(),
		now:     func() time.Time { return now },
		backoff: func(int, time.Time) time.Duration { return time.Second },
		retryCh: make(chan WebhookDelivery, 1),
		client:  localWebhookClient(server),
		jobs:    make(chan WebhookDelivery, 1),
		retryQueue: []WebhookDelivery{{
			WebhookID: "sub-1", WebhookURL: "https://callback.example",
			Event:       WebhookEvent{ID: "event-1", Event: "api.updated"},
			NextRetryAt: now, MaxRetries: 5,
		}},
	}
	manager.processRetryQueue()
	if got := len(manager.retryQueue); got != 1 {
		t.Fatalf("queue length at deadline = %d, want 1", got)
	}
	select {
	case <-requests:
		t.Fatal("retry ran at the exact deadline")
	default:
	}

	manager.now = func() time.Time { return now.Add(time.Nanosecond) }
	manager.processRetryQueue()
	select {
	case job := <-manager.jobs:
		manager.attemptDelivery(job)
	default:
		t.Fatal("ready retry was not queued")
	}
	if got := len(manager.retryQueue); got != 0 {
		t.Fatalf("queue length after deadline = %d, want 0", got)
	}
	select {
	case <-requests:
	case <-time.After(time.Second):
		t.Fatal("ready retry was not attempted")
	}
	select {
	case <-manager.retryCh:
	case <-time.After(time.Second):
		t.Fatal("failed retry attempt did not schedule the next retry")
	}
}

func TestWebhookRequestConstructionFailureDoesNotScheduleRetry(t *testing.T) {
	manager := &WebhookManager{
		logger:  log.Default(),
		now:     time.Now,
		backoff: calculateBackoffAt,
		retryCh: make(chan WebhookDelivery, 1),
	}
	manager.attemptDelivery(WebhookDelivery{
		WebhookURL: "http://[::1", MaxRetries: 5,
		Event: WebhookEvent{ID: "event-1", Event: "api.updated"},
	})
	select {
	case delivery := <-manager.retryCh:
		t.Fatalf("request construction failure scheduled retry: %+v", delivery)
	default:
	}
}

func TestCalculateBackoffAtIsDeterministicAndCapped(t *testing.T) {
	now := time.Unix(100, 123456789)
	if got, want := calculateBackoffAt(2, now), calculateBackoffAt(2, now); got != want {
		t.Fatalf("backoff changed for fixed time: %s != %s", got, want)
	}
	if got := calculateBackoffAt(20, now); got < 64*time.Second || got > 77*time.Second {
		t.Fatalf("capped backoff = %s, want within [64s, 77s]", got)
	}
}

func localWebhookClient(server *httptest.Server) *http.Client {
	client := webhookClient()

	// Only the local TLS fixture receives the request.
	client.Transport = fixtureCallback{server}
	return client
}

type fixtureCallback struct{ server *httptest.Server }

func (f fixtureCallback) RoundTrip(r *http.Request) (*http.Response, error) {
	target := r.Clone(r.Context())
	target.URL.Host = f.server.Listener.Addr().String()
	return f.server.Client().Transport.RoundTrip(target)
}

func TestWebhookDeliveryRefusesRedirects(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/callback" || r.Header.Get("X-Webhook-ID") != "event" {
			t.Error("unexpected callback request")
			w.WriteHeader(500)
			return
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	manager := WebhookManager{client: localWebhookClient(server)}
	status, err := manager.send(t.Context(), WebhookDelivery{WebhookURL: "https://callback.example/callback", Event: WebhookEvent{ID: "event"}})
	if err == nil || status != 307 {
		t.Fatalf("redirect accepted: %d %v", status, err)
	}
}

func TestWebhookTargetsAndRedaction(t *testing.T) {
	if got := webhookOrigin("https://example.org/path/secret?token=private"); got != "https://example.org" {
		t.Fatalf("unexpected callback label %q", got)
	}
	for _, raw := range []string{"http://example.org", "https://127.0.0.1", "https://[::1]", "https://localhost", "https://user@example.org", "https://[::ffff:10.0.0.1]"} {
		if webhookOrigin(raw) != "" {
			t.Errorf("unexpected target accepted: %s", raw)
		}
	}
	client := webhookClient()
	conn, err := client.Transport.(*http.Transport).DialContext(t.Context(), "tcp", "127.0.0.1:443")
	if conn != nil {
		conn.Close()
	}
	if !errors.Is(err, errWebhookTarget) {
		t.Fatalf("unexpected dial outcome %v", err)
	}
}
