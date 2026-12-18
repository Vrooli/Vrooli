package n8n

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testSandboxID = "5e33a6f0-b1bf-4f5d-9315-95ba60d9e025"

func TestWaitReadyReportsLastProbeFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			w.WriteHeader(http.StatusOK)
		case "/healthz/readiness":
			http.Error(w, "starting", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	owner := &Owner{HTTPClient: server.Client(), PollEvery: time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	err := owner.waitReady(ctx, server.URL)
	if err == nil || !strings.Contains(err.Error(), "last probe: n8n readiness returned HTTP 503") {
		t.Fatalf("expected final readiness probe cause in error, got %v", err)
	}
}

func TestRuntimeFromContainerUsesOwnerCLIWhenInternalBridgeOmitsPublishedPort(t *testing.T) {
	_, networkName := objectNames(testSandboxID)
	output := []byte(`[ {"Id":"owned-n8n","Config":{"Labels":{"com.vrooli.resource":"n8n","com.vrooli.sandbox-id":"` + testSandboxID + `","com.vrooli.runtime-id":"n8n:` + testSandboxID + `","com.vrooli.object-kind":"container"}},"State":{"Running":true},"NetworkSettings":{"Ports":{},"Networks":{"` + networkName + `":{"Aliases":["` + n8nAlias(testSandboxID) + `"]}}},"HostConfig":{"PortBindings":{"5678/tcp":[{"HostIp":"127.0.0.1","HostPort":"15678"}]}}} ]`)
	container, found, err := parseContainerInspect(output)
	if err != nil || !found {
		t.Fatalf("parse container inspection: found=%t err=%v", found, err)
	}
	owner := &Owner{}
	runtime, err := owner.runtimeFromContainer(context.Background(), testSandboxID, runtimeIDFor(testSandboxID), container)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.AccessMode != "owner-cli" || runtime.Endpoint != "" || runtime.Alias != n8nAlias(testSandboxID) {
		t.Fatalf("runtime = %#v, want private owner-cli access and no host endpoint", runtime)
	}
}

func TestStatusProbesOwnerCLIRuntimeInsideContainer(t *testing.T) {
	containerName, networkName := objectNames(testSandboxID)
	runtimeID := runtimeIDFor(testSandboxID)
	runner := &fakeRunner{call: func(_ context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch joined {
		case "info --format {{.DockerRootDir}}":
			return []byte("/var/lib/docker"), nil
		case "container inspect " + containerName:
			return []byte(`[ {"Id":"owned-n8n","Config":{"Labels":{"com.vrooli.resource":"n8n","com.vrooli.sandbox-id":"` + testSandboxID + `","com.vrooli.runtime-id":"` + runtimeID + `","com.vrooli.object-kind":"container"}},"State":{"Running":true},"NetworkSettings":{"Ports":{},"Networks":{"` + networkName + `":{"Aliases":["` + n8nAlias(testSandboxID) + `"]}}},"HostConfig":{"PortBindings":{"5678/tcp":[{"HostIp":"127.0.0.1","HostPort":"15678"}]}}} ]`), nil
		case "exec --user node " + containerName + " node -e " + n8nHealthProbeProgram:
			return nil, nil
		default:
			return nil, fmt.Errorf("unexpected command: %s", joined)
		}
	}}
	owner := &Owner{Runner: runner}
	runtime, err := owner.Status(context.Background(), testSandboxID)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.Status != "running" || runtime.AccessMode != "owner-cli" || runtime.Endpoint != "" {
		t.Fatalf("runtime = %#v, want running private owner-cli mode", runtime)
	}
}

func TestRuntimeFromContainerRejectsNonLoopbackConfiguredPortWhenMappingIsAbsent(t *testing.T) {
	_, networkName := objectNames(testSandboxID)
	output := []byte(`[ {"Id":"owned-n8n","Config":{"Labels":{"com.vrooli.resource":"n8n","com.vrooli.sandbox-id":"` + testSandboxID + `","com.vrooli.runtime-id":"n8n:` + testSandboxID + `","com.vrooli.object-kind":"container"}},"State":{"Running":true},"NetworkSettings":{"Ports":{},"Networks":{"` + networkName + `":{"Aliases":["` + n8nAlias(testSandboxID) + `"]}}},"HostConfig":{"PortBindings":{"5678/tcp":[{"HostIp":"0.0.0.0","HostPort":"15678"}]}}} ]`)
	container, found, err := parseContainerInspect(output)
	if err != nil || !found {
		t.Fatalf("parse container inspection: found=%t err=%v", found, err)
	}
	owner := &Owner{}
	if _, err := owner.runtimeFromContainer(context.Background(), testSandboxID, runtimeIDFor(testSandboxID), container); err == nil || !strings.Contains(err.Error(), "not bound to loopback") {
		t.Fatalf("runtime error = %v, want non-loopback configuration rejection", err)
	}
}

func TestProbeRuntimeReadyUsesOwnerExecWhenNoHostEndpointExists(t *testing.T) {
	runner := &fakeRunner{call: func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) != 7 || strings.Join(args[:6], " ") != "exec --user node task-container node -e" || args[6] != n8nHealthProbeProgram {
			return nil, fmt.Errorf("unexpected health probe: %s", strings.Join(args, " "))
		}
		return nil, nil
	}}
	owner := &Owner{Runner: runner}
	if err := owner.probeRuntimeReady(context.Background(), "task-container", Runtime{AccessMode: "owner-cli"}); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("health probe calls = %d, want 1", len(runner.calls))
	}
	if !strings.Contains(n8nHealthProbeProgram, "http://127.0.0.1:5678/healthz/readiness") {
		t.Fatal("private runtime must probe readiness instead of liveness")
	}
}

