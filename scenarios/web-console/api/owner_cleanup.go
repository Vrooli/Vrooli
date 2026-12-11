package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	coreRetention "github.com/vrooli/api-core/retention"
	"github.com/vrooli/api-core/storage"
	platform "github.com/vrooli/platform-go"
	"web-console/internal/continuity"
	"web-console/internal/sessionstore"
)

type ownerCleanupEstimate struct {
	ProviderID     string    `json:"provider_id"`
	EstimatedBytes int64     `json:"estimated_bytes"`
	ItemCount      int       `json:"item_count"`
	MinAgeSeconds  int64     `json:"min_age_seconds,omitempty"`
	KeepCount      int       `json:"keep_count,omitempty"`
	MaxBytes       int64     `json:"max_bytes,omitempty"`
	ObservedAt     time.Time `json:"observed_at"`
}

type ownerCleanupItem struct {
	ID         string `json:"id"`
	Path       string `json:"path"`
	Bytes      int64  `json:"bytes"`
	AgeSeconds int64  `json:"age_seconds"`
	Protected  bool   `json:"protected"`
}

type ownerCleanupPreview struct {
	ProviderID    string             `json:"provider_id"`
	Items         []ownerCleanupItem `json:"items"`
	MinAgeSeconds int64              `json:"min_age_seconds,omitempty"`
	KeepCount     int                `json:"keep_count,omitempty"`
	MaxBytes      int64              `json:"max_bytes,omitempty"`
}

type ownerCleanupApply struct {
	Preview        ownerCleanupPreview `json:"preview"`
	IdempotencyKey string              `json:"idempotency_key"`
	ApprovalMode   string              `json:"approval_mode"`
}

type ownerCleanupResult struct {
	ReclaimedBytes int64    `json:"reclaimed_bytes"`
	RemovedItemIDs []string `json:"removed_item_ids"`
	SkippedItemIDs []string `json:"skipped_item_ids"`
	Warnings       []string `json:"warnings,omitempty"`
}

type ownerOrphanReport struct {
	ProviderID string             `json:"provider_id"`
	Items      []ownerCleanupItem `json:"items"`
	Bytes      int64              `json:"bytes"`
	ObservedAt time.Time          `json:"observed_at"`
}

type webConsoleCleanup struct {
	server           *Server
	recoveryLockPath string
	retentionLedger  continuity.Ledger
	mu               sync.Mutex
	done             map[string]ownerCleanupResult
}

func (s *Server) registerOwnerCleanupRoutes() {
	h := &webConsoleCleanup{server: s, recoveryLockPath: webConsoleRecoveryLockPath(), retentionLedger: continuity.NewSQLLedger(s.db), done: make(map[string]ownerCleanupResult)}
	s.router.HandleFunc("/api/v1/cleanup/estimate", h.estimate).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/cleanup/preview", h.preview).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/cleanup/apply", h.apply).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/cleanup/orphans", h.orphans).Methods(http.MethodGet)
	h.startAutomaticRetention(context.Background())
	h.startSessionHomeRetention(context.Background())
}

func webConsoleRecoveryLockPath() string {
	if resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto}); err == nil {
		if paths, resolveErr := resolver.Resolve(storage.Options{}); resolveErr == nil && paths.StateDir != "" {
			return filepath.Join(paths.StateDir, "recovery.lock")
		}
	}
	base := strings.TrimSpace(os.Getenv("VROOLI_HOME"))
	if base == "" {
		base, _ = os.UserHomeDir()
		base = filepath.Join(base, ".vrooli")
	}
	return filepath.Join(base, "state", "storage-manager", "recovery.lock")
}

func (h *webConsoleCleanup) acquireRecoveryLock() (func(), error) {
	path := filepath.Clean(strings.TrimSpace(h.recoveryLockPath))
	if path == "." || path == "" {
		return func() {}, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create shared recovery lock directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open shared recovery lock: %w", err)
	}
	release, err := platform.LockFile(file, true)
	if err != nil {
		_ = file.Close()
		if errors.Is(err, platform.ErrLockUnavailable) {
			return nil, fmt.Errorf("storage recovery lock is held: %w", platform.ErrLockUnavailable)
		}
		return nil, fmt.Errorf("acquire shared recovery lock: %w", err)
	}
	return func() {
		release()
		_ = file.Close()
	}, nil
}

