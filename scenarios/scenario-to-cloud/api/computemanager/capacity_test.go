package computemanager

import (
	"connectrpc.com/connect"
	"context"
	"encoding/json"
	actor "github.com/vrooli/api-core/identity"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	"google.golang.org/protobuf/proto"
	"net/http"
	"net/http/httptest"
	"scenario-to-cloud/reach/bridge"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestCapacityReviewNeedsMatchingBoundedAdmission(t *testing.T) {
	start := time.Date(2036, 1, 10, 10, 0, 0, 0, time.UTC)
	clock := func(after time.Duration) *timestamppb.Timestamp { return timestamppb.New(start.Add(after)) }
	for _, tc := range []struct {
		name, want string
		mutate     func(*v1.Instance, *v1.SpendReceipt)
	}{
		{"valid at purchase", "eligible_for_deployment_review", func(*v1.Instance, *v1.SpendReceipt) {}},
		{"wrong target", "unsupported_target", func(i *v1.Instance, _ *v1.SpendReceipt) { i.Region = "other" }},
		{"deleted", "unavailable", func(i *v1.Instance, _ *v1.SpendReceipt) { i.DestroyedAt = clock(time.Minute) }},
		{"extended", "unbounded", func(i *v1.Instance, _ *v1.SpendReceipt) { i.ExpiresAt = clock(time.Hour + time.Second) }},
		{"missing lease", "unbounded", func(i *v1.Instance, _ *v1.SpendReceipt) { i.ExpiresAt = nil }},
		{"drain boundary", "draining", func(i *v1.Instance, _ *v1.SpendReceipt) { i.ExpiresAt = clock(22 * time.Minute) }},
		{"enrollment missing", "enrollment_required", func(i *v1.Instance, _ *v1.SpendReceipt) { i.BridgeMachineId = "" }},
		{"wrong spend reference", "unverified_spend", func(_ *v1.Instance, r *v1.SpendReceipt) { r.IdempotencyKey = "other" }},
		{"wrong provider instance", "unverified_spend", func(_ *v1.Instance, r *v1.SpendReceipt) { r.InstanceId = "other" }},
		{"wrong source", "unverified_spend", func(_ *v1.Instance, r *v1.SpendReceipt) { r.SourceUrl = "https://invalid.test/pricing" }},
		{"gross as net", "unverified_spend", func(_ *v1.Instance, r *v1.SpendReceipt) { r.TaxBasis = "gross"; r.CapTaxBasis = "gross" }},
		{"quote absent", "unverified_spend", func(_ *v1.Instance, r *v1.SpendReceipt) { r.ObservedAt = nil }},
		{"already stale", "unverified_spend", func(_ *v1.Instance, r *v1.SpendReceipt) { r.ExpiresAt = clock(0) }},
		{"quote age", "unverified_spend", func(_ *v1.Instance, r *v1.SpendReceipt) { r.ObservedAt = clock(-time.Hour) }},
		{"over cap", "unverified_spend", func(_ *v1.Instance, r *v1.SpendReceipt) { r.CapMonthlyMinor = 708 }},
		{"incorrect total", "unverified_spend", func(_ *v1.Instance, r *v1.SpendReceipt) { r.Ipv4MinorPerMonth = 61 }},
		{"different currency", "unverified_spend", func(_ *v1.Instance, r *v1.SpendReceipt) { r.CapCurrency = "EUR" }},
		{"missing admission", "unverified_spend", func(_ *v1.Instance, r *v1.SpendReceipt) { r.AdmissionDecision = "pending" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i, r := reviewedRental(start)
			tc.mutate(i, r)
			b, _ := (&changingReview{item: i}).ReadBinding(context.Background(), i.BridgeMachineId)
			got := reviewRental(i, r, &b, start.Add(20*time.Minute))
			if got.State != tc.want || got.NextAction == "" {
				t.Fatalf("state=%q want %q", got.State, tc.want)
			}
			if tc.want == "eligible_for_deployment_review" {
				if got.TargetSHA256 != verification.Digest([]byte("machine:"+i.BridgeMachineId)) {
					t.Fatal("review does not identify the enrolled Bridge target")
				}
				if len(got.WorkerEnvironment) != 2 || got.WorkerEnvironment["DEVICE_CONTROL_VERIFICATION_SLOTS"] != "1" ||
					got.WorkerEnvironment["DEVICE_CONTROL_VERIFICATION_DRAIN_AT"] != "2036-01-10T10:58:00Z" {
					t.Fatal("incorrect worker admission policy")
				}
			} else if len(got.WorkerEnvironment) > 0 || got.TargetSHA256 != "" {
				t.Fatal("worker settings exposed on a rejected target")
			}
			body, err := json.Marshal(got)
			if err != nil || strings.Contains(string(body), "sensitive-") {
				t.Fatal("review leaked a private machine or spend identifier")
			}
		})
	}
}

func reviewedRental(start time.Time) (*v1.Instance, *v1.SpendReceipt) {
	clock := func(after time.Duration) *timestamppb.Timestamp { return timestamppb.New(start.Add(after)) }
	i := &v1.Instance{State: v1.InstanceState_INSTANCE_STATE_RUNNING, Provider: "hetzner", Region: "nbg1", Size: "cx23", Image: "ubuntu-24.04", ProviderInstanceId: "sensitive-instance", SpendIdempotencyKey: "sensitive-key", BridgeMachineId: "sensitive-bridge", CreatedAt: clock(0), ExpiresAt: clock(time.Hour)}
	r := &v1.SpendReceipt{IdempotencyKey: i.SpendIdempotencyKey, InstanceId: i.ProviderInstanceId, Provider: i.Provider, Region: i.Region, Size: i.Size, OfferId: i.Size, Ipv4: true, AdmissionDecision: "approved", RequestState: "fulfilled", QuoteState: "approved", Term: "monthly", SourceUrl: "https://api.hetzner.cloud/v1/pricing", SourceVersion: "fixture", CreatedAt: clock(0), ObservedAt: clock(-time.Minute), ExpiresAt: clock(4 * time.Minute), Currency: "USD", CapCurrency: "USD", TaxBasis: "pre-tax", CapTaxBasis: "pre-tax", ServerMinorPerMonth: 649, Ipv4MinorPerMonth: 60, TotalMinorPerMonth: 709, CapMonthlyMinor: 709}
	i.Id = "42"
	i.Tenant = "operator"
	i.Address = "192.0.2.5"
	return i, r
}

type changingReview struct {
	rpc.UnimplementedInstanceServiceHandler
	item    *v1.Instance
	receipt *v1.SpendReceipt
	reads   atomic.Int32
	change  string
}

func (m *changingReview) GetInstance(_ context.Context, req *connect.Request[v1.GetInstanceRequest]) (*connect.Response[v1.GetInstanceResponse], error) {
	reply := &v1.GetInstanceResponse{Instance: proto.CloneOf(m.item)}
	if m.reads.Add(1) == 2 {
		switch m.change {
		case "released":
			reply.ReleaseReceipt = &v1.ReleaseReceipt{State: v1.ReleaseState_RELEASE_STATE_PENDING}
		case "reassigned":
			reply.Instance.BridgeMachineId = "reassigned"
		case "renewed":
			reply.Instance.ExpiresAt = timestamppb.New(time.Now().Add(time.Hour))
		}
	}
	return connect.NewResponse(reply), nil
}
func (m *changingReview) GetSpendReceipt(_ context.Context, req *connect.Request[v1.GetSpendReceiptRequest]) (*connect.Response[v1.GetSpendReceiptResponse], error) {
	return connect.NewResponse(&v1.GetSpendReceiptResponse{Receipt: m.receipt}), nil
}
func (m *changingReview) ReadBinding(_ context.Context, machineID string) (bridge.BindingSnapshot, error) {
	s := bridge.BindingSnapshot{Ready: true, Active: machineID == m.item.BridgeMachineId, ExclusiveIP: m.item.Address, EnrollmentGeneration: 1, CurrentNodeID: "current", SSHHostKey: "SHA256:+xnpm5VjUOcN6iaLLxLwQNy49Q7ufxeCSeZthq5WvBw"}
	if m.change == "missing host key" {
		s.SSHHostKey = ""
	}
	if m.change == "different IP" {
		s.ExclusiveIP = "192.0.2.8"
	}
	if m.change == "offline" {
		s.Ready = false
	}
	return s, nil
}

func TestCapacityRechecksOriginalRentalAfterBridge(t *testing.T) {
	for _, tc := range []struct {
		change, state string
		reads         int32
	}{
		{"stable", "eligible_for_deployment_review", 2},
		{"released", "unavailable", 2},
		{"reassigned", "unavailable", 2},
		{"renewed", "unavailable", 2},
		{"missing reader", "enrollment_required", 1},
		{"different IP", "enrollment_required", 1},
		{"missing host key", "enrollment_required", 1},
		{"offline", "enrollment_required", 1},
	} {
		t.Run(tc.change, func(t *testing.T) {
			i, r := reviewedRental(time.Now().UTC().Add(-time.Minute))
			svc := &changingReview{item: i, receipt: r, change: tc.change}
			_, handler := rpc.NewInstanceServiceHandler(svc)
			server := httptest.NewServer(handler)
			defer server.Close()
			client := NewWithResolver(server.Client(), func(context.Context) (string, error) { return server.URL, nil })
			if tc.change != "missing reader" {
				client.Bindings = svc
			}
			ctx := actor.WithPrincipal(context.Background(), actor.Principal{Kind: actor.ActorHuman, Subject: "fixture", Source: actor.SourcePersonalLocal, Verified: true})
			ctx = WithLocalSession(ctx, http.Header{"Authorization": {"LocalSession fixture"}})
			review, err := client.ReviewCapacity(ctx, i.Id)
			if err != nil || review.State != tc.state || svc.reads.Load() != tc.reads {
				t.Fatalf("state=%q reads=%d err=%v", review.State, svc.reads.Load(), err)
			}
			if tc.change != "stable" && (review.TargetSHA256 != "" || len(review.WorkerEnvironment) > 0) {
				t.Fatal("failed review exposed worker configuration")
			}
		})
	}
}

func TestCapacityBindsPrivateRentalAndEnrollment(t *testing.T) {
	now := time.Now().UTC()
	i, r := reviewedRental(now.Add(-time.Minute))
	b, _ := (&changingReview{item: i}).ReadBinding(context.Background(), i.BridgeMachineId)
	b.CurrentNodeID = "private-enrollment-node"
	first := reviewRental(i, r, &b, now)
	if !first.CanStart(now) || !reviewRental(i, r, nil, now).LiveUntil(first, now).IsZero() {
		t.Fatal("capacity issued without an enrollment")
	}
	raw, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	for _, sensitive := range []string{i.Tenant, i.SpendIdempotencyKey, i.Address, i.BridgeMachineId, b.SSHHostKey, b.CurrentNodeID} {
		if strings.Contains(string(raw), sensitive) {
			t.Fatal("private enrollment leaked")
		}
	}
	next := now.Add(time.Second)
	if first.LiveUntil(reviewRental(i, r, &b, next), next).IsZero() {
		t.Fatal("same enrollment could not be refreshed")
	}
	for name, alter := range map[string]func(*v1.Instance, *v1.SpendReceipt, *bridge.BindingSnapshot){
		"new tenant": func(i *v1.Instance, _ *v1.SpendReceipt, _ *bridge.BindingSnapshot) { i.Tenant = "another" },
		"new purchase": func(i *v1.Instance, r *v1.SpendReceipt, _ *bridge.BindingSnapshot) {
			i.SpendIdempotencyKey = "another"
			r.IdempotencyKey = i.SpendIdempotencyKey
		},
		"changed admission":     func(_ *v1.Instance, r *v1.SpendReceipt, _ *bridge.BindingSnapshot) { r.CapMonthlyMinor++ },
		"same node re-enrolled": func(_ *v1.Instance, _ *v1.SpendReceipt, b *bridge.BindingSnapshot) { b.EnrollmentGeneration++ },
		"replacement node":      func(_ *v1.Instance, _ *v1.SpendReceipt, b *bridge.BindingSnapshot) { b.CurrentNodeID = "replacement" },
		"new host key": func(_ *v1.Instance, _ *v1.SpendReceipt, b *bridge.BindingSnapshot) {
			b.SSHHostKey = "another verified key"
		},
	} {
		t.Run(name, func(t *testing.T) {
			machine, receipt, enrollment := proto.CloneOf(i), proto.CloneOf(r), b
			alter(machine, receipt, &enrollment)
			fresh := reviewRental(machine, receipt, &enrollment, next)
			if !fresh.CanStart(next) || !first.LiveUntil(fresh, next).IsZero() {
				t.Fatal("new enrollment inherited an existing signed deployment")
			}
		})
	}
}
