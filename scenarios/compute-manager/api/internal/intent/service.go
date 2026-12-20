package intent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"compute-manager/internal/clock"
	"compute-manager/internal/instance"
	"compute-manager/internal/provider"
	"github.com/google/uuid"
)

type State string

const (
	// StateReserving is retained for durable rows written by older releases.
	StateReserving State = "reserving"
	StateOpen      State = "open"
	StateFulfilled State = "fulfilled"
	StateRefused   State = "refused"
	// StateAbandoned is a legacy terminal state; new failures use StateRefused.
	StateAbandoned State = "abandoned"
)

var ErrInvalidTransition = errors.New("invalid intent state transition")

func CanTransition(from, to State) bool {
	if from == StateOpen {
		return to == StateFulfilled || to == StateRefused
	}
	return from == StateReserving &&
		(to == StateFulfilled || to == StateRefused || to == StateAbandoned)
}

func validState(state State) bool {
	return state == StateReserving || state == StateOpen || state == StateFulfilled || state == StateRefused || state == StateAbandoned
}

type Record struct {
	ID             string
	IdempotencyKey string
	RequestedBy    string
	Provider       string
	Spec           map[string]any
	ReservationID  string
	State          State
	InstanceID     string
	CreatedAt      time.Time
	ResolvedAt     time.Time
	rental         *instance.Record
}

type Store interface {
	Create(context.Context, Record) (Record, error)
	GetByIDOrKey(context.Context, string) (Record, error)
	SaveOpen(context.Context, Record) error
	Transition(context.Context, State, Record) error
}

type OpenStore interface {
	ListOpen(context.Context) ([]Record, error)
}

type Service struct {
	Store     Store
	Provider  provider.Provider
	Providers *provider.Registry
	Now       func() time.Time
}

type Request struct {
	IdempotencyKey string
	RequestedBy    string
	Provider       string
	Spec           provider.Spec
	Enroll         bool
}

// RecoverOpen matches provider resources carrying an intent tag to durable
// open intents left behind by a lost create response. It never creates or
// destroys a provider resource.
func (s Service) RecoverOpen(ctx context.Context) ([]Record, error) {
	store, ok := s.Store.(OpenStore)
	if !ok {
		return nil, nil
	}
	open, err := store.ListOpen(ctx)
	if err != nil {
		return nil, err
	}
	recovered := make([]Record, 0)
	now := clock.System{}.Now
	if s.Now != nil {
		now = s.Now
	}
	observedByProvider := make(map[string]map[string]provider.Instance)
	// A failed provider or ambiguous target must remain visible without
	// starving a later rental of its cleanup deadline. One inventory read
	// (successful or failed) per provider is enough for this sweep.
	unavailable := make(map[string]error)
	var failures []error
	for _, record := range open {
		if err := ctx.Err(); err != nil {
			return recovered, errors.Join(err, errors.Join(failures...))
		}
		if unavailable[record.Provider] != nil {
			continue
		}
		selected, selectErr := s.providerFor(record.Provider)
		if selectErr != nil {
			unavailable[record.Provider] = selectErr
			failures = append(failures, selectErr)
			continue
		}
		var item provider.Instance
		var found bool
		if reconciler, supported := selected.(provider.IntentRecoveryProvider); supported {
			item, found, err = reconciler.RecoverIntent(ctx, recoveryRequest(record))
			if err != nil {
				failures = append(failures, fmt.Errorf("recover intent %q with exact provider target: %w", record.ID, err))
				continue
			}
		} else {
			byIntent, loaded := observedByProvider[record.Provider]
			if !loaded {
				observed, listErr := selected.List(ctx)
				if listErr != nil {
					unavailable[record.Provider] = listErr
					failures = append(failures, listErr)
					continue
				}
				byIntent = make(map[string]provider.Instance)
				for _, candidate := range observed {
					if id := candidate.Tags["vrooli-intent-id"]; id != "" {
						if prior, ok := byIntent[id]; ok && prior.ID != candidate.ID {
							// Never choose a provider resource by list order.
							byIntent[id] = provider.Instance{}
						} else {
							byIntent[id] = candidate
						}
					}
				}
				observedByProvider[record.Provider] = byIntent
			}
			item, found = byIntent[record.ID]
		}
		if !found {
			continue
		}
		if owner := item.Tags["vrooli-tenant"]; item.ID == "" || owner != "" && owner != record.RequestedBy {
			failures = append(failures, fmt.Errorf("ambiguous provider match for open intent %q", record.ID))
			continue
		}
		if err := s.Fulfill(ctx, &record, item, now().UTC()); err != nil {
			failures = append(failures, err)
			continue
		}
		recovered = append(recovered, record)
	}
	return recovered, errors.Join(failures...)
}