// orphans reconciles the filesystem-owned agent roots against the session
// table. It intentionally reports rather than deletes: storage-manager or an
// operator must approve reclamation, and a missing row is not sufficient proof
// that a user no longer wants the files.
func (h *webConsoleCleanup) orphans(w http.ResponseWriter, r *http.Request) {
	rows, err := h.server.sessionStore.List(r.Context())
	if err != nil {
		writeRequestCatalogFailure(w, r, "owner_cleanup.orphans", "owner_cleanup_unavailable", "Session storage could not list cleanup candidates", err)
		return
	}
	known := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		known[row.ID] = struct{}{}
	}
	items := make([]ownerCleanupItem, 0)
	root := resolveSessionStateRoot()
	for _, agent := range []string{"codex", "grok"} {
		entries, readErr := os.ReadDir(filepath.Join(root, agent))
		if readErr != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			if _, ok := known[entry.Name()]; ok || filepath.Base(entry.Name()) != entry.Name() {
				continue
			}
			path := filepath.Join(root, agent, entry.Name())
			bytes, modTime := directoryUsage(path)
			items = append(items, ownerCleanupItem{ID: entry.Name(), Path: path, Bytes: bytes, AgeSeconds: nonNegativeAge(modTime)})
		}
	}
	writeCleanupJSON(w, ownerOrphanReport{ProviderID: "web-console-agent-homes", Items: items, Bytes: itemsBytes(items), ObservedAt: time.Now().UTC()})
}

func directoryUsage(root string) (int64, time.Time) {
	var total int64
	var newest time.Time
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		info, infoErr := entry.Info()
		if infoErr == nil {
			if info.ModTime().Before(newest) == false {
				newest = info.ModTime()
			}
			if !info.IsDir() {
				total += info.Size()
			}
		}
		return nil
	})
	return total, newest
}

func nonNegativeAge(when time.Time) int64 {
	if when.IsZero() {
		return 0
	}
	age := int64(time.Since(when).Seconds())
	if age < 0 {
		return 0
	}
	return age
}

func (h *webConsoleCleanup) candidates(r *http.Request) ([]sessionstore.Metadata, int64, int64, int, error) {
	seconds, _ := strconv.ParseInt(r.URL.Query().Get("min_age_seconds"), 10, 64)
	maxBytes := parseCleanupMaxBytes(r.URL.Query().Get("max_bytes"))
	keep, _ := strconv.Atoi(r.URL.Query().Get("keep_count"))
	rows, err := h.candidateRows(r.Context(), seconds, maxBytes, keep)
	return rows, seconds, maxBytes, keep, err
}

func parseCleanupMaxBytes(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if parsed, err := coreRetention.ParseBytes(raw); err == nil && parsed >= 0 {
		return parsed
	}
	parsed, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || parsed < 0 {
		return 0
	}
	return parsed
}

func (h *webConsoleCleanup) candidateRows(ctx context.Context, seconds, maxBytes int64, keep int) ([]sessionstore.Metadata, error) {
	rows, err := h.server.sessionStore.ListRetentionCandidates(ctx)
	if err != nil {
		return nil, err
	}
	cutoff := time.Now().Add(-time.Duration(seconds) * time.Second)
	filtered := make([]sessionstore.Metadata, 0, len(rows))
	for _, row := range rows {
		if seconds > 0 && sessionActivity(row).After(cutoff) {
			continue
		}
		filtered = append(filtered, row)
	}
	return filtered, nil
}

