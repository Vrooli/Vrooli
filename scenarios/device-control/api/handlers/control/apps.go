package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
)

// deviceApplications returns one device's installed-application inventory with
// each package's declared storage locations, the current foreground package and
// the exact reason a transport could not supply it. Focused applications sort
// first. It is read-only and never reads private application data.
func (h *handler) deviceApplications(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if _, err := h.service.DescribeDevice(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
		return
	}
	inventory, err := h.service.AppInventory(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusConflict, "app_inventory_unavailable", err.Error())
		return
	}
	write(w, http.StatusOK, inventory)
}

// deviceAppData lists bounded metadata below one installed application's
// declared data directory through the platform authority (Android run-as).
func (h *handler) deviceAppData(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if _, err := h.service.DescribeDevice(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
		return
	}
	packageName := mux.Vars(r)["package"]
	query := r.URL.Query()
	limit := 0
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit must be a non-negative integer")
			return
		}
		limit = parsed
	}
	listing, err := h.service.AppData(r.Context(), id, packageName, query.Get("path"), limit)
	if err != nil {
		writeError(w, http.StatusConflict, "app_data_unavailable", err.Error())
		return
	}
	write(w, http.StatusOK, listing)
}

// deviceAppDataFile reads at most max_bytes of one regular file below one
// installed application's declared data directory. The response carries base64
// data with the declared path, size and truncated flag.
func (h *handler) deviceAppDataFile(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if _, err := h.service.DescribeDevice(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
		return
	}
	packageName := mux.Vars(r)["package"]
	query := r.URL.Query()
	maxBytes := 0
	if raw := strings.TrimSpace(query.Get("max_bytes")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			writeError(w, http.StatusBadRequest, "invalid_max_bytes", "max_bytes must be a non-negative integer")
			return
		}
		maxBytes = parsed
	}
	file, err := h.service.ReadAppDataFile(r.Context(), id, packageName, query.Get("path"), maxBytes)
	if err != nil {
		writeError(w, http.StatusConflict, "app_data_unavailable", err.Error())
		return
	}
	write(w, http.StatusOK, file)
}

