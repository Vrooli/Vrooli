package handlers

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	logspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/logs"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services/journal"
)

func mustTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestLogsConnectQueryUnitsAndBoots(t *testing.T) {
	now := mustTime(t, "2026-12-16T10:00:00Z")
	reader := &fakeReader{
		entries: []journal.LogEntry{{Message: "hello", Cursor: "s=abc;i=1", Unit: "systemd", Timestamp: now}},
		boots:   []journal.BootRecord{{Index: 1, BootID: "boot-1", FirstEntry: now, LastEntry: now}},
	}
	h := NewLogsHandler(reader, slog.Default())
	h.now = func() time.Time { return now }

	resp, err := h.QueryLogs(context.Background(), connect.NewRequest(&logspb.QueryLogsRequest{
		Query: &logspb.LogQuery{Unit: []string{"systemd"}, Limit: 10},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Msg.GetAvailable() || len(resp.Msg.GetEntries()) != 1 || resp.Msg.GetNextCursor() == "" {
		t.Fatalf("query response = %+v", resp.Msg)
	}
	if resp.Msg.GetEntries()[0].GetMessage() != "hello" || resp.Msg.GetEntries()[0].GetUnit() != "systemd" {
		t.Fatalf("entry = %+v", resp.Msg.GetEntries()[0])
	}

	units, err := h.ListLogUnits(context.Background(), connect.NewRequest(&logspb.ListLogUnitsRequest{}))
	if err != nil || !units.Msg.GetAvailable() || len(units.Msg.GetUnits()) != 1 || units.Msg.GetUnits()[0] != "systemd" {
		t.Fatalf("units = %+v err=%v", units.Msg, err)
	}
	boots, err := h.ListLogBoots(context.Background(), connect.NewRequest(&logspb.ListLogBootsRequest{}))
	if err != nil || !boots.Msg.GetAvailable() || len(boots.Msg.GetBoots()) != 1 || boots.Msg.GetBoots()[0].GetBootId() != "boot-1" {
		t.Fatalf("boots = %+v err=%v", boots.Msg, err)
	}
}

func TestLogsRemoteRestRelaysGovernedConnect(t *testing.T) {
	now := mustTime(t, "2026-12-16T10:00:00Z")
	var gotPath string
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		body, _ := io.ReadAll(r.Body)
		req := &logspb.QueryLogsRequest{}
		if err := proto.Unmarshal(body, req); err != nil {
			t.Fatalf("decode relayed logs request: %v", err)
		}
		if len(req.GetQuery().GetUnit()) != 1 || req.GetQuery().GetUnit()[0] != "systemd" {
			t.Fatalf("relayed filters = %+v", req.GetQuery())
		}
		payload, _ := proto.Marshal(&logspb.QueryLogsResponse{
			Available: true, GeneratedAt: timestamppb.New(now), Direction: "reverse", Limit: 1,
			NextCursor: "cursor-a",
			Entries: []*logspb.LogEntry{{
				Timestamp: timestamppb.New(now), Realtime: 1234, Priority: 4, Unit: "systemd", Message: "remote line", Cursor: "s=1",
			}},
		})
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(payload)
	}))
	defer bridge.Close()

	h := NewLogsHandler(&fakeReader{}, slog.Default())
	h.bridge = nodereach.New(nodereach.Config{BridgeURL: bridge.URL})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/logs?node=minimouse&unit=systemd&limit=1", nil)
	rec := httptest.NewRecorder()
	h.Logs(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(gotPath, "vrooli.system_monitor.v1.logs.LogsService/QueryLogs") {
		t.Fatalf("relay path = %q", gotPath)
	}
	body := rec.Body.String()
	for _, want := range []string{`"message":"remote line"`, `"nextCursor":"cursor-a"`, `"available":true`, `"unit":"systemd"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("remote logs body missing %s: %s", want, body)
		}
	}
}
