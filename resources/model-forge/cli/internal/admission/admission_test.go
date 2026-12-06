package admission

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

type fakeRunner struct {
	mu       sync.Mutex
	calls    []string
	denyKind string
}

func (f *fakeRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, strings.Join(args, " "))
	denyKind := f.denyKind
	f.mu.Unlock()
	if len(args) < 2 || args[0] != "capacity" {
		return nil, fmt.Errorf("unexpected command: %v", args)
	}
	switch args[1] {
	case "claim":
		kind := flagValue(args, "--resource-kind")
		owner := flagValue(args, "--owner-id")
		amount, _ := strconv.ParseInt(flagValue(args, "--preferred"), 10, 64)
		if kind == denyKind {
			return []byte(`{"verdict":{"kind":"deny","reason":"insufficient capacity"},"claim":{}}`), nil
		}
		return json.Marshal(map[string]any{
			"verdict": map[string]any{"kind": "grant"},
			"claim": map[string]any{
				"claim_id": "claim-" + kind, "generation": 1, "owner_id": owner,
				"resource_kind": kind, "amount_bytes": amount, "status": "granted",
			},
		})
	case "heartbeat":
		return json.Marshal(map[string]any{
			"claim_id": flagValue(args, "--claim-id"), "generation": int64(1), "status": "granted",
		})
	case "release":
		return []byte(`{}`), nil
	case "disk-reserve":
		requestPath := flagValue(args, "--request-file")
		body, _ := os.ReadFile(requestPath)
		var request struct {
			OwnerID string `json:"owner_id"`
			JobID   string `json:"job_id"`
		}
		_ = json.Unmarshal(body, &request)
		return json.Marshal(map[string]any{
			"id": "disk-1", "owner_id": request.OwnerID, "job_id": request.JobID, "status": "active",
		})
	case "disk-heartbeat", "disk-sample":
		return []byte(`{"status":"active"}`), nil
	case "disk-complete":
		return []byte(`{"id":"disk-1","status":"completed"}`), nil
	default:
		return nil, fmt.Errorf("unexpected capacity command %q", args[1])
	}
}

