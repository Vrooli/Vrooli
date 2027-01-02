package artifacts

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/nodereach/jobcase"

	"vrooli-bridge/internal/runs"
)

func TestCaseReceiptRequiresExactValidatorEvidence(t *testing.T) {
	want := jobcase.Validation{Scenario: "app", Journey: "launch", Profile: "normal", Digest: "known"}
	result := jobcase.Evidence{OS: "windows", Arch: "amd64", Status: "passed"}
	type member struct{ name, data string }
	archive := func(items []member) []byte {
		t.Helper()
		var data bytes.Buffer
		gzipWriter := gzip.NewWriter(&data)
		writer := tar.NewWriter(gzipWriter)
		for _, item := range items {
			require.NoError(t, writer.WriteHeader(&tar.Header{Name: item.name, Size: int64(len(item.data))}))
			_, err := writer.Write([]byte(item.data))
			require.NoError(t, err)
		}
		require.NoError(t, writer.Close())
		require.NoError(t, gzipWriter.Close())
		return data.Bytes()
	}
	trace := `{"digest":"known","scenario":"app","journey":"launch","profile":"normal","status":"passed","exit_code":0,"duration_ms":"2"}`
	assertion := func(data string) string {
		return fmt.Sprintf(`{"os":"windows","architecture":"amd64","status":"passed","target_owned":true,"observed_at":"2026-12-29T02:30:10Z","trace_digest":"sha256:%x"}`, sha256.Sum256([]byte(data)))
	}
	changeTrace := func(from, to string) func([]member) []member {
		return func(m []member) []member {
			m[2].data = strings.Replace(m[2].data, from, to, 1)
			m[1].data = assertion(m[2].data)
			return m
		}
	}
	valid := []member{
		{"journey-sidecar.json", `{"scenario":"app","journey":"launch","profile":"normal","status":"passed","steps":["launch"]}`},
		{"machine-assertion.json", assertion(trace)},
		{"launch-trace.json", trace},
	}
	require.True(t, matchesLaunch(archive(valid), want, result))
	for name, damage := range map[string]func([]member) []member{
		"missing":                    func(m []member) []member { return m[:2] },
		"duplicate":                  func(m []member) []member { return append(m, m[0]) },
		"traversal":                  func(m []member) []member { m[0].name = "../journey-sidecar.json"; return m },
		"wrong case":                 func(m []member) []member { m[0].data = strings.Replace(m[0].data, "app", "other", 1); return m },
		"wrong OS":                   func(m []member) []member { m[1].data = strings.Replace(m[1].data, "windows", "linux", 1); return m },
		"wrong digest":               changeTrace("known", "other"),
		"contradictory exit":         changeTrace(":0", ":1"),
		"trace and sidecar disagree": changeTrace("app", "other"),
		"duplicate key":              changeTrace("{", `{"digest":"known",`),
		"unrelated matrix":           changeTrace("{", `{"matrix_id":"other",`),
		"private output":             changeTrace("{", `{"output":"private",`),
		"changed trace":              func(m []member) []member { m[2].data += " "; return m },
		"malformed":                  func(m []member) []member { m[0].data = "{}{"; return m },
		"expansion":                  func(m []member) []member { m[2].data += strings.Repeat(" ", jobcase.MaxBundleBytes); return m },
	} {
		t.Run(name, func(t *testing.T) {
			require.False(t, matchesLaunch(archive(damage(append([]member(nil), valid...))), want, result))
		})
	}
}