type fakeRunner struct {
	call      func(context.Context, ...string) ([]byte, error)
	inputCall func(context.Context, []byte, ...string) ([]byte, error)
	calls     [][]string
	stdin     [][]byte
}

func (f *fakeRunner) RunQuiet(ctx context.Context, args ...string) ([]byte, error) {
	return f.Run(ctx, args...)
}

func (f *fakeRunner) RunInputQuiet(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	f.stdin = append(f.stdin, append([]byte(nil), input...))
	f.calls = append(f.calls, append([]string(nil), args...))
	if f.inputCall != nil {
		return f.inputCall(ctx, input, args...)
	}
	if f.call != nil {
		return f.call(ctx, args...)
	}
	return nil, fmt.Errorf("unexpected Docker command: %s", strings.Join(args, " "))
}

func (f *fakeRunner) RunStdoutLimitQuiet(ctx context.Context, limit int, args ...string) ([]byte, bool, error) {
	output, err := f.Run(ctx, args...)
	if len(output) > limit {
		return output[:limit], true, err
	}
	return output, false, err
}

func (f *fakeRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string(nil), args...))
	if f.call == nil {
		return nil, fmt.Errorf("unexpected Docker command: %s", strings.Join(args, " "))
	}
	return f.call(ctx, args...)
}

func TestInvalidSandboxIDDoesNotCallDocker(t *testing.T) {
	runner := &fakeRunner{}
	owner := &Owner{Runner: runner}
	if _, err := owner.Start(context.Background(), "not-a-uuid"); err == nil {
		t.Fatal("Start accepted an invalid Sandbox ID")
	}
	if len(runner.calls) != 0 {
		t.Fatalf("invalid Sandbox ID reached Docker: %#v", runner.calls)
	}
}

func TestStartRefusesMissingDaemonAndImageWithoutPull(t *testing.T) {
	t.Run("daemon unavailable", func(t *testing.T) {
		runner := &fakeRunner{call: func(_ context.Context, args ...string) ([]byte, error) {
			return nil, errors.New("daemon unavailable")
		}}
		owner := &Owner{Runner: runner}
		if _, err := owner.Start(context.Background(), testSandboxID); !errors.Is(err, ErrDockerUnavailable) {
			t.Fatalf("Start error = %v, want ErrDockerUnavailable", err)
		}
		if len(runner.calls) != 1 || strings.Join(runner.calls[0], " ") != "info --format {{.DockerRootDir}}" {
			t.Fatalf("daemon failure issued unexpected commands: %#v", runner.calls)
		}
	})

	t.Run("pinned image absent", func(t *testing.T) {
		runner := &fakeRunner{call: func(_ context.Context, args ...string) ([]byte, error) {
			if strings.Join(args, " ") == "info --format {{.DockerRootDir}}" {
				return []byte("/var/lib/docker"), nil
			}
			if len(args) >= 2 && args[0] == "image" && args[1] == "inspect" {
				return nil, errors.New("No such image")
			}
			return nil, fmt.Errorf("unexpected command: %s", strings.Join(args, " "))
		}}
		owner := &Owner{Runner: runner, Image: ImageRef}
		if _, err := owner.Start(context.Background(), testSandboxID); !errors.Is(err, ErrImageMissing) {
			t.Fatalf("Start error = %v, want ErrImageMissing", err)
		}
		for _, call := range runner.calls {
			if len(call) > 0 && call[0] == "pull" {
				t.Fatalf("Start implicitly pulled image: %#v", runner.calls)
			}
		}
	})
}

