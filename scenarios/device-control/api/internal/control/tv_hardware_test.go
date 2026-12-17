package control

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type tvHardwareFixture struct {
	strategy.Strategy
	mu          sync.Mutex
	before      strategy.TVHardwareInspection
	after       strategy.TVHardwareInspection
	selectErr   error
	selectCalls []string
	reads       int
}

func (f *tvHardwareFixture) InspectTVHardware(context.Context) (strategy.TVHardwareInspection, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	if f.reads == 1 {
		return f.before, nil
	}
	return f.after, nil
}

func (f *tvHardwareFixture) SelectTVInput(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.selectCalls = append(f.selectCalls, id)
	return f.selectErr
}

type tvInspectorOnlyFixture struct {
	strategy.Strategy
	report strategy.TVHardwareInspection
}

func (f *tvInspectorOnlyFixture) InspectTVHardware(context.Context) (strategy.TVHardwareInspection, error) {
	return f.report, nil
}

func TestInspectTVHardwareUsesOptionalStrategyAndKeepsUnknownCapture(t *testing.T) {
	report := tvInspectionFixture("HDMI 2")
	adapter := &tvInspectorOnlyFixture{Strategy: fakes.New("tv-fixture", strategy.StatusAvailable), report: report}
	svc := New(strategyregistry.New(adapter))
	result, err := svc.InspectTVHardware(context.Background(), "tv-fixture", "usb")
	if err != nil {
		t.Fatal(err)
	}
	if result.DeviceID != "tv-fixture" || result.Inspection.CurrentInput.Value != "HDMI 2" {
		t.Fatalf("TV inventory result identity/input lost: %#v", result)
	}
	if result.Inspection.CapturePaths[0].Status != strategy.HardwareFactUnknown {
		t.Fatalf("HDMI capture must remain unknown until separately tested: %#v", result.Inspection.CapturePaths)
	}
}

func TestSelectTVInputOneShotAndRequiresVerifiedFreshReadback(t *testing.T) {
	t.Run("selects exact connected input", func(t *testing.T) {
		adapter := newTVHardwareFixture(nil, "com.vendor/.TvInput/HDMI2")
		svc := New(strategyregistry.New(adapter))
		session := mustTVInputLease(t, svc)
		result, err := svc.SelectTVInput(context.Background(), TVInputSelectionRequest{DeviceID: session.DeviceID, Actor: session.Actor, LeaseToken: session.LeaseToken, InputID: "com.vendor/.TvInput/HDMI2"})
		if err != nil {
			t.Fatal(err)
		}
		if result.Outcome != "passed" || !result.Verified || result.DispatchStatus != "accepted" || result.ReadbackStatus != "verified" {
			t.Fatalf("selection was not independently verified: %#v", result)
		}
		if len(adapter.selectCalls) != 1 || adapter.selectCalls[0] != "com.vendor/.TvInput/HDMI2" || adapter.reads != 2 {
			t.Fatalf("expected one exact dispatch and one post-readback, calls=%v reads=%d", adapter.selectCalls, adapter.reads)
		}
		if result.AuditID == "" || len(auditRecords(t, svc)) != 1 {
			t.Fatalf("selection audit missing: result=%#v audits=%#v", result, auditRecords(t, svc))
		}
	})

	t.Run("command error is read back once and never replayed", func(t *testing.T) {
		adapter := newTVHardwareFixture(errors.New("lost acknowledgement"), "com.vendor/.TvInput/HDMI2")
		svc := New(strategyregistry.New(adapter))
		session := mustTVInputLease(t, svc)
		result, err := svc.SelectTVInput(context.Background(), TVInputSelectionRequest{DeviceID: session.DeviceID, Actor: session.Actor, LeaseToken: session.LeaseToken, InputID: "com.vendor/.TvInput/HDMI2"})
		if err == nil || result.Outcome != "failed_uncertain" || result.DispatchStatus != "uncertain" || result.ReadbackStatus != "verified" || !result.Verified {
			t.Fatalf("uncertain command was misclassified: result=%#v err=%v", result, err)
		}
		if len(adapter.selectCalls) != 1 || adapter.reads != 2 {
			t.Fatalf("uncertain input effect was replayed: calls=%v reads=%d", adapter.selectCalls, adapter.reads)
		}
	})

	t.Run("mismatch stays failed", func(t *testing.T) {
		adapter := newTVHardwareFixture(nil, "com.vendor/.TvInput/HDMI1")
		svc := New(strategyregistry.New(adapter))
		session := mustTVInputLease(t, svc)
		result, err := svc.SelectTVInput(context.Background(), TVInputSelectionRequest{DeviceID: session.DeviceID, Actor: session.Actor, LeaseToken: session.LeaseToken, InputID: "com.vendor/.TvInput/HDMI2"})
		if err == nil || result.Outcome != "failed" || result.ReadbackStatus != "mismatch" || result.Verified {
			t.Fatalf("mismatching current-input readback was accepted: result=%#v err=%v", result, err)
		}
	})

	t.Run("disconnected and unknown input refuse before dispatch", func(t *testing.T) {
		adapter := newTVHardwareFixture(nil, "com.vendor/.TvInput/HDMI1")
		adapter.before.Inputs[1].State = strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: "fixture", Reason: "connection state absent"}
		svc := New(strategyregistry.New(adapter))
		session := mustTVInputLease(t, svc)
		_, err := svc.SelectTVInput(context.Background(), TVInputSelectionRequest{DeviceID: session.DeviceID, Actor: session.Actor, LeaseToken: session.LeaseToken, InputID: "com.vendor/.TvInput/HDMI2"})
		if err == nil || len(adapter.selectCalls) != 0 {
			t.Fatalf("selection dispatched without an explicit connected state: calls=%v err=%v", adapter.selectCalls, err)
		}
	})

	t.Run("unsupported route does not fall back to generic input", func(t *testing.T) {
		adapter := &tvInspectorOnlyFixture{Strategy: fakes.New("tv-fixture", strategy.StatusAvailable), report: tvInspectionFixture("com.vendor/.TvInput/HDMI1")}
		svc := New(strategyregistry.New(adapter))
		session := mustTVInputLease(t, svc)
		result, err := svc.SelectTVInput(context.Background(), TVInputSelectionRequest{DeviceID: session.DeviceID, Actor: session.Actor, LeaseToken: session.LeaseToken, InputID: "com.vendor/.TvInput/HDMI2"})
		if err == nil || result.Outcome != "unsupported" || result.DispatchStatus != "not_dispatched" {
			t.Fatalf("missing exact selector must fail closed: result=%#v err=%v", result, err)
		}
	})
}