func TestCaseQualificationRequiresStrictResultAndAssertion(t *testing.T) {
	job := jobcase.Job{EnrollmentKeyDigest: jobcase.KeyDigest(make([]byte, 32)), NodeID: "approved", OS: "windows", Arch: "amd64", Scenario: "scenario-to-desktop", Verb: jobcase.QualifyWindows,
		RequestID: "attempt-1", TimeoutSeconds: 120, Args: []string{"--pack", "C:/Vrooli Test/run.zip", "--pack-digest", "sha256:" + strings.Repeat("a", 64), "--scenario", "hello-desktop", "--run-id", "install-run-1"}}
	result := jobcase.Evidence{OS: "windows", Arch: "amd64", Status: "passed", ExitCode: 0}
	type member struct{ name, data string }
	archive := func(items []member) []byte {
		t.Helper()
		var data bytes.Buffer
		gz := gzip.NewWriter(&data)
		tw := tar.NewWriter(gz)
		for _, item := range items {
			require.NoError(t, tw.WriteHeader(&tar.Header{Name: item.name, Size: int64(len(item.data))}))
			_, err := tw.Write([]byte(item.data))
			require.NoError(t, err)
		}
		require.NoError(t, tw.Close())
		require.NoError(t, gz.Close())
		return data.Bytes()
	}
	rawResult := `{"schema_version":"windows-evidence-qualification/v1","scenario":"hello-desktop","run_id":"install-run-1","pack_sha256":"sha256:` + strings.Repeat("a", 64) + `","manifest_sha256":"sha256:` + strings.Repeat("b", 64) + `","status":"passed","exit_code":0,"os":"windows","arch":"amd64","synthetic_profile":"evidence-guest","target":"windows-x64","authority":"private_capture_only","proof_authority":false,"recordings":[{"recording_id":"install-1","kind":"install","checksum":"sha256:` + strings.Repeat("c", 64) + `","bytes":1024,"duration_ms":4200,"width":1280,"height":720}]}`
	assertion := func(data string) string {
		return fmt.Sprintf(`{"schema_version":"windows-evidence-qualification/v1","status":"passed","os":"windows","architecture":"amd64","target_owned":true,"observed_at":"2026-12-29T02:30:10Z","result_digest":"sha256:%x"}`, sha256.Sum256([]byte(data)))
	}
	valid := []member{
		{"machine-assertion.json", assertion(rawResult)},
		{"qualification-result.json", rawResult},
	}
	if _, ok := matchesQualification(archive(valid), job, result); !ok {
		t.Fatal("refused valid qualification result")
	}
	for name, damage := range map[string]func([]member) []member{
		"missing":   func(m []member) []member { return m[:1] },
		"duplicate": func(m []member) []member { return append(m, m[0]) },
		"traversal": func(m []member) []member { m[0].name = "../machine-assertion.json"; return m },
		"wrong OS": func(m []member) []member {
			m[0].data = strings.Replace(m[0].data, "windows", "linux", 1)
			m[1].data = strings.Replace(m[1].data, "windows", "linux", 1)
			return m
		},
		"wrong status": func(m []member) []member { m[1].data = strings.Replace(m[1].data, `"passed"`, `"failed"`, 1); return m },
		"proof authority": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, `"proof_authority":false`, `"proof_authority":true`, 1)
			return m
		},
		"wrong pack": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, strings.Repeat("a", 64), strings.Repeat("e", 64), 1)
			return m
		},
		"wrong scenario": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, "hello-desktop", "other", 1)
			return m
		},
		"wrong run": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, "install-run-1", "other-run-1", 1)
			return m
		},
		"no install": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, `"kind":"install"`, `"kind":"update"`, 1)
			return m
		},
		"duplicate kind": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, `"kind":"install"`, `"kind":"install","recording_id":"install-2"`, 1)
			return m
		},
		"unknown field": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, "{", `{"path":"private",`, 1)
			return m
		},
		"duplicate key": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, "{", `{"scenario":"hello-desktop",`, 1)
			return m
		},
		"stale assertion": func(m []member) []member { m[0].data = assertion(rawResult + " "); return m },
		"malformed":       func(m []member) []member { m[1].data = "{}{"; return m },
		"expansion":       func(m []member) []member { m[1].data += strings.Repeat(" ", jobcase.MaxQualificationBytes); return m },
	} {
		t.Run(name, func(t *testing.T) {
			if _, ok := matchesQualification(archive(damage(append([]member(nil), valid...))), job, result); ok {
				t.Fatal("accepted invalid qualification result")
			}
		})
	}
	run := runs.Run{ID: "case", Verb: jobcase.QualifyWindows, ArtifactRefs: []string{"bridge://run/case/" + jobcase.QualificationBundle}}
	events := []runs.RunEvent{
		{RunID: run.ID, Sequence: 1, Kind: runs.EventStatus, Status: "running"},
		{RunID: run.ID, Sequence: 2, Kind: runs.EventArtifactRef, ArtifactRef: run.ArtifactRefs[0]},
		{RunID: run.ID, Sequence: 3, Kind: runs.EventExit},
	}
	if _, err := caseEvents(run, events); err != nil {
		t.Fatalf("valid qualification history refused: %v", err)
	}
	events[1].ArtifactRef = "bridge://run/case/" + jobcase.Bundle
	if _, err := caseEvents(run, events); err == nil {
		t.Fatal("accepted the wrong bundle name for qualification")
	}
}

