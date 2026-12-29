package managed

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/releaseinstall"
)

func TestLocalDriverInspectHonorsExternalDamagedAndUnsupportedState(t *testing.T) {
	t.Run("unsupported platform changes nothing", func(t *testing.T) {
		driver := &LocalDriver{Platform: Platform{OS: "linux", Arch: "amd64"}}
		inspection, err := driver.Inspect(t.Context())
		if err != nil || inspection.Supported || inspection.Managed || inspection.External || !strings.Contains(inspection.SupportedReason, "Windows x64") {
			t.Fatalf("inspection = %+v, %v", inspection, err)
		}
	})
	t.Run("source installation is external", func(t *testing.T) {
		home := t.TempDir()
		path := repocontract.SourceRootPointerPath(home)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("/somewhere/checkout\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		driver := &LocalDriver{Home: home, Platform: Platform{OS: "windows", Arch: "amd64"}}
		inspection, err := driver.Inspect(t.Context())
		if err != nil || !inspection.External || inspection.Managed || !strings.Contains(inspection.ExternalReason, "source installation") {
			t.Fatalf("inspection = %+v, %v", inspection, err)
		}
	})
	t.Run("different receipt is external", func(t *testing.T) {
		home := t.TempDir()
		driver := &LocalDriver{
			Home: home, Platform: Platform{OS: "windows", Arch: "amd64"},
			ReadReceipt: func(string) (releaseinstall.Receipt, bool, error) {
				return releaseinstall.Receipt{Version: "v1.0.0", InstallDir: filepath.Join(home, "bin")}, true, nil
			},
		}
		inspection, err := driver.Inspect(t.Context())
		if err != nil || !inspection.External || !strings.Contains(inspection.ExternalReason, "different installation") {
			t.Fatalf("inspection = %+v, %v", inspection, err)
		}
	})
	t.Run("damaged managed release keeps its retained predecessor", func(t *testing.T) {
		home := t.TempDir()
		digest, previous := strings.Repeat("a", 64), strings.Repeat("b", 64)
		driver := &LocalDriver{
			Home: home, Platform: Platform{OS: "windows", Arch: "amd64"},
			ReadReceipt: func(string) (releaseinstall.Receipt, bool, error) {
				return releaseinstall.Receipt{
					Version: "v1.2.3", Revision: strings.Repeat("1", 40), InstallDir: filepath.Join(home, ".vrooli", "managed", digest),
					BinaryPath: filepath.Join(home, ".vrooli", "managed", digest, "vrooli.exe"),
					Runtime:    &repocontract.InstalledRuntime{ManifestSHA256: digest, PreviousSHA256: previous, Binding: "binding", OS: "windows", Arch: "amd64"},
				}, true, nil
			},
			Verify: func(context.Context, string) (releaseinstall.RuntimeIdentity, bool, error) {
				return releaseinstall.RuntimeIdentity{}, true, errors.New("damaged bytes")
			},
			Retained: func(context.Context, string) (releaseinstall.RetainedRuntime, bool, error) {
				return releaseinstall.RetainedRuntime{Version: "v1.1.0", ManifestSHA256: previous, BinaryPath: filepath.Join(home, "previous", "vrooli.exe")}, true, nil
			},
		}
		inspection, err := driver.Inspect(t.Context())
		if err != nil || !inspection.Managed || inspection.Verified || inspection.Previous == nil ||
			inspection.Previous.Version != "v1.1.0" || !strings.Contains(inspection.Damage, "missing or damaged") {
			t.Fatalf("inspection = %+v, %v", inspection, err)
		}
	})
}

func TestLocalDriverReviewRefusesNonWindowsBeforeReadingReceipt(t *testing.T) {
	driver := &LocalDriver{Platform: Platform{OS: "linux", Arch: "amd64"}, Release: []ReleaseSource{{ID: "signed", BaseURL: "https://example.invalid/release"}}}
	if _, err := driver.Review(t.Context(), Request{Version: "v1.2.3", SourceID: "signed"}); err == nil || !strings.Contains(err.Error(), "Windows x64") {
		t.Fatalf("review error = %v", err)
	}
}

func TestLocalDriverMediaReviewClarifiesMissingMatchingSignedFiles(t *testing.T) {
	home := t.TempDir()
	media := t.TempDir()
	driver := &LocalDriver{
		Home: home, InstallDir: filepath.Join(home, "bin"), Platform: Platform{OS: "windows", Arch: "amd64"},
		Release: []ReleaseSource{{ID: "media", Files: media}},
		Prepare: func(context.Context, releaseinstall.PrepareRuntimeOptions) (releaseinstall.PreparedRuntime, error) {
			return releaseinstall.PreparedRuntime{}, errors.New("missing manifest")
		},
	}
	_, err := driver.Review(t.Context(), Request{Version: "v1.2.3", SourceID: "media"})
	if err == nil || !strings.Contains(err.Error(), "matching signed release v1.2.3") {
		t.Fatalf("media review error = %v", err)
	}
}
