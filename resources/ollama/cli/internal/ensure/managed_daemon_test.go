package ensure

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/resources"
)

func TestManagedLifecycleLockKeyMatchesControlPlaneOwner(t *testing.T) {
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		ownerPath := filepath.Join(root, "internal", "resources", "lifecycle_lock.go")
		if _, err := os.Stat(ownerPath); err == nil {
			owner, err := os.ReadFile(ownerPath)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(owner), `artifactlock.AcquireContext(ctx, "resource-lifecycle:"+resource)`) {
				t.Fatalf("managed-service lifecycle lock implementation changed; update the Ollama shared lock binding")
			}
			return
		}
		parent := filepath.Dir(root)
		if parent == root {
			t.Fatal("could not locate internal/resources/lifecycle_lock.go from test source")
		}
		root = parent
	}
}

func TestManagedOllamaIdentityBindsProcessRootAndLoopbackListener(t *testing.T) {
	root := t.TempDir()
	const token = "managed-owner-token"
	tokenHash := sha256.Sum256([]byte(token))
	state := resources.ManagedServiceState{
		PID:                42,
		Incarnation:        "boot:42-start",
		OwnershipTokenHash: hex.EncodeToString(tokenHash[:]),
	}
	env := map[string]string{
		managedServiceTokenEnv: token,
		"OLLAMA_MODELS":        root,
		"OLLAMA_HOST":          "127.0.0.1:21434",
	}
	identity, err := managedOllamaIdentityFromOwner(state, root, true, state.Incarnation, env)
	if err != nil {
		t.Fatal(err)
	}
	if identity.PID != state.PID || identity.ModelRoot != root || identity.BaseURL != "http://127.0.0.1:21434" {
		t.Fatalf("managed Ollama identity=%+v", identity)
	}

	wrongRoot := filepath.Join(t.TempDir(), "other-models")
	if _, err := managedOllamaIdentityFromOwner(state, root, true, state.Incarnation, map[string]string{
		managedServiceTokenEnv: token,
		"OLLAMA_MODELS":        wrongRoot,
		"OLLAMA_HOST":          "127.0.0.1:21434",
	}); err == nil {
		t.Fatal("accepted a managed process writing to a different model root")
	}
	for name, change := range map[string]func(map[string]string, *resources.ManagedServiceState){
		"dead process":      func(_ map[string]string, _ *resources.ManagedServiceState) {},
		"wrong incarnation": func(_ map[string]string, s *resources.ManagedServiceState) { s.Incarnation = "boot:other" },
		"wrong token": func(e map[string]string, _ *resources.ManagedServiceState) {
			e[managedServiceTokenEnv] = "foreign-token"
		},
		"remote listener": func(e map[string]string, _ *resources.ManagedServiceState) { e["OLLAMA_HOST"] = "192.0.2.4:21434" },
	} {
		candidateState := state
		candidateEnv := map[string]string{}
		for key, value := range env {
			candidateEnv[key] = value
		}
		change(candidateEnv, &candidateState)
		alive := name != "dead process"
		if _, err := managedOllamaIdentityFromOwner(candidateState, root, alive, state.Incarnation, candidateEnv); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestManagedOllamaJoinedOwnerReadsPublishedChildEnvironment(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("RootlessKit ownership requires Linux procfs")
	}
	root := t.TempDir()
	stateHome := t.TempDir()
	tmp := t.TempDir()
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", stateHome)
	t.Setenv("SUDO_UID", "")
	t.Setenv("SUDO_GID", "")
	t.Setenv("SUDO_USER", "")
	t.Setenv("TMPDIR", tmp)
	t.Setenv("VROOLI_ACTIVITY_NETWORK_JOINED", "1")
	t.Setenv("OLLAMA_BASE_URL", "http://127.0.0.1:9999")
	t.Setenv(managedServiceTokenEnv, "ambient-token")
	const token = "managed-owner-token"

	// The shell models the host launcher. Its published child is the only
	// process with the supervisor token and admitted Ollama configuration.
	owner := exec.Command("sh", "-c", `
		OLLAMA_MODELS="$1" OLLAMA_HOST=127.0.0.1:21434 VROOLI_MANAGED_SERVICE_INSTANCE_TOKEN="$2" \
			sh -c 'printf "%s\n" "$$"; exec sleep 30' &
		child=$!
		trap 'kill "$child" 2>/dev/null; wait "$child"; exit 0' TERM
		wait "$child"
	`, "managed-owner-fixture", root, token)
	stdout, err := owner.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = owner.Process.Signal(syscall.SIGTERM)
		_ = owner.Wait()
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatal(err)
	}
	privateDir := filepath.Join(tmp, "vra-ollama")
	if err := os.Mkdir(privateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	childPIDPath := filepath.Join(privateDir, "child_pid")
	if err := os.WriteFile(childPIDPath, []byte(strconv.Itoa(childPID)), 0o600); err != nil {
		t.Fatal(err)
	}
	incarnation, err := process.Incarnation(owner.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	ownerState := resources.ManagedServiceState{
		PID: owner.Process.Pid, Incarnation: incarnation, InstanceID: "fixture",
		OwnershipTokenHash: fmt.Sprintf("%x", sha256.Sum256([]byte(token))),
	}
	stateDir := filepath.Join(stateHome, "state", "vrooli", "resources", "ollama")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeOwner := func() {
		t.Helper()
		raw, err := json.Marshal(ownerState)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(stateDir, "managed-service.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeOwner()

	identity, err := inspectManagedOllama(root)
	if err != nil {
		t.Fatal(err)
	}
	if identity.PID != owner.Process.Pid || identity.EnvironmentPID != childPID ||
		identity.EnvironmentIncarnation == "" || identity.BaseURL != "http://127.0.0.1:21434" {
		t.Fatalf("unexpected joined owner identity: %+v", identity)
	}
	ownerState.InstanceID = "replaced"
	writeOwner()
	if err := verifyManagedOllama(t.Context(), identity); err == nil {
		t.Fatal("accepted a replacement supervisor record")
	}
	ownerState.OwnershipTokenHash = fmt.Sprintf("%x", sha256.Sum256([]byte("ambient-token")))
	writeOwner()
	if _, err := inspectManagedOllama(root); err == nil || !strings.Contains(err.Error(), "ownership token") {
		t.Fatalf("wanted rejection of token mismatch, got %v", err)
	}
	if err := os.WriteFile(childPIDPath, []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectManagedOllama(root); err == nil || !strings.Contains(err.Error(), "not owned by its managed service") {
		t.Fatalf("wanted rejection of a foreign child PID, got %v", err)
	}
}