func TestCaseEventHistoryMustMatchTheTerminalRun(t *testing.T) {
	run := runs.Run{ID: "case", Verb: jobcase.Validate, ArtifactRefs: []string{"bridge://run/case/" + jobcase.Bundle}}
	events := []runs.RunEvent{
		{RunID: run.ID, Sequence: 1, Kind: runs.EventStatus, Status: "running"},
		{RunID: run.ID, Sequence: 2, Kind: runs.EventArtifactRef, ArtifactRef: run.ArtifactRefs[0]},
		{RunID: run.ID, Sequence: 3, Kind: runs.EventExit},
	}
	_, err := caseEvents(run, events)
	require.NoError(t, err)
	for name, breakHistory := range map[string]func([]runs.RunEvent) []runs.RunEvent{
		"missing exit":    func(e []runs.RunEvent) []runs.RunEvent { return e[:2] },
		"other run":       func(e []runs.RunEvent) []runs.RunEvent { e[1].RunID = "other"; return e },
		"stale exit":      func(e []runs.RunEvent) []runs.RunEvent { e[2].ExitCode = 1; return e },
		"sequence gap":    func(e []runs.RunEvent) []runs.RunEvent { e[2].Sequence = 4; return e },
		"changed archive": func(e []runs.RunEvent) []runs.RunEvent { e[1].ArtifactRef = "another"; return e },
		"no upload":       func(e []runs.RunEvent) []runs.RunEvent { e[1].Kind = runs.EventLog; return e },
		"changed start":   func(e []runs.RunEvent) []runs.RunEvent { e[0].Status = "rejected"; return e },
		"late entry": func(e []runs.RunEvent) []runs.RunEvent {
			return append(e, runs.RunEvent{RunID: run.ID, Sequence: 4, Kind: runs.EventLog})
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := caseEvents(run, breakHistory(append([]runs.RunEvent(nil), events...)))
			require.ErrorIs(t, err, errCaseEvidence)
		})
	}
}

