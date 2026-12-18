package browser

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/retention"
)

type ownerCleanupEstimate = retention.CleanupEstimate
type ownerCleanupItem = retention.CleanupItem
type ownerCleanupPreview = retention.CleanupPreview
type ownerCleanupApplyResponse = retention.CleanupApplyResponse

type ownerCleanupApply struct {
	ProviderID     string              `json:"provider_id"`
	Preview        ownerCleanupPreview `json:"preview"`
	IdempotencyKey string              `json:"idempotency_key"`
	ApprovalMode   string              `json:"approval_mode"`
}

type ownerCleanupRoutes struct {
	planner *retention.Service
}

func registerOwnerCleanupRoutes(r chi.Router, planner *retention.Service) {
	// The planner owns ordinary storage. A test process may only dispose
	// its own roots through the lease owner.
	r = r.With(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if coredb.IsTestMode(req.Context()) {
				http.Error(w, "dispose test evidence through its lease", http.StatusPreconditionFailed)
				return
			}
			next.ServeHTTP(w, req)
		})
	})
	s := &ownerCleanupRoutes{planner: planner}
	r.Post("/api/v1/browser/executions/{executionID}/purge-preview", s.exactPurgePreview)
	r.Post("/api/v1/browser/executions/{executionID}/purge", s.exactPurgeApply)
	r.Get("/api/v1/browser/cleanup/estimate", s.estimate)
	r.Post("/api/v1/browser/cleanup/preview", s.preview)
	r.Post("/api/v1/browser/cleanup/apply", s.apply)
}

type exactPurgeApplyRequest struct {
	Confirmation string                      `json:"confirmation"`
	Preview      retention.ExactPurgePreview `json:"preview"`
}

func (s *ownerCleanupRoutes) exactPurgePreview(w http.ResponseWriter, r *http.Request) {
	id, ok := parseExactPurgeExecutionID(chi.URLParam(r, "executionID"))
	if !ok {
		http.Error(w, "executionID must be a UUID", http.StatusBadRequest)
		return
	}
	if s.planner == nil {
		http.Error(w, "retention planner is not configured", http.StatusServiceUnavailable)
		return
	}
	preview, err := s.planner.PreviewExactPurge(r.Context(), id)
	if err != nil {
		http.Error(w, exactPurgeMessage(err), exactPurgeStatus(err))
		return
	}
	writeOwnerCleanupJSON(w, preview)
}

func (s *ownerCleanupRoutes) exactPurgeApply(w http.ResponseWriter, r *http.Request) {
	id, ok := parseExactPurgeExecutionID(chi.URLParam(r, "executionID"))
	if !ok {
		http.Error(w, "executionID must be a UUID", http.StatusBadRequest)
		return
	}
	var req exactPurgeApplyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "confirmation and exact preview metadata are required", http.StatusBadRequest)
		return
	}
	if s.planner == nil {
		http.Error(w, "retention planner is not configured", http.StatusServiceUnavailable)
		return
	}
	result, err := s.planner.PurgeExact(r.Context(), id, req.Confirmation, req.Preview)
	if err != nil {
		http.Error(w, exactPurgeMessage(err), exactPurgeStatus(err))
		return
	}
	writeOwnerCleanupJSON(w, struct {
		retention.ExactPurgePreview
		Deleted bool `json:"deleted"`
	}{ExactPurgePreview: result, Deleted: true})
}

func parseExactPurgeExecutionID(raw string) (uuid.UUID, bool) {
	id, err := uuid.Parse(raw)
	return id, err == nil && id != uuid.Nil
}

func exactPurgeStatus(err error) int {
	switch {
	case errors.Is(err, retention.ErrExactExecutionMissing):
		return http.StatusNotFound
	case errors.Is(err, retention.ErrExactExecutionActive), errors.Is(err, retention.ErrExactArtifactShared), errors.Is(err, retention.ErrExactArtifactMissing):
		return http.StatusConflict
	case errors.Is(err, retention.ErrExactConfirmation), errors.Is(err, retention.ErrExactPreviewChanged):
		return http.StatusPreconditionFailed
	default:
		return http.StatusServiceUnavailable
	}
}

func exactPurgeMessage(err error) string {
	switch {
	case errors.Is(err, retention.ErrExactExecutionMissing):
		return "execution was not found"
	case errors.Is(err, retention.ErrExactExecutionActive):
		return "execution is not terminal"
	case errors.Is(err, retention.ErrExactArtifactShared), errors.Is(err, retention.ErrExactArtifactOverlap):
		return "artifact ownership overlaps another execution"
	case errors.Is(err, retention.ErrExactArtifactMissing):
		return "execution artifact directory is missing"
	case errors.Is(err, retention.ErrExactConfirmation):
		return "confirmation must exactly match the execution UUID"
	case errors.Is(err, retention.ErrExactPreviewChanged):
		return "execution metadata or artifact inventory changed after preview"
	case errors.Is(err, retention.ErrExactInventoryInvalid):
		return "execution artifact ownership inventory is incomplete or invalid"
	default:
		return "exact purge could not complete; inspect the target before retrying"
	}
}

