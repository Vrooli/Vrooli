package windowsevidence

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func digest(seed int) string { return fmt.Sprintf("sha256:%064x", seed) }

func validPack() Pack {
	saved := digest(10)
	installDigest := digest(1)
	updateDigest := digest(3)
	return Pack{
		SchemaVersion: SchemaVersion, RunID: "win-hello-desktop-20261229-120000",
		Scenario: "hello-desktop", SyntheticProfile: "disposable-guest",
		Subject: "guest-worker-1", CaseSHA256: digest(9),
		Consent: Consent{OptIn: true, SyntheticProfileAcknowledged: true, NoSecretsAttested: true, InteractiveSessionAttested: true, NoElevationAttested: true},
		OS:      OSInfo{Family: "windows", Version: "11", Build: "26100", Architecture: "x64", Edition: "Pro"},
		Target:  "windows-x64",
		Producer: Producer{
			Tool: RecorderToolID, Version: "1.0.0", FFmpeg: "ffmpeg 7.1", FFprobe: "ffprobe 7.1",
		},
		Recordings: []Recording{
			{
				ID: "rec-install-1", Kind: KindInstall, Path: "recordings/install.mp4",
				SHA256: digest(20), Bytes: 1000, DurationMs: 2000, Width: 1280, Height: 720, FPS: 15,
				Continuous: true, MarkerTimeBasis: MarkerTimeBasis,
				Release: Release{ID: "hello-desktop-1.0.0", Version: "1.0.0", ArtifactSHA256: &installDigest},
				Phases: []Phase{{ID: "download", Label: "download", StartedMs: 0}, {ID: "installer", Label: "installer", StartedMs: 500}, {ID: "startup", Label: "startup", StartedMs: 1000}, {ID: "first_saved_work", Label: "work", StartedMs: 1500}},
				Artifacts: []Artifact{
					{Role: "installer", State: "present", SHA256: installDigest, Bytes: 100},
					{Role: "application_executable", State: "present", SHA256: digest(2), Bytes: 100},
					{Role: "saved_work", State: "present", SHA256: saved, Bytes: 100},
				},
			},
			{
				ID: "rec-update-1", Kind: KindUpdate, Path: "recordings/update.mp4",
				SHA256: digest(21), Bytes: 1000, DurationMs: 2000, Width: 1280, Height: 720, FPS: 15,
				Continuous: true, MarkerTimeBasis: MarkerTimeBasis,
				Release: Release{ID: "hello-desktop-1.1.0", Version: "1.1.0", PriorVersion: "1.0.0", ArtifactSHA256: &updateDigest},
				Phases: []Phase{{ID: "update_start", Label: "start", StartedMs: 0}, {ID: "update_applied", Label: "applied", StartedMs: 500}, {ID: "saved_work_preserved", Label: "saved", StartedMs: 1000}},
				Artifacts: []Artifact{
					{Role: "update_artifact", State: "present", SHA256: updateDigest, Bytes: 100},
					{Role: "application_executable", State: "present", SHA256: digest(2), Bytes: 100},
					{Role: "saved_work", State: "present", SHA256: saved, Bytes: 100},
				},
			},
		},
	}
}

func TestDecodeStrictJSONRejectsDuplicateAndAmbiguousKeys(t *testing.T) {
	var value map[string]string
	for name, raw := range map[string]string{
		"duplicate":       `{"scenario":"a","scenario":"b"}`,
		"nested duplicate": `{"scenario":"a","os":{"build":"1","build":"2"}}`,
		"case ambiguous":  `{"scenario":"a","Scenario":"b"}`,
	} {
		if err := DecodeStrictJSON([]byte(raw), &value); err == nil {
			t.Fatalf("%s JSON was accepted", name)
		}
	}
	var valid struct {
		Scenario string `json:"scenario"`
	}
	if err := DecodeStrictJSON([]byte(`{"scenario":"hello"}`), &valid); err != nil || valid.Scenario != "hello" {
		t.Fatalf("valid JSON rejected: %v %#v", err, valid)
	}
}

func TestDecodePackRejectsDuplicateKeysAndMissingIdentityFields(t *testing.T) {
	pack := validPack()
	raw, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodePack(raw); err != nil {
		t.Fatalf("valid pack rejected: %v", err)
	}
	duplicate := strings.Replace(string(raw), `{"schema_version":`, `{"scenario":"hello-desktop","schema_version":`, 1)
	if _, err := DecodePack([]byte(duplicate)); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate JSON key err = %v", err)
	}
	ambiguous := strings.Replace(string(raw), `{"schema_version":`, `{"Scenario":"other","schema_version":`, 1)
	if _, err := DecodePack([]byte(ambiguous)); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous JSON key err = %v", err)
	}
}

func TestDecodePackEnforcesCompleteRecordingIdentityAndDistinctness(t *testing.T) {
	for name, mutate := range map[string]func(*Pack){
		"missing subject pair": func(p *Pack) { p.Subject = "" },
		"missing install":      func(p *Pack) { p.Recordings = p.Recordings[1:] },
		"missing recording id": func(p *Pack) { p.Recordings[0].ID = "" },
		"missing release":      func(p *Pack) { p.Recordings[1].Release.Version = "" },
		"missing artifact": func(p *Pack) {
			p.Recordings[0].Artifacts = p.Recordings[0].Artifacts[1:]
		},
		"duplicate recording id": func(p *Pack) { p.Recordings[1].ID = p.Recordings[0].ID },
		"duplicate recording kind": func(p *Pack) {
			p.Recordings[1].Kind = KindInstall
		},
		"duplicate recording path": func(p *Pack) { p.Recordings[1].Path = p.Recordings[0].Path },
		"duplicate video bytes": func(p *Pack) { p.Recordings[1].SHA256 = p.Recordings[0].SHA256 },
		"same prior version": func(p *Pack) {
			p.Recordings[1].Release.PriorVersion = p.Recordings[1].Release.Version
		},
		"prior on install": func(p *Pack) { p.Recordings[0].Release.PriorVersion = "0.9.0" },
		"update equals installer": func(p *Pack) {
			digest := *p.Recordings[0].Release.ArtifactSHA256
			p.Recordings[1].Release.ArtifactSHA256 = &digest
			p.Recordings[1].Artifacts[0].SHA256 = digest
		},
	} {
		t.Run(name, func(t *testing.T) {
			pack := validPack()
			mutate(&pack)
			raw, err := json.Marshal(pack)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := DecodePack(raw); err == nil {
				t.Fatal("incomplete or ambiguous evidence pack was accepted")
			}
		})
	}
}
