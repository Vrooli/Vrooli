package capacitycli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	engine "github.com/vrooli/vrooli/internal/capacity"
)

func TestParseAdmitRequestIsAReadOnlyYesNoQuestion(t *testing.T) {
	got, err := ParseAdmitRequest([]string{
		"--owner-kind", "resource", "--owner-id", "ollaya", "--resource-kind", "vram",
		"--gpu-index", "0", "--preferred", "9GiB", "--floor", "9GiB", "--priority", "service", "--json",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.OwnerID != "ollaya" || got.ResourceKind != "vram" || got.PreferredBytes != 9<<30 || got.FloorBytes != 9<<30 {
		t.Fatalf("parsed = %+v", got)
	}
	if _, err := ParseAdmitRequest([]string{"--preferred", "1GiB"}); err == nil {
		t.Fatal("admit without an owner id must be rejected")
	}
	var out bytes.Buffer
	if err := RenderAdmit(&out, "", capacityapp.AdmitOutput{Admitted: true, Verdict: engine.Verdict{Kind: engine.VerdictGrant, GrantedBytes: 9 << 30}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"admitted: true", "grant", "9.00 GiB"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("admit render lacks %q: %s", want, out.String())
		}
	}
}

func TestParsePlacementRequestAndRenderTable(t *testing.T) {
	if err := ParsePlacementRequest([]string{"--json"}); err != nil {
		t.Fatal(err)
	}
	if err := ParsePlacementRequest([]string{"--unexpected"}); err == nil {
		t.Fatal("unknown placement option should be rejected")
	}
	var output bytes.Buffer
	err := RenderPlacementTable(&output, "", capacityapp.PlacementTableOutput{
		ObservedAt: "2026-11-16T03:14:00Z",
		Rows:       []engine.PlacementTableRow{{Role: "chat.default", Model: engine.ModelIdentity{Name: "qwen", Digest: "sha256:abc"}, Rung: "small", Device: engine.ResidencyBackendCUDA, P95LatencyMS: 120, MeasuredVRAMBytes: 2 * (1 << 30), EvidenceStatus: engine.PlacementEvidenceQualified, Suite: "gateway-chat", RunID: "run-1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"chat.default", "qwen", "small", "cuda", "p95=120.0ms", "2.00 GiB", "qualified", "run-1"} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("placement table lacks %q: %s", want, output.String())
		}
	}
}

func TestParseDiskListRequestCurrentObservation(t *testing.T) {
	got, err := ParseDiskListRequest([]string{"--observe", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Active || !got.Observe {
		t.Fatalf("disk-list flags = %+v", got)
	}
}

func TestParseDiskSampleDockerIdentityFlags(t *testing.T) {
	got, err := ParseDiskSampleRequest([]string{"--lease-file", "/tmp/lease.json", "--path", "/var/lib/docker/volumes/x/_data", "--bytes", "42", "--docker-container", "m5-openemr", "--docker-destination", "/var/lib/mysql", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if got.LeaseFile != "/tmp/lease.json" || got.DockerContainer != "m5-openemr" || got.DockerDestination != "/var/lib/mysql" || got.DockerUpperDir || got.Bytes != 42 {
		t.Fatalf("parsed sample=%+v", got)
	}
	upper, err := ParseDiskSampleRequest([]string{"--lease-file", "/tmp/lease.json", "--path", "/var/lib/docker/overlay2/x/diff", "--bytes", "7", "--docker-container", "m5-openemr", "--docker-upper-dir", "--json"})
	if err != nil || !upper.DockerUpperDir {
		t.Fatalf("upper-dir sample=%+v, err=%v", upper, err)
	}
	root, err := ParseDiskSampleRequest([]string{"--lease-file", "/tmp/lease.json", "--path", "/var/lib/docker", "--bytes", "0", "--docker-root-dir", "--json"})
	if err != nil || !root.DockerRootDir {
		t.Fatalf("Docker root sample=%+v, err=%v", root, err)
	}
}

func TestRenderClaimSeparatesRecordedAmountFromAdvisoryVerdict(t *testing.T) {
	var output bytes.Buffer
	err := RenderClaim(&output, "", capacityapp.ClaimOutput{
		Verdict: engine.Verdict{Kind: engine.VerdictDeny},
		Claim:   capacityapp.ClaimView{ClaimID: "claim-1", Status: engine.StatusGranted, AmountBytes: 4 << 30},
		Enforce: engine.EnforceAdvisory,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"recorded: granted", "4.00 GiB", "verdict: deny", "recommended: 0 B"} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("claim output lacks %q: %s", want, &output)
		}
	}
}

func TestParseFootprintRequest(t *testing.T) {
	request, err := ParseFootprintRequest([]string{"list", "--resource", "ollama"})
	if err != nil {
		t.Fatal(err)
	}
	if request.Action != "list" || request.Resource != "ollama" {
		t.Fatalf("request = %+v", request)
	}
	if _, err := ParseFootprintRequest([]string{"erase"}); err == nil {
		t.Fatal("invalid footprint action was accepted")
	}
}

func TestParseFitRequestSimulation(t *testing.T) {
	req, err := ParseFitRequest([]string{"--simulate-host", "vram=8GiB,backends=cuda+cpu,compute=8.9"})
	if err != nil {
		t.Fatal(err)
	}
	if req.SimulatedVRAM == nil || *req.SimulatedVRAM != 8*1024*1024*1024 {
		t.Fatalf("simulated vram = %v", req.SimulatedVRAM)
	}
	if len(req.SimulatedBackends) != 2 || req.SimulatedCompute != "8.9" {
		t.Fatalf("simulation = %#v", req)
	}
}

func TestParsePolicyRequest(t *testing.T) {
	cases := []struct {
		name           string
		args           []string
		wantAction     string
		wantKey, value string
		wantErr        bool
	}{
		{name: "get all", args: []string{"get"}, wantAction: "get"},
		{name: "get one key", args: []string{"get", "idle_yield_floor"}, wantAction: "get", wantKey: "idle_yield_floor"},
		{name: "set key value", args: []string{"set", "enforce", "advisory"}, wantAction: "set", wantKey: "enforce", value: "advisory"},
		{name: "set multi-token value", args: []string{"set", "quiet_hours", "23:00-", "07:00"}, wantAction: "set", wantKey: "quiet_hours", value: "23:00- 07:00"},
		{name: "set missing value", args: []string{"set", "enforce"}, wantErr: true},
		{name: "bad action", args: []string{"frobnicate"}, wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParsePolicyRequest(c.args)
			if c.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Action != c.wantAction || got.Key != c.wantKey || got.Value != c.value {
				t.Errorf("got {action=%q key=%q value=%q}, want {action=%q key=%q value=%q}",
					got.Action, got.Key, got.Value, c.wantAction, c.wantKey, c.value)
			}
		})
	}
}

func TestParseClaimRequestYieldWhenIdle(t *testing.T) {
	on, err := ParseClaimRequest([]string{"--owner-id", "whisper", "--preferred", "8GiB", "--priority", "interactive", "--yield-when-idle"})
	if err != nil {
		t.Fatalf("parse with flag: %v", err)
	}
	if !on.YieldWhenIdle {
		t.Error("--yield-when-idle should set YieldWhenIdle=true")
	}
	off, err := ParseClaimRequest([]string{"--owner-id", "whisper", "--preferred", "8GiB"})
	if err != nil {
		t.Fatalf("parse without flag: %v", err)
	}
	if off.YieldWhenIdle {
		t.Error("YieldWhenIdle should default false")
	}
}

// The companion passes the manifest's idle policy through these two flags; the
// claim must carry both, as separate dwells.
func TestParseClaimRequestCarriesIdleGraceAndIdleUnloadTTL(t *testing.T) {
	r, err := ParseClaimRequest([]string{"--owner-id", "ollama", "--preferred", "12GiB", "--idle-grace", "15m0s", "--idle-unload-ttl", "20m"})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if r.IdleGrace != 15*time.Minute || r.IdleUnloadTTL != 20*time.Minute {
		t.Fatalf("idle policy = grace %s / unload %s, want 15m / 20m", r.IdleGrace, r.IdleUnloadTTL)
	}
	none, err := ParseClaimRequest([]string{"--owner-id", "ollama", "--preferred", "12GiB"})
	if err != nil {
		t.Fatalf("parse without flags: %v", err)
	}
	if none.IdleGrace != 0 || none.IdleUnloadTTL != 0 {
		t.Fatalf("undeclared idle policy = %s / %s, want zero (off)", none.IdleGrace, none.IdleUnloadTTL)
	}
}

func TestParseClaimRequestNoReclaimPreservesPriority(t *testing.T) {
	r, err := ParseClaimRequest([]string{"--owner-id", "scene:segment", "--preferred", "2GiB", "--priority", "interactive", "--no-reclaim"})
	if err != nil {
		t.Fatal(err)
	}
	if !r.NoReclaim || r.PriorityTier != "interactive" {
		t.Fatalf("independent admission policy lost: %+v", r)
	}
	r, err = ParseClaimRequest([]string{"--owner-id", "legacy", "--preferred", "2GiB"})
	if err != nil || r.NoReclaim {
		t.Fatalf("legacy reclaim default changed: %+v, %v", r, err)
	}
}

func TestParseClaimRequestRequireAdmission(t *testing.T) {
	r, err := ParseClaimRequest([]string{"--owner-id", "research", "--preferred", "2GiB", "--no-reclaim", "--require-admission"})
	if err != nil || !r.NoReclaim || !r.RequireAdmission {
		t.Fatalf("parsed = %+v, %v", r, err)
	}
}

func TestCPUClaimRenderingUsesMillicoresInsteadOfBytes(t *testing.T) {
	for _, amount := range []int64{4, 4000} {
		c := capacityapp.ClaimView{ClaimID: "cpu", ResourceKind: engine.ResourceKindCPU, AmountBytes: amount, ObservedBytes: amount, ObservedPeakBytes: amount}
		want := "4000 mCPU (4.000 cores)"
		if amount == 4 {
			want = "4 mCPU (0.004 cores)"
		}
		renders := map[string]func(*bytes.Buffer) error{
			"admission": func(b *bytes.Buffer) error {
				return RenderClaim(b, "", capacityapp.ClaimOutput{Claim: c, Verdict: engine.Verdict{GrantedBytes: amount}})
			},
			"view": func(b *bytes.Buffer) error { return RenderClaimView(b, "", c) },
			"list": func(b *bytes.Buffer) error {
				return RenderList(b, "", capacityapp.ListOutput{Claims: []capacityapp.ClaimView{c}})
			},
		}
		for name, render := range renders {
			t.Run(name+want, func(t *testing.T) {
				var b bytes.Buffer
				if err := render(&b); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(b.String(), want) || strings.Contains(b.String(), " B") || strings.Contains(b.String(), "KiB") {
					t.Fatalf("CPU quantity must show its actual unit: %s", &b)
				}
			})
		}
	}
}

func TestRenderReconcileShowsInventoryCompletenessAndResidual(t *testing.T) {
	var output bytes.Buffer
	err := RenderReconcile(&output, "", capacityapp.ReconcileOutput{
		Inventory: capacityapp.ProcessInventory{
			Status: "ok", Complete: false, OwnerAttributionComplete: true,
			DeviceAccountingComplete: false,
			Processes:                []capacityapp.ObservedGPUProcess{{GPUIndex: 0, PID: 12, ProcessName: "Xorg", OwnerKind: "resource", OwnerID: "desktop", Attribution: "control-plane", UsedBytes: 64 << 20}},
			Devices:                  []capacityapp.GPUProcessAccounting{{GPUIndex: 0, DeviceUsedBytes: 128 << 20, ObservedProcessBytes: 64 << 20, UnattributedDeviceBytes: 64 << 20, ProcessCount: 1}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"status=ok complete=false owners=true device_accounting=false", "residual=64.00 MiB", "owner=resource/desktop", "pid=12"} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("rendered output missing %q: %s", want, output.String())
		}
	}
}

func TestParseClaimRequestHolderPID(t *testing.T) {
	r, err := ParseClaimRequest([]string{"--owner-id", "image-tools:job-1", "--preferred", "2GiB", "--holder-pid", "4242"})
	if err != nil || r.HolderPID != 4242 {
		t.Fatalf("parse --holder-pid = %+v, %v; want 4242", r, err)
	}
	none, err := ParseClaimRequest([]string{"--owner-id", "image-tools:job-1", "--preferred", "2GiB"})
	if err != nil || none.HolderPID != 0 {
		t.Fatalf("parse without --holder-pid = %+v, %v; want no holder", none, err)
	}
	for _, bad := range []string{"0", "-3", "self"} {
		if _, err := ParseClaimRequest([]string{"--owner-id", "image-tools:job-1", "--preferred", "2GiB", "--holder-pid", bad}); err == nil {
			t.Fatalf("--holder-pid %q parsed, want a usage error", bad)
		}
	}
}

func TestParseFootprintResetNamesOneRung(t *testing.T) {
	req, err := ParseFootprintRequest([]string{"reset", "--resource", "ollama", "--rung", "gemma4:12b", "--tunables-key", "num_parallel=2"})
	if err != nil || req.Resource != "ollama" || req.Rung != "gemma4:12b" || req.TunablesKey == nil || *req.TunablesKey != "num_parallel=2" {
		t.Fatalf("ParseFootprintRequest() = %+v, %v; want ollama gemma4:12b num_parallel=2", req, err)
	}
	req, err = ParseFootprintRequest([]string{"reset", "--resource", "ollama", "--rung", "gemma4:12b"})
	if err != nil || req.TunablesKey != nil {
		t.Fatalf("ParseFootprintRequest() = %+v, %v; want every tunables key", req, err)
	}
	if _, err := ParseFootprintRequest([]string{"list", "--rung", "gemma4:12b"}); err == nil {
		t.Fatal("list --rung parsed; want an error (the rung narrows reset only)")
	}
}

func TestRenderMarksPartialEvidence(t *testing.T) {
	var out bytes.Buffer
	resp := capacityapp.FootprintOutput{Action: "list", Footprints: []capacityapp.FootprintView{
		{Footprint: engine.Footprint{Resource: "forge", Rung: engine.FootprintRungOperation, PeakBytes: 2 << 30, Samples: 400, Source: engine.FootprintSourceMeasured}, Partial: true},
		{Footprint: engine.Footprint{Resource: "reranker", Rung: "gpu", PeakBytes: 1 << 30, Samples: 10, Source: engine.FootprintSourceMeasured}},
	}}
	if err := RenderFootprint(&out, "", resp); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "measured (partial): raises only") || strings.Contains(lines[1], "partial") {
		t.Fatalf("rendered footprints:\n%s\nwant only the forge row marked partial", out.String())
	}
	declared, sized := int64(1<<30), int64(2<<30)
	columns := strings.Join(sizingColumns(capacityapp.ClaimView{ResourceKind: engine.ResourceKindRAM, AmountBytes: sized, Rung: engine.FootprintRungOperation, Basis: "sourced", BasisPartial: true, DeclaredBytes: &declared, SizedBytes: &sized}), " ")
	if !strings.Contains(columns, "basis=sourced; measured (partial): raises only") || !strings.Contains(columns, "declared=") {
		t.Fatalf("claim sizing columns = %q; want the partial basis and the declared amount", columns)
	}
}

func TestRenderFootprintMarksSeedEqualRows(t *testing.T) {
	var out bytes.Buffer
	resp := capacityapp.FootprintOutput{Action: "list", Footprints: []capacityapp.FootprintView{
		{Footprint: engine.Footprint{Resource: "kokoro", Rung: "gpu", PeakBytes: 4 << 30, Samples: 10, Source: engine.FootprintSourceMeasured}, SeedEqual: true},
		{Footprint: engine.Footprint{Resource: "reranker", Rung: "gpu", PeakBytes: 1 << 30, Samples: 10, Source: engine.FootprintSourceMeasured}},
	}}
	if err := RenderFootprint(&out, "", resp); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "seed-equal") || strings.Contains(lines[1], "seed-equal") {
		t.Fatalf("rendered footprints:\n%s\nwant only the kokoro row marked seed-equal", out.String())
	}
}

func TestParseConsumersRequest(t *testing.T) {
	req, err := ParseConsumersRequest(nil)
	if err != nil || req.Limit != defaultConsumersLimit || req.Sort != "" || req.Window != 0 {
		t.Fatalf("defaults = %+v, err %v", req, err)
	}
	req, err = ParseConsumersRequest([]string{"--sort", "tasks", "--limit", "0", "--window", "5s"})
	if err != nil || req.Sort != capacityapp.ConsumersByTasks || req.Limit != 0 || req.Window != 5*time.Second {
		t.Fatalf("parsed = %+v, err %v", req, err)
	}
	for _, bad := range [][]string{{"--sort", "age"}, {"--limit", "-1"}, {"--window", "0s"}, {"--window", "2m"}, {"--window", "soon"}} {
		if _, err := ParseConsumersRequest(bad); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}

func TestDynamicClaimDistinguishesGrantFromPreferredBudget(t *testing.T) {
	held := int64(1 << 30)
	claim := capacityapp.ClaimView{AmountBytes: held, PreferredBytes: 4 * held, ResourceKind: engine.ResourceKindVRAM,
		Rung: engine.FootprintRungDynamic, Basis: "sourced", DeclaredBytes: &held}
	cols := strings.Join(sizingColumns(claim), " ")
	if strings.Contains(cols, "declared=") || !strings.Contains(cols, "preferred="+humanAmount(claim.ResourceKind, 4*held)) {
		t.Fatal(cols)
	}
}
