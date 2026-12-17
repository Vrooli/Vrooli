package handlers

import (
	"context"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	logspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/logs"
	logsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/logs/logsconnect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/httputil"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services/journal"
)

func journalBootRecord(boot *logspb.LogBootRecord) journal.BootRecord {
	return journal.BootRecord{
		Index: int(boot.GetIndex()), BootID: boot.GetBootId(),
		FirstEntry: protoTimestamp(boot.GetFirstEntry()), LastEntry: protoTimestamp(boot.GetLastEntry()),
	}
}

func protoTimestamp(value *timestamppb.Timestamp) time.Time {
	if value == nil || !value.IsValid() {
		return time.Time{}
	}
	return value.AsTime().UTC()
}

func protoTimestampOrNow(value *timestamppb.Timestamp) time.Time {
	at := protoTimestamp(value)
	if at.IsZero() {
		return time.Now().UTC()
	}
	return at
}

// handleRemoteLogs relays the REST logs surface to the selected node over the
// governed Connect contract. It never contacts the node directly.
func (h *LogsHandler) handleRemoteLogs(w http.ResponseWriter, r *http.Request, nodeID, kind string) {
	if h.bridge == nil {
		httputil.HandleError(w, h.log, r, remoteFailure(nil))
		return
	}
	callCtx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	baseURL, err := h.bridge.ScenarioURL(callCtx, nodeID, "system-monitor")
	if err != nil {
		httputil.HandleError(w, h.log, r, remoteFailure(err))
		return
	}
	client := logsconnect.NewLogsServiceClient(h.bridge.ConnectTransport(callCtx, baseURL), baseURL, readingGuard(r, h.bridge, nodeID))
	switch kind {
	case "units":
		resp, callErr := client.ListLogUnits(callCtx, connect.NewRequest(&logspb.ListLogUnitsRequest{}))
		if callErr != nil {
			httputil.HandleError(w, h.log, r, remoteFailure(callErr))
			return
		}
		msg := resp.Msg
		_ = httputil.JSON(w, UnitsResponse{
			Available: msg.GetAvailable(), Reason: msg.GetReason(), Units: msg.GetUnits(),
			GeneratedAt: protoTimestampOrNow(msg.GetGeneratedAt()),
		})
	case "boots":
		resp, callErr := client.ListLogBoots(callCtx, connect.NewRequest(&logspb.ListLogBootsRequest{}))
		if callErr != nil {
			httputil.HandleError(w, h.log, r, remoteFailure(callErr))
			return
		}
		msg := resp.Msg
		out := BootsResponse{Available: msg.GetAvailable(), Reason: msg.GetReason(), GeneratedAt: protoTimestampOrNow(msg.GetGeneratedAt())}
		for _, boot := range msg.GetBoots() {
			if boot == nil {
				continue
			}
			out.Boots = append(out.Boots, journalBootRecord(boot))
		}
		_ = httputil.JSON(w, out)
	default:
		query := r.URL.Query()
		filters := &logspb.LogQuery{
			Unit: query["unit"], Kernel: strings.EqualFold(query.Get("kernel"), "true"),
			Since: query.Get("since"), Until: query.Get("until"), Boot: query.Get("boot"),
			Priority: query.Get("priority"), Grep: query.Get("grep"), Cursor: query.Get("cursor"),
			Direction: query.Get("direction"), Limit: int32(parseLimit(query.Get("limit"))),
		}
		resp, callErr := client.QueryLogs(callCtx, connect.NewRequest(&logspb.QueryLogsRequest{Query: filters}))
		if callErr != nil {
			httputil.HandleError(w, h.log, r, remoteFailure(callErr))
			return
		}
		out := logsResponseFromProto(resp.Msg)
		// GeneratedAt fallback is the receiving node's time only when the
		// remote did not send one; valid remote timestamps survive intact.
		_ = httputil.JSON(w, out)
	}
}
