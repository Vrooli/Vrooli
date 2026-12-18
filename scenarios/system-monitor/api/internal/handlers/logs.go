package handlers

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/operatorsession"
	logspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/logs"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/httputil"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/logx"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services/journal"
)

const (
	logsDefaultLimit = 200
	logsMaxLimit     = 500
)

// JournalReader is the subset of *journal.Reader the logs handler needs.
type JournalReader interface {
	QueryLogs(ctx context.Context, opts journal.QueryOpts) ([]journal.LogEntry, error)
	ListBoots(ctx context.Context) ([]journal.BootRecord, error)
	Available(ctx context.Context) bool
}

// LogsHandler serves /api/v1/logs and friends.
type LogsHandler struct {
	reader JournalReader
	bridge *nodereach.Client
	log    logx.Logger
	now    func() time.Time
}

// NewLogsHandler builds the handler. Passing config enables the Bridge client
// used only for remote node reads; local logging never requires it.
func NewLogsHandler(reader JournalReader, log logx.Logger, configs ...*config.Config) *LogsHandler {
	var bridge *nodereach.Client
	if len(configs) > 0 && configs[0] != nil {
		bridge = nodereach.New(nodereach.Config{
			Token:         configs[0].Server.BridgeToken,
			TokenProvider: operatorsession.LocalOwnerTokenProvider(),
		})
	}
	return &LogsHandler{reader: reader, bridge: bridge, log: log, now: time.Now}
}

// LogsResponse is the response body for GET /api/v1/logs.
type LogsResponse struct {
	Available   bool               `json:"available"`
	Reason      string             `json:"reason,omitempty"`
	Error       string             `json:"error,omitempty"`
	Entries     []journal.LogEntry `json:"entries,omitempty"`
	NextCursor  string             `json:"nextCursor,omitempty"`
	Direction   string             `json:"direction,omitempty"`
	Limit       int                `json:"limit,omitempty"`
	GeneratedAt time.Time          `json:"generatedAt"`
}

// LogQueryFilters are the normalized Logs page filters shared by REST and Connect.
type LogQueryFilters struct {
	Units     []string
	Kernel    bool
	Since     string
	Until     string
	Boot      string
	Priority  string
	Grep      string
	Cursor    string
	Direction string
	Limit     int
}

func journalPlatformReason(goos string) string {
	switch goos {
	case "darwin":
		return "System logs are not available on macOS: journald logs are read on Linux only."
	case "windows":
		return "System logs are not available on Windows: journald logs are read on Linux only."
	default:
		return "System logs are unavailable: journalctl was not found."
	}
}

func normalizeLogDirection(direction, cursor string) string {
	if direction != "" {
		return direction
	}
	if cursor != "" {
		return "forward"
	}
	return "reverse"
}

func normalizeLogLimit(limit int) int {
	if limit <= 0 {
		return logsDefaultLimit
	}
	if limit > logsMaxLimit {
		return logsMaxLimit
	}
	return limit
}

func decodeLogCursor(cursor string) (string, error) {
	if cursor == "" {
		return "", nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", errors.New("invalid cursor: " + err.Error())
	}
	return string(decoded), nil
}

// queryLogs runs one bounded local journal query and returns the REST shape.
// A cursor decode failure is returned as an error so REST can keep its 400 and
// Connect can map it to InvalidArgument.
func (h *LogsHandler) queryLogs(ctx context.Context, filters LogQueryFilters, now time.Time) (LogsResponse, error) {
	limit := normalizeLogLimit(filters.Limit)
	direction := normalizeLogDirection(filters.Direction, filters.Cursor)
	if runtime.GOOS != "linux" {
		return LogsResponse{Reason: journalPlatformReason(runtime.GOOS), GeneratedAt: now}, nil
	}
	opts := journal.QueryOpts{
		Unit:     append([]string(nil), filters.Units...),
		Kernel:   filters.Kernel,
		Since:    normalizeJournalTime(filters.Since, now),
		Until:    normalizeJournalTime(filters.Until, now),
		Boot:     filters.Boot,
		Priority: filters.Priority,
		Grep:     filters.Grep,
		Tail:     limit,
		Reverse:  direction == "reverse",
	}
	if filters.Cursor != "" {
		decoded, err := decodeLogCursor(filters.Cursor)
		if err != nil {
			return LogsResponse{Reason: err.Error(), GeneratedAt: now}, err
		}
		opts.AfterCursor = decoded
	}
	if h.reader == nil {
		return LogsResponse{Reason: "journal reader not configured", GeneratedAt: now}, nil
	}
	entries, err := h.reader.QueryLogs(ctx, opts)
	if err != nil {
		reason := "journal query failed: " + err.Error()
		return LogsResponse{Reason: reason, Error: reason, GeneratedAt: now}, nil
	}
	resp := LogsResponse{
		Available:   true,
		Entries:     entries,
		Direction:   direction,
		Limit:       limit,
		GeneratedAt: now,
	}
	if n := len(entries); n > 0 {
		if last := entries[n-1].Cursor; last != "" {
			resp.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(last))
		}
	}
	return resp, nil
}