func TestAcquireImageReportsSizeAndRetentionForPinnedReuse(t *testing.T) {
	runner := &fakeRunner{call: func(_ context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch joined {
		case "info --format {{.DockerRootDir}}":
			return []byte("/var/lib/docker"), nil
		case "image inspect " + ImageRef:
			return []byte(ImageRef), nil
		case "image inspect --format {{.Size}} " + ImageRef:
			return []byte("1234567"), nil
		default:
			return nil, fmt.Errorf("unexpected command: %s", joined)
		}
	}}
	owner := &Owner{Runner: runner, Image: ImageRef}
	receipt, err := owner.AcquireImage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !receipt.AlreadyPresent || receipt.Acquired || receipt.ImageSizeBytes != 1234567 || receipt.ReusePolicy == "" || receipt.EvictionRule == "" {
		t.Fatalf("retained image receipt is incomplete: %#v", receipt)
	}
}

func TestAttachCompanionRejectsForeignAndEgressCapableRuntime(t *testing.T) {
	for _, tc := range []struct {
		name         string
		companionIDs map[string]string
		networks     []string
		wantErr      error
		wantConnect  bool
	}{
		{name: "foreign Sandbox", companionIDs: map[string]string{labelSandboxOwner: "another-sandbox", labelSandboxRunID: "db:runtime-1", labelSandboxDecl: "true"}, wantErr: ErrForeignObject},
		{name: "undeclared companion", companionIDs: map[string]string{labelSandboxOwner: testSandboxID, labelSandboxRunID: "db:runtime-1", labelSandboxDecl: "false"}, wantErr: ErrCompanionDenied},
		{name: "additional egress network", companionIDs: map[string]string{labelSandboxOwner: testSandboxID, labelSandboxRunID: "db:runtime-1", labelSandboxDecl: "true"}, networks: []string{"bridge"}, wantErr: ErrCompanionDenied},
		{name: "isolated none network", companionIDs: map[string]string{labelSandboxOwner: testSandboxID, labelSandboxRunID: "db:runtime-1", labelSandboxDecl: "true"}, networks: []string{"none"}, wantConnect: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			connected := false
			runner := &fakeRunner{call: func(_ context.Context, args ...string) ([]byte, error) {
				joined := strings.Join(args, " ")
				switch {
				case len(args) >= 2 && args[0] == "network" && args[1] == "inspect":
					return []byte(`[ {"Name":"vrooli-n8n-net-5e33a6f0b1bf4f5d931595ba60d9e025","Driver":"bridge","Internal":true,"Labels":{"com.vrooli.resource":"n8n","com.vrooli.sandbox-id":"` + testSandboxID + `","com.vrooli.runtime-id":"n8n:` + testSandboxID + `","com.vrooli.object-kind":"network"},"Containers":{}} ]`), nil
				case len(args) >= 2 && args[0] == "container" && args[1] == "inspect" && args[len(args)-1] == "vrooli-n8n-5e33a6f0b1bf4f5d931595ba60d9e025":
					return []byte(`[ {"Id":"n8n-container","Config":{"Labels":{"com.vrooli.resource":"n8n","com.vrooli.sandbox-id":"` + testSandboxID + `","com.vrooli.runtime-id":"n8n:` + testSandboxID + `","com.vrooli.object-kind":"container"}},"State":{"Running":true},"NetworkSettings":{"Ports":{"5678/tcp":[{"HostIp":"127.0.0.1","HostPort":"15678"}]},"Networks":{"vrooli-n8n-net-5e33a6f0b1bf4f5d931595ba60d9e025":{"Aliases":["n8n-5e33a6f0b1bf4f5d931595ba60d9e025"]}}}} ]`), nil
				case len(args) > 0 && args[0] == "ps":
					return []byte("companion-container\n"), nil
				case len(args) >= 2 && args[0] == "container" && args[1] == "inspect":
					var networkJSON string
					if len(tc.networks) > 0 {
						networkJSON = `,"` + tc.networks[0] + `":{"Aliases":[]}`
					}
					labels := fmt.Sprintf(`"%s":"%s","%s":"%s","%s":"%s"`, labelSandboxOwner, tc.companionIDs[labelSandboxOwner], labelSandboxRunID, tc.companionIDs[labelSandboxRunID], labelSandboxDecl, tc.companionIDs[labelSandboxDecl])
					return []byte(`[ {"Id":"companion-container","Config":{"Labels":{` + labels + `}},"State":{"Running":true},"NetworkSettings":{"Networks":{` + strings.TrimPrefix(networkJSON, ",") + `}}} ]`), nil
				case len(args) > 0 && args[0] == "network" && args[1] == "connect":
					connected = true
					return nil, nil
				default:
					return nil, fmt.Errorf("unexpected command: %s", joined)
				}
			}}
			owner := &Owner{Runner: runner}
			_, err := owner.AttachCompanion(context.Background(), testSandboxID, runtimeIDFor(testSandboxID), "db:runtime-1")
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("AttachCompanion error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && err != nil {
				t.Fatalf("AttachCompanion error = %v, want success", err)
			}
			if connected != tc.wantConnect {
				t.Fatalf("network connect = %v, want %v", connected, tc.wantConnect)
			}
		})
	}
}