func (f *fakeRunner) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func TestAcquireMaintainAndSettle(t *testing.T) {
	root := t.TempDir()
	artifactDir := filepath.Join(root, "artifacts")
	if err := os.MkdirAll(artifactDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifactDir, "adapter.safetensors"), []byte("weights"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan := testPlan(artifactDir)
	runner := &fakeRunner{}
	lease, err := Acquire(context.Background(), plan, Options{
		Root: root, Runner: runner, ProcessID: os.Getpid(), ProcessStart: "test-incarnation",
		HeartbeatInterval: 2 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	receipt := lease.Receipt()
	if len(receipt.Claims) != 3 {
		t.Fatalf("claims = %+v", receipt.Claims)
	}
	if receipt.Disk == nil || receipt.Disk.ID != "disk-1" || receipt.Disk.Status != "active" {
		t.Fatalf("disk = %+v", receipt.Disk)
	}
	requestPath := filepath.Join(root, "leases", "job-1.disk-request.json")
	raw, err := os.ReadFile(requestPath)
	if err != nil {
		t.Fatalf("read disk request: %v", err)
	}
	var request map[string]any
	if err := json.Unmarshal(raw, &request); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"owner_id", "job_id", "process_id", "process_start", "paths", "floor_bytes"} {
		if _, ok := request[key]; !ok {
			t.Fatalf("disk request is missing snake_case key %q: %s", key, raw)
		}
	}
	for _, key := range []string{"ownerId", "jobId", "processId", "processStart", "floorBytes"} {
		if _, ok := request[key]; ok {
			t.Fatalf("disk request used camelCase key %q: %s", key, raw)
		}
	}
	if _, err := os.Stat(receipt.Disk.LeaseFile); err == nil {
		t.Fatal("fake runner did not write the lease file, but the test expected the real CLI would")
	}
	receiptPath := filepath.Join(root, "leases", "job-1.admission.json")
	if err := lease.WriteReceipt(receiptPath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(receiptPath); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	lost := make(chan error, 1)
	stop := lease.Maintain(ctx, func(err error) { lost <- err })
	time.Sleep(15 * time.Millisecond)
	stop()
	cancel()
	select {
	case err := <-lost:
		t.Fatalf("heartbeat unexpectedly failed: %v", err)
	default:
	}
	heartbeats := 0
	for _, call := range runner.snapshot() {
		if strings.HasPrefix(call, "capacity heartbeat") || strings.HasPrefix(call, "capacity disk-heartbeat") {
			heartbeats++
		}
	}
	if heartbeats < 2 {
		t.Fatalf("heartbeat calls = %d, want at least 2", heartbeats)
	}

	if err := lease.Settle(context.Background()); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	calls := runner.snapshot()
	releases, samples, completes := 0, 0, 0
	for _, call := range calls {
		switch {
		case strings.HasPrefix(call, "capacity release"):
			releases++
		case strings.HasPrefix(call, "capacity disk-sample"):
			samples++
		case strings.HasPrefix(call, "capacity disk-complete"):
			completes++
		}
	}
	if releases != 3 || samples != 1 || completes != 1 {
		t.Fatalf("releases=%d samples=%d completes=%d calls=%v", releases, samples, completes, calls)
	}
	before := len(calls)
	if err := lease.Settle(context.Background()); err != nil {
		t.Fatalf("second Settle: %v", err)
	}
	if len(runner.snapshot()) != before {
		t.Fatal("second Settle issued more commands")
	}
}

func TestAcquireRefusalReleasesEarlierClaims(t *testing.T) {
	root := t.TempDir()
	plan := testPlan(filepath.Join(root, "artifacts"))
	runner := &fakeRunner{denyKind: "ram"}
	_, err := Acquire(context.Background(), plan, Options{
		Root: root, Runner: runner, ProcessID: os.Getpid(), ProcessStart: "test-incarnation",
	})
	if err == nil {
		t.Fatal("expected a capacity refusal")
	}
	var unavailable *UnavailableError
	if !errors.As(err, &unavailable) {
		t.Fatalf("error = %v, want UnavailableError", err)
	}
	releasedVRAM := false
	for _, call := range runner.snapshot() {
		if strings.HasPrefix(call, "capacity release") && strings.Contains(call, "claim-vram") {
			releasedVRAM = true
		}
	}
	if !releasedVRAM {
		t.Fatalf("VRAM claim was not released after the RAM refusal: %v", runner.snapshot())
	}
}

func TestPathBytes(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "one"), []byte("1234"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nested", "two"), []byte("123456"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := pathBytes(dir)
	if err != nil || got != 10 {
		t.Fatalf("pathBytes = %d, %v; want 10", got, err)
	}
	missing, err := pathBytes(filepath.Join(dir, "absent"))
	if err != nil || missing != 0 {
		t.Fatalf("missing pathBytes = %d, %v; want 0", missing, err)
	}
}

func TestAcquireScopesDiskJobByAttempt(t *testing.T) {
	root := t.TempDir()
	artifactDir := filepath.Join(root, "artifacts")
	if err := os.MkdirAll(artifactDir, 0o700); err != nil {
		t.Fatal(err)
	}
	plan := testPlan(artifactDir)
	runner := &fakeRunner{}
	lease, err := Acquire(context.Background(), plan, Options{
		Root: root, Runner: runner, ProcessID: os.Getpid(), ProcessStart: "test-incarnation",
		DiskJobID: "job-1-attempt-2",
	})
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if lease.Receipt().Disk == nil || lease.Receipt().Disk.JobID != "job-1-attempt-2" {
		t.Fatalf("disk pin = %+v", lease.Receipt().Disk)
	}
	requestPath := filepath.Join(root, "leases", "job-1-attempt-2.disk-request.json")
	body, err := os.ReadFile(requestPath)
	if err != nil {
		t.Fatalf("read attempt-scoped request: %v", err)
	}
	var request struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(body, &request); err != nil {
		t.Fatal(err)
	}
	if request.JobID != "job-1-attempt-2" {
		t.Fatalf("request job_id = %q", request.JobID)
	}
	if err := lease.Settle(context.Background()); err != nil {
		t.Fatalf("Settle: %v", err)
	}
}

func testPlan(artifactDir string) modelvariant.Plan {
	return modelvariant.Plan{
		JobID: "job-1",
		Capacity: modelvariant.Capacity{
			RAMPeakBytes: 1 << 30, VRAMPeakBytes: 2 << 30, CPUMilli: 4000,
			DiskPaths: []modelvariant.DiskPath{{Path: artifactDir, Role: "output", PeakBytes: 1 << 20}},
		},
	}
}

func flagValue(args []string, name string) string {
	for index := 0; index < len(args)-1; index++ {
		if args[index] == name {
			return args[index+1]
		}
	}
	return ""
}

func TestCapacityProcessStartMatchesLinuxProc(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the capacity broker uses the Linux start-time token on Linux")
	}
	token, err := capacityProcessStart(os.Getpid())
	if err != nil {
		t.Fatalf("capacityProcessStart: %v", err)
	}
	raw, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	end := strings.LastIndexByte(text, ')')
	if end < 0 {
		t.Fatal("malformed /proc/self/stat")
	}
	fields := strings.Fields(text[end+2:])
	if len(fields) <= 19 {
		t.Fatal("/proc/self/stat lacks a start token")
	}
	if token != fields[19] {
		t.Fatalf("token = %q, want %q", token, fields[19])
	}
	if strings.Contains(token, ":") {
		t.Fatalf("token %q still carries the registry incarnation format", token)
	}
}
