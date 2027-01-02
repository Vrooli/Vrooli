package destinations_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/destinations"
	"data-backup-manager/internal/destinations/mocks"
	"data-backup-manager/internal/engine"
	enginemocks "data-backup-manager/internal/testutil/mocks"
)

func TestRelocateFilesystemDestinationPreservesCatalogAndLegacyHistory(t *testing.T) {
	for _, failure := range []string{"", "marker differs", "history differs", "catalog update fails", "catalog update fails with pinned volume"} {
		t.Run(failure, func(t *testing.T) {
			ctx := context.Background()
			mount := t.TempDir()
			location := filepath.Join(mount, "vrooli-backups", "baseline")
			repo := mocks.NewFakeRepository()
			current, err := repo.Create(ctx, destinations.Destination{
				ID: "existing-id", Name: "baseline", BackendKind: destinations.BackendFilesystem,
				Location: t.TempDir(), CapBytes: 100, CapPolicy: destinations.CapPolicyAlertBlock,
				SecretRef: "fixture:repository-passphrase", EncryptionAlgorithm: "AES256-GCM-HMAC-SHA256",
			})
			if err != nil {
				t.Fatal(err)
			}
			current.RepositoryLocation = destinations.RepositoryPathFor(current.Location, current.Name)
			current, err = repo.Update(ctx, current)
			if err != nil {
				t.Fatal(err)
			}
			bundle := &destinations.FSBundleWriter{}
			meta := destinations.BundleMetadata{
				DestinationID: current.ID, Name: current.Name, Backend: string(current.BackendKind),
				BundleRoot: current.Location, RepositoryPath: current.RepositoryLocation,
				EncryptionAlgorithm: current.EncryptionAlgorithm, SecretRef: current.SecretRef, CreatedAt: current.CreatedAt,
			}
			if err := bundle.PrepareRepository(ctx, current.Location, current.RepositoryLocation); err != nil {
				t.Fatal(err)
			}
			writeRelocationFixture(t, filepath.Join(current.RepositoryLocation, "kopia.repository.f"), []byte(`{"uniqueID":"repo-anchor"}`))
			if err := bundle.WriteMetadata(ctx, meta); err != nil {
				t.Fatal(err)
			}
			oldManifestPath := filepath.Join(current.Location, destinations.BundleManifestFile)
			manifestData, err := os.ReadFile(oldManifestPath)
			if err != nil {
				t.Fatal(err)
			}
			var legacyManifest map[string]any
			if err := json.Unmarshal(manifestData, &legacyManifest); err != nil {
				t.Fatal(err)
			}
			delete(legacyManifest, "repository_unique_id")
			legacyData, err := json.Marshal(legacyManifest)
			if err != nil {
				t.Fatal(err)
			}
			writeRelocationFixture(t, oldManifestPath, legacyData)
			copiedRepo := destinations.RepositoryPathFor(location, current.Name)
			if err := bundle.PrepareRepository(ctx, location, copiedRepo); err != nil {
				t.Fatal(err)
			}
			copiedID := "repo-anchor"
			if failure == "marker differs" {
				copiedID = "wrong-repository"
			}
			writeRelocationFixture(t, filepath.Join(copiedRepo, "kopia.repository.f"), []byte(`{"uniqueID":"`+copiedID+`"}`))
			writeRelocationFixture(t, filepath.Join(location, destinations.BundleManifestFile), legacyData)

			active := current.RepositoryLocation
			pinned := failure == "catalog update fails with pinned volume"
			eng := &enginemocks.FakeKopiaEngine{
				RepoRebindFn: func(_ context.Context, _, path string) error {
					if pinned && path == current.RepositoryLocation {
						t.Fatal("relocation attempted to reconnect a legacy repository on the rejected volume")
					}
					active = path
					return nil
				},
				RepoInventoryAtFn: func(_ context.Context, _, path string) ([]engine.Snapshot, error) {
					if failure == "history differs" && path == copiedRepo {
						return []engine.Snapshot{{ID: "one"}}, nil
					}
					return []engine.Snapshot{{ID: "one"}, {ID: "two"}}, nil
				},
			}
			identity := destinationreadiness.DeviceIdentity{DevicePath: "/dev/fixture", Mountpoint: mount, UUID: "external-volume", Filesystem: "ext4"}
			ready := &stubReadiness{report: destinationreadiness.Report{
				Identity: identity, Mounted: true, OverallSeverity: destinationreadiness.SeverityPass,
				WriteVerdict: destinationreadiness.WriteReady,
			}}
			options := []destinations.Option{destinations.WithReadinessGate(ready), testVolumeLeaseOption()}
			if pinned {
				probe := &requiredVolumeFixture{mutableDestinationProbe: mutableDestinationProbe{
					inspection: destinationreadiness.Inspection{
						Identity: identity, Mounted: true, LocationExists: true, LocationIsDirectory: true,
					},
				}, foreignPath: current.Location}
				options = append(options, destinations.WithRequiredVolumePolicy(destinations.NewRequiredVolumePolicy(identity.UUID, probe)))
			}
			svc := destinations.NewService(repo, eng, bundle, filepath.Join(mount, "protected"), options...)
			catalogFailure := failure == "catalog update fails" || pinned
			if catalogFailure {
				repo.UpdateErr = errors.New("fixture catalog unavailable")
			}
			got, err := svc.RelocateFilesystemDestination(ctx, current.ID, location, identity)
			if failure != "" {
				wantBinding := current.RepositoryLocation
				if pinned {
					wantBinding = copiedRepo
				}
				if err == nil || active != wantBinding {
					t.Fatalf("relocation failure left binding %q, want %q: %v", active, wantBinding, err)
				}
				stored, getErr := svc.GetDestination(ctx, current.ID)
				if getErr != nil || stored.Location != current.Location {
					t.Fatalf("relocation failure changed catalog: %+v err=%v", stored, getErr)
				}
				if !catalogFailure {
					return
				}
				repo.UpdateErr = nil
				got, err = svc.RelocateFilesystemDestination(ctx, current.ID, location, identity)
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.ID != current.ID || got.Name != current.Name || got.CapBytes != current.CapBytes ||
				got.CapPolicy != current.CapPolicy || got.SecretRef != current.SecretRef || got.CreatedAt != current.CreatedAt ||
				got.RepositoryLocation != copiedRepo || active != copiedRepo || repo.Creates.Load() != 1 {
				t.Fatalf("relocation changed catalog identity, policy, or credential reference: %+v", got)
			}
			if got.DeviceIdentity == nil || got.DeviceIdentity.UUID != identity.UUID {
				t.Fatalf("relocation failed to bind the external volume: %+v", got.DeviceIdentity)
			}
			existing, err := bundle.ReadExisting(ctx, location)
			if err != nil || existing.RepositoryUniqueID != copiedID || existing.Metadata.RelativePath != filepath.Join("vrooli-backups", "baseline") {
				t.Fatalf("relocation did not anchor copied bundle: %+v err=%v", existing, err)
			}
			sourceData, err := os.ReadFile(oldManifestPath)
			if err != nil || string(sourceData) != string(legacyData) {
				t.Fatalf("relocation modified the source manifest: %q err=%v", sourceData, err)
			}
			retried, err := svc.RelocateFilesystemDestination(ctx, current.ID, location, identity)
			if err != nil || retried.ID != got.ID || retried.Location != got.Location {
				t.Fatalf("retry failed: %+v err=%v", retried, err)
			}
			for _, call := range eng.Calls {
				if strings.HasPrefix(call, "RepoCreate(") {
					t.Fatalf("relocation called %s", call)
				}
			}
		})
	}
}

func writeRelocationFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
