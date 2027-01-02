package delivery

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/vrooli/api-core/desktopupdate"
)

// The head lock and the receiver's own offer, rather than a version string
// provided by a caller, establish which installer this update replaces.
func TestWindowsUpdateReopensExactServingPackage(t *testing.T) {
	sha := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	pkg := desktopupdate.WindowsPackage{TargetID: "win-x64", SourceCommit: strings.Repeat("a", 40), Version: "1.0.0-beta.4", ObjectID: "inert",
		SignerRef: "authenticode:" + strings.Repeat("B", 40), SignatureDigest: "sha512:" + strings.Repeat("c", 128), InventoryDigest: sha("1"),
		Installer: sha("2"), InstallerBytes: 50, Executable: sha("3"), Uninstaller: sha("4"), Payload: sha("5"), Files: 3, Bytes: 70}
	digest, err := pkg.Digest()
	if err != nil {
		t.Fatal(err)
	}
	outer, download := strings.TrimPrefix(pkg.Installer, "sha256:"), strings.Repeat("f", 128)
	metadata, err := json.Marshal(map[string]any{
		desktopupdate.WindowsMetadata: pkg, desktopupdate.WindowsDigest: digest, "requires_entitlement": false, "target_id": pkg.TargetID,
		"platform": "windows", "architecture": "amd64", "bundle_key": "app-bundle", "app_key": "app", "release_id": "prior", "release_version": pkg.Version,
		"channel": "stable", "sha256": outer, "sha512": download, "candidate_id": "prior-candidate", "authorization_epoch": 1, "artifact_manifest_digest": "manifest",
		"destination_revision_id": "destination", "readiness_review_key": "review",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, expected, version, target string
		snapshot                        []byte
		active                          bool
	}{
		{"ok", digest, "1.0.0-beta.11", pkg.TargetID, metadata, true},
		{"another build of the same version", sha("9"), "1.0.0-beta.11", pkg.TargetID, metadata, true},
		{"old installer", digest, "1.0.0-beta.2", pkg.TargetID, metadata, true},
		{"same version", digest, pkg.Version, pkg.TargetID, metadata, true},
		{"wrong target", digest, "1.0.0", "windows-arm64", metadata, true},
		{"changed asset", digest, "1.0.0", pkg.TargetID, []byte("{}"), true},
		{"withdrawn", digest, "1.0.0", pkg.TargetID, metadata, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			mock.ExpectBegin()
			query := mock.ExpectQuery("SELECT a.release_id,.*NOT EXISTS.*FOR UPDATE OF d").WithArgs("app-bundle", "app", int64(7), "default")
			if tc.active {
				query.WillReturnRows(sqlmock.NewRows(strings.Fields("id ver sha256 sha512 meta bytes commit name current checksum paid snapshot")).AddRow(
					"prior", pkg.Version, outer, download, metadata, pkg.InstallerBytes, pkg.SourceCommit, "App.exe", pkg.Version, outer, false, tc.snapshot))
			} else {
				query.WillReturnError(sql.ErrNoRows)
			}
			mock.ExpectRollback()
			tx, err := db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			req := ChannelPromotionRequest{BundleKey: "app-bundle", AppKey: "app", VariantKey: "default", ExpectedRevision: 4, WindowsPredecessorDigest: tc.expected}
			next := Artifact{ReleaseID: "next", ReleaseVersion: tc.version, Metadata: map[string]any{"target_id": tc.target, "channel": "stable"}}
			err = verifyWindowsPredecessor(t.Context(), tx, req, []byte(`{"windows":7}`), next)
			if (err == nil) != (tc.name == "ok") {
				t.Errorf("unexpected result: %v", err)
			}
			if err := tx.Rollback(); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRecoveryPreviewHonorsWindowsPromotionRequirements(t *testing.T) {
	for _, tc := range []struct {
		current, requested, action string
		allowed                    bool
	}{
		{"windows", "win-x64", "forward_repair", false},
		{"windows", "", "rollback", false},
		{"windows", "", "withdraw", true},
		{"linux", "win-x64", "forward_repair", false},
		{"linux", "linux", "forward_repair", true},
	} {
		t.Run(tc.current+"-"+tc.action+"-"+tc.requested, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			current, err := json.Marshal(map[string]int64{tc.current: 42})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery("SELECT current_revision, artifact_set, ch.updated_at").WithArgs("suite", "app", "default").WillReturnRows(
				sqlmock.NewRows(strings.Fields("revision set updated halted withdrawn versions")).AddRow(3, current, time.Now(), false, false, []byte("{}")))
			req := ChannelRecoveryRequest{BundleKey: "suite", AppKey: "app", ExpectedRevision: 3, ExpectedPredecessor: 2, Action: tc.action, DataCompatibility: "compatible", DryRun: true}
			if tc.requested != "" {
				req.ArtifactIDs = map[string]int64{tc.requested: 43}
			}
			report, err := NewCatalogService(db).RecoverChannel(t.Context(), req)
			if tc.allowed {
				if err != nil || report == nil || !report.DryRun || report.Outcome != "preview" {
					t.Fatal(report, err)
				}
			} else if !errors.Is(err, errWindowsTransition) || report != nil {
				t.Fatal(report, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
