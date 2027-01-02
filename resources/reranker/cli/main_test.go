package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/packages/capacity/activityedge"
	"github.com/vrooli/vrooli/packages/capacity/companion"
)

func TestResourceManifestDeclaresAuditedResidencyAndThreadBudgets(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "resource.json"))
	if err != nil {
		t.Fatalf("read resource manifest: %v", err)
	}
	var manifest struct {
		ManagedService struct {
			Arguments   []string          `json:"arguments"`
			Environment map[string]string `json:"environment"`
		} `json:"managed_service"`
		Requirements struct {
			RAMMB    int `json:"ram_mb"`
			CPUCores int `json:"cpu_cores"`
		} `json:"requirements"`
		Acceleration struct {
			Claim struct {
				IdleGraceSeconds     int `json:"idle_grace_seconds"`
				IdleUnloadTTLSeconds int `json:"idle_unload_ttl_seconds"`
				Profile              struct {
					Steps []struct {
						Label              string `json:"label"`
						DefaultAmountBytes int64  `json:"default_amount_bytes"`
					} `json:"steps"`
				} `json:"profile"`
			} `json:"claim"`
		} `json:"acceleration"`
		Ports []struct {
			Name string `json:"name"`
			Host int    `json:"host"`
		} `json:"ports"`
		Companions []struct {
			Name string `json:"name"`
		} `json:"companions"`
	}
	if err := json.Unmarshal(body, &manifest); err != nil {
		t.Fatalf("decode resource manifest: %v", err)
	}
	if manifest.Requirements.RAMMB != 3072 || manifest.Requirements.CPUCores != 2 {
		t.Fatalf("host budget = %d MiB/%d cores, want audited 3072 MiB/2 cores", manifest.Requirements.RAMMB, manifest.Requirements.CPUCores)
	}
	if manifest.ManagedService.Environment["RERANKER_TOKENIZATION_WORKERS"] != "4" || manifest.ManagedService.Environment["RAYON_NUM_THREADS"] != "4" || manifest.ManagedService.Environment["RERANKER_MAX_CONCURRENT_REQUESTS"] != "2" {
		t.Fatalf("reranker worker limits = %v, want tokenizer/Rayon 4 and concurrency 2", manifest.ManagedService.Environment)
	}
	edge, err := activityedge.ForResource(appName)
	if err != nil || edge.MaxConcurrentWork != 2 {
		t.Fatalf("expected a two-client HTTP budget: %v", err)
	}
	// TEI v1.7.4 enqueues pairs and scheduler commands on the same
	// bounded queue. Setting it to two caused even a two-document query
	// to abort the process at core/src/queue.rs:87 with Full(..).
	argNumber := func(key string) int {
		for _, arg := range manifest.ManagedService.Arguments {
			if v, ok := strings.CutPrefix(arg, key+"="); ok {
				n, err := strconv.Atoi(v)
				if err != nil {
					t.Fatal(err)
				}
				return n
			}
		}
		return 0
	}
	pairs, queue := argNumber("--max-client-batch-size"), argNumber("--max-concurrent-requests")
	if pairs != 32 || queue < 2*pairs*edge.MaxConcurrentWork {
		t.Fatalf("TEI queue %d lacks room for %d concurrent %d-document requests and scheduling", queue, edge.MaxConcurrentWork, pairs)
	}
	joinedArgs := strings.Join(manifest.ManagedService.Arguments, " ")
	if !strings.Contains(joinedArgs, "--max-batch-requests=${RERANKER_MAX_CONCURRENT_REQUESTS}") {
		t.Fatalf("TEI arguments do not apply the declared concurrency budget: %v", manifest.ManagedService.Arguments)
	}
	if got := manifest.Acceleration.Claim; got.IdleGraceSeconds != 900 || got.IdleUnloadTTLSeconds != 900 {
		t.Fatalf("resource claim idle policy = grace %ds/unload %ds, want shared capacity policy", got.IdleGraceSeconds, got.IdleUnloadTTLSeconds)
	}
	steps := manifest.Acceleration.Claim.Profile.Steps
	if len(steps) != 2 || steps[0].Label != "gpu" || steps[1].Label != "unloaded" || steps[1].DefaultAmountBytes != 0 {
		t.Fatalf("capacity profile = %+v, want GPU and zero-byte unloaded steps (CPU target is unsupported)", steps)
	}
	for _, c := range manifest.Companions {
		if c.Name == "capacity-sync" {
			t.Fatal("the private edge owns renewal; a second companion can race worker unload")
		}
	}
	for _, port := range manifest.Ports {
		if port.Name == "upstream" {
			if port.Host != 0 {
				t.Fatalf("backend host port = %d, want unpublished backend behind the activity edge", port.Host)
			}
			return
		}
	}
	t.Fatal("resource manifest has no private upstream port")
}

func TestCapacityStepsUseSupportedUnloadLifecycleAction(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("RESOURCE_ROOT", root)
	command := companion.ResidentCapacityCommands(appName).Subcommands[0]
	if err := command.Run([]string{"--to", "unloaded", "--dry-run"}); err != nil {
		t.Fatal(err)
	}
	if err := command.Run([]string{"--to", "cpu", "--dry-run"}); !errors.Is(err, companion.ErrUnknownStep) {
		t.Fatalf("unsupported CPU step accepted: %v", err)
	}
}

func TestNewAppConfiguresResourceApp(t *testing.T) {
	app, err := newApp()
	if err != nil {
		t.Fatalf("newApp() error = %v", err)
	}
	if app == nil {
		t.Fatal("newApp() returned nil app")
	}
	if app.CLI == nil {
		t.Fatal("newApp() returned nil CLI")
	}
	if app.StaleChecker == nil {
		t.Fatal("newApp() returned nil stale checker")
	}
	if app.StaleChecker.SourceContextPath != ".." {
		t.Fatalf("SourceContextPath = %q, want %q", app.StaleChecker.SourceContextPath, "..")
	}
	if app.StaleChecker.ManifestSourcePath != "resource.json" {
		t.Fatalf("ManifestSourcePath = %q, want %q", app.StaleChecker.ManifestSourcePath, "resource.json")
	}
	if len(app.StaleChecker.FreshnessInputs) < 3 {
		t.Fatalf("FreshnessInputs len = %d, want at least the 3 required inputs", len(app.StaleChecker.FreshnessInputs))
	}
	if got, want := app.StaleChecker.FreshnessInputs[0], "cli/**"; got != want {
		t.Fatalf("FreshnessInputs[0] = %q, want %q", got, want)
	}
	if got, want := app.StaleChecker.FreshnessInputs[1], "resource.json"; got != want {
		t.Fatalf("FreshnessInputs[1] = %q, want %q", got, want)
	}
	if got, want := app.StaleChecker.FreshnessInputs[2], "../../packages/cli-core"; got != want {
		t.Fatalf("FreshnessInputs[2] = %q, want %q", got, want)
	}
}