// deviceAppDataQuery runs one bounded read-only SQL query against a SQLite
// database below one installed application's declared data directory. On
// Android the adapter snapshots the database and its WAL/journal companions
// into a private temporary copy and queries that copy; the live application
// database is never opened for writes.
func (h *handler) deviceAppDataQuery(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if _, err := h.service.DescribeDevice(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
		return
	}
	packageName := mux.Vars(r)["package"]
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256*1024))
	if err != nil || r.URL.RawQuery != "" || !singleRequestObject(data) {
		writeError(w, http.StatusBadRequest, "invalid_request", "Send one valid app-data query request in the body.")
		return
	}
	var in struct {
		Path             string `json:"path"`
		Query            string `json:"query"`
		MaxRows          int    `json:"max_rows"`
		MaxBytes         int    `json:"max_bytes"`
		MaxSnapshotBytes int64  `json:"max_snapshot_bytes"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&in) != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Send one valid app-data query request in the body.")
		return
	}
	result, err := h.service.AppDataSQLiteQuery(r.Context(), id, packageName, in.Path, in.Query, in.MaxRows, in.MaxBytes, in.MaxSnapshotBytes)
	if err != nil {
		if errors.Is(err, appdata.ErrInvalidQuery) || errors.Is(err, appdata.ErrInvalidPath) || errors.Is(err, appdata.ErrNotSQLite) || errors.Is(err, appdata.ErrNotRegular) {
			writeError(w, http.StatusBadRequest, "invalid_app_data_query", err.Error())
			return
		}
		if errors.Is(err, appdata.ErrInvalidSnapshotLimit) || errors.Is(err, appdata.ErrInvalidOffset) {
			writeError(w, http.StatusBadRequest, "invalid_app_data_query", err.Error())
			return
		}
		if errors.Is(err, appdata.ErrQueryTooLarge) {
			writeError(w, http.StatusConflict, "app_data_query_too_large", err.Error())
			return
		}
		if errors.Is(err, appdata.ErrSnapshotTooLarge) {
			writeError(w, http.StatusConflict, "app_data_snapshot_too_large", err.Error())
			return
		}
		writeError(w, http.StatusConflict, "app_data_query_unavailable", err.Error())
		return
	}
	write(w, http.StatusOK, result)
}

// deviceAppDataExport reads one resumable bounded chunk of a regular file below
// one installed application's declared data directory. It supports offsets
// above the inline read/snapshot bounds and reports offset, next_offset,
// size_bytes, bytes_read, eof and a per-chunk sha256 digest.
func (h *handler) deviceAppDataExport(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if _, err := h.service.DescribeDevice(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
		return
	}
	packageName := mux.Vars(r)["package"]
	query := r.URL.Query()
	var offset uint64
	if raw := strings.TrimSpace(query.Get("offset")); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_offset", "offset must be a non-negative integer")
			return
		}
		offset = parsed
	}
	maxBytes := 0
	if raw := strings.TrimSpace(query.Get("max_bytes")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			writeError(w, http.StatusBadRequest, "invalid_max_bytes", "max_bytes must be a non-negative integer")
			return
		}
		maxBytes = parsed
	}
	chunk, err := h.service.ExportAppDataChunk(r.Context(), id, packageName, query.Get("path"), offset, maxBytes)
	if err != nil {
		if errors.Is(err, appdata.ErrInvalidPath) || errors.Is(err, appdata.ErrInvalidOffset) || errors.Is(err, appdata.ErrNotRegular) {
			writeError(w, http.StatusBadRequest, "invalid_app_data_export", err.Error())
			return
		}
		if errors.Is(err, appdata.ErrExportChanged) {
			writeError(w, http.StatusConflict, "app_data_export_changed", err.Error())
			return
		}
		writeError(w, http.StatusConflict, "app_data_export_unavailable", err.Error())
		return
	}
	write(w, http.StatusOK, chunk)
}

// readAppDataWrite decodes the shared request contract for the synchronous
// and streaming governed-write routes before any effect is attempted.
func (h *handler) readAppDataWrite(w http.ResponseWriter, r *http.Request) (string, string, internal.AppDataWriteOperation, bool) {
	id := mux.Vars(r)["id"]
	if _, err := h.service.DescribeDevice(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
		return "", "", internal.AppDataWriteOperation{}, false
	}
	packageName := mux.Vars(r)["package"]
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
	if err != nil || r.URL.RawQuery != "" || !singleRequestObject(data) {
		writeError(w, http.StatusBadRequest, "invalid_request", "Send one valid app-data write request in the body.")
		return "", "", internal.AppDataWriteOperation{}, false
	}
	var request internal.AppDataWriteOperation
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Send one valid app-data write request in the body.")
		return "", "", internal.AppDataWriteOperation{}, false
	}
	return id, packageName, request, true
}

func appDataWriteFailure(err error, response internal.AppDataWriteResponse) (string, int) {
	code, status := "app_data_write_failed", http.StatusConflict
	if strings.Contains(err.Error(), "requires explicit confirmation") {
		code, status = "confirmation_required", http.StatusPreconditionRequired
	} else if errors.Is(err, appdata.ErrInvalidWriteStatement) || errors.Is(err, appdata.ErrInvalidPath) || errors.Is(err, appdata.ErrInvalidSnapshotLimit) {
		code, status = "invalid_app_data_write", http.StatusBadRequest
	} else if errors.Is(err, appdata.ErrUnexpectedChanges) {
		code, status = "app_data_write_expectation_mismatch", http.StatusConflict
	} else if errors.Is(err, appdata.ErrSnapshotTooLarge) || errors.Is(err, appdata.ErrWriteSnapshotTooLarge) {
		code, status = "app_data_snapshot_too_large", http.StatusConflict
	}
	return code, status
}

// deviceAppDataWrite applies one confirmed, lease-owned SQLite write or
// bounded migration to a database below an installed application's declared
// data directory. The request must carry a control lease token, explicit
// confirmation, the exact path and either one INSERT/UPDATE/DELETE/REPLACE
// statement or a bounded atomic statements migration; optional expected_changes
// applies only to a single statement and makes a row-count mismatch roll back.
func (h *handler) deviceAppDataWrite(w http.ResponseWriter, r *http.Request) {
	id, packageName, request, ok := h.readAppDataWrite(w, r)
	if !ok {
		return
	}
	response, err := h.service.ExecuteAppDataWrite(r.Context(), id, packageName, request)
	if err != nil {
		code, status := appDataWriteFailure(err, response)
		write(w, status, map[string]any{"status": "failed", "code": code, "message": err.Error(), "response": response})
		return
	}
	write(w, http.StatusOK, response)
}

// appDataWriteStreamEvent is one SSE data payload on the governed write stream:
// progress while the operation runs, then exactly one result or error event.
type appDataWriteStreamEvent struct {
	Event      string                         `json:"event"`
	Stage      string                         `json:"stage,omitempty"`
	BytesDone  uint64                         `json:"bytes_done,omitempty"`
	BytesTotal uint64                         `json:"bytes_total,omitempty"`
	ChunksDone int                            `json:"chunks_done,omitempty"`
	Detail     string                         `json:"detail,omitempty"`
	Status     int                            `json:"status,omitempty"`
	Code       string                         `json:"code,omitempty"`
	Message    string                         `json:"message,omitempty"`
	Response   *internal.AppDataWriteResponse `json:"response,omitempty"`
}

// deviceAppDataWriteStream runs the same confirmed, lease-owned governed write
// as deviceAppDataWrite but streams bounded progress events and the final
// result or error over SSE. Validation, confirmation and lease refusals that
// happen before work starts still return a JSON HTTP error; failures after the
// stream has started are an explicit error event so the caller never mistakes a
// broken stream for a completed write.
func (h *handler) deviceAppDataWriteStream(w http.ResponseWriter, r *http.Request) {
	id, packageName, request, ok := h.readAppDataWrite(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	controller := http.NewResponseController(w)
	started := false
	disconnected := false
	writeEvent := func(event appDataWriteStreamEvent) error {
		payload, err := json.Marshal(event)
		if err != nil {
			return nil
		}
		_ = controller.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err := w.Write(append(append([]byte("data: "), payload...), '\n', '\n')); err != nil {
			return err
		}
		return controller.Flush()
	}
	start := func() error {
		if started {
			return nil
		}
		started = true
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		w.Header().Set("Connection", "keep-alive")
		_ = controller.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return controller.Flush()
	}
	report := func(progress appdata.WriteProgress) {
		if disconnected {
			return
		}
		if err := start(); err != nil {
			disconnected = true
			cancel()
			return
		}
		if err := writeEvent(appDataWriteStreamEvent{
			Event: "progress", Stage: progress.Stage, BytesDone: progress.BytesDone,
			BytesTotal: progress.BytesTotal, ChunksDone: progress.ChunksDone, Detail: progress.Detail,
		}); err != nil {
			disconnected = true
			cancel()
		}
	}
	response, err := h.service.ExecuteAppDataWrite(appdata.WithWriteProgress(ctx, report), id, packageName, request)
	if disconnected || r.Context().Err() != nil {
		return
	}
	if err != nil {
		code, status := appDataWriteFailure(err, response)
		if !started {
			write(w, status, map[string]any{"status": "failed", "code": code, "message": err.Error(), "response": response})
			return
		}
		_ = start()
		_ = writeEvent(appDataWriteStreamEvent{
			Event: "error", Status: status, Code: code, Message: err.Error(), Response: &response,
		})
		return
	}
	if err := start(); err != nil {
		return
	}
	_ = writeEvent(appDataWriteStreamEvent{Event: "result", Status: http.StatusOK, Response: &response})
}