// startAutomaticRetention runs the owner-local safe policy. It removes only
// archived, inactive evidence older than seven days; live sessions are still
// protected by isProtected and the session-store candidate query. The global
// storage-manager apply endpoint remains available for operator-directed
// reclamation and does not need to be used for routine expiry.
func (h *webConsoleCleanup) startAutomaticRetention(ctx context.Context) {
	enabled, seconds, keep, maxBytes := automaticRetentionPolicy()
	if !enabled {
		return
	}
	interval := 15 * time.Minute
	if raw := strings.TrimSpace(os.Getenv("WC_OWNER_RETENTION_INTERVAL")); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
			interval = parsed
		}
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				workCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
				h.autoSweep(workCtx, seconds, keep, maxBytes)
				cancel()
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (h *webConsoleCleanup) autoSweep(ctx context.Context, seconds int64, keep int, maxBytes int64) {
	release, err := h.acquireRecoveryLock()
	if err != nil {
		code := "owner_cleanup_failed"
		if errors.Is(err, platform.ErrLockUnavailable) {
			code = "owner_cleanup_conflict"
		}
		logBackgroundCatalogFailure("owner_cleanup.retention.lock", "", code, "", err)
		return
	}
	defer release()
	rows, err := h.candidateRows(ctx, seconds, maxBytes, keep)
	if err != nil {
		logBackgroundCatalogFailure("owner_cleanup.retention.candidates", "", "owner_cleanup_unavailable", "", err)
		return
	}
	items := h.items(rows, maxBytes, keep)
	if len(items) == 0 {
		return
	}
	if h.retentionLedger == nil {
		logBackgroundCatalogFailure("owner_cleanup.retention.receipt", "", "owner_cleanup_unavailable", "", nil)
		return
	}
	operationID := fmt.Sprintf("web-console:owner-retention:%d", time.Now().UTC().UnixNano())
	if _, err := h.retentionLedger.Put(ctx, continuity.Receipt{
		OperationID: operationID,
		SessionID:   "owner-retention",
		ActorKind:   "system",
		ActorID:     "owner-retention",
		Command:     "retention",
		FromState:   continuity.StateArchived,
		ToState:     continuity.StateArchived,
		ReasonCode:  "configured_owner_retention_policy",
		Status:      "pending",
		CreatedAt:   time.Now().UTC(),
	}); err != nil {
		logBackgroundCatalogFailure("owner_cleanup.retention.receipt", operationID, "owner_cleanup_failed", "", err)
		return
	}
	byID := make(map[string]sessionstore.Metadata, len(rows))
	failed := false
	for _, row := range rows {
		byID[row.ID] = row
	}
	for _, item := range items {
		row, ok := byID[item.ID]
		if !ok || h.isProtected(row.ID) {
			continue
		}
		// Agent history is the only native recovery copy for sessions without
		// durable conversation events. Automatic retention must not remove that
		// copy merely because the row is archived and inactive.
		if h.server.conversations != nil && h.server.conversations.CountSessionEvents(ctx, row.ID) == 0 {
			continue
		}
		if _, err := pruneArchivedAgentHistory(row); err != nil {
			failed = true
			logBackgroundCatalogFailure("owner_cleanup.retention.prune", operationID, "owner_cleanup_failed", row.ID, err)
			continue
		}
	}
	status, code := "succeeded", ""
	if failed {
		status, code = "failed", "retention_prune_failed"
	}
	if _, err := h.retentionLedger.Complete(ctx, operationID, status, code, time.Now().UTC()); err != nil {
		logBackgroundCatalogFailure("owner_cleanup.retention.receipt", operationID, "owner_cleanup_failed", "", err)
	}
}