func TestSelectTVInputRefusesDuplicateAdapterIDsBeforeDispatch(t *testing.T) {
	const inputID = "com.vendor/.TvInput/HDMI2"
	inputs := androidadb.ParseTVHardwareInputs(
		"TvInputInfo {mId="+inputID+", mLabel=HDMI 2, mState=connected}\n"+
			"TvInputInfo {mId="+inputID+", mLabel=HDMI 2, mState=disconnected}",
		"fixture:tv_input",
	)
	inspection := tvInspectionFixture("com.vendor/.TvInput/HDMI1")
	inspection.Inputs = inputs
	adapter := &tvHardwareFixture{Strategy: fakes.New("tv-fixture", strategy.StatusAvailable), before: inspection, after: inspection}
	svc := New(strategyregistry.New(adapter))
	session := mustTVInputLease(t, svc)
	result, err := svc.SelectTVInput(context.Background(), TVInputSelectionRequest{DeviceID: session.DeviceID, Actor: session.Actor, LeaseToken: session.LeaseToken, InputID: inputID})
	if err == nil || result.Outcome != "rejected" || result.DispatchStatus != "not_dispatched" {
		t.Fatalf("ambiguous adapter identity should refuse before selection: result=%#v err=%v", result, err)
	}
	if len(adapter.selectCalls) != 0 {
		t.Fatalf("ambiguous duplicate adapter identity reached selector: %v", adapter.selectCalls)
	}
}

func newTVHardwareFixture(selectErr error, afterCurrent string) *tvHardwareFixture {
	return &tvHardwareFixture{Strategy: fakes.New("tv-fixture", strategy.StatusAvailable), before: tvInspectionFixture("com.vendor/.TvInput/HDMI1"), after: tvInspectionFixture(afterCurrent), selectErr: selectErr}
}

func tvInspectionFixture(current string) strategy.TVHardwareInspection {
	p1, p2 := 1, 2
	return strategy.TVHardwareInspection{
		ObservedAt: time.Now().UTC(),
		Inputs: []strategy.TVHardwareInput{
			{ID: "com.vendor/.TvInput/HDMI1", Name: "HDMI 1", Port: &p1, Status: strategy.HardwareFactObserved, EvidenceSource: "fixture", State: strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: "connected", EvidenceSource: "fixture"}},
			{ID: "com.vendor/.TvInput/HDMI2", Name: "HDMI 2", Port: &p2, Status: strategy.HardwareFactObserved, EvidenceSource: "fixture", State: strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: "connected", EvidenceSource: "fixture"}},
		},
		InputEnumeration: strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: "2 inputs", EvidenceSource: "fixture"},
		CurrentInput:     strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: current, EvidenceSource: "fixture"},
		ActiveSource:     strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: "fixture", Reason: "active source separate from TV input"},
		CapturePaths:     []strategy.HardwareFact{{Status: strategy.HardwareFactUnknown, Value: "external HDMI source pixels", EvidenceSource: "fixture", Reason: "not tested"}},
	}
}

func mustTVInputLease(t *testing.T, svc *Service) Session {
	t.Helper()
	session, err := svc.AcquireContext(context.Background(), "tv-fixture", "operator", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return session
}
