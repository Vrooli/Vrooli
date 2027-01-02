package n8n

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestSyntheticPostgresRefusesMissingPinnedImageWithoutPull(t *testing.T) {
	imageInspected := false
	runner := &fakeRunner{call: func(_ context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case joined == "info --format {{.DockerRootDir}}":
			return []byte("/var/lib/docker"), nil
		case len(args) == 3 && args[0] == "image" && args[1] == "inspect":
			if args[2] != SyntheticPostgresImage {
				t.Fatalf("unexpected image reference: %v", args)
			}
			imageInspected = true
			return nil, errors.New("No such image")
		default:
			return nil, fmt.Errorf("unexpected Docker command: %s", joined)
		}
	}}
	owner := &Owner{Runner: runner, Image: ImageRef}
	if _, err := owner.StartSyntheticPostgres(context.Background(), testSandboxID, SyntheticPostgresName, SyntheticPostgresVersion, SyntheticPostgresDB); err == nil || !strings.Contains(err.Error(), "image is not installed") {
		t.Fatalf("missing pinned Postgres image error = %v", err)
	}
	if !imageInspected {
		t.Fatal("did not verify the pinned Postgres image")
	}
	for _, args := range runner.calls {
		if len(args) > 0 && args[0] == "pull" {
			t.Fatalf("companion start pulled an image: %#v", runner.calls)
		}
		if len(args) > 0 && args[0] == "run" {
			t.Fatalf("companion started without its pinned image: %#v", runner.calls)
		}
	}
}

func TestSyntheticPostgresRejectsCallerChosenImageProfileBeforeDocker(t *testing.T) {
	runner := &fakeRunner{}
	owner := &Owner{Runner: runner}
	if _, err := owner.StartSyntheticPostgres(context.Background(), testSandboxID, "pg", "latest", "client-db"); err == nil {
		t.Fatal("accepted caller-selected Postgres profile")
	}
	if len(runner.calls) != 0 {
		t.Fatalf("invalid profile reached Docker: %#v", runner.calls)
	}
}

func TestSyntheticPostgresRequiresOnlyTmpfsForWritableState(t *testing.T) {
	var inspect containerInspect
	inspect.Mounts = []struct {
		Type        string `json:"Type"`
		Destination string `json:"Destination"`
	}{{Type: "tmpfs", Destination: "/var/lib/postgresql/data"}, {Type: "tmpfs", Destination: "/var/run/postgresql"}, {Type: "tmpfs", Destination: "/tmp"}}
	if err := verifySyntheticPostgresTmpfs(inspect); err != nil {
		t.Fatalf("valid tmpfs mounts rejected: %v", err)
	}
	inspect.Mounts[0].Type = "volume"
	if err := verifySyntheticPostgresTmpfs(inspect); err == nil {
		t.Fatal("image-declared disk volume was accepted as ephemeral tmpfs")
	}
}

