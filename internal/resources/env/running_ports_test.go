package env

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/process"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
)

func TestRunningServiceKeepsThePortItWasStartedWith(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the stand-in process is a Unix command")
	}
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", t.TempDir())
	declared := manifestpkg.ResourceManifest{
		Name:            "engine",
		ManagedService:  &manifestpkg.ResourceManagedService{},
		ActivityNetwork: &manifestpkg.ResourceActivityNetwork{UpstreamPortName: "upstream"},
		Ports: []manifestpkg.ResourcePort{
			{Name: "http", Host: 11437},
			{Name: "upstream", Host: 8896, Container: 18898},
		},
		HealthChecks: []manifestpkg.ResourceHealthCheck{
			{Target: "127.0.0.1:11437"}, {Target: "http://localhost:18898/ready"}, {Target: "http://127.0.0.1:114370/"},
		},
	}
	ports := func() [2]int {
		running := WithRunningPorts("", declared)
		return [2]int{manifestpkg.RuntimePortValue(running, running.Ports[0]), manifestpkg.RuntimePortValue(running, running.Ports[1])}
	}
	asDeclared, asStarted := [2]int{11437, 18898}, [2]int{11435, 18896}
	if got := ports(); got != asDeclared {
		t.Fatalf("not running: %v", got)
	}

	engine := exec.Command("sleep", "60")
	engine.Env = []string{ManagedServiceOwnershipTokenEnv + "=token", "RESOURCE_PORT_HTTP=11435", "RESOURCE_PORT_UPSTREAM=18896"}
	if err := engine.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = engine.Process.Kill(); _, _ = engine.Process.Wait() })
	// Start returns before the kernel shows the new program's environment.
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(time.Millisecond) {
		if got, err := process.ReadEnvironment(engine.Process.Pid); err == nil && got[ManagedServiceOwnershipTokenEnv] != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the stand-in's environment never showed")
		}
	}
	record := func(token string) {
		paths, err := resolveResourceStoragePaths("", declared.Name)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(map[string]any{"pid": engine.Process.Pid, "ownership_token_hash": ManagedServiceTokenHash(token)})
		if err := os.MkdirAll(paths.StateDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(paths.StateDir, ManagedServiceStateFile), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	record("another process")
	if got := ports(); got != asDeclared {
		t.Fatalf("a process that is not this service: %v", got)
	}
	record("token")
	if got := ports(); got != asStarted {
		t.Fatalf("running: %v", got)
	}
	var targets []string
	for _, check := range WithRunningPorts("", declared).HealthChecks {
		targets = append(targets, check.Target)
	}
	if want := []string{"127.0.0.1:11435", "http://localhost:18896/ready", "http://127.0.0.1:114370/"}; !slices.Equal(targets, want) {
		t.Fatalf("health asks %v", targets)
	}
	if declared.Ports[0].Host != 11437 || declared.HealthChecks[0].Target != "127.0.0.1:11437" {
		t.Fatal("the manifest was changed")
	}
}
