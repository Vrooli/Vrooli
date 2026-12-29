//go:build linux

package privilegebroker

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

const listenAs = "VROOLI_TEST_LISTEN"

// TestMain lets this test binary be the app that listens.
func TestMain(m *testing.M) {
	if address := os.Getenv(listenAs); address != "" {
		listener, err := net.Listen("tcp", address)
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		fmt.Println("ready")
		for {
			if connection, err := listener.Accept(); err == nil {
				_ = connection.Close()
			}
		}
	}
	os.Exit(m.Run())
}

// aRunningApp is a real app record with a real process behind its port.
func aRunningApp(t *testing.T) (record string, port int, stop func()) {
	t.Helper()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port = free.Addr().(*net.TCPAddr).Port
	_ = free.Close()
	app := exec.Command(os.Args[0])
	app.Env = append(os.Environ(), fmt.Sprintf("%s=127.0.0.1:%d", listenAs, port), "VROOLI_SCENARIO=portal",
		scenarioruntime.EnvVariant+"="+scenarioruntime.DefaultVariant, "UI_PORT="+strconv.Itoa(port))
	said, err := app.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	stop = func() { _ = app.Process.Kill(); _ = app.Wait() }
	t.Cleanup(stop)
	line := make([]byte, 64)
	if n, _ := said.Read(line); !strings.HasPrefix(string(line[:n]), "ready") {
		t.Fatalf("the app said %q", line[:n])
	}
	record = filepath.Join(t.TempDir(), "runtime.db")
	store, err := scenarioruntime.NewSQLiteStore(t.Context(), scenarioruntime.Config{DBPath: record})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	// Its heartbeat is long over, as after a long restart of the supervisor.
	lapsed := time.Now().Add(-time.Hour)
	instance, err := store.CreateInstance(t.Context(), scenarioruntime.Instance{InstanceID: "portal-1", Scenario: "portal", Variant: scenarioruntime.DefaultVariant, Status: scenarioruntime.StatusRunning, HeartbeatDeadlineAt: &lapsed})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AcquirePortClaim(t.Context(), scenarioruntime.PortClaim{ClaimID: "portal-ui", InstanceID: instance.InstanceID, Scenario: "portal", Variant: scenarioruntime.DefaultVariant, PortName: "ui", EnvVar: "UI_PORT", Port: port, BindHost: "127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.BindPortClaim(t.Context(), "portal-ui"); err != nil {
		t.Fatal(err)
	}
	return record, port, stop
}

func setRecordVersion(t *testing.T, record string, version int) {
	t.Helper()
	db, err := sql.Open("sqlite", record)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		t.Fatal(err)
	}
}

func TestARecordOfAnotherVersionTakesNoRuleAway(t *testing.T) {
	record, port, stop := aRunningApp(t)
	m, firewall, _ := admissionFixture(t)
	m.Resolve = func(ctx context.Context, binding LocalAdmissionBinding) (int, error) {
		binding.Interface, binding.HostIP, binding.SourceIP = "lo", "127.0.0.1", "127.0.0.2"
		return resolveAdmissionListener(ctx, LocalAdmissionPolicy{UID: uint32(os.Getuid()), RuntimeDB: record}, binding)
	}
	expect := func(when string, rules int) {
		t.Helper()
		results := m.Reconcile(t.Context())
		if len(firewall.rules) != rules || (rules == 1 && firewall.rules[0].Port != port) {
			t.Fatalf("%s: rules %+v, results %+v", when, firewall.rules, results)
		}
	}
	expect("the app runs", 1)
	for _, version := range []int{scenarioruntime.SchemaVersion - 1, scenarioruntime.SchemaVersion + 1} {
		setRecordVersion(t, record, version)
		expect(fmt.Sprintf("record %d", version), 1)
	}

	// An older helper has taken the rule away meanwhile. It isn't put back while
	// nothing is known, and comes back at the first look at a readable record.
	firewall.rules = nil
	expect("still unreadable", 0)
	setRecordVersion(t, record, scenarioruntime.SchemaVersion)
	expect("the new helper's first look", 1)

	if err := os.Rename(record, record+".gone"); err != nil {
		t.Fatal(err)
	}
	expect("no record at all", 1)
	if err := os.Rename(record+".gone", record); err != nil {
		t.Fatal(err)
	}
	stop()
	expect("the app is gone", 0)
}
