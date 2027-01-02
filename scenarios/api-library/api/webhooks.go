package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"
	"github.com/vrooli/scenarios/api-library/api/internal/repository"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	postgres "github.com/vrooli/scenarios/api-library/api/internal/postgres"
)

// WebhookSubscription represents a webhook subscription
type WebhookSubscription struct {
	ID            string     `json:"id"`
	URL           string     `json:"url"`
	Events        []string   `json:"events"` // e.g., ["api.created", "api.updated", "api.deprecated"]
	Active        bool       `json:"active"`
	CreatedAt     time.Time  `json:"created_at"`
	LastTriggered *time.Time `json:"last_triggered,omitempty"`
	FailureCount  int        `json:"failure_count"`
}

// WebhookEvent represents an event to be sent to webhooks
type WebhookEvent struct {
	ID        string                 `json:"id"`
	Event     string                 `json:"event"`
	Timestamp time.Time              `json:"timestamp"`
	Data      map[string]interface{} `json:"data"`
	dbContext context.Context
}

// WebhookDelivery represents a webhook delivery attempt with retry information
type WebhookDelivery struct {
	WebhookID   string
	WebhookURL  string
	Event       WebhookEvent
	RetryCount  int
	NextRetryAt time.Time
	MaxRetries  int
	dbContext   context.Context
}

// WebhookManager manages webhook subscriptions and delivery
type WebhookManager struct {
	db interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}
	client     *http.Client
	logger     *log.Logger
	ctx        context.Context
	cancel     context.CancelFunc
	workers    sync.WaitGroup
	now        func() time.Time
	backoff    func(int, time.Time) time.Duration
	mu         sync.RWMutex
	deliveryCh chan WebhookEvent
	retryCh    chan WebhookDelivery
	jobs       chan WebhookDelivery
	retryQueue []WebhookDelivery
}

// NewWebhookManager creates a new webhook manager
func NewWebhookManager(db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
},
) *WebhookManager {
	return newWebhookManager(context.Background(), db, time.Now, calculateBackoffAt)
}

// newWebhookManager keeps the clock and retry jitter controllable for behavior tests.
// The public constructor preserves production timing and backoff defaults.

func newWebhookManager(parent context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, now func() time.Time, backoff func(int, time.Time) time.Duration,
) *WebhookManager {
	ctx, cancel := context.WithCancel(parent)
	wm := &WebhookManager{
		db:         db,
		client:     webhookClient(),
		logger:     log.Default(),
		ctx:        ctx,
		cancel:     cancel,
		now:        now,
		backoff:    backoff,
		deliveryCh: make(chan WebhookEvent, 100),
		retryCh:    make(chan WebhookDelivery, 100),
		jobs:       make(chan WebhookDelivery, 100),
		retryQueue: make([]WebhookDelivery, 0),
	}

	// Initial deliveries and retries share a fixed worker limit.
	for range 4 {
		wm.workers.Add(1)
		go func() {
			defer wm.workers.Done()
			for {
				select {
				case <-wm.workerContext().Done():
					return
				case job := <-wm.jobs:
					wm.attemptDelivery(job)
				}
			}
		}()
	}

	// Start the delivery worker
	wm.workers.Add(1)
	go wm.deliveryWorker()

	// Start the retry worker
	wm.workers.Add(1)
	go wm.retryWorker()

	return wm
}

// deliveryWorker processes webhook events in the background
func (wm *WebhookManager) deliveryWorker() {
	defer wm.workers.Done()
	for {
		select {
		case <-wm.workerContext().Done():
			return
		case event := <-wm.deliveryCh:
			wm.deliverEvent(event)
		}
	}
}

