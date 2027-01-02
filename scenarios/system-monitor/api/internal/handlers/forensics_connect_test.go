package handlers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	forensicspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/forensics"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services/autoheal"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services/forensics"
)

func TestForensicsConnectRoundTripsEnvelopes(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	svc := &fakeForensics{
		pstore: forensics.Envelope{Available: true, GeneratedAt: now, Data: forensics.PstoreReport{
			Path: "/sys/fs/pstore", Entries: []forensics.PstoreEntry{{Name: "dmesg-1", Kind: "dmesg", Size: 128, Modified: now}},
		}},
		bootHist: forensics.Envelope{Available: true, GeneratedAt: now, Data: forensics.BootHistoryReport{
			Boots: []forensics.BootEntry{{Index: 0, BootID: "boot-0", FirstEntry: now, LastEntry: now, Clean: true}},
		}},
		mce: forensics.Envelope{Available: true, GeneratedAt: now, Data: forensics.MCEReport{Window: "1h", Uncorrected: 0, Corrected: 2, RawSummary: "raw"}},
	}
	ah := &fakeAutoheal{env: autoheal.Envelope{Available: true, Checks: []autoheal.ForensicsRelevantCheck{{
		CheckID: "system-pstore-evidence", Status: "OK", Message: "ok", Details: map[string]interface{}{"count": 1},
	}}}}
	h := newForensicsHandler(svc, ah)

	pstore, err := h.GetPstore(context.Background(), connect.NewRequest(&forensicspb.GetPstoreRequest{}))
	if err != nil || !pstore.Msg.GetAvailable() || pstore.Msg.GetData().GetEntries()[0].GetName() != "dmesg-1" {
		t.Fatalf("pstore = %+v err=%v", pstore.Msg, err)
	}
	boots, err := h.GetBootHistory(context.Background(), connect.NewRequest(&forensicspb.GetBootHistoryRequest{}))
	if err != nil || boots.Msg.GetData().GetBoots()[0].GetBootId() != "boot-0" {
		t.Fatalf("boots = %+v err=%v", boots.Msg, err)
	}
	mce, err := h.GetMCE(context.Background(), connect.NewRequest(&forensicspb.GetMCERequest{}))
	if err != nil || mce.Msg.GetData().GetCorrected() != 2 {
		t.Fatalf("mce = %+v err=%v", mce.Msg, err)
	}
	summary, err := h.GetForensicsSummary(context.Background(), connect.NewRequest(&forensicspb.GetForensicsSummaryRequest{}))
	if err != nil || summary.Msg.GetPstore().GetData().GetPath() != "/sys/fs/pstore" || len(summary.Msg.GetAutoheal().GetChecks()) != 1 {
		t.Fatalf("summary = %+v err=%v", summary.Msg, err)
	}
}

func TestForensicsRemoteRestRelaysGovernedConnect(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	details, _ := structpb.NewStruct(map[string]interface{}{"count": 1})
	var gotPath string
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = io.ReadAll(r.Body)
		payload, _ := proto.Marshal(&forensicspb.GetForensicsSummaryResponse{
			GeneratedAt: timestamppb.New(now),
			Pstore: &forensicspb.GetPstoreResponse{Available: true, GeneratedAt: timestamppb.New(now), Data: &forensicspb.PstoreReport{
				Path: "/sys/fs/pstore", Entries: []*forensicspb.PstoreEntry{{Name: "dmesg-1", Kind: "dmesg", Size: 64, Modified: now.Format(time.RFC3339Nano)}},
			}},
			BootHistory: &forensicspb.GetBootHistoryResponse{Available: false, Reason: "not available", GeneratedAt: timestamppb.New(now)},
			Mce:         &forensicspb.GetMCEResponse{Available: false, Reason: "not available", GeneratedAt: timestamppb.New(now)},
			Autoheal: &forensicspb.AutohealEnvelope{Available: true, Checks: []*forensicspb.AutohealCheck{{
				CheckId: "system-pstore-evidence", Status: "OK", Details: details,
			}}},
		})
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(payload)
	}))
	defer bridge.Close()

	h := newForensicsHandler(&fakeForensics{}, nil)
	h.bridge = nodereach.New(nodereach.Config{BridgeURL: bridge.URL})
	rec := httptest.NewRecorder()
	h.Summary(rec, httptest.NewRequest(http.MethodGet, "/api/v1/forensics/summary?node=minimouse", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(gotPath, "vrooli.system_monitor.v1.forensics.ForensicsService/GetForensicsSummary") {
		t.Fatalf("relay path = %q", gotPath)
	}
	body := rec.Body.String()
	for _, want := range []string{`"path":"/sys/fs/pstore"`, `"checkId":"system-pstore-evidence"`, `"bootHistory"`, `"available":false`} {
		if !strings.Contains(body, want) {
			t.Fatalf("remote forensics body missing %s: %s", want, body)
		}
	}
}
