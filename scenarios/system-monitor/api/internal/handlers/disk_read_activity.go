package handlers

import (
	"context"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	metricspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	metricsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics/metricsconnect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/httputil"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/procsampler"
)

func diskReadActivityToProto(activity procsampler.ReadActivity) *metricspb.DiskReadActivity {
	out := &metricspb.DiskReadActivity{
		Status: activity.Status, Reason: activity.Reason, Platform: activity.Platform,
		WindowSeconds:   activity.WindowSeconds,
		FirstEnumerated: int32(activity.FirstEnumerated), LastEnumerated: int32(activity.LastEnumerated),
		UnreadableObservations: int32(activity.Unreadable), PermissionDeniedObservations: int32(activity.PermissionDenied),
		DisappearedObservations: int32(activity.Disappeared), Unmatched: int32(activity.Unmatched),
		Truncated: activity.Truncated, Matched: int32(activity.Matched), Active: int32(activity.Active),
		RowsTruncated: activity.RowsTruncated, Semantics: activity.Semantics,
	}
	if activity.FirstObservedAt != nil {
		out.FirstObservedAt = timestamppb.New(*activity.FirstObservedAt)
	}
	if activity.LastObservedAt != nil {
		out.LastObservedAt = timestamppb.New(*activity.LastObservedAt)
	}
	out.Rows = diskReadRowsToProto(activity.Rows)
	out.StorageRows = diskReadRowsToProto(activity.StorageRows)
	return out
}

func diskReadRowsToProto(rows []procsampler.ReadActivityRow) []*metricspb.DiskReadActivityRow {
	out := make([]*metricspb.DiskReadActivityRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, &metricspb.DiskReadActivityRow{
			Pid: int32(row.PID), Name: row.Name, Owner: row.Owner,
			ReturnedBytesPerSecond: row.ReturnedBytesPerSecond, StorageBytesPerSecond: row.StorageBytesPerSecond,
			IntervalSeconds: row.IntervalSeconds, ObservedChildExits: int32(row.ObservedChildExits),
		})
	}
	return out
}

func diskReadActivityFromProto(msg *metricspb.DiskReadActivity) procsampler.ReadActivity {
	if msg == nil {
		return procsampler.ReadActivity{}
	}
	out := procsampler.ReadActivity{
		Status: msg.GetStatus(), Reason: msg.GetReason(), Platform: msg.GetPlatform(),
		WindowSeconds:   msg.GetWindowSeconds(),
		FirstEnumerated: int(msg.GetFirstEnumerated()), LastEnumerated: int(msg.GetLastEnumerated()),
		Unreadable: int(msg.GetUnreadableObservations()), PermissionDenied: int(msg.GetPermissionDeniedObservations()),
		Disappeared: int(msg.GetDisappearedObservations()), Unmatched: int(msg.GetUnmatched()),
		Truncated: msg.GetTruncated(), Matched: int(msg.GetMatched()), Active: int(msg.GetActive()),
		RowsTruncated: msg.GetRowsTruncated(), Semantics: msg.GetSemantics(),
		Rows: diskReadRowsFromProto(msg.GetRows()), StorageRows: diskReadRowsFromProto(msg.GetStorageRows()),
	}
	if ts := protoTimestamp(msg.GetFirstObservedAt()); !ts.IsZero() {
		out.FirstObservedAt = &ts
	}
	if ts := protoTimestamp(msg.GetLastObservedAt()); !ts.IsZero() {
		out.LastObservedAt = &ts
	}
	return out
}

func diskReadRowsFromProto(rows []*metricspb.DiskReadActivityRow) []procsampler.ReadActivityRow {
	out := make([]procsampler.ReadActivityRow, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		out = append(out, procsampler.ReadActivityRow{
			PID: int(row.GetPid()), Name: row.GetName(), Owner: row.GetOwner(),
			ReturnedBytesPerSecond: row.GetReturnedBytesPerSecond(), StorageBytesPerSecond: row.GetStorageBytesPerSecond(),
			IntervalSeconds: row.GetIntervalSeconds(), ObservedChildExits: int(row.GetObservedChildExits()),
		})
	}
	return out
}

// GetDiskReadActivity serves the governed Connect verb and the remote relay.
func (h *MetricsHandler) GetDiskReadActivity(ctx context.Context, _ *connect.Request[metricspb.GetDiskReadActivityRequest]) (*connect.Response[metricspb.GetDiskReadActivityResponse], error) {
	activity, err := h.monitorSvc.GetDiskReadActivity(ctx)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&metricspb.GetDiskReadActivityResponse{Activity: diskReadActivityToProto(activity)}), nil
}

func (h *MetricsHandler) handleRemoteDiskReadActivity(w http.ResponseWriter, r *http.Request, nodeID string) {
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
	client := metricsconnect.NewMetricsServiceClient(h.bridge.ConnectTransport(callCtx, baseURL), baseURL, readingGuard(r, h.bridge, nodeID))
	resp, err := client.GetDiskReadActivity(callCtx, connect.NewRequest(&metricspb.GetDiskReadActivityRequest{}))
	if err != nil {
		h.handleNodeClientError(w, r, err)
		return
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetActivity() == nil {
		h.handleNodeClientError(w, r, remoteFailure(nil))
		return
	}
	_ = httputil.JSON(w, diskReadActivityFromProto(resp.Msg.GetActivity()))
}

func diskReadActivityNodeID(r *http.Request) string {
	return strings.TrimSpace(r.URL.Query().Get("node"))
}