func TestStartCleansPartialOwnedContainerAndNetwork(t *testing.T) {
	containerExists, networkExists, running := false, false, false
	ephemeralCredentialStore, correctUserFolder, correctDatabasePath := false, false, false
	runner := &fakeRunner{call: func(_ context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case joined == "info --format {{.DockerRootDir}}":
			return []byte("/var/lib/docker"), nil
		case len(args) >= 2 && args[0] == "image" && args[1] == "inspect":
			return []byte(ImageRef), nil
		case len(args) >= 2 && args[0] == "network" && args[1] == "inspect":
			if !networkExists {
				return nil, errors.New("No such network")
			}
			return []byte(`[ {"Name":"vrooli-n8n-net-5e33a6f0b1bf4f5d931595ba60d9e025","Driver":"bridge","Internal":true,"Labels":{"com.vrooli.resource":"n8n","com.vrooli.sandbox-id":"` + testSandboxID + `","com.vrooli.runtime-id":"n8n:` + testSandboxID + `","com.vrooli.object-kind":"network"},"Containers":{}} ]`), nil
		case len(args) > 0 && args[0] == "network" && args[1] == "create":
			networkExists = true
			return []byte("network-id"), nil
		case len(args) > 0 && args[0] == "run":
			if !containsArgPair(args, "--env", "N8N_RUNNERS_BROKER_PORT=0") {
				t.Fatal("owner runtime did not reserve an ephemeral task-runner broker port")
			}
			correctUserFolder = containsArgPair(args, "--env", "N8N_USER_FOLDER=/home/node")
			correctDatabasePath = containsArgPair(args, "--env", "DB_SQLITE_DATABASE=/home/node/.n8n/database.sqlite")
			for i := 0; i+1 < len(args); i++ {
				if args[i] == "--tmpfs" && strings.HasPrefix(args[i+1], "/home/node/.n8n:") {
					ephemeralCredentialStore = true
				}
			}
			containerExists, running = true, true
			return []byte("partial create"), errors.New("daemon interrupted after create")
		case len(args) >= 2 && args[0] == "container" && args[1] == "inspect":
			if !containerExists {
				return nil, errors.New("No such container")
			}
			return []byte(`[ {"Id":"n8n-container","Config":{"Labels":{"com.vrooli.resource":"n8n","com.vrooli.sandbox-id":"` + testSandboxID + `","com.vrooli.runtime-id":"n8n:` + testSandboxID + `","com.vrooli.object-kind":"container"}},"State":{"Running":true}} ]`), nil
		case len(args) > 0 && args[0] == "stop":
			running = false
			return nil, nil
		case len(args) > 0 && args[0] == "rm":
			containerExists = false
			return nil, nil
		case len(args) >= 2 && args[0] == "network" && args[1] == "rm":
			networkExists = false
			return nil, nil
		default:
			return nil, fmt.Errorf("unexpected command: %s", joined)
		}
	}}
	owner := &Owner{Runner: runner, Image: ImageRef}
	if _, err := owner.Start(context.Background(), testSandboxID); err == nil {
		t.Fatal("Start unexpectedly succeeded after Docker reported a partial create error")
	}
	if !ephemeralCredentialStore {
		t.Fatal("n8n credential database is not on the owner-managed ephemeral tmpfs")
	}
	if !correctUserFolder {
		t.Fatal("n8n user folder must be the parent of the owner-managed /home/node/.n8n tmpfs")
	}
	if !correctDatabasePath {
		t.Fatal("server and CLI must use the same absolute SQLite database inside the owner-managed tmpfs")
	}
	if containerExists || networkExists || running {
		t.Fatalf("partial owned runtime was not cleaned: container=%v network=%v running=%v", containerExists, networkExists, running)
	}
}