func automaticRetentionPolicy() (bool, int64, int, int64) {
	enabled := true
	if raw := strings.TrimSpace(os.Getenv("WC_OWNER_RETENTION_ENABLED")); raw != "" {
		enabled = raw == "1" || strings.EqualFold(raw, "true") || strings.EqualFold(raw, "yes")
	}
	seconds := int64((30 * 24 * time.Hour) / time.Second)
	if raw := strings.TrimSpace(os.Getenv("WC_OWNER_RETENTION_MAX_AGE")); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed >= 0 {
			seconds = int64(parsed / time.Second)
		}
	}
	keep := 0
	if raw := strings.TrimSpace(os.Getenv("WC_OWNER_RETENTION_KEEP_COUNT")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
			keep = parsed
		}
	}
	maxBytes := int64(0)
	if raw := strings.TrimSpace(os.Getenv("WC_OWNER_RETENTION_MAX_BYTES")); raw != "" {
		if parsed, err := coreRetention.ParseBytes(raw); err == nil && parsed >= 0 {
			maxBytes = parsed
		}
	}
	return enabled, seconds, keep, maxBytes
}

func (h *webConsoleCleanup) estimate(w http.ResponseWriter, r *http.Request) {
	rows, seconds, maxBytes, keep, err := h.candidates(r)
	if err != nil {
		writeRequestCatalogFailure(w, r, "owner_cleanup.estimate", "owner_cleanup_unavailable", "Session storage could not list cleanup candidates", err)
		return
	}
	items := h.items(rows, maxBytes, keep)
	writeCleanupJSON(w, ownerCleanupEstimate{ProviderID: "web-console-sessions", EstimatedBytes: itemsBytes(items), ItemCount: len(items), MinAgeSeconds: seconds, KeepCount: keep, MaxBytes: maxBytes, ObservedAt: time.Now().UTC()})
}

