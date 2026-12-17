package instance

import (
	"github.com/vrooli/cli-core/cliapp"
	"strings"
	"testing"
	"time"

	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestRentalStatus(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	item := &instancev1.Instance{Id: "vm-7", Provider: "hetzner", State: instancev1.InstanceState_INSTANCE_STATE_RUNNING}
	check := func(want string) {
		t.Helper()
		got := describeInstance(item, now)
		if !strings.Contains(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	check("expiry unavailable")
	item.ExpiresAt = timestamppb.New(now.Add(time.Hour))
	check("expires 2026-12-14T11:00:00Z")
	item.ExpiresAt = timestamppb.New(now)
	check("expiry passed 2026-12-14T10:00:00Z, charges may continue")
	item.State = instancev1.InstanceState_INSTANCE_STATE_UNKNOWN
	check("release unconfirmed, charges may continue")
	item.State = instancev1.InstanceState_INSTANCE_STATE_DESTROYED
	item.DestroyedAt = timestamppb.New(now)
	check("destroyed 2026-12-14T10:00:00Z · check settlement separately")
	item.Provider = "operator-owned"
	check("disconnected · external host")
}

func TestReleaseBindingAndSettlement(t *testing.T) {
	item := &instancev1.Instance{Id: "vm", Provider: "hetzner", ProviderInstanceId: "p1", Tenant: "owner", State: instancev1.InstanceState_INSTANCE_STATE_DESTROYED}
	receipt := &instancev1.ReleaseReceipt{InstanceId: "vm", Provider: "hetzner", ProviderInstanceId: "p1", Owner: "owner", Action: "release", IdempotencyKey: "original", State: instancev1.ReleaseState_RELEASE_STATE_RELEASED}
	if err := verifyRelease("original", receipt, item); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(releaseStatus(receipt, item), " "), "final charges") {
		t.Fatal("provider release must distinguish settlement")
	}
	if verifyRelease("wrong", receipt, item) == nil {
		t.Fatal("accepted different key")
	}
	item.ProviderInstanceId = "p2"
	if verifyRelease("original", receipt, item) == nil {
		t.Fatal("accepted rebound instance")
	}
}

func TestUnavailableReviewDoesNotSuggestPurchase(t *testing.T) {
	for _, reason := range []string{"over cap", "expired", "unavailable"} {
		p := &instancev1.PreviewInstanceResponse{WithinCap: reason != "over cap", PurchaseReady: reason != "unavailable", ReviewDigest: "hidden", ExpiresAt: timestamppb.New(time.Now().Add(time.Hour)), UnavailableReason: reason}
		if reason == "expired" {
			p.ExpiresAt = timestamppb.New(time.Now().Add(-time.Hour))
		}
		var ctx cliapp.OperationContext
		report := new(handlers).previewReport(ctx, p)
		if len(report.NextSteps) != 0 || !strings.Contains(strings.Join(report.Status, " "), reason) {
			t.Fatalf("%s: %+v", reason, report)
		}
	}
}

func TestPreviewReconcilesLimitBeforeSuggestingPurchase(t *testing.T) {
	var ctx cliapp.OperationContext
	p := &instancev1.PreviewInstanceResponse{LifetimeSeconds: 3600, WithinCap: true, PurchaseReady: true, ReviewDigest: "reviewed", ExpiresAt: timestamppb.New(time.Now().Add(time.Hour)), ServerMinorPerMonth: 899, Ipv4MinorPerMonth: 60, TotalMinorPerMonth: 959, CapMonthlyMinor: 959}
	report := new(handlers).previewReport(ctx, p)
	if len(report.NextSteps) != 1 || !strings.Contains(strings.Join(report.Status, " "), "Estimated cleanup") {
		t.Fatal(report)
	}
	p.LifetimeSeconds = 3601
	report = new(handlers).previewReport(ctx, p)
	if !strings.Contains(strings.Join(report.Status, " "), "61 compute minutes") {
		t.Fatal(report)
	}
	p.CapMonthlyMinor--
	if report = new(handlers).previewReport(ctx, p); len(report.NextSteps) != 0 {
		t.Fatal(report)
	}
}