// Logs handles GET /api/v1/logs.
func (h *LogsHandler) Logs(w http.ResponseWriter, r *http.Request) {
	if nodeID := strings.TrimSpace(r.URL.Query().Get("node")); nodeID != "" {
		h.handleRemoteLogs(w, r, nodeID, "query")
		return
	}
	now := h.now().UTC()
	q := r.URL.Query()
	filters := LogQueryFilters{
		Units:     q["unit"],
		Kernel:    strings.EqualFold(q.Get("kernel"), "true"),
		Since:     q.Get("since"),
		Until:     q.Get("until"),
		Boot:      q.Get("boot"),
		Priority:  q.Get("priority"),
		Grep:      q.Get("grep"),
		Cursor:    q.Get("cursor"),
		Direction: q.Get("direction"),
		Limit:     parseLimit(q.Get("limit")),
	}
	resp, err := h.queryLogs(r.Context(), filters, now)
	if err != nil {
		httputil.JSONWithStatus(w, http.StatusBadRequest, resp) //nolint:errcheck // response write failure cannot be recovered after disconnect
		return
	}
	httputil.JSON(w, resp) //nolint:errcheck // response write failure cannot be recovered after disconnect
}

// UnitsResponse is the response for GET /api/v1/logs/units.
type UnitsResponse struct {
	Available   bool      `json:"available"`
	Reason      string    `json:"reason,omitempty"`
	Units       []string  `json:"units,omitempty"`
	GeneratedAt time.Time `json:"generatedAt"`
}

func (h *LogsHandler) queryUnits(ctx context.Context, now time.Time) UnitsResponse {
	if runtime.GOOS != "linux" {
		return UnitsResponse{Reason: journalPlatformReason(runtime.GOOS), GeneratedAt: now}
	}
	if h.reader == nil {
		return UnitsResponse{Reason: "journal reader not configured", GeneratedAt: now}
	}
	entries, err := h.reader.QueryLogs(ctx, journal.QueryOpts{Tail: 1000, Reverse: true})
	if err != nil {
		return UnitsResponse{Reason: "journal query failed: " + err.Error(), GeneratedAt: now}
	}
	seen := map[string]struct{}{}
	for _, e := range entries {
		switch {
		case e.Unit != "":
			seen[e.Unit] = struct{}{}
		case e.UserUnit != "":
			seen[e.UserUnit] = struct{}{}
		}
	}
	units := make([]string, 0, len(seen))
	for u := range seen {
		units = append(units, u)
	}
	return UnitsResponse{Available: true, Units: units, GeneratedAt: now}
}

// Units handles GET /api/v1/logs/units.
func (h *LogsHandler) Units(w http.ResponseWriter, r *http.Request) {
	if nodeID := strings.TrimSpace(r.URL.Query().Get("node")); nodeID != "" {
		h.handleRemoteLogs(w, r, nodeID, "units")
		return
	}
	httputil.JSON(w, h.queryUnits(r.Context(), h.now().UTC())) //nolint:errcheck // response write failure cannot be recovered after disconnect
}

// BootsResponse is the response for GET /api/v1/logs/boots.
type BootsResponse struct {
	Available   bool                 `json:"available"`
	Reason      string               `json:"reason,omitempty"`
	Boots       []journal.BootRecord `json:"boots,omitempty"`
	GeneratedAt time.Time            `json:"generatedAt"`
}

func (h *LogsHandler) queryBoots(ctx context.Context, now time.Time) BootsResponse {
	if runtime.GOOS != "linux" {
		return BootsResponse{Reason: journalPlatformReason(runtime.GOOS), GeneratedAt: now}
	}
	if h.reader == nil {
		return BootsResponse{Reason: "journal reader not configured", GeneratedAt: now}
	}
	boots, err := h.reader.ListBoots(ctx)
	if err != nil {
		return BootsResponse{Reason: "list-boots failed: " + err.Error(), GeneratedAt: now}
	}
	return BootsResponse{Available: true, Boots: boots, GeneratedAt: now}
}

// Boots handles GET /api/v1/logs/boots.
func (h *LogsHandler) Boots(w http.ResponseWriter, r *http.Request) {
	if nodeID := strings.TrimSpace(r.URL.Query().Get("node")); nodeID != "" {
		h.handleRemoteLogs(w, r, nodeID, "boots")
		return
	}
	httputil.JSON(w, h.queryBoots(r.Context(), h.now().UTC())) //nolint:errcheck // response write failure cannot be recovered after disconnect
}

// QueryLogs is the governed Connect verb used by remote Relay and CLI clients.
func (h *LogsHandler) QueryLogs(ctx context.Context, req *connect.Request[logspb.QueryLogsRequest]) (*connect.Response[logspb.QueryLogsResponse], error) {
	in := req.Msg.GetQuery()
	now := h.now().UTC()
	resp, err := h.queryLogs(ctx, LogQueryFilters{
		Units: in.GetUnit(), Kernel: in.GetKernel(), Since: in.GetSince(), Until: in.GetUntil(),
		Boot: in.GetBoot(), Priority: in.GetPriority(), Grep: in.GetGrep(), Cursor: in.GetCursor(),
		Direction: in.GetDirection(), Limit: int(in.GetLimit()),
	}, now)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(logsResponseToProto(resp)), nil
}

