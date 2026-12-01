package aidoor

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/lpbsbatch"
)

var (
	ErrBatchUnauthenticated = errors.New("consumer authentication required")
	ErrBatchEntitlement     = errors.New("batch feature entitlement required")
	batchOperationID        = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`)
)

const batchProviderPath = "/api/v1/private/provider-routes/batch"
const batchCancellationCheckInterval = 200 * time.Millisecond

type BatchFeature struct {
	AppKey, MeterVersion string
	UnitsPerCredit       int64
	// InputUnits validates a single, bounded payload and derives reserved units.
	// The caller cannot supply duration, account, prices or a provider target.
	InputUnits    func(json.RawMessage) (int64, error)
	MaxInputBytes int64
	MaxCostMicros int64
	// FullDelivery requires an output for the entire accepted request. It is
	// used by synthesis, where an incomplete clip is never billable.
	FullDelivery   bool
	ValidateOutput func(json.RawMessage, BatchResult) error
}

// ValidateDelivery checks the structural policy required by the prepared-result door.
func (f BatchFeature) ValidateDelivery(workTimeout, deliveryWindow time.Duration) error {
	if f.InputUnits == nil || strings.TrimSpace(f.AppKey) == "" || strings.TrimSpace(f.MeterVersion) == "" ||
		f.UnitsPerCredit <= 0 || f.MaxInputBytes <= 0 || f.MaxCostMicros <= 0 {
		return errors.New("batch feature requires an app, a versioned meter, an input validator, and positive limits")
	}
	if f.FullDelivery && f.ValidateOutput == nil {
		return errors.New("full batch delivery requires an output validator")
	}
	if workTimeout <= 0 || deliveryWindow <= workTimeout || deliveryWindow >= 9*time.Minute {
		return errors.New("batch delivery window must exceed the positive work timeout and be shorter than nine minutes")
	}
	return nil
}

type BatchActor struct {
	Account, Actor, Tier string
}

type BatchResult struct {
	Text              string `json:"text"`
	Language          string `json:"language"`
	Audio             []byte `json:"audio,omitempty"`
	Format            string `json:"format,omitempty"`
	Voice             string `json:"voice,omitempty"`
	Provider          string `json:"provider"`
	Model             string `json:"model"`
	ReceiptID         string `json:"receipt_id"`
	ProviderReceiptID string `json:"-"`
	ProcessedSamples  int64  `json:"processed_samples,omitempty"`
	ProcessedUnits    int64  `json:"processed_units,omitempty"`
	CostMicros        int64  `json:"cost_micros"`
}

// BatchDoor composes the shared wallet with an explicitly registered,
// prepared-result feature. See Door for other LPBS inference contracts.
type BatchDoor struct {
	Door                        *Door
	Store                       BatchStore
	Features                    map[string]BatchFeature
	Authenticate                func(*http.Request, string, string) (BatchActor, error)
	Sign                        func(consumeridentity.CreditAssertionExpectation) (string, error)
	InsufficientFunds           error
	WorkTimeout, DeliveryWindow time.Duration
	ObserveRecovery             func(BatchRecoveryPass)
}

func (d *BatchDoor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/features/")
	featureID, operation, ok := strings.Cut(path, "/batch")
	feature, registered := d.Features[featureID]
	if !ok || !registered || (operation != "" && operation != "/ack") {
		fail(w, http.StatusNotFound, "batch feature unavailable")
		return
	}
	if d.Door == nil || d.Door.Wallet == nil || d.Store.DB == nil || d.Authenticate == nil || d.Sign == nil ||
		feature.ValidateDelivery(d.WorkTimeout, d.DeliveryWindow) != nil {
		fail(w, http.StatusServiceUnavailable, "batch authority unavailable")
		return
	}
	actor, err := d.Authenticate(r, feature.AppKey, featureID)
	if err != nil {
		switch {
		case errors.Is(err, ErrBatchUnauthenticated):
			fail(w, http.StatusUnauthorized, ErrBatchUnauthenticated.Error())
		case errors.Is(err, ErrBatchEntitlement):
			fail(w, http.StatusForbidden, ErrBatchEntitlement.Error())
		default:
			fail(w, http.StatusServiceUnavailable, "batch entitlement authority unavailable")
		}
		return
	}
	if actor.Account == "" || actor.Actor == "" || actor.Tier == "" {
		fail(w, http.StatusServiceUnavailable, "batch account authority unavailable")
		return
	}
	id := r.Header.Get("Idempotency-Key")
	if !batchOperationID.MatchString(id) {
		fail(w, http.StatusBadRequest, "canonical UUIDv4 Idempotency-Key required")
		return
	}
	scope := BatchScope{Account: actor.Account, Actor: actor.Actor, App: feature.AppKey, Feature: featureID,
		liveMode: d.Door.Wallet.FundingLiveMode()}
	switch {
	case r.Method == http.MethodPost && operation == "":
		d.execute(w, r, scope, actor.Tier, id, feature)
	case r.Method == http.MethodPost && operation == "/ack":
		d.ack(w, r, scope, id)
	case r.Method == http.MethodDelete && operation == "":
		d.release(w, r, scope, id)
	default:
		fail(w, http.StatusMethodNotAllowed, "batch method unavailable")
	}
}

func (d *BatchDoor) execute(w http.ResponseWriter, r *http.Request, scope BatchScope, tier, id string, feature BatchFeature) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, feature.MaxInputBytes))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, "batch input exceeds its limit")
		return
	}
	units, err := feature.InputUnits(raw)
	if err != nil || units <= 0 {
		fail(w, http.StatusBadRequest, "invalid batch input")
		return
	}
	fingerprint := sha256.Sum256(raw)
	digest := hex.EncodeToString(fingerprint[:])
	ctx := r.Context()
	delivery, err := d.Store.lookup(ctx, scope, id)
	if errors.Is(err, sql.ErrNoRows) {
		binding := batchBinding{BatchScope: scope, ID: id, Digest: digest, Meter: feature.MeterVersion, Units: units,
			UnitsPerCredit: feature.UnitsPerCredit, Credits: batchCredits(units, feature.UnitsPerCredit), MaxCostMicros: feature.MaxCostMicros,
			ExpiresAt: time.Now().UTC().Add(d.DeliveryWindow)}
		_, _, err = d.Door.Wallet.ReserveScopedCreditsWithAdmission(ctx, scope.Account, scope.Actor, tier, "ai_credits", scope.App, binding.Credits, id, d.Store.admission(binding))
		switch {
		case errors.Is(err, errBatchCanceledBeforeAdmission):
			fail(w, http.StatusGone, errBatchCanceledBeforeAdmission.Error())
			return
		case errors.Is(err, errBatchConflict):
			fail(w, http.StatusConflict, errBatchConflict.Error())
			return
		case d.InsufficientFunds != nil && errors.Is(err, d.InsufficientFunds):
			fail(w, http.StatusPaymentRequired, "insufficient credits")
			return
		case err != nil:
			fail(w, http.StatusServiceUnavailable, "batch reservation unavailable")
			return
		}
		delivery, err = d.Store.lookup(ctx, scope, id)
	}
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "batch state unavailable")
		return
	}
	if delivery.Digest != digest {
		fail(w, http.StatusConflict, errBatchConflict.Error())
		return
	}
	if delivery.Phase != "queued" || !delivery.ExpiresAt.After(time.Now()) {
		d.replay(w, ctx, delivery)
		return
	}
	// Once dispatch begins, losing the HTTP connection must not destroy a
	// retrievable result. Owner work and any cleanup have bounded deadlines.
	deadline := time.Now().Add(d.WorkTimeout)
	if delivery.ExpiresAt.Before(deadline) {
		deadline = delivery.ExpiresAt
	}
	work, cancel := context.WithDeadline(context.WithoutCancel(ctx), deadline)
	defer cancel()
	started, err := d.Store.start(work, delivery.batchBinding)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "batch dispatch fence unavailable")
		return
	}
	if !started {
		if refreshed, err := d.Store.lookup(work, scope, id); err == nil {
			d.replay(w, work, refreshed)
			return
		}
		fail(w, http.StatusServiceUnavailable, "batch state unavailable")
		return
	}
	result, err := d.dispatchWhileRunning(work, delivery.batchBinding, raw, feature)
	cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if err == nil {
		var prepared bool
		prepared, err = d.Store.prepare(cleanup, delivery.batchBinding, result)
		if err == nil && prepared {
			writeBatchResult(w, result)
			return
		}
	}
	// A result that never entered the delivery lifecycle cannot be billed.
	// Cancel fences any late result before releasing its wallet hold.
	if err := d.cancel(cleanup, delivery); err != nil {
		fail(w, http.StatusServiceUnavailable, "batch release pending")
		return
	}
	fail(w, http.StatusBadGateway, "batch produced no deliverable result")
}

func (d *BatchDoor) replay(w http.ResponseWriter, ctx context.Context, delivery batchDelivery) {
	if !delivery.ExpiresAt.After(time.Now()) {
		if delivery.Phase != "delivered" && delivery.Phase != "acking" {
			if err := d.cancel(ctx, delivery); err != nil {
				fail(w, http.StatusServiceUnavailable, "batch release pending")
				return
			}
		}
		fail(w, http.StatusGone, "batch delivery window expired")
		return
	}
	switch delivery.Phase {
	case "ready", "acking", "delivered":
		writeBatchResult(w, delivery.Result)
	case "releasing", "released":
		if err := d.cancel(ctx, delivery); err != nil {
			fail(w, http.StatusServiceUnavailable, "batch release pending")
			return
		}
		fail(w, http.StatusGone, "batch released")
	default:
		if delivery.Phase == "queued" || delivery.Phase == "running" {
			w.Header().Set(lpbsbatch.StateHeader, lpbsbatch.StatePending)
		}
		fail(w, http.StatusServiceUnavailable, "batch execution pending")
	}
}

func (d *BatchDoor) dispatchWhileRunning(ctx context.Context, b batchBinding, raw json.RawMessage, feature BatchFeature) (BatchResult, error) {
	if running, err := d.Store.isRunning(ctx, b); err != nil || !running {
		return BatchResult{}, errors.New("batch dispatch authority unavailable")
	}
	dispatch, cancel := context.WithCancel(ctx)
	defer cancel()
	unwatch := d.Store.watchRunning(dispatch, b, cancel)
	defer unwatch()
	result, err := d.dispatch(dispatch, b, raw, feature)
	if err == nil && dispatch.Err() != nil {
		return BatchResult{}, dispatch.Err()
	}
	return result, err
}

func (d *BatchDoor) dispatch(ctx context.Context, b batchBinding, raw json.RawMessage, feature BatchFeature) (BatchResult, error) {
	assertion, err := d.Sign(consumeridentity.CreditAssertionExpectation{
		BusinessAccountID: b.Account, ActorID: b.Actor, AppKey: b.App, FeatureID: b.Feature,
		MaxCredits: b.Credits, MaxCostMicros: b.MaxCostMicros, Audience: consumeridentity.CreditGatewayAudience,
		OperationID: b.ID, Source: consumeridentity.CreditAssertionSource,
	})
	if err != nil || assertion == "" {
		return BatchResult{}, errors.New("batch credit assertion unavailable")
	}
	resp, err := d.Door.postWithAssertion(ctx, batchProviderPath, map[string]any{
		"operation_id": b.ID, "business_account_id": b.Account, "actor_id": b.Actor,
		"app_key": b.App, "feature_id": b.Feature, "max_credits": b.Credits,
		"max_cost_micros": b.MaxCostMicros, "payload": raw,
	}, assertion)
	if err != nil {
		return BatchResult{}, err
	}
	defer resp.Body.Close()
	var result BatchResult
	if resp.StatusCode != http.StatusOK || lpbsbatch.DecodeReceipt(resp.Body, b.Feature, &result) != nil ||
		result.ReceiptID == "" || result.Model == "" || result.Provider == "" || result.units() <= 0 ||
		result.units() > b.Units || result.CostMicros < 0 || result.CostMicros > b.MaxCostMicros ||
		(b.Feature == lpbsbatch.TranscriptionFeature && result.ProcessedSamples <= 0) {
		return BatchResult{}, errors.New("invalid batch provider receipt")
	}
	if feature.FullDelivery && result.units() != b.Units {
		return BatchResult{}, errors.New("batch provider output is incomplete")
	}
	if b.Feature == lpbsbatch.PresetSynthesisFeature && !validPresetDelivery(raw, result) {
		return BatchResult{}, errors.New("invalid batch provider receipt")
	}
	if feature.ValidateOutput != nil {
		if err := feature.ValidateOutput(raw, result); err != nil {
			return BatchResult{}, err
		}
	}
	// The provider identifier can be predictable from the request. An
	// independent delivery token demonstrates access to this prepared result.
	result.ProviderReceiptID, result.ReceiptID = result.ReceiptID, randomID()
	return result, nil
}

func validPresetDelivery(raw json.RawMessage, result BatchResult) bool {
	input, err := lpbsbatch.DecodePresetSynthesisInput(raw)
	if err != nil {
		return false
	}
	units, err := input.Units()
	return err == nil && result.Format == lpbsbatch.PresetWAVFormat && result.Voice == input.Voice &&
		result.ProcessedSamples == 0 && result.ProcessedUnits == int64(units) && lpbsbatch.ValidPresetWAV(result.Audio)
}

func (d *BatchDoor) ack(w http.ResponseWriter, r *http.Request, scope BatchScope, id string) {
	var acknowledgement struct {
		ReceiptID string `json:"receipt_id"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&acknowledgement) != nil || acknowledgement.ReceiptID == "" || decoder.Decode(new(any)) != io.EOF {
		fail(w, http.StatusBadRequest, "batch receipt required")
		return
	}
	ctx, stop := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer stop()
	delivery, err := d.Store.lookup(ctx, scope, id)
	if err != nil {
		fail(w, http.StatusConflict, "batch delivery unavailable")
		return
	}
	if delivery.Result.ReceiptID != acknowledgement.ReceiptID {
		fail(w, http.StatusConflict, "batch receipt does not match")
		return
	}
	if delivery.Phase == "ready" {
		_, err := d.Door.Wallet.AcknowledgeReservation(ctx, delivery.Account, delivery.Actor, delivery.App, delivery.ID,
			func(ctx context.Context, tx *sql.Tx) (bool, error) { return d.Store.acknowledge(ctx, tx, delivery) })
		if err != nil {
			fail(w, http.StatusServiceUnavailable, "batch acknowledgement unavailable")
			return
		}
		delivery, err = d.Store.lookup(ctx, scope, id)
		if err != nil {
			fail(w, http.StatusServiceUnavailable, "batch acknowledgement unavailable")
			return
		}
	}
	switch delivery.Phase {
	case "delivered":
		w.WriteHeader(http.StatusNoContent)
	case "acking":
		if err := d.finalize(ctx, delivery); err != nil {
			fail(w, http.StatusServiceUnavailable, "batch settlement pending")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		fail(w, http.StatusConflict, "batch cannot be acknowledged")
	}
}

