package resourcecli

import "testing"

func TestOpenEMRInstallAndAcquireAreEquivalentImageOperations(t *testing.T) {
	install, err := ParseOpenEMRRequest(OpenEMRInstall, []string{"--json"})
	if err != nil {
		t.Fatal(err)
	}
	acquire, err := ParseOpenEMRRequest(OpenEMRAcquire, []string{"--json"})
	if err != nil {
		t.Fatal(err)
	}
	if !install.JSON || install != acquire {
		t.Fatalf("install/acquire requests differ: install=%+v acquire=%+v", install, acquire)
	}
}

func TestOpenEMRHealthAndStatusAreEquivalentReadOperations(t *testing.T) {
	health, err := ParseOpenEMRRequest(OpenEMRHealth, []string{"--instance-id", "demo", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	status, err := ParseOpenEMRRequest(OpenEMRStatus, []string{"--instance-id", "demo", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if health != status {
		t.Fatalf("health/status requests differ: health=%+v status=%+v", health, status)
	}
}

func TestParseOpenEMRRequestPinsVersionsAndRequiresIdentifiers(t *testing.T) {
	if _, err := ParseOpenEMRRequest(OpenEMRStart, []string{"--version", "8.4.1"}); err == nil {
		t.Fatal("start without instance ID accepted")
	}
	r, err := ParseOpenEMRRequest(OpenEMRStart, []string{"--instance-id", "synthetic-demo", "--version", "8.4.1", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != "8.4.1" || r.InstanceID != "synthetic-demo" || !r.JSON {
		t.Fatalf("start request = %+v", r)
	}
	if _, err = ParseOpenEMRRequest(OpenEMRUpgrade, []string{"--instance-id", "demo", "--to", "9.0.0"}); err == nil {
		t.Fatal("unrecognized upgrade version accepted")
	}
	if _, err = ParseOpenEMRRequest(OpenEMRBackup, []string{"--instance-id", "demo"}); err == nil {
		t.Fatal("backup without destination ID accepted")
	}
	r, err = ParseOpenEMRRequest(OpenEMRBackup, []string{"--instance-id", "demo", "--destination-id", "elements-local"})
	if err != nil {
		t.Fatal(err)
	}
	if r.DestinationID != "elements-local" {
		t.Fatalf("backup destination = %q", r.DestinationID)
	}
}

func TestParseOpenEMRVerifySnapshotRequiresOwnerAndPath(t *testing.T) {
	if _, err := ParseOpenEMRRequest(OpenEMRVerifySnapshot, []string{"--instance-id", "demo"}); err == nil {
		t.Fatal("verify-snapshot without --snapshot was accepted")
	}
	r, err := ParseOpenEMRRequest(OpenEMRVerifySnapshot, []string{"--instance-id", "demo", "--snapshot", "/private/demo/snapshots/one", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if r.InstanceID != "demo" || r.Snapshot != "/private/demo/snapshots/one" || !r.JSON {
		t.Fatalf("request = %+v", r)
	}
}

func TestKopiaBackupRequiresVerifiedSnapshotAndRepository(t *testing.T) {
	r, err := ParseOpenEMRRequest(OpenEMRBackup, []string{"--instance-id", "demo", "--snapshot", "/safe/snapshot", "--destination", "/backup/openemr", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Snapshot != "/safe/snapshot" || r.Destination != "/backup/openemr" {
		t.Fatalf("Kopia backup request = %+v", r)
	}
	if _, err = ParseOpenEMRRequest(OpenEMRBackup, []string{"--instance-id", "demo", "--snapshot", "/safe/snapshot", "--destination-id", "elements-local", "--destination", "/backup/openemr"}); err == nil {
		t.Fatal("ambiguous DBM and Kopia destinations accepted")
	}
}
