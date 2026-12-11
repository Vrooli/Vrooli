package resources

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// These tests are opt-in because they launch the signed native artifacts and
// require the local artifact staging directory. They intentionally use
// ephemeral ports, so they can validate startup/readiness without competing
// with operator-managed resource instances on the canonical ports.
func TestMinioManagedArtifactReadinessIntegration(t *testing.T) {
	if os.Getenv("VROOLI_RESOURCE_INTEGRATION") != "1" {
		t.Skip("set VROOLI_RESOURCE_INTEGRATION=1 to run native managed-service integration tests")
	}
	artifact := stagedArtifact(t, "minio", "minio")
	data := t.TempDir()
	apiPort := freePort(t)
	consolePort := freePort(t)
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/minio/health/ready", apiPort)
	if probeHTTP(endpoint) {
		t.Fatal("MinIO readiness endpoint unexpectedly served before process start")
	}
	cmd := exec.Command(artifact, "server", "--address", fmt.Sprintf("127.0.0.1:%d", apiPort), data, "--console-address", fmt.Sprintf("127.0.0.1:%d", consolePort))
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	cmd.Env = append(os.Environ(), "MINIO_ROOT_USER=minioadmin", "MINIO_ROOT_PASSWORD=minioadmin", "MINIO_BROWSER=off")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start MinIO artifact: %v", err)
	}
	defer stopIntegrationProcess(t, cmd, &output)
	if !waitForHTTP(endpoint, 30*time.Second) {
		t.Fatalf("MinIO readiness never succeeded; output: %s", output.String())
	}
}

func TestQdrantManagedArtifactReadinessIntegration(t *testing.T) {
	if os.Getenv("VROOLI_RESOURCE_INTEGRATION") != "1" {
		t.Skip("set VROOLI_RESOURCE_INTEGRATION=1 to run native managed-service integration tests")
	}
	artifact := stagedArtifact(t, "qdrant", "qdrant")
	data := t.TempDir()
	config := filepath.Join(t.TempDir(), "config.yaml")
	httpPort := freePort(t)
	grpcPort := freePort(t)
	contents := fmt.Sprintf("storage:\n  storage_path: %s\nservice:\n  host: 127.0.0.1\n  http_port: %d\n  grpc_port: %d\n", data, httpPort, grpcPort)
	if err := os.WriteFile(config, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/readyz", httpPort)
	if probeHTTP(endpoint) {
		t.Fatal("Qdrant readiness endpoint unexpectedly served before process start")
	}
	cmd := exec.Command(artifact, "--config-path", config)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	cmd.Env = append(os.Environ(), "QDRANT__SERVICE__HOST=127.0.0.1", fmt.Sprintf("QDRANT__SERVICE__HTTP_PORT=%d", httpPort), fmt.Sprintf("QDRANT__SERVICE__GRPC_PORT=%d", grpcPort), "QDRANT__TELEMETRY_DISABLED=true")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start Qdrant artifact: %v", err)
	}
	defer stopIntegrationProcess(t, cmd, &output)
	if !waitForHTTP(endpoint, 30*time.Second) {
		t.Fatalf("Qdrant readiness never succeeded; output: %s", output.String())
	}
}

