//go:build linux

package capacity

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	shared "github.com/vrooli/vrooli/packages/capacity"
)

func TestAdoptionRecoveryRealLedgerProducerExit(t *testing.T) {
	const child = "IMAGE_TOOLS_RECOVERY_TEST_CHILD"
	if os.Getenv(child) == "1" {
		broker, err := shared.NewBroker(context.Background(), os.Getenv("IMAGE_TOOLS_RECOVERY_TEST_DB"))
		if err != nil {
			t.Fatal(err)
		}
		lease, err := broker.ReserveDiskJob(context.Background(), shared.DiskJobRequest{OwnerID: "image-tools:stray-adopt", JobID: "real-ledger-attempt", Paths: []shared.DiskJobPath{{Path: os.Getenv("IMAGE_TOOLS_RECOVERY_TEST_DIR"), Role: "stray-adoption", PeakBytes: 1 << 20}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := json.NewEncoder(os.Stdout).Encode(lease.Reservation()); err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	ctx := context.Background()
	root := t.TempDir()
	db := filepath.Join(root, "capacity.db")
	broker, err := shared.NewBroker(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer broker.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestAdoptionRecoveryRealLedgerProducerExit$")
	cmd.Env = append(os.Environ(), child+"=1", "IMAGE_TOOLS_RECOVERY_TEST_DB="+db, "IMAGE_TOOLS_RECOVERY_TEST_DIR="+root)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = stdin.Close(); _ = cmd.Wait() }()
	scan := bufio.NewScanner(stdout)
	if !scan.Scan() {
		t.Fatalf("child did not report receipt: %v", scan.Err())
	}
	var receipt shared.DiskJobReceipt
	if err := json.Unmarshal(scan.Bytes(), &receipt); err != nil {
		t.Fatalf("child receipt: %s: %v", scan.Text(), err)
	}
	stage := filepath.Join(root, "scratch")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	payload := filepath.Join(stage, "payload")
	if err := os.WriteFile(payload, []byte("staged"), 0600); err != nil {
		t.Fatal(err)
	}
	cleanup := func() error { return os.Remove(payload) }
	finish := func() error { return os.Remove(stage) }
	if err := recoverAdoptionDiskJob(ctx, broker, receipt.JobID, root, cleanup, finish); err == nil {
		t.Fatal("recovered while producer alive")
	}
	if _, err := os.Stat(payload); err != nil {
		t.Fatalf("live producer payload changed: %v", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close()
	_ = cmd.Wait()
	if err := recoverAdoptionDiskJob(ctx, broker, receipt.JobID, root, cleanup, finish); err != nil {
		t.Fatal(err)
	}
	done, err := broker.GetDiskJob(ctx, receipt.OwnerID, receipt.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != "completed" || !done.CleanupVerified {
		t.Fatalf("receipt %+v", done)
	}
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Fatalf("stage still exists: %v", err)
	}
}
