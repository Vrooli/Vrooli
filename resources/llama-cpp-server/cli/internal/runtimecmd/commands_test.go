package runtimecmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/models"
	modelruntime "github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/runtime"
)

func TestReserveModelIsIdempotenceGuardedAndOwnerScoped(t *testing.T) {
	dataDir := t.TempDir()
	writeActiveModelFixture(t, dataDir)
	env := func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return dataDir
		}
		return ""
	}
	args := []string{"--role", "code.local", "--ttl-seconds", "60", "--json"}
	var first bytes.Buffer
	if err := reserve(args, env, &first, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var receipt Reservation
	if err := json.Unmarshal(first.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.ID == "" || receipt.Model != modelsModelIDForTest || receipt.Requested != requestedRAM || !receipt.ExpiresAt.After(time.Now()) {
		t.Fatalf("reservation receipt incomplete: %+v", receipt)
	}
	if err := reserve(args, env, &bytes.Buffer{}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "unexpired model capacity reservation") {
		t.Fatalf("duplicate reservation error=%v, want conflict", err)
	}
	var released bytes.Buffer
	if err := release([]string{"--id", "wrong-id", "--json"}, env, &released, &bytes.Buffer{}); err == nil {
		t.Fatal("released another owner's reservation")
	}
	if err := release([]string{"--id", receipt.ID, "--json"}, env, &released, &bytes.Buffer{}); err != nil {
		t.Fatalf("release exact reservation: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, reservationStore)); !os.IsNotExist(err) {
		t.Fatalf("reservation file still exists after release: %v", err)
	}
}

func TestConfirmedLeaseRequiresExactCurrentResourceClaim(t *testing.T) {
	now := time.Now().UTC()
	r := Reservation{ID: "reservation-1", Role: "code.local", Model: models.ModelID, Requested: requestedRAM, ExpiresAt: now.Add(time.Minute)}
	c := claim{ClaimID: "claim-1", OwnerKind: "resource", OwnerID: resourceName, ResourceKind: "ram", AmountBytes: requestedRAM, Status: "granted"}
	lease, err := confirmedLease(r, c, now)
	if err != nil || lease.ReservationID != r.ID || lease.ClaimID != c.ClaimID {
		t.Fatalf("confirmedLease() = %+v, %v", lease, err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*Reservation, *claim)
	}{
		{"wrong owner", func(_ *Reservation, c *claim) { c.OwnerID = "ollama" }},
		{"wrong resource kind", func(_ *Reservation, c *claim) { c.ResourceKind = "vram" }},
		{"ungranted claim", func(_ *Reservation, c *claim) { c.Status = "denied" }},
		{"claim too small", func(_ *Reservation, c *claim) { c.AmountBytes-- }},
		{"expired reservation", func(r *Reservation, _ *claim) { r.ExpiresAt = now }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			badReservation, badClaim := r, c
			tc.mutate(&badReservation, &badClaim)
			if _, err := confirmedLease(badReservation, badClaim, now); err == nil {
				t.Fatal("invalid reservation/claim pair was accepted")
			}
		})
	}
}

func TestGrantedRAMClaimSelectsTheResourcesOneGrantedClaim(t *testing.T) {
	ram := claim{ClaimID: "ram-1", OwnerKind: "resource", OwnerID: resourceName, ResourceKind: "ram", AmountBytes: requestedRAM, Status: "granted"}
	noise := []claim{
		{ClaimID: "vram", OwnerKind: "resource", OwnerID: resourceName, ResourceKind: "vram", Status: "granted"},
		{ClaimID: "other-owner", OwnerKind: "resource", OwnerID: "ollama", ResourceKind: "ram", Status: "granted"},
		{ClaimID: "op", OwnerKind: "op", OwnerID: resourceName, ResourceKind: "ram", Status: "granted"},
		{ClaimID: "reserved", OwnerKind: "resource", OwnerID: resourceName, ResourceKind: "ram", Status: "reserved"},
	}
	if got, err := grantedRAMClaim(append(noise, ram)); err != nil || got.ClaimID != "ram-1" {
		t.Fatalf("grantedRAMClaim = %+v, %v; want ram-1", got, err)
	}
	if _, err := grantedRAMClaim(noise); err == nil {
		t.Fatal("a ledger with no granted RAM claim of the resource was accepted")
	}
	second := ram
	second.ClaimID = "ram-2"
	if _, err := grantedRAMClaim([]claim{ram, second}); err == nil {
		t.Fatal("two granted RAM claims were not refused as ambiguous")
	}
}

func TestRuntimeServeRefusesUntilPinnedBuildReceiptExists(t *testing.T) {
	dataDir := t.TempDir()
	env := func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return dataDir
		}
		return ""
	}
	var stderr bytes.Buffer
	err := runServe(nil, env, &stderr)
	if err == nil || !strings.Contains(err.Error(), "active runtime build") {
		t.Fatalf("runServe() error=%v, want missing pinned build refusal", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "runtime", "server-process.json")); !os.IsNotExist(err) {
		t.Fatalf("refused runtime wrote a process receipt: %v", err)
	}
}

