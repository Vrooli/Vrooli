package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type rentalReadback struct {
	instanceconnect.UnimplementedInstanceServiceHandler
	destroys, purchases *atomic.Int32
}

func (rentalReadback) GetInstance(_ context.Context, req *connect.Request[instancev1.GetInstanceRequest]) (*connect.Response[instancev1.GetInstanceResponse], error) {
	return connect.NewResponse(&instancev1.GetInstanceResponse{Instance: &instancev1.Instance{Id: req.Msg.Id, Tenant: "owner", Provider: "hetzner", ProviderInstanceId: "target", State: instancev1.InstanceState_INSTANCE_STATE_UNKNOWN},
		ReleaseReceipt: &instancev1.ReleaseReceipt{IdempotencyKey: "expiry-vm-7", Owner: "owner", Provider: "hetzner", ProviderInstanceId: "target", Action: "expire", InstanceId: req.Msg.Id, State: instancev1.ReleaseState_RELEASE_STATE_AMBIGUOUS}}), nil
}

func (rentalReadback) ListFleetRentals(context.Context, *connect.Request[instancev1.ListFleetRentalsRequest]) (*connect.Response[instancev1.ListFleetRentalsResponse], error) {
	observed := &timestamppb.Timestamp{Seconds: 1700000000}
	return connect.NewResponse(&instancev1.ListFleetRentalsResponse{Rentals: []*instancev1.FleetRental{
		{NodeId: "managed", Provider: "hetzner", Currency: "EUR", MonthlyMinor: 950, PriceObservedAt: observed, CleanupDueAt: &timestamppb.Timestamp{Seconds: 1700086400}},
		{NodeId: "droplet", Provider: "digitalocean", Region: "nyc3", Currency: "USD", MonthlyMinor: 600, TaxBasis: "pre-tax", PriceObservedAt: observed, CleanupDueAt: &timestamppb.Timestamp{Seconds: 1700086400}},
		{NodeId: "external", Provider: "adopted-vps", Currency: "USD", MonthlyMinor: 800, PriceObservedAt: observed},
	}}), nil
}

const releaseKey = "release-fixture-1234"

func (s rentalReadback) DestroyInstance(_ context.Context, req *connect.Request[instancev1.DestroyInstanceRequest]) (*connect.Response[instancev1.DestroyInstanceResponse], error) {
	s.destroys.Add(1)
	if req.Msg.Id != "vm-7" || req.Msg.IdempotencyKey != releaseKey {
		return nil, fmt.Errorf("unexpected release request")
	}
	return connect.NewResponse(&instancev1.DestroyInstanceResponse{
		Instance: &instancev1.Instance{Id: "vm-7", Tenant: "owner", Provider: "hetzner", State: instancev1.InstanceState_INSTANCE_STATE_UNKNOWN},
		Receipt:  &instancev1.ReleaseReceipt{InstanceId: "vm-7", Owner: "owner", Provider: "hetzner", IdempotencyKey: releaseKey, Action: "release", State: instancev1.ReleaseState_RELEASE_STATE_AMBIGUOUS},
	}), nil
}

func (rentalReadback) GetDestroyReceipt(_ context.Context, req *connect.Request[instancev1.GetDestroyReceiptRequest]) (*connect.Response[instancev1.GetDestroyReceiptResponse], error) {
	if req.Msg.IdempotencyKey != "external-release-key" {
		return nil, fmt.Errorf("wrong key")
	}
	return connect.NewResponse(&instancev1.GetDestroyReceiptResponse{
		Instance: &instancev1.Instance{Id: "external", Tenant: "owner", Provider: "adopted-vps", State: instancev1.InstanceState_INSTANCE_STATE_DESTROYED},
		Receipt:  &instancev1.ReleaseReceipt{InstanceId: "external", Owner: "owner", Provider: "adopted-vps", IdempotencyKey: req.Msg.IdempotencyKey, Action: "release", State: instancev1.ReleaseState_RELEASE_STATE_RELEASED},
	}), nil
}

func (rentalReadback) AdoptInstance(_ context.Context, req *connect.Request[instancev1.AdoptInstanceRequest]) (*connect.Response[instancev1.AdoptInstanceResponse], error) {
	a := req.Msg
	if a.IdempotencyKey != "adoption-fixture-123" || a.MonthlyCostMinor != 599 || a.Host != "example.invalid" || a.User != "root" || a.Currency != "USD" || a.TaxBasis != "pre-tax" || a.DisplayName != "Example" {
		return nil, fmt.Errorf("incorrect adoption terms")
	}
	return connect.NewResponse(&instancev1.AdoptInstanceResponse{Instance: &instancev1.Instance{Id: "external", AdoptionState: "awaiting_secret"}}), nil
}

func matchesSelection(s *instancev1.RequestInstanceRequest) bool {
	return s.Provider == "hetzner" && s.Region == "fsn1" && s.Size == "cx23" && s.Image == "ubuntu" && s.LifetimeSeconds == 3600 && s.IdempotencyKey == "review-fixture-123"
}

