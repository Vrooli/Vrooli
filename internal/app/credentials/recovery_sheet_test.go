package credentials

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/credentialauthority"
	"github.com/vrooli/vrooli/internal/securestore"
	"github.com/vrooli/vrooli/internal/testenv"
)

const sheetWords = "made-up-words-for-a-test"

func useStore(t *testing.T) *credentialauthority.Authority {
	t.Helper()
	authority, err := credentialauthority.NewAuthority(testenv.NewCredentialStore(securestore.ErrNotFound))
	if err != nil {
		t.Fatal(err)
	}
	previous := credentialauthority.DefaultAuthority
	credentialauthority.DefaultAuthority = func() (*credentialauthority.Authority, error) { return authority, nil }
	t.Cleanup(func() { credentialauthority.DefaultAuthority = previous })
	return authority
}

func TestASheetAndAPassingBundleLeaveTheLastExportAsItWas(t *testing.T) {
	t.Setenv("VROOLI_HOME", t.TempDir())
	authority := useStore(t)
	if err := authority.Put("vrooli/fixture", "api-key", "made-up"); err != nil {
		t.Fatal(err)
	}
	state, err := recoveryStateDir()
	if err != nil {
		t.Fatal(err)
	}
	checked := credentialauthority.RecoveryReceipt{Checksum: "sum", Verification: "decrypt-readback"}
	if err := credentialauthority.WriteRecoveryReceiptWithMetadata(state, "escrow", nil, checked, time.Unix(1000, 0)); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(state, "recovery-receipt.json"))
	if err != nil {
		t.Fatal(err)
	}
	export := func(record string) error {
		var out bytes.Buffer
		return (&Service{}).ExportRecovery(t.Context(), t.TempDir(), &out, &out, RecoveryExportOptions{Entries: []string{"vrooli/fixture:api-key"}, Output: filepath.Join(t.TempDir(), "bundle"), Record: record}, strings.NewReader(sheetWords+"\n"))
	}
	if err := export("none"); err != nil {
		t.Fatal(err)
	}
	if _, made, _ := credentialauthority.ReadSheetReceipt(state); made {
		t.Error("a passing bundle counts as a sheet")
	}
	if err := export("sheet"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(state, "recovery-receipt.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Errorf("the receipt of the last export changed: %s", after)
	}
	sheet, made, err := credentialauthority.ReadSheetReceipt(state)
	if err != nil || !made || !sheet.Covers("vrooli/fixture", "api-key") {
		t.Errorf("sheet = %+v, %v, %v", sheet, made, err)
	}
	status := computeRecoveryStatus([]credentialEntry{{LogicalID: "vrooli/fixture", Field: "api-key", Configured: true}, {LogicalID: "vrooli/later", Field: "value", Configured: true}})
	if status.Sheet == nil || !slices.Equal(status.Sheet.Uncovered, []string{"vrooli/later:value"}) || status.ExportedAt == nil || status.ExportedAt.Unix() != 1000 {
		t.Errorf("status = %+v sheet %+v", status, status.Sheet)
	}
	if err := export("other"); err == nil {
		t.Error("an unknown record was accepted")
	}
}

func TestOnlyMissingKeysArePutIn(t *testing.T) {
	t.Setenv("VROOLI_HOME", t.TempDir())
	old := useStore(t)
	for _, name := range []string{"one", "two"} {
		if err := old.Put(credentialauthority.Identity("vrooli/"+name), "api-key", "old-"+name); err != nil {
			t.Fatal(err)
		}
	}
	bundle, err := old.ExportRecovery([]credentialauthority.RecoveryEntry{{Identity: "vrooli/one", Field: "api-key"}, {Identity: "vrooli/two", Field: "api-key"}}, sheetWords)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "bundle")
	if err := os.WriteFile(path, bundle, 0o600); err != nil {
		t.Fatal(err)
	}
	here := useStore(t)
	if err := here.Put("vrooli/two", "api-key", "here-two"); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := (&Service{}).RestoreRecovery(t.Context(), &out, &out, RecoveryBundleOptions{Input: path, OnlyMissing: true, Format: "json"}, strings.NewReader(sheetWords+"\n")); err != nil {
		t.Fatal(err)
	}
	var report credentialRecoveryRestoreReport
	if err := json.Unmarshal(out.Bytes()[bytes.IndexByte(out.Bytes(), '{'):], &report); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	if report.Restored != 1 || !slices.Equal(report.Kept, []string{"vrooli/two:api-key"}) {
		t.Errorf("report = %+v", report)
	}
	values, err := here.ExportRecovery([]credentialauthority.RecoveryEntry{{Identity: "vrooli/one", Field: "api-key"}, {Identity: "vrooli/two", Field: "api-key"}}, sheetWords)
	if err != nil {
		t.Fatalf("the missing one did not arrive: %v", err)
	}
	// The one that was here is as it was: restoring into an empty store shows it.
	check := useStore(t)
	if err := check.RestoreRecovery(values, sheetWords); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"one": "old-one", "two": "here-two"} {
		status, err := check.Resolve(credentialauthority.Identity("vrooli/"+name), "api-key")
		if err != nil || status != want {
			t.Errorf("%s = %q, %v", name, status, err)
		}
	}
}
