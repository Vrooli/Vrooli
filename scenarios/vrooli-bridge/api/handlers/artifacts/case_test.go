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