func (s *ownerCleanupRoutes) sweep(r *http.Request, ids []uuid.UUID, captureIDs, recordingIDs map[string]struct{}, estimatedBytes map[uuid.UUID]int64, recoveryOnly bool) (*retention.Report, []retention.CleanupItem, int64, int, int64, error) {
	if s.planner == nil {
		return nil, nil, 0, 0, 0, errors.New("retention planner is not configured")
	}
	seconds := retention.ParseCleanupAge(r.URL.Query().Get("min_age_seconds"))
	keep, _ := strconv.Atoi(r.URL.Query().Get("keep_count"))
	maxBytes := retention.ParseCleanupMaxBytes(r.URL.Query().Get("max_bytes"))
	return s.planner.CleanupSweep(r.Context(), false, ids, captureIDs, recordingIDs, estimatedBytes, seconds, keep, maxBytes, recoveryOnly)
}

func (s *ownerCleanupRoutes) estimate(w http.ResponseWriter, r *http.Request) {
	recoveryOnly := r.Header.Get("X-Vrooli-Recovery-Only") == "true"
	report, captures, maxBytes, keep, seconds, err := s.sweep(r, nil, nil, nil, nil, recoveryOnly)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	bytes, count := report.EstimatedBytes, report.RemovedCount
	for _, item := range captures {
		bytes += item.Bytes
		count++
	}
	writeOwnerCleanupJSON(w, ownerCleanupEstimate{ProviderID: "device-control", EstimatedBytes: bytes, ItemCount: count, MinAgeSeconds: seconds, KeepCount: keep, MaxBytes: maxBytes, ObservedAt: time.Now().UTC()})
}

func (s *ownerCleanupRoutes) preview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Estimate ownerCleanupEstimate `json:"estimate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid cleanup preview", http.StatusBadRequest)
		return
	}
	r2 := r.Clone(r.Context())
	q := r2.URL.Query()
	q.Set("min_age_seconds", strconv.FormatInt(req.Estimate.MinAgeSeconds, 10))
	q.Set("keep_count", strconv.Itoa(req.Estimate.KeepCount))
	q.Set("max_bytes", strconv.FormatInt(req.Estimate.MaxBytes, 10))
	r2.URL.RawQuery = q.Encode()
	recoveryOnly := r.Header.Get("X-Vrooli-Recovery-Only") == "true"
	report, captures, maxBytes, keep, seconds, err := s.sweep(r2, nil, nil, nil, nil, recoveryOnly)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	items := make([]ownerCleanupItem, 0, len(report.Removed)+len(captures))
	for _, item := range report.Removed {
		items = append(items, ownerCleanupItem{ID: item.ExecutionID.String(), Path: item.ArtifactDir, Bytes: item.EstimatedBytes, AgeSeconds: retentionItemAgeSeconds(item)})
	}
	for _, item := range captures {
		items = append(items, item)
	}
	writeOwnerCleanupJSON(w, ownerCleanupPreview{ProviderID: "device-control", Items: items, Warnings: report.StorageWarnings(), MinAgeSeconds: seconds, KeepCount: keep, MaxBytes: maxBytes})
}

func retentionItemAgeSeconds(item retention.Item) int64 {
	observed := item.StartedAt
	if item.CompletedAt != nil && !item.CompletedAt.IsZero() {
		observed = *item.CompletedAt
	}
	if observed.IsZero() {
		return 0
	}
	age := int64(time.Since(observed).Seconds())
	if age < 0 {
		return 0
	}
	return age
}

func (s *ownerCleanupRoutes) apply(w http.ResponseWriter, r *http.Request) {
	var req ownerCleanupApply
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.IdempotencyKey == "" {
		http.Error(w, "idempotency_key and valid cleanup preview are required", http.StatusBadRequest)
		return
	}
	delegatedRecovery := r.Header.Get("X-Vrooli-Recovery-Lock") == "held-by-storage-manager"
	if !cleanupApprovalAllowed(req.ApprovalMode, delegatedRecovery) {
		http.Error(w, "owner or operator approval is required", http.StatusForbidden)
		return
	}
	if s.planner == nil {
		http.Error(w, "retention planner is not configured", http.StatusServiceUnavailable)
		return
	}
	recoveryOnly := r.Header.Get("X-Vrooli-Recovery-Only") == "true"
	result, err := s.planner.ApplyCleanup(r.Context(), req.Preview, req.IdempotencyKey, recoveryOnly, delegatedRecovery)
	if err != nil {
		status := http.StatusServiceUnavailable
		http.Error(w, err.Error(), cleanupApplyStatus(err, status))
		return
	}
	writeOwnerCleanupJSON(w, result)
}

func cleanupApprovalAllowed(mode string, delegatedRecovery bool) bool {
	return mode == "owner" || mode == "operator" || delegatedRecovery && mode == "none"
}

func cleanupApplyStatus(err error, fallback int) int {
	if errors.Is(err, retention.ErrInvalidCleanupPreview) {
		return http.StatusBadRequest
	}
	if errors.Is(err, retention.ErrRecoveryLockHeld) {
		return http.StatusConflict
	}
	return fallback
}

func writeOwnerCleanupJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
