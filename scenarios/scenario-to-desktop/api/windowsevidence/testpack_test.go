package windowsevidence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"scenario-to-desktop-api/screenrecording"
)

type testMedia struct {
	sha256 string
	bytes  int64
	width  int
	height int
}

func requireMediaTools(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is unavailable for media fixtures")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe is unavailable for media fixtures")
	}
}

func makeTestVideo(t *testing.T, dir, recID, rel string, blank bool) testMedia {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	source := "testsrc2=size=960x540:rate=5"
	if blank {
		source = "color=c=black:size=960x540:rate=5"
	}
	cmd := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", source,
		"-t", "2", "-metadata", "title="+recID,
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-movflags", "+faststart", path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate %s fixture: %v: %s", recID, err, output)
	}
	media, err := screenrecording.InspectVideo(context.Background(), path)
	if err != nil && !blank {
		t.Fatalf("inspect %s fixture: %v", recID, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	width, height := media.Width, media.Height
	if width == 0 || height == 0 {
		width, height = 960, 540
	}
	return testMedia{sha256: "sha256:" + hex.EncodeToString(sum[:]), bytes: int64(len(raw)), width: width, height: height}
}

func testDigest(seed int) string {
	return fmt.Sprintf("sha256:%064x", seed)
}

func newTestPack() Pack {
	return Pack{
		SchemaVersion:    SchemaVersion,
		RunID:            "win-hello-desktop-20261229-120000",
		Scenario:         "hello-desktop",
		SyntheticProfile: "vrooli-evidence-guest",
		Consent: Consent{
			OptIn: true, SyntheticProfileAcknowledged: true, NoSecretsAttested: true,
			InteractiveSessionAttested: true, NoElevationAttested: true,
		},
		OS: OSInfo{
			Family: "windows", Version: "11", DisplayVersion: "24H2", Build: "26100",
			Architecture: "x64", Edition: "Pro",
		},
		Target: "windows-x64",
		Producer: Producer{
			Tool: RecorderToolID, Version: "1.0.0",
			FFmpeg: "ffmpeg version 7.1", FFprobe: "ffprobe version 7.1",
		},
	}
}

var phaseLabels = map[string]string{
	"download":               "Downloading the installer",
	"installer":              "Running the Windows installer",
	"startup":                "Launching the installed application",
	"first_saved_work":       "Saving first work",
	"expansion_start":        "Starting expansion",
	"expansion_ready":        "Expansion is ready",
	"saved_work_available":   "Saved work is available",
	"update_start":           "Starting update",
	"update_applied":         "Update applied",
	"saved_work_preserved":   "Saved work preserved",
	"restore_start":          "Starting restore",
	"restore_applied":        "Restore applied",
	"removal_start":          "Starting removal",
	"app_removed":            "Application removed",
	"unrelated_data_checked": "Unrelated data checked",
}

func phasesFor(kind string) []Phase {
	ids := RequiredPhases(kind)
	phases := make([]Phase, 0, len(ids))
	for i, id := range ids {
		phases = append(phases, Phase{ID: id, Label: phaseLabels[id], StartedMs: int64(i * 500)})
	}
	return phases
}

func artifactsFor(kind string, media testMedia) []Artifact {
	saved := testDigest(10)
	switch kind {
	case KindInstall:
		return []Artifact{
			{Role: "installer", State: "present", SHA256: testDigest(1), Bytes: 100},
			{Role: "application_executable", State: "present", SHA256: testDigest(2), Bytes: 100},
			{Role: "saved_work", State: "present", SHA256: saved, Bytes: 100},
		}
	case KindExpansion:
		return []Artifact{
			{Role: "application_executable", State: "present", SHA256: testDigest(2), Bytes: 100},
			{Role: "saved_work", State: "present", SHA256: saved, Bytes: 100},
		}
	case KindUpdate:
		return []Artifact{
			{Role: "update_artifact", State: "present", SHA256: testDigest(3), Bytes: 100},
			{Role: "application_executable", State: "present", SHA256: testDigest(4), Bytes: 100},
			{Role: "saved_work", State: "present", SHA256: saved, Bytes: 100},
		}
	case KindRestore:
		return []Artifact{
			{Role: "restore_source", State: "present", SHA256: saved, Bytes: 100},
			{Role: "saved_work", State: "present", SHA256: saved, Bytes: 100},
		}
	case KindRemoval:
		return []Artifact{
			{Role: "application_executable", State: "absent"},
			{Role: "unrelated_data", State: "present", SHA256: testDigest(5), Bytes: 100},
		}
	default:
		return nil
	}
}

func recordingForKind(t *testing.T, dir, kind string) Recording {
	t.Helper()
	id := "rec-" + kind
	rel := "recordings/" + kind + ".mp4"
	media := makeTestVideo(t, dir, id, rel, false)
	recording := Recording{
		ID: id, Kind: kind, Path: rel, SHA256: media.sha256, Bytes: media.bytes,
		DurationMs: 2000, Width: media.width, Height: media.height, FPS: 5,
		Continuous: true, MarkerTimeBasis: MarkerTimeBasis,
		Release:   Release{ID: "hello-desktop-1.0.0", Version: "1.0.0"},
		Phases:    phasesFor(kind),
		Artifacts: artifactsFor(kind, media),
	}
	digest := testDigest(1)
	switch kind {
	case KindInstall:
		recording.Release.ArtifactSHA256 = &digest
	case KindUpdate:
		digest = testDigest(3)
		recording.Release.ArtifactSHA256 = &digest
	}
	return recording
}

func newValidPack(t *testing.T, dir string, kinds ...string) Pack {
	t.Helper()
	requireMediaTools(t)
	pack := newTestPack()
	for _, kind := range kinds {
		pack.Recordings = append(pack.Recordings, recordingForKind(t, dir, kind))
	}
	return pack
}

func writeTestPack(t *testing.T, dir string, pack Pack) {
	t.Helper()
	data, err := json.MarshalIndent(pack, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "evidence.json"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeRawManifest(t *testing.T, dir, raw string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "evidence.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
}

func clonePack(t *testing.T, pack Pack) Pack {
	t.Helper()
	data, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	var cloned Pack
	if err := json.Unmarshal(data, &cloned); err != nil {
		t.Fatal(err)
	}
	return cloned
}

func hasPathPrefix(value string) bool {
	return strings.HasPrefix(value, "/") || (len(value) > 1 && value[1] == ':')
}
