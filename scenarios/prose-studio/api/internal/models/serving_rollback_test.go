package models

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func voiceCount(t *testing.T, f voiceFixture) int {
	t.Helper()
	var count int
	require.NoError(t, f.db.QueryRow("SELECT count(*) FROM training_voices").Scan(&count))
	return count
}

func TestPromoteFailsBeforeCatalogCommitWhenAdapterCannotServe(t *testing.T) {
	for _, test := range []struct {
		name      string
		failCheck bool
		badRecipe bool
	}{
		{name: "adapter not ready", failCheck: true},
		{name: "materialized recipe mismatch", badRecipe: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newVoiceFixture(t)
			owner := &pilot{}
			startPilot(t, owner)
			var calls []string
			custom := func(args []string) ([]byte, bool, error) {
				key := args[0] + " " + args[1]
				switch {
				case key == "adapters check" && test.failCheck:
					return adapterCheckJSON(f, false), true, nil
				case key == "adapters materialize" && test.badRecipe:
					out := materializeJSON(t, f, args)
					modelfile := filepath.Join(servingFlagValue(args, "--out"), "Modelfile")
					require.NoError(t, os.WriteFile(modelfile, []byte("FROM wrong\nADAPTER wrong\n"), 0600))
					return out, true, nil
				}
				return nil, false, nil
			}
			s := trainingStore{f.db, recordingRunner(t, f, &calls, custom)}
			_, e := s.promote(t.Context(), f.job, f.result, f.original, f.manifest, "gate")
			require.Error(t, e)
			require.NotContains(t, calls, "variants promote")
			require.NotContains(t, calls, "variants rollback")
			require.Equal(t, 0, voiceCount(t, f))
		})
	}
}

func TestPromoteRollsBackAfterReceiptPersistenceFailure(t *testing.T) {
	f := newVoiceFixture(t)
	owner := &pilot{}
	startPilot(t, owner)
	pointer := "prior"
	var calls []string
	custom := func(args []string) ([]byte, bool, error) {
		key := args[0] + " " + args[1]
		switch key {
		case "variants promote":
			pointer = f.job.ID
			return variantPromoteJSON(f), true, nil
		case "variants rollback":
			pointer = "prior"
			return []byte(encode(object{"current": object{"id": "prior", "role": pilotRole}})), true, nil
		}
		return nil, false, nil
	}
	_, e := f.db.Exec("CREATE TRIGGER deny_voice BEFORE INSERT ON training_voices BEGIN SELECT RAISE(ABORT,'deny'); END")
	require.NoError(t, e)
	s := trainingStore{f.db, recordingRunner(t, f, &calls, custom)}
	_, e = s.promote(t.Context(), f.job, f.result, f.original, f.manifest, "gate")
	require.Error(t, e)
	require.Equal(t, "prior", pointer)
	require.Contains(t, calls, "variants promote")
	require.Contains(t, calls, "variants rollback")
	require.Equal(t, 0, voiceCount(t, f))
}

func TestPromoteFailsClosedWhenFirstEverRoleHasNoRollback(t *testing.T) {
	for _, test := range []struct {
		name  string
		reply []byte
		err   error
	}{
		{name: "forge refuses no previous variant", err: errNoPreviousVariant},
		{name: "forge returns empty current", reply: []byte(`{"current":{"id":"","role":""}}`)},
		{name: "forge leaves promoted variant current", reply: []byte(encode(object{"current": object{"id": "voice-pilot", "role": pilotRole}}))},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newVoiceFixture(t)
			owner := &pilot{}
			startPilot(t, owner)
			pointer := "prior"
			var calls []string
			custom := func(args []string) ([]byte, bool, error) {
				key := args[0] + " " + args[1]
				switch key {
				case "variants promote":
					pointer = f.job.ID
					return variantPromoteJSON(f), true, nil
				case "variants rollback":
					if test.err != nil {
						return nil, true, test.err
					}
					return test.reply, true, nil
				}
				return nil, false, nil
			}
			_, e := f.db.Exec("CREATE TRIGGER deny_voice BEFORE INSERT ON training_voices BEGIN SELECT RAISE(ABORT,'deny'); END")
			require.NoError(t, e)
			s := trainingStore{f.db, recordingRunner(t, f, &calls, custom)}
			_, e = s.promote(t.Context(), f.job, f.result, f.original, f.manifest, "gate")
			require.Error(t, e)
			require.Contains(t, e.Error(), "No usable voice receipt was stored")
			require.Contains(t, calls, "variants rollback")
			require.Equal(t, 0, voiceCount(t, f))
			require.Equal(t, f.job.ID, pointer)
		})
	}
}

var errNoPreviousVariant = errors.New("variant \"voice-pilot\" has no previous variant to restore")

func TestMultiCaseCanaryRejectsSecondCase(t *testing.T) {
	f := newVoiceFixture(t)
	owner := &pilot{}
	startPilot(t, owner)
	f.result.Cases[1].Candidate = "A different sentence."
	var calls []string
	s := trainingStore{f.db, recordingRunner(t, f, &calls, nil)}
	_, e := s.promote(t.Context(), f.job, f.result, f.original, f.manifest, "gate")
	require.ErrorContains(t, e, "canary")
	require.NotContains(t, calls, "variants promote")
	require.NotContains(t, calls, "adapters check")
	f.result.Cases = f.result.Cases[:1]
	_, e = s.promote(t.Context(), f.job, f.result, f.original, f.manifest, "gate")
	require.ErrorContains(t, e, "At least two")
}

func TestDetachRevokedVoiceClearsRestoreChain(t *testing.T) {
	f := newVoiceFixture(t)
	owner := &pilot{}
	startPilot(t, owner)
	var calls []string
	s := trainingStore{f.db, recordingRunner(t, f, &calls, nil)}
	v, e := s.promote(t.Context(), f.job, f.result, f.original, f.manifest, "gate")
	require.NoError(t, e)
	_, e = f.db.Exec("INSERT INTO training_bindings VALUES('piece',?,?,'','')", v.Job, v.Receipt)
	require.NoError(t, e)
	_, e = f.db.Exec("UPDATE training_snapshots SET revoked=1")
	require.NoError(t, e)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/models/drafts/piece/voice", nil)
	req.SetPathValue("piece", "piece")
	req.Header.Set("Idempotency-Key", "detach-revoked")
	s.binding("detach", w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.True(t, strings.Contains(w.Body.String(), `"pieceId":"piece"`))
	var job, prior string
	require.NoError(t, f.db.QueryRow("SELECT job,prior_job FROM training_bindings WHERE piece='piece'").Scan(&job, &prior))
	require.Empty(t, job)
	require.Empty(t, prior)
	_, e = f.db.Exec("UPDATE training_snapshots SET revoked=0")
	require.NoError(t, e)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/models/drafts/piece/voice/rollback", nil)
	req.SetPathValue("piece", "piece")
	req.Header.Set("Idempotency-Key", "rollback-cleared")
	s.binding("rollback", w, req)
	require.Equal(t, http.StatusConflict, w.Code)
}