func (s Service) providerFor(name string) (provider.Provider, error) {
	if s.Providers != nil {
		return s.Providers.Get(name)
	}
	if s.Provider != nil && s.Provider.Name() == name {
		return s.Provider, nil
	}
	return nil, fmt.Errorf("provider %q is unavailable for intent recovery", name)
}

func recoveryRequest(record Record) provider.IntentRecoveryRequest {
	facts := make(map[string]string)
	if selected, ok := record.Spec["akash_lease"].(map[string]any); ok {
		for key, raw := range selected {
			if value, ok := raw.(string); ok {
				facts[key] = value

			}
		}
	}
	return provider.IntentRecoveryRequest{IntentID: record.ID, IdempotencyKey: record.IdempotencyKey, Provider: record.Provider, Facts: facts}
}

// CreateIntent durably records the requested operation before any external
// reservation or provider call.
func (s Service) CreateIntent(ctx context.Context, req Request) (Record, error) {
	if req.IdempotencyKey == "" {
		return Record{}, fmt.Errorf("idempotency key is required")
	}
	if existing, err := s.Store.GetByIDOrKey(ctx, req.IdempotencyKey); err == nil {
		// Even an open intent may already have reached the provider. Only a
		// successful new insert grants the caller permission to provision.
		if existing.RequestedBy != req.RequestedBy || existing.IdempotencyKey != req.IdempotencyKey {
			return Record{}, fmt.Errorf("idempotency key unavailable")
		}
		return existing, fmt.Errorf("existing intent %q in state %q requires reconciliation; provider create was not repeated", req.IdempotencyKey, existing.State)
	} else if !errors.Is(err, ErrNotFound) {
		return Record{}, err
	}
	now := clock.System{}.Now
	if s.Now != nil {
		now = s.Now
	}
	spec := map[string]any{"region": req.Spec.Region, "size": req.Spec.Size, "ipv4": req.Spec.IPv4, "image": req.Spec.Image}
	if expiry := req.Spec.Tags["vrooli-expiry"]; (req.Provider == "hetzner" || req.Provider == "digitalocean") && expiry != "" {
		until, err := time.Parse(time.RFC3339Nano, expiry)
		if err != nil || until.IsZero() {
			return Record{}, errors.New("invalid provider rental expiry")
		}
		spec["expires_at"] = formatTime(until)
		if req.Enroll {
			spec["enroll"] = true
		}
	}
	// Adopted targets are operator-owned facts needed to validate an exact
	// replay after a lost response. Persist only non-secret connection metadata;
	// credentials are deliberately not part of provider.Spec or intent JSON.
	if target := req.Spec.AdoptedTarget; target != nil {
		spec["adopted_target"] = map[string]any{
			"host":         target.Host,
			"user":         target.User,
			"display_name": target.DisplayName,
		}
	}
	if req.Provider == "akash" {
		// This explicit allowlist is the durable intent-to-bid attribution used
		// for exact lookup after a lost response. Do not persist arbitrary tags.
		akashFacts := map[string]any{
			"dseq": req.Spec.Tags["akash-dseq"], "gseq": req.Spec.Tags["akash-gseq"],
			"oseq": req.Spec.Tags["akash-oseq"], "provider": req.Spec.Tags["akash-provider"],
			"rate_amount": req.Spec.Tags["akash-rate-amount"], "rate_denom": req.Spec.Tags["akash-rate-denom"],
			"lifetime_seconds": req.Spec.Tags["akash-lifetime-seconds"],
		}
		spec["akash_lease"] = akashFacts
	}
	record, err := s.Store.Create(ctx, Record{IdempotencyKey: req.IdempotencyKey, RequestedBy: req.RequestedBy, Provider: req.Provider, Spec: spec, CreatedAt: now().UTC(), State: StateOpen})
	if err != nil {
		return Record{}, err
	}
	return record, nil
}

