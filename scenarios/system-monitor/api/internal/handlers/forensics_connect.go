package handlers

import (
	"context"
	"net/http"
	"time"

	"connectrpc.com/connect"
	forensicspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/forensics"
	forensicsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/forensics/forensicsconnect"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/httputil"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services/autoheal"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services/forensics"
)

func protoTimeString(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func parseProtoTimeString(value string) time.Time {
	if value == "" {
		return time.Time{}
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}
	}
	return parsed.UTC()
}

func pstoreToProto(env forensics.Envelope) *forensicspb.GetPstoreResponse {
	out := &forensicspb.GetPstoreResponse{
		Available: env.Available, Reason: env.Reason, GeneratedAt: timestamppb.New(env.GeneratedAt),
	}
	if report, ok := env.Data.(forensics.PstoreReport); ok {
		out.Data = &forensicspb.PstoreReport{Path: report.Path}
		for _, entry := range report.Entries {
			out.Data.Entries = append(out.Data.Entries, &forensicspb.PstoreEntry{
				Name: entry.Name, Kind: entry.Kind, Size: entry.Size, Modified: protoTimeString(entry.Modified),
			})
		}
	}
	return out
}

func pstoreFromProto(msg *forensicspb.GetPstoreResponse) forensics.Envelope {
	env := forensics.Envelope{
		Available: msg.GetAvailable(), Reason: msg.GetReason(), GeneratedAt: protoTimestampOrNow(msg.GetGeneratedAt()),
	}
	if data := msg.GetData(); data != nil {
		report := forensics.PstoreReport{Path: data.GetPath(), Entries: make([]forensics.PstoreEntry, 0, len(data.GetEntries()))}
		for _, entry := range data.GetEntries() {
			if entry == nil {
				continue
			}
			report.Entries = append(report.Entries, forensics.PstoreEntry{
				Name: entry.GetName(), Kind: entry.GetKind(), Size: entry.GetSize(), Modified: parseProtoTimeString(entry.GetModified()),
			})
		}
		env.Data = report
	}
	return env
}

func bootHistoryToProto(env forensics.Envelope) *forensicspb.GetBootHistoryResponse {
	out := &forensicspb.GetBootHistoryResponse{
		Available: env.Available, Reason: env.Reason, GeneratedAt: timestamppb.New(env.GeneratedAt),
	}
	if report, ok := env.Data.(forensics.BootHistoryReport); ok {
		out.Data = &forensicspb.BootHistoryReport{}
		for _, boot := range report.Boots {
			out.Data.Boots = append(out.Data.Boots, &forensicspb.BootEntry{
				Index: int32(boot.Index), BootId: boot.BootID,
				FirstEntry: protoTimeString(boot.FirstEntry), LastEntry: protoTimeString(boot.LastEntry),
				Clean: boot.Clean, Reason: boot.Reason,
			})
		}
	}
	return out
}

func bootHistoryFromProto(msg *forensicspb.GetBootHistoryResponse) forensics.Envelope {
	env := forensics.Envelope{
		Available: msg.GetAvailable(), Reason: msg.GetReason(), GeneratedAt: protoTimestampOrNow(msg.GetGeneratedAt()),
	}
	if data := msg.GetData(); data != nil {
		report := forensics.BootHistoryReport{Boots: make([]forensics.BootEntry, 0, len(data.GetBoots()))}
		for _, boot := range data.GetBoots() {
			if boot == nil {
				continue
			}
			report.Boots = append(report.Boots, forensics.BootEntry{
				Index: int(boot.GetIndex()), BootID: boot.GetBootId(),
				FirstEntry: parseProtoTimeString(boot.GetFirstEntry()), LastEntry: parseProtoTimeString(boot.GetLastEntry()),
				Clean: boot.GetClean(), Reason: boot.GetReason(),
			})
		}
		env.Data = report
	}
	return env
}

func mceToProto(env forensics.Envelope) *forensicspb.GetMCEResponse {
	out := &forensicspb.GetMCEResponse{
		Available: env.Available, Reason: env.Reason, GeneratedAt: timestamppb.New(env.GeneratedAt),
	}
	if report, ok := env.Data.(forensics.MCEReport); ok {
		out.Data = &forensicspb.MCEReport{
			Window: report.Window, Uncorrected: int64(report.Uncorrected),
			Corrected: int64(report.Corrected), RawSummary: report.RawSummary,
		}
	}
	return out
}

func mceFromProto(msg *forensicspb.GetMCEResponse) forensics.Envelope {
	env := forensics.Envelope{
		Available: msg.GetAvailable(), Reason: msg.GetReason(), GeneratedAt: protoTimestampOrNow(msg.GetGeneratedAt()),
	}
	if data := msg.GetData(); data != nil {
		env.Data = forensics.MCEReport{
			Window: data.GetWindow(), Uncorrected: int(data.GetUncorrected()),
			Corrected: int(data.GetCorrected()), RawSummary: data.GetRawSummary(),
		}
	}
	return env
}