func (rentalReadback) PreviewInstance(_ context.Context, req *connect.Request[instancev1.PreviewInstanceRequest]) (*connect.Response[instancev1.PreviewInstanceResponse], error) {
	s := req.Msg.Selection
	if !matchesSelection(s) || s.ReviewDigest != "" {
		return nil, fmt.Errorf("wrong selection")
	}
	return connect.NewResponse(&instancev1.PreviewInstanceResponse{PayerReference: "abc123456def", Provider: s.Provider, Region: s.Region, Size: s.Size, Image: s.Image, LifetimeSeconds: s.LifetimeSeconds, Currency: "EUR", TaxBasis: "pre-tax", ServerMinorPerMonth: 399, Ipv4MinorPerMonth: 50, TotalMinorPerMonth: 449, CapMonthlyMinor: 500, WithinCap: true, PurchaseReady: true, ExpiresAt: &timestamppb.Timestamp{Seconds: 4102444800}, ReviewDigest: "fixture-digest"}), nil
}

func (r rentalReadback) RequestInstance(_ context.Context, req *connect.Request[instancev1.RequestInstanceRequest]) (*connect.Response[instancev1.RequestInstanceResponse], error) {
	if req.Msg.ReviewDigest == "replay" {
		return nil, connect.NewError(connect.CodeAlreadyExists, fmt.Errorf("order already recorded"))
	}
	r.purchases.Add(1)
	if !matchesSelection(req.Msg) || req.Msg.ReviewDigest != "fixture-digest" {
		return nil, fmt.Errorf("wrong purchase terms")
	}
	return connect.NewResponse(&instancev1.RequestInstanceResponse{Instance: &instancev1.Instance{Id: "reviewed-vm"}}), nil
}

