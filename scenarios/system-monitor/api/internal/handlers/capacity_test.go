package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"connectrpc.com/connect"
	platformgo "github.com/vrooli/platform-go"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	engine "github.com/vrooli/vrooli/internal/capacity"
	capacitypb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services"
)

// fakeCapacityProvider implements CapacityProvider for handler tests.
type fakeCapacityProvider struct {
	overview     services.CapacityOverview
	overviewErr  error
	claims       []capacityapp.ClaimView
	findings     []engine.Finding
	reconcileErr error
	policy       []capacityapp.PolicyEntry
	setErr       error
	gotSetKey    string
	gotSetValue  string
	usage        capacityapp.UsageOutput
	usageErr     error
	gotPool      string
	gotDays      int
	queue        capacityapp.QueueOutput
	queueErr     error
	footprints   []capacityapp.FootprintView
	footprintErr error
	gotResource  string
	consumers    capacityapp.ConsumersOutput
	consumersErr error
	gotOrder     string
	gotLimit     int
}

func (f *fakeCapacityProvider) Overview(context.Context) (services.CapacityOverview, error) {
	return f.overview, f.overviewErr
}

func (f *fakeCapacityProvider) ListClaims(context.Context, string, bool) ([]capacityapp.ClaimView, error) {
	return f.claims, nil
}

func (f *fakeCapacityProvider) Reconcile(context.Context) ([]engine.Finding, error) {
	return f.findings, f.reconcileErr
}

func (f *fakeCapacityProvider) Policy(context.Context) ([]capacityapp.PolicyEntry, error) {
	return f.policy, nil
}

func (f *fakeCapacityProvider) SetPolicy(_ context.Context, key, value string) ([]capacityapp.PolicyEntry, error) {
	f.gotSetKey, f.gotSetValue = key, value
	if f.setErr != nil {
		return nil, f.setErr
	}
	return f.policy, nil
}

func (f *fakeCapacityProvider) Usage(_ context.Context, pool string, days int) (capacityapp.UsageOutput, error) {
	f.gotPool, f.gotDays = pool, days
	return f.usage, f.usageErr
}

func (f *fakeCapacityProvider) Queue(context.Context) (capacityapp.QueueOutput, error) {
	return f.queue, f.queueErr
}

func (f *fakeCapacityProvider) Footprints(_ context.Context, resource string) ([]capacityapp.FootprintView, error) {
	f.gotResource = resource
	return f.footprints, f.footprintErr
}

func (f *fakeCapacityProvider) Consumers(_ context.Context, req capacityapp.ConsumersRequest) (capacityapp.ConsumersOutput, error) {
	f.gotOrder, f.gotLimit = req.Sort, req.Limit
	return f.consumers, f.consumersErr
}

func TestCapacity_Overview_OK(t *testing.T) {
	h := NewCapacityHandler(&fakeCapacityProvider{
		overview: services.CapacityOverview{
			GPUs:             []services.GpuContention{{Index: 0, Name: "RTX", TotalBytes: new(int64(16)), FreeBytes: new(int64(0)), ClaimedBytes: new(int64(8))}},
			Claims:           []capacityapp.ClaimView{{ClaimID: "a", OwnerID: "whisper"}},
			SensingAvailable: true,
		},
	}, slog.Default())

	resp, err := h.GetCapacityOverview(context.Background(), connect.NewRequest(&capacitypb.GetCapacityOverviewRequest{}))
	if err != nil {
		t.Fatalf("GetCapacityOverview: %v", err)
	}
	if !resp.Msg.GetSuccess() || !resp.Msg.GetSensingAvailable() {
		t.Errorf("success=%v sensing_available=%v, want both true", resp.Msg.GetSuccess(), resp.Msg.GetSensingAvailable())
	}
	if len(resp.Msg.GetGpus()) != 1 || len(resp.Msg.GetClaims()) != 1 {
		t.Fatalf("gpus=%d claims=%d, want 1 and 1", len(resp.Msg.GetGpus()), len(resp.Msg.GetClaims()))
	}
	if gpu := resp.Msg.Gpus[0]; gpu.UsedBytes != nil || gpu.FreeBytes == nil || *gpu.FreeBytes != 0 || gpu.MemoryUtilizationPercent != nil {
		t.Fatalf("missing sensors and measured zero must stay distinct: %v", gpu)
	}
}

func TestCapacity_Reconcile_SensingFailureIsUnavailable(t *testing.T) {
	h := NewCapacityHandler(&fakeCapacityProvider{reconcileErr: errors.New("nvidia-smi gone")}, slog.Default())
	_, err := h.ReconcileCapacity(context.Background(), connect.NewRequest(&capacitypb.ReconcileCapacityRequest{}))
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("code %v, want unavailable", connect.CodeOf(err))
	}
}

func TestCapacity_SetPolicy_ForwardsAndValidates(t *testing.T) {
	fake := &fakeCapacityProvider{policy: []capacityapp.PolicyEntry{{Key: "enforce", Value: "on"}}}
	h := NewCapacityHandler(fake, slog.Default())
	resp, err := h.SetCapacityPolicy(context.Background(), connect.NewRequest(&capacitypb.SetCapacityPolicyRequest{Key: "enforce", Value: "on"}))
	if err != nil {
		t.Fatalf("SetCapacityPolicy: %v", err)
	}
	if fake.gotSetKey != "enforce" || fake.gotSetValue != "on" {
		t.Errorf("key/value not forwarded: %q=%q", fake.gotSetKey, fake.gotSetValue)
	}
	if len(resp.Msg.GetLevers()) != 1 {
		t.Errorf("levers=%d, want 1", len(resp.Msg.GetLevers()))
	}
}

func TestCapacity_SetPolicy_RequiresKey(t *testing.T) {
	h := NewCapacityHandler(&fakeCapacityProvider{}, slog.Default())
	_, err := h.SetCapacityPolicy(context.Background(), connect.NewRequest(&capacitypb.SetCapacityPolicyRequest{Value: "on"}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("code %v, want invalid argument", connect.CodeOf(err))
	}
}

func TestCapacity_SetPolicy_InvalidValueIsInvalidArgument(t *testing.T) {
	h := NewCapacityHandler(&fakeCapacityProvider{setErr: engine.ErrInvalidClaim}, slog.Default())
	_, err := h.SetCapacityPolicy(context.Background(), connect.NewRequest(&capacitypb.SetCapacityPolicyRequest{Key: "enforce", Value: "bogus"}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("code %v, want invalid argument", connect.CodeOf(err))
	}
}

func (f *fakeCapacityProvider) CheckJobFit(_ context.Context, demand capacityapp.JobDemand) (capacityapp.JobFit, error) {
	return capacityapp.JobFit{Fits: demand.CPUMillis == 1500 && demand.MemoryMiB == 8192}, nil
}

func TestGetCapacityConsumersMapsUnsupportedPlatform(t *testing.T) {
	platformErr := fmt.Errorf("read the host's units: %w", platformgo.ErrUnsupported)
	handler := NewCapacityHandler(&fakeCapacityProvider{consumersErr: platformErr}, nil)
	_, err := handler.GetCapacityConsumers(context.Background(), connect.NewRequest(&capacitypb.GetCapacityConsumersRequest{}))
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) || connectErr.Code() != connect.CodeUnimplemented {
		t.Fatalf("unsupported consumers error = %v", err)
	}
	if !strings.Contains(connectErr.Message(), "Linux cgroup v2") {
		t.Fatalf("unsupported consumers message = %q", connectErr.Message())
	}
}