func autohealToProto(env autoheal.Envelope) *forensicspb.AutohealEnvelope {
	out := &forensicspb.AutohealEnvelope{Available: env.Available, Reason: env.Reason}
	for _, check := range env.Checks {
		row := &forensicspb.AutohealCheck{
			CheckId: check.CheckID, Status: check.Status, Message: check.Message,
			Category: check.Category, LastRunAt: check.LastRunAt,
		}
		if len(check.Details) > 0 {
			if details, err := structpb.NewStruct(check.Details); err == nil {
				row.Details = details
			}
		}
		out.Checks = append(out.Checks, row)
	}
	return out
}

func autohealFromProto(msg *forensicspb.AutohealEnvelope) autoheal.Envelope {
	out := autoheal.Envelope{Available: msg.GetAvailable(), Reason: msg.GetReason()}
	for _, check := range msg.GetChecks() {
		if check == nil {
			continue
		}
		row := autoheal.ForensicsRelevantCheck{
			CheckID: check.GetCheckId(), Status: check.GetStatus(), Message: check.GetMessage(),
			Category: check.GetCategory(), LastRunAt: check.GetLastRunAt(),
		}
		if check.GetDetails() != nil {
			row.Details = check.GetDetails().AsMap()
		}
		out.Checks = append(out.Checks, row)
	}
	return out
}

// GetForensicsSummary is the governed Connect aggregate for remote Forensics.
func (h *ForensicsHandler) GetForensicsSummary(ctx context.Context, _ *connect.Request[forensicspb.GetForensicsSummaryRequest]) (*connect.Response[forensicspb.GetForensicsSummaryResponse], error) {
	resp := h.summary(ctx)
	return connect.NewResponse(&forensicspb.GetForensicsSummaryResponse{
		GeneratedAt: timestamppb.New(resp.GeneratedAt),
		Pstore:      pstoreToProto(resp.Pstore),
		BootHistory: bootHistoryToProto(resp.BootHistory),
		Mce:         mceToProto(resp.MCE),
		Autoheal:    autohealToProto(resp.Autoheal),
	}), nil
}

func (h *ForensicsHandler) GetPstore(_ context.Context, _ *connect.Request[forensicspb.GetPstoreRequest]) (*connect.Response[forensicspb.GetPstoreResponse], error) {
	return connect.NewResponse(pstoreToProto(h.svc.Pstore())), nil
}

func (h *ForensicsHandler) GetBootHistory(ctx context.Context, _ *connect.Request[forensicspb.GetBootHistoryRequest]) (*connect.Response[forensicspb.GetBootHistoryResponse], error) {
	return connect.NewResponse(bootHistoryToProto(h.svc.BootHistory(ctx))), nil
}

func (h *ForensicsHandler) GetMCE(ctx context.Context, _ *connect.Request[forensicspb.GetMCERequest]) (*connect.Response[forensicspb.GetMCEResponse], error) {
	return connect.NewResponse(mceToProto(h.svc.MCE(ctx))), nil
}

// handleRemoteForensics relays the REST forensics surface to the selected node
// over the governed Connect contract.
func (h *ForensicsHandler) handleRemoteForensics(w http.ResponseWriter, r *http.Request, nodeID, kind string) {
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
	client := forensicsconnect.NewForensicsServiceClient(h.bridge.ConnectTransport(callCtx, baseURL), baseURL, readingGuard(r, h.bridge, nodeID))
	switch kind {
	case "pstore":
		resp, callErr := client.GetPstore(callCtx, connect.NewRequest(&forensicspb.GetPstoreRequest{}))
		if callErr != nil {
			httputil.HandleError(w, h.log, r, remoteFailure(callErr))
			return
		}
		_ = httputil.JSON(w, pstoreFromProto(resp.Msg))
	case "boot-history":
		resp, callErr := client.GetBootHistory(callCtx, connect.NewRequest(&forensicspb.GetBootHistoryRequest{}))
		if callErr != nil {
			httputil.HandleError(w, h.log, r, remoteFailure(callErr))
			return
		}
		_ = httputil.JSON(w, bootHistoryFromProto(resp.Msg))
	case "mce":
		resp, callErr := client.GetMCE(callCtx, connect.NewRequest(&forensicspb.GetMCERequest{}))
		if callErr != nil {
			httputil.HandleError(w, h.log, r, remoteFailure(callErr))
			return
		}
		_ = httputil.JSON(w, mceFromProto(resp.Msg))
	default:
		resp, callErr := client.GetForensicsSummary(callCtx, connect.NewRequest(&forensicspb.GetForensicsSummaryRequest{}))
		if callErr != nil {
			httputil.HandleError(w, h.log, r, remoteFailure(callErr))
			return
		}
		msg := resp.Msg
		_ = httputil.JSON(w, SummaryResponse{
			GeneratedAt: protoTimestampOrNow(msg.GetGeneratedAt()),
			Pstore:      pstoreFromProto(msg.GetPstore()),
			BootHistory: bootHistoryFromProto(msg.GetBootHistory()),
			MCE:         mceFromProto(msg.GetMce()),
			Autoheal:    autohealFromProto(msg.GetAutoheal()),
		})
	}
}
