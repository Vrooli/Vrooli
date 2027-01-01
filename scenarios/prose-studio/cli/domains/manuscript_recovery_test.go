package domains

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type recoveryRecordedClient struct {
	calls []string
	body  string
	err   error
}

func (c *recoveryRecordedClient) RequestWithHeaders(method, path string, _ url.Values, _ any, _ map[string]string) ([]byte, error) {
	c.calls = append(c.calls, method+" "+path)
	if c.err != nil {
		return nil, c.err
	}
	return []byte(c.body), nil
}

func TestManuscriptPausedFailedRunNamesValidRunAndRecoveryCommand(t *testing.T) {
	var events bytes.Buffer
	s := manuscriptSession{events: json.NewEncoder(&events), seen: map[string]bool{}}
	q := manuscriptRequest{ID: "request-1", RunID: "run-1", Status: "failed", Error: "chapter incomplete: beat 2 of 4 failed"}
	err := s.paused(q, "failed: chapter incomplete")
	require.Error(t, err)
	require.Contains(t, err.Error(), "request-1")
	require.Contains(t, err.Error(), "run-1")
	require.Contains(t, err.Error(), "prose-studio write manuscript --recover run-1 --out NEW_FILE")

	var event map[string]any
	require.NoError(t, json.Unmarshal(events.Bytes(), &event))
	require.Equal(t, "paused", event["event"])
	require.Equal(t, "request-1", event["requestId"])
	require.Equal(t, "run-1", event["runId"])
	require.Equal(t, "prose-studio write manuscript --recover run-1 --out NEW_FILE", event["recoveryCommand"])
	require.NotContains(t, events.String(), "private accepted prose")

	events.Reset()
	q = manuscriptRequest{ID: "request-2", RunID: "bad/run", Status: "failed"}
	err = s.paused(q, "failed: no run")
	require.Error(t, err)
	var invalid map[string]any
	require.NoError(t, json.Unmarshal(events.Bytes(), &invalid))
	require.NotContains(t, invalid, "runId")
	require.NotContains(t, invalid, "recoveryCommand")
	require.NotContains(t, err.Error(), "bad/run")
}

func TestManuscriptPausedAvailableProposalDoesNotOfferPartialRecovery(t *testing.T) {
	var events bytes.Buffer
	s := manuscriptSession{events: json.NewEncoder(&events), seen: map[string]bool{}}
	q := manuscriptRequest{ID: "request-3", RunID: "run-3", Status: "available"}
	require.Error(t, s.paused(q, "missing draft"))
	var event map[string]any
	require.NoError(t, json.Unmarshal(events.Bytes(), &event))
	require.Equal(t, "run-3", event["runId"])
	require.NotContains(t, event, "recoveryCommand")
}

func TestManuscriptRecoverAcceptedPartialProseIntoNewPrivateFile(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "partial.md")
	client := &recoveryRecordedClient{body: `{"id":"run-1","status":"failed","error":"chapter incomplete","acceptedProse":"Earlier accepted beat prose that stays off the terminal."}`}
	var output bytes.Buffer
	err := manuscriptCommand(client, []string{"--recover", "run-1", "--out", outPath}, &output)
	require.NoError(t, err)
	require.Equal(t, []string{"GET /studio/runs/run-1"}, client.calls)

	data, err := os.ReadFile(outPath)
	require.NoError(t, err)
	content := string(data)
	require.Contains(t, content, "Earlier accepted beat prose that stays off the terminal.")
	require.Contains(t, content, "partial")
	require.Contains(t, content, "not a complete chapter")
	require.Contains(t, content, "not accepted or published")
	info, err := os.Stat(outPath)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())

	require.NotContains(t, output.String(), "Earlier accepted beat prose")
	var event map[string]any
	require.NoError(t, json.Unmarshal(output.Bytes(), &event))
	require.Equal(t, "recovered", event["event"])
	require.Equal(t, "run-1", event["runId"])
	require.Equal(t, true, event["partial"])
	require.Equal(t, false, event["complete"])
	require.Contains(t, event["notice"], "not a complete chapter")
}