// Fulfill binds an observed provider resource to its original rental deadline.
// A write failure leaves the open intent recoverable by the same tagged read.
func (s Service) Fulfill(ctx context.Context, record *Record, target provider.Instance, now time.Time) error {
	if target.ID == "" {
		return errors.New("provider instance identity missing")
	}
	if raw, ok := record.Spec["expires_at"].(string); ok {
		expiry, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil || expiry.IsZero() || target.CreatedAt.IsZero() || record.ReservationID == "" || target.Region != record.Spec["region"] || target.Size != record.Spec["size"] {
			return errors.New("observed rental does not match the admitted machine")
		}
		if record.Provider == "hetzner" {
			tags := target.Tags
			bound := tags["vrooli-binding"] == provider.RentalBinding(record.ID, record.RequestedBy, record.IdempotencyKey)
			legacy := tags["vrooli-binding"] == "" && tags["vrooli-tenant"] == record.RequestedBy && tags["vrooli-request"] == record.IdempotencyKey
			if tags["vrooli-managed"] != "compute-manager" || tags["vrooli-intent-id"] != record.ID || (!bound && !legacy) {
				return errors.New("observed Hetzner rental does not match the purchase")
			}
		}
		record.rental = &instance.Record{ID: target.ID, Provider: record.Provider, ProviderInstanceID: target.ID, State: "INSTANCE_STATE_RUNNING", Region: target.Region, Size: target.Size, Image: target.Image, Address: target.Address, SSHUser: target.SSHUser, SSHPort: target.SSHPort, Tenant: record.RequestedBy, ReservationID: record.ReservationID, SpendIdempotencyKey: record.IdempotencyKey, ExpiresAt: expiry, CreatedAt: target.CreatedAt, RunningAt: now}
		defer func() { record.rental = nil }()
	}
	record.InstanceID = target.ID
	record.ResolvedAt = now
	return s.Transition(ctx, record, StateFulfilled)
}

// Transition is the sole domain owner for persisted intent state changes.
func (s Service) Transition(ctx context.Context, record *Record, to State) error {
	if record == nil || !CanTransition(record.State, to) {
		return fmt.Errorf("%w: %q -> %q", ErrInvalidTransition, stateOf(record), to)
	}
	from := record.State
	record.State = to
	if err := s.Store.Transition(ctx, from, *record); err != nil {
		record.State = from
		return err
	}
	return nil
}

func stateOf(record *Record) State {
	if record == nil {
		return ""
	}
	return record.State
}

// SaveOpen persists reservation metadata without allowing an arbitrary state change.
func (s Service) SaveOpen(ctx context.Context, record Record) error {
	if record.State != StateOpen {
		return fmt.Errorf("%w: open metadata save has state %q", ErrInvalidTransition, record.State)
	}
	return s.Store.SaveOpen(ctx, record)
}

type SQLStore struct {
	DB  *sql.DB
	Now func() time.Time
}

func (s SQLStore) ListOpen(ctx context.Context) ([]Record, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,idempotency_key,requested_by,provider,spec_json,reservation_id,state,instance_id,created_at,resolved_at FROM instance_intents WHERE state IN (?,?) ORDER BY created_at`, StateOpen, StateReserving)
	if err != nil {
		return nil, fmt.Errorf("list open intents: %w", err)
	}
	defer rows.Close()
	result := make([]Record, 0)
	for rows.Next() {
		var record Record
		var spec, created, resolved string
		if err := rows.Scan(&record.ID, &record.IdempotencyKey, &record.RequestedBy, &record.Provider, &spec, &record.ReservationID, &record.State, &record.InstanceID, &created, &resolved); err != nil {
			return nil, fmt.Errorf("scan open intent: %w", err)
		}
		if err := json.Unmarshal([]byte(spec), &record.Spec); err != nil {
			return nil, fmt.Errorf("decode open intent spec: %w", err)
		}
		if record.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
			return nil, fmt.Errorf("parse open intent created_at: %w", err)
		}
		if resolved != "" {
			if record.ResolvedAt, err = time.Parse(time.RFC3339Nano, resolved); err != nil {
				return nil, fmt.Errorf("parse open intent resolved_at: %w", err)
			}
		}
		result = append(result, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate open intents: %w", err)
	}
	return result, nil
}

var ErrNotFound = errors.New("intent not found")

func (s SQLStore) Create(ctx context.Context, record Record) (Record, error) {
	if record.ID == "" {
		record.ID = uuid.NewString()
	}
	if record.CreatedAt.IsZero() {
		now := s.Now
		if now == nil {
			now = clock.System{}.Now
		}
		record.CreatedAt = now().UTC()
	}
	if record.State == "" {
		record.State = StateOpen
	}
	if record.State != StateOpen {
		return Record{}, fmt.Errorf("%w: create state %q", ErrInvalidTransition, record.State)
	}
	spec, err := json.Marshal(record.Spec)
	if err != nil {
		return Record{}, fmt.Errorf("marshal intent spec: %w", err)
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO instance_intents (id,idempotency_key,requested_by,provider,spec_json,reservation_id,state,instance_id,created_at,resolved_at) VALUES (?,?,?,?,?,?,?,?,?,?)`, record.ID, record.IdempotencyKey, record.RequestedBy, record.Provider, string(spec), record.ReservationID, record.State, record.InstanceID, record.CreatedAt.UTC().Format(time.RFC3339Nano), formatTime(record.ResolvedAt))
	if err != nil {
		return Record{}, fmt.Errorf("create intent: %w", err)
	}
	return record, nil
}

