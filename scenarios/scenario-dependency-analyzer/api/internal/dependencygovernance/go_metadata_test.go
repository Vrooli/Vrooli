package dependencygovernance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/packages/capacity"
	governancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-dependency-analyzer/v1/dependency_governance"
	"github.com/vrooli/vrooli/internal/gomodreconcile"
)

const metadataPackage = "github.com/vrooli/vrooli/packages/metadata-fixture"

func goMetadataFixture(t *testing.T) (string, string) {
	t.Helper()
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	fixture.WriteScenarioStub(t, "demo")
	writeRegistry(t, fixture.Root, `{"records":[]}`)
	for name, body := range map[string]string{
		"go.mod":                            "module github.com/vrooli/vrooli\n\ngo 1.25.0\n",
		"packages/metadata-fixture/go.mod":  "module " + metadataPackage + "\n\ngo 1.25.0\n",
		"packages/metadata-fixture/main.go": "package fixture\nimport \"strings\"\nvar V = strings.TrimSpace(\" v \")\n",
		"scenarios/demo/api/go.mod":         "module demo/api\n\ngo 1.25.0\n",
		"scenarios/demo/api/main.go":        "package main\nimport \"" + metadataPackage + "\"\nfunc main(){println(fixture.V)}\n",
	} {
		filename := filepath.Join(fixture.Root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return fixture.Root, filepath.Join(fixture.Root, "scenarios", "demo", "api")
}

type metadataWitnessBroker struct {
	lease   *metadataWitnessLease
	request capacity.DiskJobRequest
}

func (b *metadataWitnessBroker) ReserveDiskJob(_ context.Context, req capacity.DiskJobRequest) (capacity.DiskJobLease, error) {
	b.request = req
	p := req.Paths[0]
	b.lease.receipt.Paths = []capacity.DiskJobPathReceipt{{Path: p.Path, Role: p.Role, PeakBytes: p.PeakBytes, FilesystemID: "fixture"}}
	b.lease.receipt.Filesystems = []capacity.DiskJobFilesystem{{FilesystemID: "fixture", AvailableBytes: 10 << 30, PeakBytes: p.PeakBytes, FloorBytes: 8 << 30}}
	return b.lease, nil
}

type metadataWitnessLease struct {
	testDiskJobLease
	free     int64
	extended int
}

func (l *metadataWitnessLease) Observe(context.Context) (capacity.DiskJobHeadroom, error) {
	return capacity.DiskJobHeadroom{Status: "active", Filesystems: []capacity.DiskJobHeadroomFilesystem{
		{FilesystemID: "fixture", CurrentFreeBytes: l.free, CurrentJobPeakBytes: l.receipt.Paths[0].PeakBytes, FloorBytes: 8 << 30, SafeAdditionalPeakBytes: 1 << 30},
	}}, nil
}
func (l *metadataWitnessLease) Extend(_ context.Context, p []capacity.DiskJobPath) (capacity.DiskJobReceipt, error) {
	l.extended++
	if p[0].PeakBytes > capacity.DiskJobMetadataMaxPeakBytes {
		return l.receipt, capacity.ErrDiskAdmissionDenied
	}
	return l.receipt, fmt.Errorf("unexpected fixture extension")
}

func TestFirstPartyGoMetadataApplyUsesFixedManifestBoundAndHonestFloor(t *testing.T) {
	for _, low := range []bool{false, true} {
		t.Run(fmt.Sprintf("low_headroom_%t", low), func(t *testing.T) {
			repo, surface := goMetadataFixture(t)
			ctx := context.Background()
			manifest := filepath.Join(surface, "go.mod")
			before, err := os.ReadFile(manifest)
			if err != nil {
				t.Fatal(err)
			}
			lease := &metadataWitnessLease{testDiskJobLease: testDiskJobLease{receipt: capacity.DiskJobReceipt{ID: "fixture", Status: "active"}}, free: (10 << 30) - (50 << 20)}
			if low {
				lease.free = 8 << 30
			}
			broker := &metadataWitnessBroker{lease: lease}
			h := &connectHandler{scenariosDir: func() string { return filepath.Join(repo, "scenarios") }, diskBroker: broker}
			request := &governancev1.InstallDependencyRequest{Scenario: "demo", Surface: "api", Ecosystem: "go", PackageName: metadataPackage, Version: "v0.0.0", LockOnly: true}
			preview, err := h.InstallDependency(ctx, connect.NewRequest(request))
			if err != nil || preview.Msg.GetBlocked() || !strings.Contains(preview.Msg.GetCommand(), "publish locally replaced") || len(broker.request.Paths) != 0 {
				t.Fatalf("preview=%v err=%v", preview, err)
			}
			request.Apply = true
			result, err := h.InstallDependency(ctx, connect.NewRequest(request))
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(manifest)
			if err != nil {
				t.Fatal(err)
			}
			if broker.request.Class != capacity.DiskJobClassMetadata || len(broker.request.Paths) != 1 || broker.request.Paths[0].Path != surface {
				t.Fatalf("reservation: %+v", broker.request)
			}
			if lease.extended != 0 {
				t.Fatal("bounded write was treated as filesystem growth")
			}
			if low {
				if result.Msg.GetSourceUpdated() || !bytes.Equal(before, got) || lease.receipt.Status != "active" {
					t.Fatalf("unsafe published result %v", result.Msg)
				}
				return
			}
			if !result.Msg.GetSourceUpdated() || result.Msg.GetInstalled() || lease.receipt.Status != "completed" || !lease.receipt.CleanupVerified || bytes.Equal(before, got) {
				t.Fatalf("apply=%v lease=%v", result.Msg, lease.receipt)
			}
			if err := observeAndExtendDiskJob(ctx, lease); !errors.Is(err, capacity.ErrDiskAdmissionDenied) {
				t.Fatalf("old observation did not reproduce rejection: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(surface, "go.sum")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("sum changed: %v", err)
			}
			topo, err := gomodreconcile.LoadTopology(repo)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := gomodreconcile.Plan(ctx, manifest, topo)
			if err != nil || len(plan) != 0 {
				t.Fatalf("remaining plan %v err %v", plan, err)
			}
			cmd := exec.Command("go", "mod", "tidy", "-diff")
			cmd.Dir = surface
			cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("tidy drift %v %s", err, out)
			}
		})
	}
}
