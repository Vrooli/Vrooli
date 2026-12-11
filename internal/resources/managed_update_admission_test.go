package resources

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/capacity"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

func TestManagedUpdateAdmissionReplayDoesNotNeedCurrentSourceOrAuthority(t *testing.T) {
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", filepath.Join(t.TempDir(), "state"))
	u := updateTestInitial(t)
	store, err := newManagedUpdateStore(u.Resource)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Create(context.Background(), u, false); err != nil {
		t.Fatal(err)
	}
	c := NewController(t.TempDir(), t.TempDir())
	opts := ManagedServiceUpdateAdmission{RequestID: u.RequestID, ExpectedVersion: u.Target.Artifact.Version, ExpectedSHA256: u.Target.Artifact.SHA256}
	replayed, reused, err := c.AdmitManagedServiceUpdate(context.Background(), u.Resource, opts)
	if err != nil || !reused || replayed.ID != u.ID || replayed.Revision != u.Revision || replayed.Candidate.Intent != nil {
		t.Fatalf("replay changed or redispatched an admitted operation: %+v %t %v", replayed, reused, err)
	}
	opts.ExpectedSHA256 = updateTestDigest("different-release")
	if _, _, err := c.AdmitManagedServiceUpdate(context.Background(), u.Resource, opts); !errors.Is(err, ErrManagedUpdateConflict) {
		t.Fatalf("request reused for a different release: %v", err)
	}
	current, err := LookupManagedServiceUpdate(u.Resource, u.RequestID)
	if err != nil || current.Revision != u.Revision || current.Phase != UpdatePrepared {
		t.Fatalf("rejected replay changed checkpoint: %+v %v", current, err)
	}
}

func TestManagedUpdateAdmissionCapacityBudgetCannotChange(t *testing.T) {
	u := updateTestInitial(t)
	budget := managedUpdateCapacityBudget(u)
	budget.LedgerPath = capacity.LedgerReference(filepath.Join(t.TempDir(), "capacity.db"))
	u.Capacity = &budget
	s := updateTestStore(t, u)
	if _, _, err := s.Create(context.Background(), u, false); err != nil {
		t.Fatal(err)
	}
	changed := updateTestClone(t, u)
	changed.Capacity = nil
	if _, _, err := s.Create(context.Background(), changed, false); !errors.Is(err, ErrManagedUpdateConflict) {
		t.Fatalf("admission replay removed required capacity budget: %v", err)
	}
	for _, change := range []func(*ManagedUpdateCapacityBudget){func(b *ManagedUpdateCapacityBudget) { b.OwnerID = "foreign" }, func(b *ManagedUpdateCapacityBudget) { b.InstanceID = "foreign" }, func(b *ManagedUpdateCapacityBudget) { b.AmountBytes-- }} {
		changed = updateTestClone(t, u)
		change(changed.Capacity)
		if err := changed.Validate(); err == nil {
			t.Fatal("checkpoint accepted mismatched operation capacity budget")
		}
	}
}

func TestManagedUpdateAdmissionRejectsComposedTreeBeforeEffects(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", filepath.Join(t.TempDir(), "state"))
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	for _, tc := range []struct {
		name       string
		bounded    bool
		wantDigest string
		wantError  string
	}{
		{name: "bounded exact composed tree", bounded: true, wantError: "entry executable and whole-tree digest"},
		{name: "unbounded composed step", bounded: false, wantError: "capacity limits require positive"},
		{name: "changed requested tree digest", bounded: true, wantDigest: updateTestDigest("different-tree"), wantError: "entry executable and whole-tree digest"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			name := "composed-update-gate-fixture"
			digest := updateTestDigest("composed-tree")
			m := managedServiceTestManifest(digest)
			m.Name = name
			m.ManagedService.ProviderPolicy.AllowedModes = []resourcedeployment.ProviderMode{resourcedeployment.ProviderManagedPrivate}
			m.ManagedService.ProviderPolicy.ExternalAccessCapabilities = nil
			m.ManagedService.Artifact.Path = "runtime"
			m.ManagedService.Artifact.Layout = "dir"
			m.ManagedService.Artifact.EntryPath = "bin/service"
			m.ManagedService.UpdatePolicy = &resourcedeployment.ServiceUpdatePolicy{Strategy: resourcedeployment.UpdateStrategyRollingStateless, CandidatePort: "http"}
			m.ManagedService.Arguments = []string{"--port=${RESOURCE_PORT_HTTP}"}
			step := binaryfetch.ComposeStep{Role: "runtime", Kind: "url", Dest: "runtime", URL: server.URL + "/runtime.tar.gz", SHA256: digest, Archive: "tar.gz", DownloadBytes: 1 << 20, MaxExpandedBytes: 4 << 20, MaxEntries: 100}
			if !tc.bounded {
				step.MaxEntries = 0
			}
			m.ManagedService.Acquisition = &binaryfetch.Acquisition{Kind: "composed", Targets: []binaryfetch.AcquisitionTarget{{
				Kind: "composed", Layout: "dir", ArtifactSHA256: digest, Compose: []binaryfetch.ComposeStep{step},
			}}}
			m.Ports = []ResourcePort{{Name: "http", Host: 18080, Container: 18080}}
			m.HealthChecks[0] = ResourceHealthCheck{Type: manifestpkg.HealthCheckHTTP, Kind: manifestpkg.HealthCheckReadiness, Target: "http://127.0.0.1:${RESOURCE_PORT_HTTP}/ready", ExpectedStatus: []int{200}, IntervalSeconds: 10, TimeoutSeconds: 10}
			writeResourceManifest(t, root, name, m)

			wantDigest := digest
			if tc.wantDigest != "" {
				wantDigest = tc.wantDigest
			}
			c := NewController(root, filepath.Join(root, "home"))
			_, _, err := c.AdmitManagedServiceUpdate(context.Background(), name, ManagedServiceUpdateAdmission{
				RequestID: "composed-update-request", ExpectedVersion: "1.0.0", ExpectedSHA256: wantDigest,
			})
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("update admission did not fail at the expected composed boundary %q: %v", tc.wantError, err)
			}
			if got := requests.Load(); got != 0 {
				t.Fatalf("unsupported update reached the composed archive source %d times", got)
			}
			store, err := newManagedUpdateStore(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.Lookup("composed-update-request"); !errors.Is(err, ErrManagedUpdateNotFound) {
				t.Fatalf("unsupported composed update wrote a durable operation: %v", err)
			}
			if m.ManagedService.Acquisition.Kind != "composed" {
				t.Fatal("fixture did not exercise the composed manifest path")
			}
		})
	}
}
