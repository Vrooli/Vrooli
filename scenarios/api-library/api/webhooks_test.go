package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWebhookRetrySchedulingUsesInjectedClockAndBackoff(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	const retryDelay = 7 * time.Second
	manager := &WebhookManager{
		now:     func() time.Time { return now },
		backoff: func(int, time.Time) time.Duration { return retryDelay },
		retryCh: make(chan WebhookDelivery, 1),
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "temporary failure", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	manager.attemptDelivery(WebhookDelivery{
		WebhookID: "sub-1", WebhookURL: server.URL,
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
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests <- struct{}{}
		http.Error(w, "temporary failure", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	manager := &WebhookManager{
		now:     func() time.Time { return now },
		backoff: func(int, time.Time) time.Duration { return time.Second },
		retryCh: make(chan WebhookDelivery, 1),
		retryQueue: []WebhookDelivery{{
			WebhookID: "sub-1", WebhookURL: server.URL,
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