func TestProcStatusHasParentRequiresExactManagedSupervisor(t *testing.T) {
	status := []byte("Name:\tllama-server\nState:\tS\nPPid:\t2468\n")
	if !procStatusHasParent(status, 2468) || procStatusHasParent(status, 2469) || procStatusHasParent([]byte("Name:\tllama-server\n"), 2468) {
		t.Fatal("process parent binding did not require the exact supervisor PID")
	}
}

func TestActiveImportReceiptIdentityBindsPathAndContentDigest(t *testing.T) {
	dataDir := t.TempDir()
	model := modelruntime.ModelRecord{Name: models.ModelID, ServedID: models.ModelID, Path: filepath.Join(dataDir, "models", models.ModelFile), SHA256: models.ModelSHA256, SizeBytes: models.ModelBytes}
	importPath := filepath.Join(dataDir, "runtime", "imports", models.ModelID+".json")
	importBody, err := json.Marshal(map[string]any{"status": "ready", "active_for_runtime": true, "model": model})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(importPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(importPath, importBody, 0o600); err != nil {
		t.Fatal(err)
	}
	importSHA, err := sha256File(importPath)
	if err != nil {
		t.Fatal(err)
	}
	activeBody, err := json.Marshal(map[string]any{"status": "ready", "active_for_runtime": true, "model": model, "import_receipt_ref": importPath, "import_receipt_sha256": importSHA})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "runtime", "active-model.json"), activeBody, 0o600); err != nil {
		t.Fatal(err)
	}
	gotPath, gotSHA, err := activeImportReceiptIdentity(dataDir)
	if err != nil || gotPath != importPath || gotSHA != importSHA {
		t.Fatalf("active import identity = %q %q err=%v", gotPath, gotSHA, err)
	}
	if err := os.WriteFile(importPath, append(importBody, ' '), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := activeImportReceiptIdentity(dataDir); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("tampered import receipt error=%v", err)
	}
	outside := filepath.Join(dataDir, "outside.json")
	if err := os.WriteFile(outside, importBody, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(importPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, importPath); err != nil {
		t.Skipf("symlink unavailable on this platform: %v", err)
	}
	if _, _, err := activeImportReceiptIdentity(dataDir); err == nil || !strings.Contains(err.Error(), "regular non-symlink") {
		t.Fatalf("symlink import receipt error=%v", err)
	}
}

