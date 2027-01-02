package windowsevidence

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scenario-to-desktop-api/screenrecording"
)

func TestVerifyAcceptsCompleteLifecyclePack(t *testing.T) {
	dir := t.TempDir()
	pack := newValidPack(t, dir, KindInstall, KindExpansion, KindUpdate, KindRestore, KindRemoval)
	writeTestPack(t, dir, pack)

	verified, err := DefaultVerifier().VerifyDir(context.Background(), dir)
	if err != nil {
		t.Fatalf("VerifyDir: %v", err)
	}
	if verified.Pack.RunID != pack.RunID || len(verified.Recordings) != 5 {
		t.Fatalf("verified = %#v", verified)
	}
	if !strings.HasPrefix(verified.PackSHA256, "sha256:") || len(verified.PackSHA256) != len("sha256:")+64 {
		t.Fatalf("pack digest = %q", verified.PackSHA256)
	}
	for _, item := range verified.Recordings {
		if !item.Media.UsefulFrame || item.Media.DurationMs <= 0 || item.Media.Width != 960 || item.Media.Height != 540 {
			t.Fatalf("unexpected media for %s: %#v", item.Recording.ID, item.Media)
		}
	}
}

func TestVerifyAcceptsMinimumInstallOnlyPack(t *testing.T) {
	dir := t.TempDir()
	writeTestPack(t, dir, newValidPack(t, dir, KindInstall))
	if _, err := DefaultVerifier().VerifyDir(context.Background(), dir); err != nil {
		t.Fatalf("install-only pack: %v", err)
	}
}