// TestManagedArtifactPrivateLifecycleIntegration exercises the same native
// supervisor and manifest path used by the resource control plane. It selects
// managed-private explicitly so a headless CI host does not need an unlocked
// desktop keyring; the control-plane default remains managed-shared for normal
// operator runs.
func TestManagedArtifactPrivateLifecycleIntegration(t *testing.T) {
	if os.Getenv("VROOLI_RESOURCE_INTEGRATION") != "1" {
		t.Skip("set VROOLI_RESOURCE_INTEGRATION=1 to run native managed-service integration tests")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, resource := range []struct {
		name   string
		binary string
	}{
		{name: "minio", binary: "minio"},
		{name: "qdrant", binary: "qdrant"},
		{name: "redis", binary: "redis"},
		{name: "postgres", binary: "postgres"},
		{name: "ollama", binary: "ollama"},
		{name: "vault", binary: "vault"},
		{name: "reranker", binary: "reranker"},
	} {
		t.Run(resource.name, func(t *testing.T) {
			artifactPath := stagedArtifact(t, resource.name, resource.binary)
			controller := NewController(repoRoot, t.TempDir())
			shortStorageRoot, err := os.MkdirTemp("/tmp", "vr-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(shortStorageRoot) })
			t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", shortStorageRoot)
			manifest, err := controller.LoadManifest(filepath.Join(repoRoot, "resources", resource.name, "resource.json"))
			if err != nil {
				t.Fatal(err)
			}
			portMap := make(map[int]int, len(manifest.Ports))
			for index := range manifest.Ports {
				oldPort := manifest.Ports[index].Host
				newPort := freePort(t)
				manifest.Ports[index].Host = newPort
				portMap[oldPort] = newPort
			}
			for index := range manifest.HealthChecks {
				target := manifest.HealthChecks[index].Target
				for oldPort, newPort := range portMap {
					target = strings.ReplaceAll(target, ":"+strconv.Itoa(oldPort), ":"+strconv.Itoa(newPort))
				}
				manifest.HealthChecks[index].Target = target
			}
			if resource.name == "ollama" {
				manifest.HealthChecks = []ResourceHealthCheck{{
					Type:           "http",
					Target:         fmt.Sprintf("http://127.0.0.1:%d/api/tags", portMap[11434]),
					ExpectedStatus: []int{200},
					Kind:           "readiness",
					TimeoutSeconds: 10,
				}}
			}
			if resource.name == "reranker" {
				paths, err := resourceStoragePaths(resource.name)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(paths.DataDir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(paths.DataDir, "active.env"), []byte("RERANKER_MODEL=BAAI/bge-reranker-v2-m3\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				// Reuse a verified local model cache when present. The symlink itself
				// lives under the ephemeral test storage root, so the lifecycle test
				// never mutates the operator's resource state.
				home, err := os.UserHomeDir()
				if err != nil {
					t.Fatal(err)
				}
				cachedModel := filepath.Join(home, ".local", "share", "vrooli", "resources", "reranker", "model-cache")
				if _, err := os.Stat(cachedModel); err == nil {
					if err := os.Symlink(cachedModel, filepath.Join(paths.DataDir, "model-cache")); err != nil {
						t.Fatal(err)
					}
				}
				manifest.HealthChecks = []ResourceHealthCheck{{
					Type:           "http",
					Target:         fmt.Sprintf("http://127.0.0.1:%d/health", portMap[11453]),
					ExpectedStatus: []int{200},
					Kind:           "readiness",
					TimeoutSeconds: 10,
				}}
			}
			driver := managedServiceDriver{}
			item := Resource{Name: resource.name}
			private := []string{"--provider=managed-private"}
			t.Cleanup(func() {
				_ = driver.Run(context.Background(), controller, item, manifest, "stop", private, io.Discard, io.Discard)
			})
			if resource.name == "redis" {
				// Exercise a failed readiness admission through the production driver,
				// then recover through the supported stop/start path. The health probe
				// points at a closed loopback port while the isolated Redis process
				// uses its ephemeral test port.
				readinessChecks := append([]ResourceHealthCheck(nil), manifest.HealthChecks...)
				manifest.Lifecycle.StartTimeoutSeconds = 1
				manifest.HealthChecks[0].Target = "127.0.0.1:1"
				startErr := driver.Run(context.Background(), controller, item, manifest, "start", private, io.Discard, io.Discard)
				if startErr == nil {
					t.Fatal("start with an unavailable readiness target unexpectedly succeeded")
				}
				failedStatus, statusErr := driver.Status(context.Background(), controller, item, manifest, false)
				if statusErr != nil || !failedStatus.Running || failedStatus.Health == "healthy" {
					t.Fatalf("failed readiness status = %+v, %v; startup error: %v", failedStatus, statusErr, startErr)
				}
				if err := driver.Run(context.Background(), controller, item, manifest, "stop", private, io.Discard, io.Discard); err != nil {
					t.Fatalf("stop after failed readiness: %v", err)
				}
				stoppedStatus, statusErr := driver.Status(context.Background(), controller, item, manifest, true)
				if statusErr != nil || stoppedStatus.Running {
					t.Fatalf("status after failed-readiness recovery stop = %+v, %v", stoppedStatus, statusErr)
				}
				manifest.HealthChecks = readinessChecks
			}
			if err := driver.Run(context.Background(), controller, item, manifest, "start", private, io.Discard, io.Discard); err != nil {
				var startupLogs bytes.Buffer
				_ = driver.Run(context.Background(), controller, item, manifest, "logs", private, &startupLogs, io.Discard)
				t.Fatalf("start verified private artifact %s: %v; logs: %s", artifactPath, err, strings.TrimSpace(startupLogs.String()))
			}

			status, err := driver.Status(context.Background(), controller, item, manifest, false)
			if err != nil || !status.Installed || !status.Running || status.Health != "healthy" {
				t.Fatalf("private %s status = %+v, %v", resource.name, status, err)
			}
			var logs bytes.Buffer
			if err := driver.Run(context.Background(), controller, item, manifest, "logs", private, &logs, io.Discard); err != nil {
				t.Fatalf("logs %s: %v", resource.name, err)
			}
			if err := driver.Run(context.Background(), controller, item, manifest, "restart", private, io.Discard, io.Discard); err != nil {
				t.Fatalf("restart %s: %v", resource.name, err)
			}
			if err := driver.Run(context.Background(), controller, item, manifest, "stop", private, io.Discard, io.Discard); err != nil {
				t.Fatalf("stop %s: %v", resource.name, err)
			}
			status, err = driver.Status(context.Background(), controller, item, manifest, true)
			if err != nil || status.Running {
				t.Fatalf("stopped %s status = %+v, %v", resource.name, status, err)
			}
		})
	}
}

func stagedArtifact(t *testing.T, resource, binary string) string {
	t.Helper()
	// Explicit native integration may read the pre-staged signed artifacts.
	// Keep its runtime state/config private; never weaken TestMain isolation
	// merely because the opt-in flag was inherited by unrelated tests.
	if os.Getenv("VROOLI_RESOURCE_INTEGRATION") != "1" {
		t.Fatal("staged native artifacts require explicit resource integration opt-in")
	}
	root := inheritedResourceTestEnvironment["VROOLI_RESOURCE_ARTIFACT_DIR"].value
	if root == "" {
		root = filepath.Join(inheritedResourceTestHome, ".vrooli", "artifacts")
	}
	t.Setenv("VROOLI_RESOURCE_ARTIFACT_DIR", root)
	name := fmt.Sprintf("%s_%s_%s", binary, runtime.GOOS, runtime.GOARCH)
	path := filepath.Join(root, resource, map[string]string{
		"minio":    "RELEASE.2025-07-23T15-54-02Z",
		"qdrant":   "1.15.3",
		"redis":    "8.2.1-bookworm",
		"postgres": "16.14-bookworm",
		"ollama":   "0.30.10",
		"vault":    "1.17.6",
		"reranker": "1.7.4",
	}[resource], name)
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	if _, err := os.Stat(path); err != nil {
		t.Skipf("staged %s artifact unavailable: %v", resource, err)
	}
	return path
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func probeHTTP(endpoint string) bool {
	client := &http.Client{Timeout: 250 * time.Millisecond}
	response, err := client.Get(endpoint)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)
	return response.StatusCode >= 200 && response.StatusCode < 300
}

func waitForHTTP(endpoint string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if probeHTTP(endpoint) {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func stopIntegrationProcess(t *testing.T, cmd *exec.Cmd, output *bytes.Buffer) {
	t.Helper()
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if err := cmd.Wait(); err != nil && !isProcessKilled(err) {
		t.Logf("managed artifact exit: %v; output: %s", err, output.String())
	}
}

func isProcessKilled(err error) bool {
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ProcessState != nil && !exit.ProcessState.Success()
	}
	return false
}