func TestManuscriptRecoverRejectsMissingIDAndConflictingFlags(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "partial.md")
	for _, args := range [][]string{
		{"--recover", "", "--out", outPath},
		{"--recover", "..", "--out", outPath},
		{"--recover", "run-1"},
		{"--recover", "run-1", "--out", ""},
		{"--recover", "run-1", "--out", outPath, "--plan", "plan.json"},
		{"--recover", "run-1", "--out", outPath, "--limit", "1"},
	} {
		client := &recoveryRecordedClient{}
		var output bytes.Buffer
		err := manuscriptCommand(client, args, &output)
		require.Error(t, err, "%q", args)
		require.Empty(t, client.calls, "%q", args)
	}
	_, err := os.Stat(outPath)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestManuscriptRecoverRejectsUnavailablePartialAndInvalidResponses(t *testing.T) {
	cases := []struct {
		name, body, want string
	}{
		{"missing partial", `{"id":"run-1","status":"failed"}`, "no accepted partial prose"},
		{"whitespace partial", `{"id":"run-1","status":"failed","acceptedProse":"  \n "}`, "no accepted partial prose"},
		{"not failed", `{"id":"run-1","status":"done","acceptedProse":"private prose"}`, "only a failed staged chapter"},
		{"completed draft", `{"id":"run-1","status":"failed","drafts":["complete"],"acceptedProse":"private prose"}`, "refusing partial recovery"},
		{"malformed", `{`, "invalid run response"},
		{"missing id", `{"status":"failed","acceptedProse":"private prose"}`, "invalid run response"},
		{"missing status", `{"id":"run-1","acceptedProse":"private prose"}`, "invalid run response"},
		{"unknown status", `{"id":"run-1","status":"private prose","acceptedProse":"private prose"}`, "invalid run response"},
		{"mismatched id", `{"id":"run-2","status":"failed","acceptedProse":"private prose"}`, "run ID does not match"},
		{"trailing data", `{"id":"run-1","status":"failed","acceptedProse":"private prose"} extra`, "invalid run response"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			outPath := filepath.Join(dir, "partial.md")
			client := &recoveryRecordedClient{body: tc.body}
			var output bytes.Buffer
			err := manuscriptCommand(client, []string{"--recover", "run-1", "--out", outPath}, &output)
			require.ErrorContains(t, err, tc.want)
			require.Equal(t, []string{"GET /studio/runs/run-1"}, client.calls)
			require.NotContains(t, output.String(), "private prose")
			_, statErr := os.Stat(outPath)
			require.ErrorIs(t, statErr, os.ErrNotExist)
		})
	}
}

func TestManuscriptRecoverPropagatesReadFailureAndNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "existing.md")
	require.NoError(t, os.WriteFile(outPath, []byte("keep me"), 0600))

	client := &recoveryRecordedClient{body: `{"id":"run-1","status":"failed","acceptedProse":"private prose"}`}
	var output bytes.Buffer
	err := manuscriptCommand(client, []string{"--recover", "run-1", "--out", outPath}, &output)
	require.ErrorIs(t, err, os.ErrExist)
	require.NotContains(t, output.String(), "private prose")
	data, readErr := os.ReadFile(outPath)
	require.NoError(t, readErr)
	require.Equal(t, "keep me", string(data))

	client = &recoveryRecordedClient{err: errors.New("desk unavailable")}
	missingOut := filepath.Join(dir, "missing.md")
	output.Reset()
	err = manuscriptCommand(client, []string{"--recover", "run-1", "--out", missingOut}, &output)
	require.ErrorContains(t, err, "desk unavailable")
	require.NotContains(t, output.String(), "private prose")
	_, statErr := os.Stat(missingOut)
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestManuscriptRecoveryCommandIsUsableAfterPause(t *testing.T) {
	var events bytes.Buffer
	s := manuscriptSession{events: json.NewEncoder(&events), seen: map[string]bool{}}
	q := manuscriptRequest{ID: "request-1", RunID: "run-1", Status: "failed"}
	require.Error(t, s.paused(q, "failed: chapter incomplete"))
	var event map[string]any
	require.NoError(t, json.Unmarshal(events.Bytes(), &event))
	command := event["recoveryCommand"].(string)
	fields := strings.Fields(command)
	require.Contains(t, fields, "--recover")
	require.Contains(t, fields, "run-1")
	require.Contains(t, fields, "--out")

	dir := t.TempDir()
	replace := filepath.Join(dir, "recovered.md")
	fields[len(fields)-1] = replace
	client := &recoveryRecordedClient{body: `{"id":"run-1","status":"failed","acceptedProse":"one accepted beat"}`}
	var output bytes.Buffer
	require.NoError(t, manuscriptCommand(client, fields[3:], &output))
	data, err := os.ReadFile(replace)
	require.NoError(t, err)
	require.Contains(t, string(data), "one accepted beat")
	require.Contains(t, string(data), "not a complete chapter")
}