func TestVerifyRejectsManifestViolations(t *testing.T) {
	baseDir := t.TempDir()
	base := newValidPack(t, baseDir, KindInstall, KindRestore, KindRemoval, KindUpdate)
	base = clonePack(t, base)

	tests := []struct {
		name   string
		mutate func(*Pack)
		want   string
	}{
		{"wrong schema", func(p *Pack) { p.SchemaVersion = "windows-lifecycle/v2" }, "schema_version"},
		{"wrong scenario", func(p *Pack) { p.Scenario = "Hello_Desktop" }, "scenario"},
		{"missing synthetic profile", func(p *Pack) { p.SyntheticProfile = "" }, "synthetic_profile"},
		{"missing opt in", func(p *Pack) { p.Consent.OptIn = false }, "consent"},
		{"no secrets not attested", func(p *Pack) { p.Consent.NoSecretsAttested = false }, "consent"},
		{"no elevation not attested", func(p *Pack) { p.Consent.NoElevationAttested = false }, "consent"},
		{"wrong OS version", func(p *Pack) { p.OS.Version = "10" }, "Windows 11"},
		{"wrong architecture", func(p *Pack) { p.OS.Architecture = "arm64" }, "Windows 11"},
		{"wrong target", func(p *Pack) { p.Target = "windows-arm64" }, "windows-x64"},
		{"wrong producer", func(p *Pack) { p.Producer.Tool = "manual" }, "producer.tool"},
		{"path in edition", func(p *Pack) { p.OS.Edition = `C:\Users\guest` }, "os.edition"},
		{"secret label in edition", func(p *Pack) { p.OS.Edition = "password vault" }, "os.edition"},
		{"no install recording", func(p *Pack) {
			p.Recordings = p.Recordings[1:]
		}, "install recording is required"},
		{"unsafe recording path", func(p *Pack) { p.Recordings[0].Path = "recordings/../evil.mp4" }, "path"},
		{"missing phase", func(p *Pack) { p.Recordings[0].Phases = p.Recordings[0].Phases[:2] }, "phases"},
		{"out of order phase", func(p *Pack) {
			p.Recordings[0].Phases[1].StartedMs = p.Recordings[0].Phases[2].StartedMs
		}, "marker"},
		{"phase after recording end", func(p *Pack) {
			p.Recordings[0].Phases[3].StartedMs = p.Recordings[0].DurationMs
		}, "continuous recording"},
		{"phase label with path", func(p *Pack) { p.Recordings[0].Phases[1].Label = `C:\Users\guest\setup.exe` }, "label"},
		{"missing marker basis", func(p *Pack) { p.Recordings[0].MarkerTimeBasis = "" }, "time basis"},
		{"not continuous", func(p *Pack) { p.Recordings[0].Continuous = false }, "continuous"},
		{"wrong release artifact digest", func(p *Pack) {
			digest := testDigest(99)
			p.Recordings[0].Release.ArtifactSHA256 = &digest
		}, "release artifact digest"},
		{"missing installer witness", func(p *Pack) {
			p.Recordings[0].Artifacts = p.Recordings[0].Artifacts[1:]
		}, `artifact "installer"`},
		{"present witness without hash", func(p *Pack) {
			p.Recordings[0].Artifacts[0].SHA256 = ""
		}, "requires a hash"},
		{"absent witness with hash", func(p *Pack) {
			removal := &p.Recordings[2]
			removal.Artifacts[0].SHA256 = testDigest(4)
		}, "cannot carry a hash"},
		{"restore mismatch", func(p *Pack) {
			p.Recordings[1].Artifacts[0].SHA256 = testDigest(77)
		}, "restore source"},
		{"removal still present", func(p *Pack) {
			p.Recordings[2].Artifacts[0].State = "present"
			p.Recordings[2].Artifacts[0].SHA256 = testDigest(4)
			p.Recordings[2].Artifacts[0].Bytes = 1
		}, "application_executable"},
		{"update release digest missing", func(p *Pack) {
			p.Recordings[3].Release.ArtifactSHA256 = nil
		}, "artifact_sha256 is required"},
		{"duplicate recording id", func(p *Pack) {
			p.Recordings[1].ID = p.Recordings[0].ID
		}, "duplicated"},
		{"duplicate recording path", func(p *Pack) {
			p.Recordings[1].Path = p.Recordings[0].Path
		}, "duplicated"},
		{"checksum typo", func(p *Pack) {
			p.Recordings[0].SHA256 = "sha256:" + strings.Repeat("0", 64)
		}, "checksum does not match"},
		{"byte count mismatch", func(p *Pack) {
			p.Recordings[0].Bytes++
		}, "byte count"},
		{"resolution differs from media", func(p *Pack) {
			p.Recordings[0].Width = 1280
		}, "dimensions"},
		{"duration differs from media", func(p *Pack) {
			p.Recordings[0].DurationMs = 9000
		}, "duration"},
		{"implausible media metadata", func(p *Pack) {
			p.Recordings[0].FPS = 0
		}, "plausible media"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, "recordings"), 0o700); err != nil {
				t.Fatal(err)
			}
			// Copy videos without copying evidence.json so each mutation has
			// the same measured base files.
			entries, err := os.ReadDir(filepath.Join(baseDir, "recordings"))
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				copyFile(t, filepath.Join(baseDir, "recordings", entry.Name()), filepath.Join(dir, "recordings", entry.Name()))
			}
			pack := clonePack(t, base)
			test.mutate(&pack)
			writeTestPack(t, dir, pack)
			_, err = DefaultVerifier().VerifyDir(context.Background(), dir)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("VerifyDir error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestVerifyRejectsUnknownManifestField(t *testing.T) {
	dir := t.TempDir()
	writeTestPack(t, dir, newValidPack(t, dir, KindInstall))
	path := filepath.Join(dir, "evidence.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), `"run_id":`, `"host_name":"guest-pc", "run_id":`, 1))
	writeRawManifest(t, dir, string(raw))
	if _, err := DefaultVerifier().VerifyDir(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("unknown field error = %v", err)
	}
}

func TestVerifyRejectsDuplicateVideoBytes(t *testing.T) {
	dir := t.TempDir()
	// Use one unique kind so verification reaches the byte-hash check instead
	// of failing earlier on a duplicate lifecycle kind.
	pack := newValidPack(t, dir, KindInstall)
	duplicateRel := "recordings/duplicate.mp4"
	copyFile(t, filepath.Join(dir, "recordings", "install.mp4"), filepath.Join(dir, filepath.FromSlash(duplicateRel)))
	duplicate := pack.Recordings[0]
	duplicate.ID = "rec-duplicate"
	duplicate.Path = duplicateRel
	duplicate.Kind = KindExpansion
	duplicate.Release.ArtifactSHA256 = nil
	duplicate.Phases = phasesFor(KindExpansion)
	duplicate.Artifacts = artifactsFor(KindExpansion, testMedia{})
	pack.Recordings = append(pack.Recordings, duplicate)
	writeTestPack(t, dir, pack)
	if _, err := DefaultVerifier().VerifyDir(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "reuses video bytes") {
		t.Fatalf("duplicate bytes error = %v", err)
	}
}

func TestVerifyRejectsUnusefulMediaThroughRealInspection(t *testing.T) {
	dir := t.TempDir()
	media := makeTestVideo(t, dir, "rec-install", "recordings/install.mp4", true)
	pack := newTestPack()
	pack.Recordings = []Recording{{
		ID: "rec-install", Kind: KindInstall, Path: "recordings/install.mp4", SHA256: media.sha256,
		Bytes: media.bytes, DurationMs: 2000, Width: media.width, Height: media.height, FPS: 5,
		Continuous: true, MarkerTimeBasis: MarkerTimeBasis,
		Release:   Release{ID: "hello-desktop-1.0.0", Version: "1.0.0", ArtifactSHA256: stringPtr(testDigest(1))},
		Phases:    phasesFor(KindInstall),
		Artifacts: artifactsFor(KindInstall, media),
	}}
	writeTestPack(t, dir, pack)
	if _, err := DefaultVerifier().VerifyDir(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "useful application frames") {
		t.Fatalf("blank media error = %v", err)
	}
}

func TestVerifyRejectsNonVideoBytes(t *testing.T) {
	dir := t.TempDir()
	writeTestPack(t, dir, newValidPack(t, dir, KindInstall))
	path := filepath.Join(dir, "recordings", "install.mp4")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, info.Size()), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := DefaultVerifier().VerifyDir(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("non-video error = %v", err)
	}
}

func TestVerifyRejectsInspectionFailure(t *testing.T) {
	dir := t.TempDir()
	writeTestPack(t, dir, newValidPack(t, dir, KindInstall))
	verifier := DefaultVerifier()
	verifier.Inspect = func(context.Context, string) (screenrecording.MediaInspection, error) {
		return screenrecording.MediaInspection{}, os.ErrInvalid
	}
	if _, err := verifier.VerifyDir(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "media verification failed") {
		t.Fatalf("inspection failure = %v", err)
	}
}

func copyFile(t *testing.T, src, dest string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func stringPtr(value string) *string { return &value }