func TestStopIsSafeAndIdempotentWhenRuntimeIsAbsent(t *testing.T) {
	runner := &fakeRunner{call: func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) >= 2 && args[0] == "container" && args[1] == "inspect" {
			return nil, errors.New("No such container")
		}
		if len(args) >= 2 && args[0] == "network" && args[1] == "inspect" {
			return nil, errors.New("No such network")
		}
		return nil, fmt.Errorf("unexpected mutation command: %s", strings.Join(args, " "))
	}}
	owner := &Owner{Runner: runner}
	for i := 0; i < 2; i++ {
		result, err := owner.Stop(context.Background(), testSandboxID, runtimeIDFor(testSandboxID))
		if err != nil || result.Status != "stopped" {
			t.Fatalf("Stop attempt %d = %#v, %v", i+1, result, err)
		}
	}
	for _, call := range runner.calls {
		if len(call) > 0 && (call[0] == "rm" || call[0] == "stop" || (call[0] == "network" && len(call) > 1 && call[1] != "inspect")) {
			t.Fatalf("absent runtime triggered a Docker mutation: %#v", call)
		}
	}
}

func TestStopNeverMutatesForeignContainer(t *testing.T) {
	runner := &fakeRunner{call: func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) >= 2 && args[0] == "container" && args[1] == "inspect" {
			return []byte(`[ {"Id":"foreign","Config":{"Labels":{"com.vrooli.resource":"somebody-else"}},"State":{"Running":true}} ]`), nil
		}
		return nil, fmt.Errorf("unexpected command after foreign inspection: %s", strings.Join(args, " "))
	}}
	owner := &Owner{Runner: runner}
	if _, err := owner.Stop(context.Background(), testSandboxID, runtimeIDFor(testSandboxID)); !errors.Is(err, ErrForeignObject) {
		t.Fatalf("Stop error = %v, want ErrForeignObject", err)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("foreign object caused additional Docker operations: %#v", runner.calls)
	}
}

func TestStopRemovesOnlyOwnedRuntimeAndNetwork(t *testing.T) {
	containerExists, networkExists, running := true, true, true
	runner := &fakeRunner{call: func(_ context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case len(args) >= 2 && args[0] == "container" && args[1] == "inspect":
			if !containerExists {
				return nil, errors.New("No such container")
			}
			status := "false"
			if running {
				status = "true"
			}
			return []byte(`[ {"Id":"owned","Config":{"Labels":{"com.vrooli.resource":"n8n","com.vrooli.sandbox-id":"` + testSandboxID + `","com.vrooli.runtime-id":"n8n:` + testSandboxID + `","com.vrooli.object-kind":"container"}},"State":{"Running":` + status + `}} ]`), nil
		case len(args) > 0 && args[0] == "stop":
			running = false
			return nil, nil
		case len(args) > 0 && args[0] == "rm":
			containerExists = false
			return nil, nil
		case len(args) >= 2 && args[0] == "network" && args[1] == "inspect":
			if !networkExists {
				return nil, errors.New("No such network")
			}
			return []byte(`[ {"Name":"vrooli-n8n-net-5e33a6f0b1bf4f5d931595ba60d9e025","Driver":"bridge","Internal":true,"Labels":{"com.vrooli.resource":"n8n","com.vrooli.sandbox-id":"` + testSandboxID + `","com.vrooli.runtime-id":"n8n:` + testSandboxID + `","com.vrooli.object-kind":"network"},"Containers":{}} ]`), nil
		case len(args) >= 2 && args[0] == "network" && args[1] == "rm":
			networkExists = false
			return nil, nil
		default:
			return nil, fmt.Errorf("unexpected command: %s", joined)
		}
	}}
	owner := &Owner{Runner: runner}
	if _, err := owner.Stop(context.Background(), testSandboxID, runtimeIDFor(testSandboxID)); err != nil {
		t.Fatal(err)
	}
	if containerExists || networkExists || running {
		t.Fatalf("owned runtime not removed: container=%v network=%v running=%v", containerExists, networkExists, running)
	}
}