func TestSyntheticPostgresCreatesNoneNetworkContainerThenOwnerAttachesIt(t *testing.T) {
	created, running, attached := false, false, false
	_, taskNetwork := objectNames(testSandboxID)
	runner := &fakeRunner{}
	runner.call = func(_ context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case joined == "info --format {{.DockerRootDir}}":
			return []byte("/var/lib/docker"), nil
		case joined == "image inspect "+SyntheticPostgresImage:
			return []byte(SyntheticPostgresImage), nil
		case len(args) == 3 && args[0] == "container" && args[1] == "inspect":
			if args[2] == postgresContainerName(testSandboxID) {
				if !created {
					return nil, errors.New("No such container")
				}
				return syntheticPostgresInspect(testSandboxID, created, running, attached), nil
			}
			if args[2] == func() string { name, _ := objectNames(testSandboxID); return name }() {
				return syntheticN8nInspect(testSandboxID), nil
			}
			if args[2] == "postgres-container" && created {
				return syntheticPostgresInspect(testSandboxID, created, running, attached), nil
			}
		case len(args) >= 2 && args[0] == "run":
			if !containsArgPair(args, "--network", "none") {
				t.Fatalf("Postgres container not created network=none: %#v", args)
			}
			for _, forbidden := range []string{"--publish", "--volume", "-v", "--network-alias"} {
				if containsArg(args, forbidden) {
					t.Fatalf("unexpected egress/persistence option %q: %#v", forbidden, args)
				}
			}
			if !containsArg(args, "--read-only") || !containsArgPair(args, "--cap-drop", "ALL") || !containsArg(args, "--security-opt") {
				t.Fatalf("Postgres container missing hardening flags: %#v", args)
			}
			if args[len(args)-1] != SyntheticPostgresImage {
				t.Fatalf("caller-selected Postgres image: %#v", args)
			}
			created, running = true, true
			return []byte("postgres-container"), nil
		case len(args) > 0 && args[0] == "exec":
			if strings.Join(args[1:], " ") != "postgres-container pg_isready -U synthetic -d workflow" {
				t.Fatalf("unexpected fixed readiness command: %#v", args)
			}
			return []byte("accepting connections"), nil
		case len(args) >= 2 && args[0] == "network" && args[1] == "inspect":
			return []byte(`[ {"Name":"` + taskNetwork + `","Driver":"bridge","Internal":true,"Labels":{"com.vrooli.resource":"n8n","com.vrooli.sandbox-id":"` + testSandboxID + `","com.vrooli.runtime-id":"n8n:` + testSandboxID + `","com.vrooli.object-kind":"network"},"Containers":{}} ]`), nil
		case len(args) > 0 && args[0] == "ps":
			return []byte("postgres-container\n"), nil
		case len(args) >= 2 && args[0] == "network" && args[1] == "connect":
			attached = true
			return nil, nil
		case len(args) >= 2 && args[0] == "network" && args[1] == "disconnect":
			attached = false
			return nil, nil
		case len(args) >= 2 && args[0] == "stop":
			running = false
			return nil, nil
		case len(args) >= 2 && args[0] == "rm":
			created, running, attached = false, false, false
			return nil, nil
		default:
			return nil, fmt.Errorf("unexpected Docker command: %s", joined)
		}
		return nil, fmt.Errorf("unexpected Docker command: %s", joined)
	}
	owner := &Owner{Runner: runner, Image: ImageRef}
	receipt, err := owner.StartSyntheticPostgres(context.Background(), testSandboxID, SyntheticPostgresName, SyntheticPostgresVersion, SyntheticPostgresDB)
	if err != nil {
		t.Fatal(err)
	}
	if !receipt.NoEgressVerified || receipt.Status != "attached" || receipt.CompanionRuntimeID != postgresRuntimeIDFor(testSandboxID) || !attached {
		t.Fatalf("unexpected owner receipt or attach state: %+v attached=%t", receipt, attached)
	}
	container, found, err := owner.inspectContainer(context.Background(), postgresContainerName(testSandboxID))
	if err != nil || !found {
		t.Fatalf("inspect after start: found=%t err=%v", found, err)
	}
	if err := verifyNoEgressExceptTask(container, taskNetwork); err != nil {
		t.Fatalf("Postgres output did not retain only none and the owned task network: %v", err)
	}
	if err := owner.StopSyntheticPostgres(context.Background(), testSandboxID, receipt.CompanionRuntimeID); err != nil {
		t.Fatalf("stop owned companion: %v", err)
	}
	if created || running || attached {
		t.Fatalf("stop did not remove only the companion: created=%t running=%t attached=%t", created, running, attached)
	}
	if err := owner.StopSyntheticPostgres(context.Background(), testSandboxID, receipt.CompanionRuntimeID); err != nil {
		t.Fatalf("idempotent stop: %v", err)
	}
	var removedAnonymousVolumes bool
	for _, args := range runner.calls {
		if len(args) >= 3 && args[0] == "rm" && args[1] == "--volumes" && args[2] == "postgres-container" {
			removedAnonymousVolumes = true
		}
	}
	if !removedAnonymousVolumes {
		t.Fatalf("stop did not clean the matching image-declared anonymous volume: %#v", runner.calls)
	}
	if len(runner.calls) == 0 {
		t.Fatal("owner performed no Docker operations")
	}
}

func syntheticPostgresInspect(sandboxID string, created, running, attached bool) []byte {
	if !created {
		return []byte("[]")
	}
	networks := `"none":{"Aliases":[]}`
	_, taskNetwork := objectNames(sandboxID)
	if attached {
		networks += `,"` + taskNetwork + `":{"Aliases":["` + companionAlias(sandboxID, postgresRuntimeIDFor(sandboxID)) + `"]}`
	}
	return []byte(`[ {"Id":"postgres-container","Config":{"Labels":{"com.vrooli.resource-companion":"n8n-postgres","com.vrooli.workspace-sandbox.sandbox-id":"` + sandboxID + `","com.vrooli.workspace-sandbox.runtime-id":"` + postgresRuntimeIDFor(sandboxID) + `","com.vrooli.workspace-sandbox.companion-declared":"true"}},"State":{"Running":` + fmt.Sprint(running) + `},"Mounts":[{"Type":"tmpfs","Destination":"/var/lib/postgresql/data"},{"Type":"tmpfs","Destination":"/var/run/postgresql"},{"Type":"tmpfs","Destination":"/tmp"}],"NetworkSettings":{"Networks":{` + networks + `}}} ]`)
}

func syntheticN8nInspect(sandboxID string) []byte {
	_, taskNetwork := objectNames(sandboxID)
	return []byte(`[ {"Id":"n8n-container","Config":{"Image":"` + ImageRef + `","Labels":{"com.vrooli.resource":"n8n","com.vrooli.sandbox-id":"` + sandboxID + `","com.vrooli.runtime-id":"n8n:` + sandboxID + `","com.vrooli.object-kind":"container"}},"State":{"Running":true},"NetworkSettings":{"Ports":{"5678/tcp":[{"HostIp":"127.0.0.1","HostPort":"15678"}]},"Networks":{"` + taskNetwork + `":{"Aliases":["` + n8nAlias(sandboxID) + `"]}}}} ]`)
}

func containsArg(args []string, wanted string) bool {
	for _, arg := range args {
		if arg == wanted {
			return true
		}
	}
	return false
}

func containsArgPair(args []string, flag, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == value {
			return true
		}
	}
	return false
}

func TestSyntheticPostgresStopRejectsForeignRuntimeBeforeDocker(t *testing.T) {
	runner := &fakeRunner{}
	owner := &Owner{Runner: runner}
	if err := owner.StopSyntheticPostgres(context.Background(), testSandboxID, "sandbox.postgres:foreign"); !errors.Is(err, ErrForeignObject) {
		t.Fatalf("stop error = %v, want foreign object", err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("foreign runtime ID reached Docker: %#v", runner.calls)
	}
}
