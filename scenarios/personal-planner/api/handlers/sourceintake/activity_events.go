package sourceintake

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/machineactivity"
	"github.com/vrooli/api-core/operatordecision"
	"github.com/vrooli/api-core/schedule"

	d "personal-planner/internal/sourceintake"
	"personal-planner/internal/workspaceaccess"
)

// ActivityEventsPath receives signed machine activity deliveries from Vrooli
// Events. It is outside the private workspace router: the bus signature, not a
// person's session, authenticates it, and it writes only the installation
// owner's workspace.
const ActivityEventsPath = Root + "/activity-events"

// ActivitySubscriptionName is Planner's durable subscription on Vrooli Events.
const ActivitySubscriptionName = "personal-planner-machine-activity"

const maxActivityEventBody = 64 << 10

// Workspaces lends an existing private workspace to server-owned work.
type Workspaces interface {
	WithBackgroundWorkspace(context.Context, string, func(*database.RoutedDB) error) error
}

// ActivityReceiver applies machine activity events to the owner's workspace.
//
// Responses follow the bus contract: 2xx settles the delivery, anything else is
// redelivered. Permanent refusals (unregistered source, invalid observation,
// stale or conflicting sequence, a source Vrooli Events did not prove, owner
// without a workspace) settle with
// {"ignored":true} so they never cause a retry storm; only a signature failure
// (401) and a storage failure (500) are not settled.
type ActivityReceiver struct {
	Secret     func() string
	Workspaces Workspaces
	OwnerKey   string
	Clock      schedule.Clock
	Logger     *log.Logger

	// unproven remembers the sources already reported as unproven, so a
	// publisher without its credential is named once, not on every job.
	unproven sync.Map
}

type activityEnvelope struct {
	EventID   string          `json:"event_id"`
	EventType string          `json:"event_type"`
	Source    string          `json:"source_scenario"`
	Payload   json.RawMessage `json:"payload"`
	// Verified is Vrooli Events' word, covered by the delivery signature, that
	// the publisher's own event-publisher principal proved Source.
	Verified bool `json:"publisher_verified"`
}

func (r *ActivityReceiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if req.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, maxActivityEventBody+1))
	if err != nil || len(body) > maxActivityEventBody {
		http.Error(w, "activity event body is unreadable or too large", http.StatusRequestEntityTooLarge)
		return
	}
	secret := ""
	if r.Secret != nil {
		secret = r.Secret()
	}
	if !operatordecision.ValidSignature(body, req.Header.Get(operatordecision.SignatureHeader), secret) {
		http.Error(w, "activity event signature is invalid or unavailable", http.StatusUnauthorized)
		return
	}
	var envelope activityEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		r.settle(w, "unreadable envelope")
		return
	}
	entry, reason, err := r.apply(req.Context(), envelope)
	switch {
	case err != nil:
		r.logf("machine activity from %s could not be stored; Vrooli Events will retry: %v", envelope.Source, err)
		http.Error(w, "Planner could not store the activity", http.StatusInternalServerError)
	case reason != "":
		r.settle(w, reason)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"handled": true, "id": entry.ID})
	}
}

// apply returns a non-empty reason for a settled refusal, or an error to retry.
func (r *ActivityReceiver) apply(ctx context.Context, envelope activityEnvelope) (d.Entry, string, error) {
	source, ok := activitySource(envelope.Source, envelope.EventType)
	if !ok {
		return d.Entry{}, "not a registered activity source", nil
	}
	// Only the source app itself may say what its jobs are doing.
	if !envelope.Verified {
		if _, reported := r.unproven.LoadOrStore(source, true); !reported {
			r.logf("machine activity from %s is ignored until it publishes with its %s-event-publisher credential (scenario-authenticator service-principals sync --apply)", source, source)
		}
		return d.Entry{}, "source not proven by Vrooli Events", nil
	}
	activity, err := machineactivity.Decode(envelope.Payload)
	if err != nil {
		r.logf("machine activity from %s refused: %v", source, err)
		return d.Entry{}, "invalid activity observation", nil
	}
	delivery, err := d.ActivityDelivery(source, eventKey(envelope.EventID, envelope.Payload), activity)
	if err != nil {
		return d.Entry{}, "invalid activity observation", nil
	}
	var entry d.Entry
	err = r.Workspaces.WithBackgroundWorkspace(ctx, r.OwnerKey, func(db *database.RoutedDB) error {
		var deliverErr error
		entry, deliverErr = d.NewStore(db, r.Clock).Deliver(ctx, delivery)
		return deliverErr
	})
	var invalid d.Invalid
	switch {
	case errors.Is(err, workspaceaccess.ErrWorkspaceMissing):
		return d.Entry{}, "the owner has not opened Planner yet", nil
	case errors.Is(err, d.ErrConflict):
		return d.Entry{}, "a different observation already holds this sequence", nil
	case errors.As(err, &invalid):
		r.logf("machine activity from %s refused: %v", source, err)
		return d.Entry{}, "invalid activity observation", nil
	}
	return entry, "", err
}

func activitySource(source, eventType string) (string, bool) {
	for _, capability := range d.ActivitySources() {
		if capability.ID == source && capability.Activity.EventType == eventType {
			return source, true
		}
	}
	return "", false
}

// eventKey is a bounded delivery key for the bus event.
func eventKey(eventID string, payload []byte) string {
	if eventID == "" {
		eventID = string(payload)
	}
	sum := sha256.Sum256([]byte(eventID))
	return "event-" + hex.EncodeToString(sum[:20])
}

func (r *ActivityReceiver) settle(w http.ResponseWriter, reason string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ignored": true, "reason": reason})
}

func (r *ActivityReceiver) logf(format string, args ...any) {
	if r.Logger != nil {
		r.Logger.Printf(format, args...)
	}
}

// ReconcileActivitySubscription keeps one Planner-owned Vrooli Events route
// for every source's machine activity. Events owns the durable row; Planner
// keeps the pattern and target current across restarts.
func ReconcileActivitySubscription(ctx context.Context, eventsBase, target string) error {
	base := strings.TrimRight(strings.TrimSpace(eventsBase), "/")
	if base == "" {
		resolved, err := discovery.ResolveScenarioURLDefault(ctx, "vrooli-events")
		if err != nil {
			return err
		}
		base = strings.TrimRight(resolved, "/")
	}
	if base == "" || strings.TrimSpace(target) == "" {
		return errors.New("Vrooli Events base URL and the Planner activity target are required")
	}
	client, err := eventbus.NewSubscriptionClient(base, &http.Client{Timeout: 10 * time.Second})
	if err != nil {
		return err
	}
	return client.EnsureNamedSubscription(ctx, ActivitySubscription(target))
}

// ActivitySubscription is the desired subscription row.
func ActivitySubscription(target string) eventbus.Subscription {
	return eventbus.Subscription{
		Name: ActivitySubscriptionName, OwnerScenario: workspaceaccess.Resource,
		EventPattern: machineactivity.EventPattern, DeliveryType: "webhook",
		DeliveryTarget: strings.TrimSpace(target), Enabled: true,
	}
}
