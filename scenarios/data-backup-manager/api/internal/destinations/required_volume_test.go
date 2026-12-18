package destinations_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/destinations"
	"data-backup-manager/internal/destinations/mocks"
	"data-backup-manager/internal/sysmounts"
	enginemocks "data-backup-manager/internal/testutil/mocks"
)

func TestLoadRequiredVolumeUUID(t *testing.T) {
	t.Setenv(destinations.RequiredVolumeUUIDEnv, "")
	root := t.TempDir()
	if uuid, err := destinations.LoadRequiredVolumeUUID(root); err != nil || uuid != "" {
		t.Fatalf("unset policy = %q, %v", uuid, err)
	}
	t.Setenv(destinations.RequiredVolumeUUIDEnv, "aBc-123")
	if uuid, err := destinations.LoadRequiredVolumeUUID(root); err != nil || uuid != "aBc-123" {
		t.Fatalf("environment policy = %q, %v", uuid, err)
	}
	path := filepath.Join(root, destinations.RequiredVolumeUUIDFile)
	if err := os.WriteFile(path, []byte("ABC-123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if uuid, err := destinations.LoadRequiredVolumeUUID(root); err != nil || uuid != "ABC-123" {
		t.Fatalf("durable policy = %q, %v", uuid, err)
	}
	t.Setenv(destinations.RequiredVolumeUUIDEnv, "different")
	if _, err := destinations.LoadRequiredVolumeUUID(root); err == nil {
		t.Fatal("conflicting durable and environment policies were accepted")
	}
	t.Setenv(destinations.RequiredVolumeUUIDEnv, "")
	override := t.TempDir()
	if uuid, err := destinations.LoadRequiredVolumeUUID(root, override); err != nil || uuid != "ABC-123" {
		t.Fatalf("empty scenario override hid the host policy: %q, %v", uuid, err)
	}
	if err := os.WriteFile(filepath.Join(override, destinations.RequiredVolumeUUIDFile), []byte("DEF-456\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := destinations.LoadRequiredVolumeUUID(root, override); err == nil {
		t.Fatal("conflicting scenario config override replaced the host policy")
	}
	for _, content := range []string{"\n", "ABC-123\nDEF-456\n", "/media/external\n"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := destinations.LoadRequiredVolumeUUID(root); err == nil {
			t.Fatalf("malformed file %q disabled the policy", content)
		}
	}
}

type requiredVolumeFixture struct {
	mutableDestinationProbe
	foreignPath string
	writeProbes []string
}

func (f *requiredVolumeFixture) Inspect(_ context.Context, path string) (destinationreadiness.Inspection, error) {
	result := f.inspection
	if f.foreignPath != "" && (path == f.foreignPath || strings.HasPrefix(path, f.foreignPath+string(filepath.Separator))) {
		result.Identity.UUID = "wrong-volume"
		result.Identity.Mountpoint = f.foreignPath
	}
	return result, nil
}

func (f *requiredVolumeFixture) WriteProbe(ctx context.Context, path string) (destinationreadiness.WriteProbeResult, error) {
	f.writeProbes = append(f.writeProbes, path)
	return f.mutableDestinationProbe.WriteProbe(ctx, path)
}

func makeRequiredVolumeFixture(t *testing.T) *requiredVolumeFixture {
	t.Helper()
	mount, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &requiredVolumeFixture{mutableDestinationProbe: mutableDestinationProbe{inspection: destinationreadiness.Inspection{
		Identity:       destinationreadiness.DeviceIdentity{UUID: "external-123", DevicePath: "/dev/test", Mountpoint: mount, Filesystem: "ext4"},
		Mounted:        true,
		LocationExists: true, LocationIsDirectory: true,
		FilesystemState: sysmounts.FilesystemStateClean,
	}}}
}

func TestRequiredVolumeRejectsWrongCreatePathsBeforeProvisioning(t *testing.T) {
	ctx := context.Background()
	volume := makeRequiredVolumeFixture(t)
	mount := volume.inspection.Identity.Mountpoint
	bundle := mocks.NewFakeBundleWriter()
	kopia := &enginemocks.FakeKopiaEngine{}
	repo := mocks.NewFakeRepository()
	policy := destinations.NewRequiredVolumePolicy("external-123", volume)
	svc := destinations.NewService(repo, kopia, bundle, t.TempDir(),
		destinations.WithReadinessGate(volume), testVolumeLeaseOption(), destinations.WithRequiredVolumePolicy(policy))

	if _, err := svc.CreateDestination(ctx, destinations.CreateInput{Name: "local", Backend: destinations.BackendFilesystem, Location: t.TempDir(), AcknowledgeReadinessFailure: true}); err == nil {
		t.Error("created a destination outside the required mount")
	}
	if _, err := svc.CreateDestination(ctx, destinations.CreateInput{Name: "remote", Backend: destinations.BackendS3, Location: "s3://bucket"}); err == nil {
		t.Error("created a remote destination while an external volume was required")
	}
	volume.foreignPath = filepath.Join(mount, "wrong", "repositories")
	if _, err := svc.CreateDestination(ctx, destinations.CreateInput{Name: "nested", Backend: destinations.BackendFilesystem, Location: filepath.Dir(volume.foreignPath)}); err == nil {
		t.Error("created a repository on a different mount nested inside its bundle")
	}
	link := filepath.Join(mount, "link")
	if err := os.Symlink(filepath.Join(t.TempDir(), "missing"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateDestination(ctx, destinations.CreateInput{Name: "link", Backend: destinations.BackendFilesystem, Location: filepath.Join(link, "bundle")}); err == nil {
		t.Error("created a bundle beneath a dangling symlink")
	}
	if len(kopia.Calls) != 0 || len(bundle.Prepared) != 0 {
		t.Fatalf("rejected destinations reached provisioning: kopia=%v prepare=%v", kopia.Calls, bundle.Prepared)
	}

	want := filepath.Join(mount, "permitted")
	d, err := svc.CreateDestination(ctx, destinations.CreateInput{Name: "permitted", Backend: destinations.BackendFilesystem, Location: want})
	if err != nil {
		t.Fatal(err)
	}
	if d.Location != want || d.DeviceIdentity == nil || d.DeviceIdentity.UUID != "external-123" || d.RelativePath != "permitted" {
		t.Fatalf("provisioned destination lost its external identity: %+v", d)
	}
}

func TestRequiredVolumeBlocksWritesBeforeCallback(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name     string
		bound    bool
		editLive func(*requiredVolumeFixture)
	}{
		{name: "legacy local path"},
		{name: "unmounted", bound: true, editLive: func(v *requiredVolumeFixture) { v.inspection.Mounted = false }},
		{name: "replacement device", bound: true, editLive: func(v *requiredVolumeFixture) { v.inspection.Identity.UUID = "wrong-volume" }},
		{name: "serial without live UUID", bound: true, editLive: func(v *requiredVolumeFixture) { v.inspection.Identity.UUID = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			volume := makeRequiredVolumeFixture(t)
			volume.inspection.Identity.Serial = "fixture"
			d := destinations.Destination{ID: "d1", Name: "baseline-safety", BackendKind: destinations.BackendFilesystem,
				Location: filepath.Join(t.TempDir(), "host-backups"), RelativePath: "safety"}
			if tc.bound {
				identity := volume.inspection.Identity
				d.DeviceIdentity = &identity
				tc.editLive(volume)
			}
			repo := mocks.NewFakeRepository()
			if _, err := repo.Create(ctx, d); err != nil {
				t.Fatal(err)
			}
			kopia := &enginemocks.FakeKopiaEngine{}
			svc := destinations.NewService(repo, kopia, mocks.NewFakeBundleWriter(), t.TempDir(),
				destinations.WithReadinessGate(volume), testVolumeLeaseOption(),
				destinations.WithRequiredVolumePolicy(destinations.NewRequiredVolumePolicy("external-123", volume)))
			if err := svc.WithResolvedDestinationForWrite(ctx, d.ID, func(destinations.Destination) error {
				t.Fatal("the repository write callback ran without proven external storage")
				return nil
			}); err == nil {
				t.Fatal("expected write admission to fail")
			}
			if len(kopia.Calls) != 0 || len(volume.writeProbes) != 0 {
				t.Fatalf("failed admission touched storage: kopia=%v probes=%v", kopia.Calls, volume.writeProbes)
			}
			if !tc.bound {
				if err := svc.WithResolvedDestinationForRead(ctx, d.ID, func(destinations.Destination) error { return nil }); err != nil {
					t.Fatalf("existing local snapshots should remain accessible: %v", err)
				}
			}
		})
	}
}

func TestRequiredVolumeSafetyLocationFollowsCurrentMount(t *testing.T) {
	ctx := context.Background()
	volume := makeRequiredVolumeFixture(t)
	policy := destinations.NewRequiredVolumePolicy("external-123", volume)
	for i := 0; i < 2; i++ {
		want := filepath.Join(volume.inspection.Identity.Mountpoint, "vrooli-baseline-safety")
		if got, err := policy.SafetyLocation(ctx); err != nil || got != want {
			t.Fatalf("safety bundle = %q, %v; want %q", got, err, want)
		}
		volume.inspection.Identity.Mountpoint = makeRequiredVolumeFixture(t).inspection.Identity.Mountpoint
	}
	volume.inspection.Mounted = false
	if got, err := policy.SafetyLocation(ctx); err == nil || got != "" {
		t.Fatalf("absent volume returned safety bundle %q, %v", got, err)
	}
}

func TestRequiredVolumeScratchRefusesFallbackAndFollowsCurrentMount(t *testing.T) {
	ctx := context.Background()
	volume := makeRequiredVolumeFixture(t)
	policy := destinations.NewRequiredVolumePolicy("external-123", volume)
	const dirname = ".vrooli-data-backup-manager-scratch"
	mount := volume.inspection.Identity.Mountpoint
	want := filepath.Join(mount, dirname, "verify")

	path, release, err := policy.OpenScratch(ctx, "verify", false)
	if err != nil || path != want {
		t.Fatalf("scratch lookup = %q, %v; want %q", path, err, want)
	}
	release()
	if _, err := os.Stat(filepath.Join(mount, dirname)); !os.IsNotExist(err) {
		t.Fatalf("read-only scratch lookup provisioned storage: %v", err)
	}

	volume.inspection.Mounted = false
	if path, _, err := policy.OpenScratch(ctx, "verify", true); err == nil || path != "" {
		t.Fatalf("unmounted volume opened scratch %q, %v", path, err)
	}
	if _, err := os.Stat(filepath.Join(mount, dirname)); !os.IsNotExist(err) {
		t.Fatalf("missing mount left scratch on the underlying filesystem: %v", err)
	}

	volume.inspection.Mounted = true
	volume.foreignPath = want
	if path, _, err := policy.OpenScratch(ctx, "verify", true); err == nil || path != "" {
		t.Fatalf("foreign nested mount opened scratch %q, %v", path, err)
	}
	if _, err := os.Stat(filepath.Join(mount, dirname)); !os.IsNotExist(err) {
		t.Fatalf("rejected nested mount left scratch: %v", err)
	}

	volume.foreignPath = ""
	volume.inspection.Identity.Mountpoint = makeRequiredVolumeFixture(t).inspection.Identity.Mountpoint
	want = filepath.Join(volume.inspection.Identity.Mountpoint, dirname, "verify")
	path, release, err = policy.OpenScratch(ctx, "verify", true)
	if err != nil || path != want {
		t.Fatalf("scratch after remount = %q, %v; want %q", path, err, want)
	}
	defer release()
	if err := os.WriteFile(filepath.Join(path, "restore-payload"), []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRequiredVolumeProbeFollowsVerifiedMount(t *testing.T) {
	ctx := context.Background()
	volume := makeRequiredVolumeFixture(t)
	location := filepath.Join(volume.inspection.Identity.Mountpoint, "safety")
	path := destinations.RepositoryPathFor(location, "baseline-safety")
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "kopia.repository.f"), []byte(`{"uniqueID":"fixture-repository"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	old := volume.inspection.Identity
	old.Mountpoint = t.TempDir()
	d := destinations.Destination{ID: "d1", Name: "baseline-safety", BackendKind: destinations.BackendFilesystem,
		DeviceIdentity: &old, Location: filepath.Join(old.Mountpoint, "safety"), RelativePath: "safety"}
	repo := mocks.NewFakeRepository()
	if _, err := repo.Create(ctx, d); err != nil {
		t.Fatal(err)
	}
	kopia := &enginemocks.FakeKopiaEngine{}
	svc := destinations.NewService(repo, kopia, mocks.NewFakeBundleWriter(), t.TempDir(),
		destinations.WithReadinessGate(volume), testVolumeLeaseOption(),
		destinations.WithRequiredVolumePolicy(destinations.NewRequiredVolumePolicy("external-123", volume)))
	err := svc.WithResolvedDestinationForWrite(ctx, d.ID, func(current destinations.Destination) error {
		if current.Location != location || current.RepositoryLocation != path {
			t.Fatalf("write resolved to stale location: %+v", current)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(volume.writeProbes) != 1 || volume.writeProbes[0] != location {
		t.Fatalf("write probes = %v, want %q", volume.writeProbes, location)
	}
}