func TestExactReceiptIdentityBindsCanonicalReceiptBytes(t *testing.T) {
	dataDir := t.TempDir()
	path := filepath.Join(dataDir, "runtime", "confirmed-lease.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"reservation_id":"r-1","claim_id":"claim-1","requested_bytes":10,"admitted_bytes":12}`)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	gotPath, gotDigest, err := exactReceiptIdentity(path)
	if err != nil {
		t.Fatal(err)
	}
	wantDigest, err := sha256File(path)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != path || gotDigest != wantDigest {
		t.Fatalf("receipt identity = (%q, %q), want (%q, %q)", gotPath, gotDigest, path, wantDigest)
	}
	if err := os.WriteFile(path, append(body, ' '), 0o600); err != nil {
		t.Fatal(err)
	}
	_, changedDigest, err := exactReceiptIdentity(path)
	if err != nil || changedDigest == gotDigest {
		t.Fatalf("receipt identity did not follow exact changed bytes: digest=%q err=%v", changedDigest, err)
	}
	outside := filepath.Join(dataDir, "outside.json")
	if err := os.WriteFile(outside, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, _, err := exactReceiptIdentity(path); err == nil || !strings.Contains(err.Error(), "non-symlink") {
		t.Fatalf("symlinked lease receipt error=%v", err)
	}
}

func TestBindOperationalReceiptsCarriesLeaseAndReadinessLineage(t *testing.T) {
	dataDir := t.TempDir()
	lease := modelruntime.Lease{ReservationID: "00112233445566778899aabbccddeeff", ClaimID: "claim-1", RequestedBytes: 10, AdmittedBytes: 12, ExpiresAt: time.Now().Add(time.Minute)}
	leasePath, err := operationalReceiptPath(dataDir, leaseReceiptsDir, lease.ReservationID)
	if err != nil {
		t.Fatal(err)
	}
	readinessPath, err := operationalReceiptPath(dataDir, readinessDir, lease.ReservationID)
	if err != nil {
		t.Fatal(err)
	}
	leaseBody, err := json.Marshal(lease)
	if err != nil {
		t.Fatal(err)
	}
	readiness := modelruntime.ReadinessReceipt{ModelName: "model", ServedID: "model", ModelSHA256: "artifact", RuntimeVersion: "version", RuntimeCommit: "commit", ExecutableSHA256: strings.Repeat("a", 64), Incarnation: "process-1", Endpoint: "http://127.0.0.1:8080", Placement: "cpu", ReservationID: lease.ReservationID, CapacityClaimID: lease.ClaimID}
	readinessBody, err := json.Marshal(readiness)
	if err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string][]byte{leasePath: leaseBody, readinessPath: readinessBody} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	identity := RuntimeIdentity{RuntimeVersion: readiness.RuntimeVersion, RuntimeCommit: readiness.RuntimeCommit, RuntimeSHA256: readiness.ExecutableSHA256, Model: readiness.ModelName, ArtifactSHA256: readiness.ModelSHA256, ProcessIncarnation: readiness.Incarnation, Endpoint: readiness.Endpoint, Placement: readiness.Placement}
	if err := bindOperationalReceipts(&identity, dataDir, readinessPath, lease); err != nil {
		t.Fatal(err)
	}
	leaseDigest, err := sha256File(leasePath)
	if err != nil {
		t.Fatal(err)
	}
	readinessDigest, err := sha256File(readinessPath)
	if err != nil {
		t.Fatal(err)
	}
	if identity.CapacityClaimID != lease.ClaimID || identity.CapacityLeaseReceiptRef != leasePath || identity.CapacityLeaseReceiptSHA256 != leaseDigest || identity.ReadinessReceiptRef != readinessPath || identity.ReadinessReceiptSHA256 != readinessDigest {
		t.Fatalf("operational receipts were not carried into runtime identity: %+v", identity)
	}
	readiness.CapacityClaimID = "other-claim"
	changedReadinessBody, err := json.Marshal(readiness)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(readinessPath, changedReadinessBody, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := bindOperationalReceipts(&identity, dataDir, readinessPath, lease); err == nil || !strings.Contains(err.Error(), "differs from the current runtime") {
		t.Fatalf("mismatched readiness claim was accepted: %v", err)
	}
}

func TestReadinessReceiptIsImmutableAndIdempotentPerReservation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime", "readiness", "00112233445566778899aabbccddeeff.json")
	first := modelruntime.ReadinessReceipt{ModelName: "model", ServedID: "model", ModelSHA256: strings.Repeat("a", 64), RuntimeVersion: "version", RuntimeCommit: "commit", ExecutableSHA256: strings.Repeat("b", 64), ProcessID: 123, Incarnation: "process-1", Endpoint: "http://127.0.0.1:8080", Placement: "cpu", ReservationID: "00112233445566778899aabbccddeeff", CapacityClaimID: "claim-1", VerifiedAt: time.Now().UTC()}
	wrote, err := preserveReadinessReceipt(path, first)
	if err != nil || wrote != first {
		t.Fatalf("first readiness receipt = %+v, %v", wrote, err)
	}
	retry := first
	retry.VerifiedAt = first.VerifiedAt.Add(time.Second)
	reused, err := preserveReadinessReceipt(path, retry)
	if err != nil || !reused.VerifiedAt.Equal(first.VerifiedAt) {
		t.Fatalf("retry replaced immutable readiness evidence: %+v, %v", reused, err)
	}
	retry.ProcessID++
	if _, err := preserveReadinessReceipt(path, retry); err == nil || !strings.Contains(err.Error(), "different runtime identity") {
		t.Fatalf("different process identity reused a reservation receipt: %v", err)
	}
}

const modelsModelIDForTest = "sensenova-loop-9b-q4_k_m"

func writeActiveModelFixture(t *testing.T, dataDir string) {
	t.Helper()
	path := filepath.Join(dataDir, "models", modelsModelIDForTest+".gguf")
	model := modelruntime.ModelRecord{
		Name: modelsModelIDForTest, ServedID: modelsModelIDForTest, Path: path,
		SHA256: models.ModelSHA256, SizeBytes: models.ModelBytes,
		Rights: modelruntime.RightsMetadata{License: "Apache-2.0", EvidenceURL: "https://example.invalid/pinned-card"},
	}
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dataDir, "runtime", "active-model.json")), 0o700); err != nil {
		t.Fatal(err)
	}
	importReceipt := map[string]any{"status": "ready", "active_for_runtime": true, "model": model}
	body, err := json.Marshal(importReceipt)
	if err != nil {
		t.Fatal(err)
	}
	importPath := filepath.Join(dataDir, "runtime", "imports", modelsModelIDForTest+".json")
	if err := os.MkdirAll(filepath.Dir(importPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(importPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	digest, err := sha256File(importPath)
	if err != nil {
		t.Fatal(err)
	}
	active := map[string]any{"status": "ready", "active_for_runtime": true, "model": model, "import_receipt_ref": importPath, "import_receipt_sha256": digest}
	activeBody, err := json.Marshal(active)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "runtime", "active-model.json"), activeBody, 0o600); err != nil {
		t.Fatal(err)
	}
}