// Shutdown stops accepting background work and waits for all manager workers.
func (wm *WebhookManager) Shutdown(ctx context.Context) error {
	if wm.cancel == nil {
		return nil
	}
	wm.cancel()
	done := make(chan struct{})
	go func() {
		wm.workers.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (wm *WebhookManager) workerContext() context.Context {
	if wm.ctx == nil { // Preserve behavior for lightweight synchronous test managers.
		return context.Background()
	}
	return wm.ctx
}

// retryWorker processes webhook retries with exponential backoff
func (wm *WebhookManager) retryWorker() {
	defer wm.workers.Done()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-wm.workerContext().Done():
			return
		case delivery := <-wm.retryCh:
			// Add to retry queue
			wm.mu.Lock()
			wm.retryQueue = append(wm.retryQueue, delivery)
			wm.mu.Unlock()

		case <-ticker.C:
			// Check retry queue for deliveries that are ready
			wm.processRetryQueue()
		}
	}
}

// processRetryQueue processes webhooks that are ready for retry
func (wm *WebhookManager) processRetryQueue() {
	wm.mu.Lock()
	now := wm.now()
	readyDeliveries := make([]WebhookDelivery, 0)
	remainingQueue := make([]WebhookDelivery, 0)

	for _, delivery := range wm.retryQueue {
		if now.After(delivery.NextRetryAt) {
			readyDeliveries = append(readyDeliveries, delivery)
		} else {
			remainingQueue = append(remainingQueue, delivery)
		}
	}

	wm.retryQueue = remainingQueue
	wm.mu.Unlock()

	// Process ready deliveries
	for _, delivery := range readyDeliveries {
		select {
		case wm.jobs <- delivery:
		case <-wm.workerContext().Done():
			return
		}
	}
}

// calculateBackoffAt calculates exponential backoff with time-derived jitter.
// Passing the clock value keeps retry scheduling reproducible in tests.
func calculateBackoffAt(retryCount int, now time.Time) time.Duration {
	// Base delay: 1s, 2s, 4s, 8s, 16s, 32s, 64s (max)
	baseDelay := time.Duration(1<<uint(retryCount)) * time.Second
	if baseDelay > 64*time.Second {
		baseDelay = 64 * time.Second
	}

	// Add jitter (0-20% of base delay)
	jitter := time.Duration(float64(baseDelay) * 0.2 * (0.5 + 0.5*float64(now.UnixNano()%1000)/1000))
	return baseDelay + jitter
}