func (d *BatchDoor) finalize(ctx context.Context, delivery batchDelivery) error {
	if delivery.ProcessedUnits <= 0 || delivery.ProcessedUnits > delivery.Units ||
		delivery.UnitsPerCredit <= 0 || delivery.CostMicros < 0 || delivery.CostMicros > delivery.MaxCostMicros ||
		delivery.SettlementModel == "" || delivery.SettlementProvider == "" {
		return errors.New("batch settlement measurement unavailable")
	}
	charge := batchCredits(delivery.ProcessedUnits, delivery.UnitsPerCredit)
	if err := d.Door.Wallet.FinalizeFeatureReservationWithCost(ctx, delivery.Account, delivery.ID, charge,
		delivery.App, delivery.SettlementModel, delivery.CostMicros, 0, 0, delivery.SettlementProvider, delivery.Feature); err != nil {
		return err
	}
	return d.Store.markDelivered(ctx, delivery)
}

func (d *BatchDoor) release(w http.ResponseWriter, r *http.Request, scope BatchScope, id string) {
	ctx, stop := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer stop()
	delivery, err := d.Store.lookup(ctx, scope, id)
	if errors.Is(err, sql.ErrNoRows) {
		recorded, recordErr := d.Store.recordPreAdmissionCancellation(ctx, scope, id)
		if recordErr != nil {
			fail(w, http.StatusServiceUnavailable, "batch cancellation unavailable")
			return
		}
		if recorded {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		delivery, err = d.Store.lookup(ctx, scope, id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusConflict, "batch cannot be canceled")
		return
	}
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "batch cancellation unavailable")
		return
	}
	if err := d.cancel(ctx, delivery); err != nil {
		if errors.Is(err, errBatchConflict) {
			fail(w, http.StatusConflict, "batch cannot be canceled after acknowledgement")
		} else {
			fail(w, http.StatusServiceUnavailable, "batch release pending")
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (d *BatchDoor) cancel(ctx context.Context, delivery batchDelivery) error {
	if delivery.Phase == "released" {
		return nil
	}
	canceled, err := d.Store.cancel(ctx, delivery)
	if err != nil {
		return err
	}
	if !canceled {
		latest, err := d.Store.lookup(ctx, delivery.BatchScope, delivery.ID)
		if err == nil && latest.Phase == "released" {
			return nil
		}
		return errBatchConflict
	}
	if err := d.Door.Wallet.ReleaseReservation(ctx, delivery.Account, delivery.ID); err != nil {
		return err
	}
	return d.Store.markReleased(ctx, delivery)
}

func batchCredits(units, unitsPerCredit int64) int64 {
	return 1 + (units-1)/unitsPerCredit
}

func (r BatchResult) units() int64 {
	switch {
	case r.ProcessedUnits == 0:
		return r.ProcessedSamples
	case r.ProcessedSamples == 0:
		return r.ProcessedUnits
	default:
		return 0
	}
}

func writeBatchResult(w http.ResponseWriter, result BatchResult) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}