func TestRentalReadbackCommand(t *testing.T) {
	if base := os.Getenv("CM_TEST_READBACK_URL"); base != "" {
		app, err := NewApp()
		if err != nil {
			t.Fatal(err)
		}
		args := []string{"--api-base", base, "instance", "get", "vm-7"}
		format := os.Getenv("CM_TEST_READBACK_FORMAT")
		if strings.HasPrefix(format, "fleet-") {
			args = []string{"--api-base", base, "instance", "fleet-rentals"}
		}
		switch format {
		case "preview", "preview-json", "request", "replay", "missing-review", "invalid-life":
			command := "request"
			if strings.HasPrefix(format, "preview") {
				command = "preview"
			}
			args = append(args[:3], command, "--idempotency-key", "review-fixture-123", "--provider", "hetzner", "--region", "fsn1", "--size", "cx23", "--image", "ubuntu", "--lifetime-seconds", "3600")
			if format == "invalid-life" {
				args[len(args)-1] = "3600x"
			}
			if command == "request" && format != "missing-review" {
				args = append(args, "--review-digest", "fixture-digest")
				if format == "replay" {
					args[len(args)-1] = "replay"
				}
			}
		case "destroy", "wrong-target", "missing-key", "missing-confirmation":
			args = append(args[:3], "destroy", "vm-7")
			if format != "missing-key" {
				args = append(args, "--idempotency-key", releaseKey)
			}
			if format != "missing-confirmation" {
				args = append(args, "--confirm-id", "vm-7")
			}
			if format == "wrong-target" {
				args[len(args)-1] = "vm-8"
			}
		case "spend", "spend-json":
			args = append(args[:3], "spend-receipt", "review-fixture-123")
		case "receipt", "receipt-json":
			args = append(args[:3], "release-receipt", "external-release-key")
		case "adopt":
			args = append(args[:3], "adopt", "--host", "example.invalid", "--user", "root", "--display-name", "Example", "--currency", "USD", "--tax-basis", "pre-tax", "--monthly-cost-minor", "599", "--idempotency-key", "adoption-fixture-123")
		}
		if strings.HasSuffix(format, "json") {
			args = append(args, "--json")
		}
		if err := app.Run(args); err != nil {
			t.Fatal(err)
		}
		os.Exit(0)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"healthy"}`)
	})
	var destroys, purchases atomic.Int32
	path, handler := instanceconnect.NewInstanceServiceHandler(rentalReadback{destroys: &destroys, purchases: &purchases})
	mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer local-fixture" {
			http.Error(w, "session required", http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	for _, format := range []string{"spend", "spend-json", "preview", "preview-json", "request", "replay", "missing-review", "invalid-life", "human", "json", "fleet-human", "fleet-json", "destroy", "wrong-target", "missing-key", "missing-confirmation", "receipt", "receipt-json", "adopt"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestRentalReadbackCommand$")
		// This loopback fixture must never contact a real session owner.
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "COMPUTE_MANAGER_API_TOKEN=local-fixture", "HOME=" + t.TempDir(), "CM_TEST_READBACK_URL=" + server.URL, "CM_TEST_READBACK_FORMAT=" + format}
		output, err := cmd.Output()
		if format == "replay" {
			if err == nil || !strings.Contains(string(output), "instance spend-receipt") || !strings.Contains(string(output), "review-fixture-123") {
				t.Fatalf("missing replay instructions %s %v", output, err)
			}
			continue
		}
		if format == "missing-review" || format == "invalid-life" || format == "wrong-target" || format == "missing-key" || format == "missing-confirmation" {
			if err == nil {
				t.Fatalf("accepted %s", format)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v %s", format, err, output)
		}
		t.Logf("%s: %s", format, output)
		switch format {
		case "spend-json":
			var response instancev1.GetSpendReceiptResponse
			if err := protojson.Unmarshal(output, &response); err != nil || response.Receipt.GetIdempotencyKey() != "review-fixture-123" {
				t.Fatalf("receipt: %s", output)
			}
		case "spend":
			if !strings.Contains(string(output), "abc123456def") || !strings.Contains(string(output), "EUR 4.49") || !strings.Contains(string(output), "fulfilled") || !strings.Contains(string(output), "vm-7") {
				t.Fatalf("receipt: %s", output)
			}
		case "preview-json":
			var response instancev1.PreviewInstanceResponse
			if err := protojson.Unmarshal(output, &response); err != nil || response.ReviewDigest != "fixture-digest" || response.TotalMinorPerMonth != 449 {
				t.Fatalf("invalid preview %s", output)
			}
		case "preview", "request", "destroy", "receipt", "adopt":
			for _, want := range map[string][]string{
				"preview": {"abc123456def", "server EUR 3.99", "IPv4 EUR 0.50", "EUR 4.49", "Review expires 2100-01-01", "--review-digest fixture-digest"},
				"request": {"reviewed-vm"},
				"destroy": {"ambiguous", "charges may continue", releaseKey},
				"receipt": {"Connection removed", "external host remains", "charges may continue"},
				"adopt":   {"awaiting_secret"},
			}[format] {
				if !strings.Contains(string(output), want) {
					t.Fatalf("missing %q: %s", want, output)
				}
			}
		case "receipt-json":
			var response instancev1.GetDestroyReceiptResponse
			if err := protojson.Unmarshal(output, &response); err != nil || response.GetReceipt().GetIdempotencyKey() != "external-release-key" || response.GetInstance().GetProvider() != "adopted-vps" {
				t.Fatalf("unexpected receipt %s: %v", output, err)
			}
		case "fleet-human":
			_, external, found := strings.Cut(string(output), "external")
			if !strings.Contains(string(output), "EUR 9.50") || !strings.Contains(string(output), "USD 8.00") || !strings.Contains(string(output), "digitalocean · nyc3 · USD 6.00/month (pre-tax)") || strings.Count(string(output), "cleanup due") != 2 || !found || strings.Contains(external, "cleanup due") {
				t.Fatalf("incorrect terms %s", output)
			}
		case "fleet-json":
			var response instancev1.ListFleetRentalsResponse
			if err := protojson.Unmarshal(output, &response); err != nil || len(response.Rentals) != 3 || response.Rentals[0].CleanupDueAt == nil || response.Rentals[1].Provider != "digitalocean" || response.Rentals[1].CleanupDueAt == nil || response.Rentals[2].CleanupDueAt != nil {
				t.Fatalf("incorrect terms %s: %v", output, err)
			}
		case "human":
			if !strings.Contains(string(output), "expiry-vm-7") || !strings.Contains(string(output), "charges may continue") {
				t.Fatalf("no uncertainty warning: %s", output)
			}
		case "json":
			var response instancev1.GetInstanceResponse
			if err := protojson.Unmarshal(output, &response); err != nil || response.GetInstance().GetState() != instancev1.InstanceState_INSTANCE_STATE_UNKNOWN || response.GetInstance().GetId() != "vm-7" || response.GetReleaseReceipt().GetAction() != "expire" {
				t.Fatalf("unexpected response %s: %v", output, err)
			}
		}
	}
	if purchases.Load() != 1 {
		t.Fatalf("got %d purchase attempts", purchases.Load())
	}
	if destroys.Load() != 1 {
		t.Fatalf("expected only one confirmed destroy, got %d", destroys.Load())
	}
}

func (rentalReadback) GetSpendReceipt(_ context.Context, req *connect.Request[instancev1.GetSpendReceiptRequest]) (*connect.Response[instancev1.GetSpendReceiptResponse], error) {
	return connect.NewResponse(&instancev1.GetSpendReceiptResponse{Receipt: &instancev1.SpendReceipt{PayerReference: "abc123456def", IdempotencyKey: req.Msg.IdempotencyKey, Provider: "hetzner", RequestState: "fulfilled", InstanceId: "vm-7", QuoteState: "approved", Currency: "EUR", TotalMinorPerMonth: 449, SourceVersion: "v1", ObservedAt: &timestamppb.Timestamp{Seconds: 1700000000}}}), nil
}