func (s SQLStore) GetByIDOrKey(ctx context.Context, value string) (Record, error) {
	var r Record
	var spec, created, resolved string
	err := s.DB.QueryRowContext(ctx, `SELECT id,idempotency_key,requested_by,provider,spec_json,reservation_id,state,instance_id,created_at,resolved_at FROM instance_intents WHERE id=? OR idempotency_key=? LIMIT 1`, value, value).Scan(&r.ID, &r.IdempotencyKey, &r.RequestedBy, &r.Provider, &spec, &r.ReservationID, &r.State, &r.InstanceID, &created, &resolved)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, fmt.Errorf("get intent: %w", err)
	}
	if !validState(r.State) {
		return Record{}, fmt.Errorf("invalid persisted intent state %q", r.State)
	}
	if r.Spec = map[string]any{}; spec != "" {
		if err := json.Unmarshal([]byte(spec), &r.Spec); err != nil {
			return Record{}, fmt.Errorf("decode intent spec: %w", err)
		}
	}
	if r.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return Record{}, fmt.Errorf("parse intent created_at: %w", err)
	}
	if resolved != "" {
		r.ResolvedAt, err = time.Parse(time.RFC3339Nano, resolved)
		if err != nil {
			return Record{}, fmt.Errorf("parse intent resolved_at: %w", err)
		}
	}
	return r, nil
}

func (s SQLStore) SaveOpen(ctx context.Context, r Record) error {
	if r.State != StateOpen {
		return fmt.Errorf("%w: save-open state %q", ErrInvalidTransition, r.State)
	}
	spec, err := json.Marshal(r.Spec)
	if err != nil {
		return err
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE instance_intents SET reservation_id=?,spec_json=? WHERE id=? AND state=?`, r.ReservationID, string(spec), r.ID, StateOpen)
	if err != nil {
		return fmt.Errorf("save open intent: %w", err)
	}
	if n, err := result.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("save open intent: %w", ErrNotFound)
	}
	return nil
}

func (s SQLStore) Transition(ctx context.Context, from State, r Record) error {
	if !CanTransition(from, r.State) {
		return fmt.Errorf("%w: %q -> %q", ErrInvalidTransition, from, r.State)
	}
	spec, err := json.Marshal(r.Spec)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE instance_intents SET reservation_id=?,state=?,instance_id=?,resolved_at=?,spec_json=? WHERE id=? AND state=? AND (reservation_id='' OR reservation_id=?)`, r.ReservationID, r.State, r.InstanceID, formatTime(r.ResolvedAt), string(spec), r.ID, from, r.ReservationID)
	if err != nil {
		return fmt.Errorf("transition intent: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return fmt.Errorf("transition intent: %w", ErrNotFound)
	}
	// A paid intent and its held reservation must name the same target
	// atomically, whether the provider replied or recovery found it later.
	if r.State == StateFulfilled && r.ReservationID != "" {
		if r.InstanceID == "" {
			return errors.New("fulfilled reservation requires a provider instance")
		}
		linked, err := tx.ExecContext(ctx, `UPDATE reservations SET instance_id=? WHERE id=? AND intent_id=? AND state='held' AND meter_key='compute_minutes' AND (instance_id='' OR instance_id=?)`, r.InstanceID, r.ReservationID, r.ID, r.InstanceID)
		if err != nil {
			return fmt.Errorf("link reservation to fulfilled intent: %w", err)
		}
		if n, err := linked.RowsAffected(); err != nil || n != 1 {
			return errors.New("fulfilled intent does not match its reservation")
		}
		if _, bounded := r.Spec["expires_at"]; bounded {
			if r.rental == nil {
				return errors.New("provider rental requires the observed expiry record")
			}
			repo := instance.Repository{DB: tx}
			if err := repo.InsertRental(ctx, *r.rental); err != nil {
				return fmt.Errorf("save expiring rental: %w", err)
			}
			if r.Spec["enroll"] == true && r.rental.Address != "" {
				if err := repo.QueueEnrollment(ctx, *r.rental, r.ResolvedAt, r.Spec["bootstrap_missing"] == true); err != nil {
					return fmt.Errorf("queue original enrollment: %w", err)
				}
			}
		}
	}
	return tx.Commit()
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