func (h *webConsoleCleanup) preview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Estimate ownerCleanupEstimate `json:"estimate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeRequestBodyError(w, r, "owner_cleanup.preview", err)
		return
	}
	r2 := r.Clone(r.Context())
	q := r2.URL.Query()
	q.Set("min_age_seconds", strconv.FormatInt(req.Estimate.MinAgeSeconds, 10))
	q.Set("keep_count", strconv.Itoa(req.Estimate.KeepCount))
	q.Set("max_bytes", strconv.FormatInt(req.Estimate.MaxBytes, 10))
	r2.URL.RawQuery = q.Encode()
	rows, seconds, maxBytes, keep, err := h.candidates(r2)
	if err != nil {
		writeRequestCatalogFailure(w, r, "owner_cleanup.preview", "owner_cleanup_unavailable", "Session storage could not list cleanup candidates", err)
		return
	}
	writeCleanupJSON(w, ownerCleanupPreview{ProviderID: "web-console-sessions", Items: h.items(rows, maxBytes, keep), MinAgeSeconds: seconds, KeepCount: keep, MaxBytes: maxBytes})
}

func (h *webConsoleCleanup) apply(w http.ResponseWriter, r *http.Request) {
	var req ownerCleanupApply
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeRequestBodyError(w, r, "owner_cleanup.apply", err)
		return
	}
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		writeRequestCatalogError(w, r, "owner_cleanup.apply", "invalid_argument", "An idempotency key is required")
		return
	}
	if req.ApprovalMode != "owner" && req.ApprovalMode != "operator" {
		writeRequestCatalogError(w, r, "owner_cleanup.apply", "invalid_argument", "Approval mode must be owner or operator")
		return
	}
	h.mu.Lock()
	if cached, ok := h.done[req.IdempotencyKey]; ok {
		h.mu.Unlock()
		writeCleanupJSON(w, cached)
		return
	}
	h.mu.Unlock()
	release, lockErr := h.acquireRecoveryLock()
	if lockErr != nil {
		if errors.Is(lockErr, platform.ErrLockUnavailable) {
			writeRequestCatalogError(w, r, "owner_cleanup.apply", "owner_cleanup_conflict", "A storage recovery operation is already in progress")
		} else {
			writeRequestCatalogFailure(w, r, "owner_cleanup.apply", "owner_cleanup_failed", "The cleanup lock could not be acquired", lockErr)
		}
		return
	}
	defer release()
	rows, _, _, _, err := h.candidates(r)
	if err != nil {
		writeRequestCatalogFailure(w, r, "owner_cleanup.apply", "owner_cleanup_unavailable", "Session storage could not list cleanup candidates", err)
		return
	}
	byID := make(map[string]sessionstore.Metadata, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	result := ownerCleanupResult{RemovedItemIDs: []string{}, SkippedItemIDs: []string{}}
	for _, item := range req.Preview.Items {
		row, ok := byID[item.ID]
		if !ok {
			result.SkippedItemIDs = append(result.SkippedItemIDs, item.ID)
			continue
		}
		if h.isProtected(row.ID) || item.Protected {
			result.SkippedItemIDs = append(result.SkippedItemIDs, item.ID)
			result.Warnings = append(result.Warnings, "protected live session: "+item.ID)
			continue
		}
		if h.server.conversations != nil && h.server.conversations.CountSessionEvents(r.Context(), row.ID) > 0 {
			result.SkippedItemIDs = append(result.SkippedItemIDs, item.ID)
			result.Warnings = append(result.Warnings, "durable transcript protected: "+item.ID)
			continue
		}
		if h.server.lifecycleDelete == nil {
			result.SkippedItemIDs = append(result.SkippedItemIDs, item.ID)
			logRequestCatalogFailure(r, "owner_cleanup.apply", "owner_cleanup_unavailable", http.StatusOK, false, nil)
			result.Warnings = append(result.Warnings, "Session could not be removed because its lifecycle owner is unavailable")
			continue
		}
		if err := h.server.lifecycleDelete(r.Context(), row.ID); err != nil {
			result.SkippedItemIDs = append(result.SkippedItemIDs, item.ID)
			logRequestCatalogFailure(r, "owner_cleanup.apply", "owner_cleanup_failed", http.StatusOK, false, err)
			result.Warnings = append(result.Warnings, "Session could not be removed; use the request reference to find server diagnostics")
			continue
		}
		// lifecycleDelete owns the complete artifact cascade, including native
		// agent history. Count the reviewed estimate only after that owner has
		// acknowledged success; cleanup must not destroy evidence ahead of it.
		result.ReclaimedBytes += item.Bytes
		result.RemovedItemIDs = append(result.RemovedItemIDs, item.ID)
	}
	h.mu.Lock()
	h.done[req.IdempotencyKey] = result
	h.mu.Unlock()
	writeCleanupJSON(w, result)
}

func (h *webConsoleCleanup) items(rows []sessionstore.Metadata, maxBytes int64, keepCount int) []ownerCleanupItem {
	items := make([]ownerCleanupItem, 0, len(rows))
	var total int64
	for index, row := range rows {
		if keepCount > 0 && index >= len(rows)-keepCount {
			continue
		}
		if h.isProtected(row.ID) {
			continue
		}
		bytes, err := archivedAgentHistorySize(row)
		if err != nil || bytes == 0 {
			continue
		}
		if maxBytes > 0 && total+bytes > maxBytes {
			break
		}
		total += bytes
		path, _ := archivedAgentHistoryPath(row)
		items = append(items, ownerCleanupItem{ID: row.ID, Path: path, Bytes: bytes, AgeSeconds: sessionAgeSeconds(row)})
	}
	return items
}

func (h *webConsoleCleanup) isProtected(id string) bool {
	if h == nil || h.server == nil || h.server.sessions == nil {
		return false
	}
	_, ok := h.server.sessions.Get(id)
	return ok
}

func sessionActivity(row sessionstore.Metadata) time.Time {
	if !row.LastActivityAt.IsZero() {
		return row.LastActivityAt
	}
	if !row.ArchivedAt.IsZero() {
		return row.ArchivedAt
	}
	return row.Created
}

func sessionAgeSeconds(row sessionstore.Metadata) int64 {
	age := int64(time.Since(sessionActivity(row)).Seconds())
	if age < 0 {
		return 0
	}
	return age
}

func itemsBytes(items []ownerCleanupItem) int64 {
	var total int64
	for _, item := range items {
		total += item.Bytes
	}
	return total
}

func writeCleanupJSON(w http.ResponseWriter, value any) {
	writeJSON(w, http.StatusOK, value)
}