// ListLogUnits is the governed Connect verb for unit autocomplete.
func (h *LogsHandler) ListLogUnits(ctx context.Context, _ *connect.Request[logspb.ListLogUnitsRequest]) (*connect.Response[logspb.ListLogUnitsResponse], error) {
	resp := h.queryUnits(ctx, h.now().UTC())
	return connect.NewResponse(&logspb.ListLogUnitsResponse{
		Available: resp.Available, Reason: resp.Reason, Units: resp.Units, GeneratedAt: timestamppb.New(resp.GeneratedAt),
	}), nil
}

// ListLogBoots is the governed Connect verb for recorded boots.
func (h *LogsHandler) ListLogBoots(ctx context.Context, _ *connect.Request[logspb.ListLogBootsRequest]) (*connect.Response[logspb.ListLogBootsResponse], error) {
	resp := h.queryBoots(ctx, h.now().UTC())
	boots := make([]*logspb.LogBootRecord, 0, len(resp.Boots))
	for _, boot := range resp.Boots {
		boots = append(boots, &logspb.LogBootRecord{
			Index: int32(boot.Index), BootId: boot.BootID,
			FirstEntry: timestamppb.New(boot.FirstEntry), LastEntry: timestamppb.New(boot.LastEntry),
		})
	}
	return connect.NewResponse(&logspb.ListLogBootsResponse{
		Available: resp.Available, Reason: resp.Reason, Boots: boots, GeneratedAt: timestamppb.New(resp.GeneratedAt),
	}), nil
}

func logsResponseToProto(resp LogsResponse) *logspb.QueryLogsResponse {
	entries := make([]*logspb.LogEntry, 0, len(resp.Entries))
	for _, entry := range resp.Entries {
		entries = append(entries, &logspb.LogEntry{
			Timestamp: timestamppb.New(entry.Timestamp), Realtime: entry.Realtime, Priority: int32(entry.Priority),
			Unit: entry.Unit, UserUnit: entry.UserUnit, Identifier: entry.Identifier, Hostname: entry.Hostname,
			Pid: int32(entry.PID), BootId: entry.BootID, Cursor: entry.Cursor, Message: entry.Message, Raw: entry.Raw,
		})
	}
	return &logspb.QueryLogsResponse{
		Available: resp.Available, Reason: resp.Reason, Error: resp.Error, Entries: entries,
		NextCursor: resp.NextCursor, Direction: resp.Direction, Limit: int32(resp.Limit), GeneratedAt: timestamppb.New(resp.GeneratedAt),
	}
}

func logsResponseFromProto(msg *logspb.QueryLogsResponse) LogsResponse {
	resp := LogsResponse{
		Available: msg.GetAvailable(), Reason: msg.GetReason(), Error: msg.GetError(),
		NextCursor: msg.GetNextCursor(), Direction: msg.GetDirection(), Limit: int(msg.GetLimit()),
		GeneratedAt: protoTimestampOrNow(msg.GetGeneratedAt()),
	}
	for _, entry := range msg.GetEntries() {
		if entry == nil {
			continue
		}
		resp.Entries = append(resp.Entries, journal.LogEntry{
			Timestamp: protoTimestamp(entry.GetTimestamp()), Realtime: entry.GetRealtime(), Priority: int(entry.GetPriority()),
			Unit: entry.GetUnit(), UserUnit: entry.GetUserUnit(), Identifier: entry.GetIdentifier(), Hostname: entry.GetHostname(),
			PID: int(entry.GetPid()), BootID: entry.GetBootId(), Cursor: entry.GetCursor(), Message: entry.GetMessage(), Raw: entry.GetRaw(),
		})
	}
	return resp
}

// normalizeJournalTime accepts either a Go duration ("5m", "1h30m", "30s")
// — interpreted as a window before now — or any other string, which is
// passed through to journalctl --since/--until verbatim. Empty stays empty.
// journalctl rejects bare Go-style durations like "5m"; convert those to
// absolute UTC timestamps so the dashboard's "last 5 minutes" UX works.
func normalizeJournalTime(s string, now time.Time) string {
	if s == "" {
		return ""
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		// journalctl --since/--until interprets bare timestamps in local
		// time. Pass an RFC3339 with explicit offset so we don't depend
		// on the running process's timezone matching the host's.
		return now.Add(-d).Format(time.RFC3339)
	}
	return s
}

func parseLimit(s string) int {
	if s == "" {
		return logsDefaultLimit
	}
	v, err := strconv.Atoi(s)
	if err != nil || v <= 0 {
		return logsDefaultLimit
	}
	if v > logsMaxLimit {
		return logsMaxLimit
	}
	return v
}