func TestCaseLifecycleQualificationRequiresStrictResultAndDisposableAssertion(t *testing.T) {
	job := jobcase.Job{EnrollmentKeyDigest: jobcase.KeyDigest(make([]byte, 32)), NodeID: "lab", OS: "windows", Arch: "amd64", Scenario: "scenario-to-desktop", Verb: jobcase.LifecycleQualify,
		RequestID: "lifecycle-1", TimeoutSeconds: 300, Args: []string{
			"--installer", "C:/Lab/setup.exe", "--installer-digest", "sha256:" + strings.Repeat("a", 64),
			"--scenario", "hello-desktop", "--run-id", "lab-run-1", "--synthetic-profile", "disposable-synthetic",
			"--guest-case", "C:/Lab/attended/case.json", "--guest-case-digest", "sha256:" + strings.Repeat("b", 64),
			"--guest-evidence", "C:/Lab/attended/evidence", "--guest-subject", "guest-worker-1",
		}}
	result := jobcase.Evidence{OS: "windows", Arch: "amd64", Status: "passed", ExitCode: 0}
	type member struct{ name, data string }
	archive := func(items []member) []byte {
		t.Helper()
		var data bytes.Buffer
		gz := gzip.NewWriter(&data)
		tw := tar.NewWriter(gz)
		for _, item := range items {
			require.NoError(t, tw.WriteHeader(&tar.Header{Name: item.name, Size: int64(len(item.data))}))
			_, err := tw.Write([]byte(item.data))
			require.NoError(t, err)
		}
		require.NoError(t, tw.Close())
		require.NoError(t, gz.Close())
		return data.Bytes()
	}
	rawResult := `{"schema_version":"windows-lifecycle-qualification/v1","scenario":"hello-desktop","run_id":"lab-run-1","installer_sha256":"sha256:` + strings.Repeat("a", 64) + `","status":"passed","exit_code":0,"os":"windows","arch":"amd64","synthetic_profile":"disposable-synthetic","target":"windows-x64","authority":"disposable_lab_only","proof_authority":false,"phases":[{"phase":"install","status":"passed","exit_code":0,"duration_ms":1},{"phase":"launch","status":"passed","exit_code":0,"duration_ms":2},{"phase":"update","status":"passed","exit_code":0,"duration_ms":3},{"phase":"restore","status":"passed","exit_code":0,"duration_ms":4},{"phase":"removal","status":"passed","exit_code":0,"duration_ms":5}]}`
	assertion := func(data string) string {
		return fmt.Sprintf(`{"schema_version":"windows-lifecycle-qualification/v1","status":"passed","os":"windows","architecture":"amd64","target_owned":true,"disposable_worker":true,"observed_at":"2026-12-29T02:30:10Z","result_digest":"sha256:%x"}`, sha256.Sum256([]byte(data)))
	}
	valid := []member{
		{"machine-assertion.json", assertion(rawResult)},
		{"lifecycle-qualification-result.json", rawResult},
	}
	if _, ok := matchesLifecycleQualification(archive(valid), job, result); !ok {
		t.Fatal("refused valid lifecycle qualification result")
	}
	for name, damage := range map[string]func([]member) []member{
		"missing":   func(m []member) []member { return m[:1] },
		"duplicate": func(m []member) []member { return append(m, m[0]) },
		"traversal": func(m []member) []member { m[0].name = "../machine-assertion.json"; return m },
		"not disposable": func(m []member) []member {
			m[0].data = strings.Replace(m[0].data, `"disposable_worker":true`, `"disposable_worker":false`, 1)
			return m
		},
		"wrong status": func(m []member) []member { m[0].data = strings.Replace(m[0].data, `"passed"`, `"failed"`, 1); return m },
		"wrong result hash": func(m []member) []member {
			m[0].data = strings.Replace(m[0].data, `"result_digest":"sha256:`, `"result_digest":"sha256:0`, 1)
			return m
		},
		"proof authority": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, `"proof_authority":false`, `"proof_authority":true`, 1)
			return m
		},
		"missing phase": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, `,{"phase":"removal","status":"passed","exit_code":0,"duration_ms":5}`, ``, 1)
			return m
		},
		"duplicate phase": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, `"phase":"launch"`, `"phase":"install"`, 1)
			return m
		},
		"out of order": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, `"phase":"install"`, `"phase":"update"`, 1)
			return m
		},
		"unknown field": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, "{", `{"path":"private",`, 1)
			return m
		},
		"duplicate key": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, "{", `{"scenario":"hello-desktop",`, 1)
			return m
		},
		"capture field": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, "{", `{"recording":"private",`, 1)
			return m
		},
		"wrong scenario": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, "hello-desktop", "other", 1)
			return m
		},
		"wrong installer": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, strings.Repeat("a", 64), strings.Repeat("e", 64), 1)
			return m
		},
		"wrong synthetic": func(m []member) []member {
			m[1].data = strings.Replace(m[1].data, "disposable-synthetic", "other", 1)
			return m
		},
		"malformed": func(m []member) []member { m[1].data = "{}{"; return m },
		"expansion": func(m []member) []member { m[1].data += strings.Repeat(" ", jobcase.MaxLifecycleBytes); return m },
	} {
		t.Run(name, func(t *testing.T) {
			_, ok := matchesLifecycleQualification(archive(damage(append([]member(nil), valid...))), job, result)
			require.False(t, ok)
		})
	}
}