// deliverEvent sends an event to all relevant webhooks
func (wm *WebhookManager) deliverEvent(event WebhookEvent) {
	// Get all active webhooks subscribed to this event type
	queryCtx, cancel := webhookDBContext(event.dbContext, wm.workerContext())
	rows, err := repository.New(wm.db).WebhookSubscribers(queryCtx, event.Event)
	cancel()
	if err != nil {
		wm.logger.Printf("Error fetching webhooks: %v", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var id, url string
		var failureCount int
		if err := rows.Scan(&id, &url, &failureCount); err != nil {
			continue
		}

		// Create initial delivery attempt
		delivery := WebhookDelivery{
			WebhookID:   id,
			WebhookURL:  url,
			Event:       event,
			RetryCount:  0,
			NextRetryAt: wm.now(),
			MaxRetries:  5, // Maximum of 5 retries
			dbContext:   event.dbContext,
		}

		// Attempt immediate delivery
		select {
		case wm.jobs <- delivery:
		case <-wm.workerContext().Done():
			return
		}
	}
}

// attemptDelivery attempts to deliver a webhook with retry logic
func (wm *WebhookManager) attemptDelivery(delivery WebhookDelivery) {
	// A retry may outlive a subscription. Recheck before transmitting.
	if delivery.RetryCount > 0 && wm.db != nil {
		queryCtx, cancel := webhookDBContext(delivery.dbContext, wm.workerContext())
		active := repository.New(wm.db).WebhookActive(queryCtx, delivery.WebhookID, delivery.WebhookURL)
		cancel()
		if !active {
			return
		}
	}
	_, err := wm.send(wm.workerContext(), delivery)
	if err == errWebhookTarget {
		return
	}
	if err != nil {
		wm.handleDeliveryFailure(delivery)
		return
	}
	wm.recordDeliverySuccess(delivery)
}

func (wm *WebhookManager) recordDeliverySuccess(delivery WebhookDelivery) {
	queryCtx, cancel := webhookDBContext(delivery.dbContext, wm.workerContext())
	if err := repository.New(wm.db).RecordWebhookSuccess(queryCtx, delivery.WebhookID, wm.now()); err != nil {
		wm.logger.Printf("failed to reset webhook state for %s: %v", delivery.WebhookID, err)
	}
	cancel()
	if delivery.RetryCount > 0 {
		wm.logger.Printf("Webhook delivered successfully to %s after %d retries", delivery.WebhookID, delivery.RetryCount)
	}
}

func (wm *WebhookManager) handleDeliveryFailure(delivery WebhookDelivery) {
	if delivery.RetryCount >= delivery.MaxRetries {
		wm.disableAfterDeliveryFailure(delivery)
		return
	}
	delivery.RetryCount++
	now := wm.now()
	delivery.NextRetryAt = now.Add(wm.backoff(delivery.RetryCount, now))
	select {
	case wm.retryCh <- delivery:
		wm.logger.Printf("Webhook delivery to %s failed (attempt %d/%d), scheduled retry at %s",
			delivery.WebhookID, delivery.RetryCount, delivery.MaxRetries+1, delivery.NextRetryAt.Format(time.RFC3339))
	default:
		wm.logger.Printf("Retry queue full, dropping webhook retry for %s", delivery.WebhookID)
	}
}

func (wm *WebhookManager) disableAfterDeliveryFailure(delivery WebhookDelivery) {
	queryCtx, cancel := webhookDBContext(delivery.dbContext, wm.workerContext())
	if err := repository.New(wm.db).DisableWebhook(queryCtx, delivery.WebhookID); err != nil {
		wm.logger.Printf("failed to disable webhook %s after delivery failures: %v", delivery.WebhookID, err)
	}
	cancel()
	wm.logger.Printf("Webhook delivery to %s failed after %d attempts, webhook disabled", delivery.WebhookID, delivery.MaxRetries+1)
}

// TriggerEvent queues an event for delivery
func (wm *WebhookManager) TriggerEvent(eventType string, data map[string]interface{}) {
	wm.TriggerEventContext(wm.ctx, eventType, data)
}

// TriggerEventContext preserves request-scoped storage routing for queued database work.
func (wm *WebhookManager) TriggerEventContext(ctx context.Context, eventType string, data map[string]interface{}) {
	event := WebhookEvent{
		ID:        uuid.New().String(),
		Event:     eventType,
		Timestamp: wm.now(),
		Data:      data,
		dbContext: detachedWebhookDBContext(ctx),
	}

	select {
	case wm.deliveryCh <- event:
		// Event queued successfully
	case <-time.After(time.Second):
		wm.logger.Printf("Warning: webhook delivery queue full, dropping event %s", event.ID)
	}
}

func detachedWebhookDBContext(ctx context.Context) context.Context {
	if ctx == nil {
		return nil
	}
	return context.WithoutCancel(ctx)
}

func webhookDBContext(requestCtx, workerCtx context.Context) (context.Context, context.CancelFunc) {
	if requestCtx == nil {
		return workerCtx, func() {}
	}
	return context.WithTimeout(requestCtx, 10*time.Second)
}

// Handler functions for webhook management

// createWebhookHandler creates a new webhook subscription
func createWebhookHandler(w http.ResponseWriter, r *http.Request) {
	var subscription struct {
		URL    string   `json:"url"`
		Events []string `json:"events"`
	}

	if err := json.NewDecoder(r.Body).Decode(&subscription); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Validate URL
	if webhookOrigin(subscription.URL) == "" || len(subscription.Events) == 0 {
		http.Error(w, "Public HTTPS URL and events are required", http.StatusBadRequest)
		return
	}

	// Validate events
	validEvents := map[string]bool{
		"api.created":    true,
		"api.updated":    true,
		"api.deleted":    true,
		"api.deprecated": true,
		"api.configured": true,
		"note.added":     true,
		"version.added":  true,
		"price.updated":  true,
	}

	for _, event := range subscription.Events {
		if !validEvents[event] {
			http.Error(w, fmt.Sprintf("Invalid event type: %s", event), http.StatusBadRequest)
			return
		}
	}

	// Create the subscription
	id := uuid.New().String()
	createdAt, err := repository.New(db).CreateWebhook(r.Context(), id, subscription.URL, subscription.Events)
	if err != nil {
		http.Error(w, "Failed to create webhook", http.StatusInternalServerError)
		return
	}

	response := WebhookSubscription{
		ID:           id,
		URL:          webhookOrigin(subscription.URL),
		Events:       subscription.Events,
		Active:       true,
		CreatedAt:    createdAt,
		FailureCount: 0,
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, response)
}

// listWebhooksHandler lists all webhook subscriptions
func listWebhooksHandler(w http.ResponseWriter, r *http.Request) {
	rows, err := repository.New(db).Webhooks(r.Context())
	if err != nil {
		http.Error(w, "Failed to fetch webhooks", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	webhooks := []WebhookSubscription{}
	for rows.Next() {
		var webhook WebhookSubscription
		var lastTriggered sql.NullTime
		var events postgres.StringArray

		err := rows.Scan(
			&webhook.ID,
			&webhook.URL,
			&events,
			&webhook.Active,
			&webhook.CreatedAt,
			&lastTriggered,
			&webhook.FailureCount,
		)
		if err != nil {
			http.Error(w, "Failed to read subscription", http.StatusInternalServerError)
			return
		}
		webhook.URL = webhookOrigin(webhook.URL)
		if webhook.URL == "" {
			webhook.Active = false
		}
		webhook.Events = []string(events)
		if lastTriggered.Valid {
			webhook.LastTriggered = &lastTriggered.Time
		}

		webhooks = append(webhooks, webhook)
	}

	w.Header().Set("Content-Type", "application/json")
	if rows.Err() != nil {
		http.Error(w, "Failed to read subscriptions", http.StatusInternalServerError)
		return
	}
	httpjson.Encode(w, webhooks)
}

// deleteWebhookHandler deletes a webhook subscription
func deleteWebhookHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]

	rowsAffected, err := repository.New(db).DeleteWebhook(r.Context(), id)
	if err != nil {
		http.Error(w, "Failed to delete webhook", http.StatusInternalServerError)
		return
	}

	if rowsAffected == 0 {
		http.Error(w, "Webhook not found", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// testWebhookHandler tests a webhook by sending a test event
func testWebhookHandler(w http.ResponseWriter, r *http.Request) {
	if webhookManager == nil {
		http.Error(w, "Webhook service unavailable", http.StatusServiceUnavailable)
		return
	}
	vars := mux.Vars(r)
	id := vars["id"]

	url, err := repository.New(db).WebhookURL(r.Context(), id)
	if err != nil {
		http.Error(w, "Webhook not found", http.StatusNotFound)
		return
	}

	// Send test event
	testEvent := WebhookEvent{
		ID:        uuid.New().String(),
		Event:     "webhook.test",
		Timestamp: webhookManager.now(),
		Data: map[string]interface{}{
			"message": "This is a test webhook event",
		},
	}

	status, err := webhookManager.send(r.Context(), WebhookDelivery{WebhookID: id, WebhookURL: url, Event: testEvent})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, map[string]interface{}{
		"success":     true,
		"message":     "Test webhook delivered successfully",
		"status_code": status,
	})
}
