package ops

import (
	"audio-tools/internal/evidence"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestImportRejectionChecksLockedTakesAndPersistsVeto(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	source := filepath.Join(dir, "source.db")
	target := filepath.Join(dir, "target.db")
	store, err := evidence.Open(source)
	require.NoError(t, err)
	const route = "candidate-v7"
	const version = "candidate@v7"
	rec := dictateRecord(t, dir, route, "gpu", "abc", "the quick brown fox jumps over the lazy dog", 50, "")
	rec.Metadata = map[string]any{"candidate_version": version, "hypothesis_text": rec.HypothesisText}
	take, err := IngestProducerRecord(ctx, store, evidence.DefaultSensors(), rec)
	require.NoError(t, err)
	req := evidence.ChoiceRequest{Job: evidence.JobDictate, Platform: rec.Platform, Condition: rec.Condition}
	before, err := evidence.Select(ctx, store, evidence.DefaultRule(), req)
	require.NoError(t, err)
	require.True(t, before.Degraded)
	require.NotContains(t, before.Reason, "rejected:")
	require.NoError(t, store.Close())
	raw, err := os.ReadFile(source)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(target, raw, 0600))
	write := func(name string, data any) controlFile {
		b, err := json.Marshal(data)
		require.NoError(t, err)
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, b, 0600))
		digest, err := digestFile(path)
		require.NoError(t, err)
		return controlFile{path, digest}
	}
	dbDigest, err := digestFile(source)
	require.NoError(t, err)
	db := controlFile{source, dbDigest}
	frozen := write("frozen.json", map[string]any{"cases": []any{map[string]string{"case_key": rec.CaseKey, "reference": rec.ReferenceText}}})
	tier := write("tier.json", map[string]string{"name": "test"})
	lock := write("lock.json", map[string]any{"schema": "audio-tools.evidence-lock/v1", "files": []controlFile{db, frozen, tier}})
	promoted := false
	one := 1
	r := controlResult{Schema: "audio-tools.control-result/v2", Job: rec.Job, Route: route, Version: version, Platform: rec.Platform, Condition: rec.Condition,
		Scope: "fixed_reference", Critic: "critic:au5-dictation-v2", Decision: "reject", Promoted: &promoted, Comparisons: 1, Critical: &one,
		DB: db, Frozen: frozen, Tier: tier, Lock: lock, Cases: []controlCase{{Key: rec.CaseKey, Take: take.TakeID, Reference: rec.ReferenceText, Hypothesis: rec.HypothesisText, Critical: &one}}}
	for _, version := range []string{"critic:au5-dictation-v2", "critic:au5-dictation-v3", "critic:au5-dictation-v4"} {
		r.Critic = version
		require.NoError(t, r.verify(ctx, lock.Path))
	}
	report := write("report.json", r)
	_, err = ImportRejection(ctx, source, lock.Path, report.Path)
	require.ErrorContains(t, err, "locked source")
	for _, mutate := range []func(*controlResult){
		func(c *controlResult) { c.Critic = "unknown" },
		func(c *controlResult) { c.Route = "wrong" },
		func(c *controlResult) { c.Version = "wrong" },
		func(c *controlResult) { c.Comparisons = 2 },
		func(c *controlResult) { c.DB.SHA256 = "wrong" },
		func(c *controlResult) { c.Decision = "keep" },
	} {
		bad := r
		mutate(&bad)
		_, err := ImportRejection(ctx, target, lock.Path, write("bad.json", bad).Path)
		require.Error(t, err)
	}
	for i := 0; i < 2; i++ {
		_, err = ImportRejection(ctx, target, lock.Path, report.Path)
		require.NoError(t, err)
	}
	store, err = evidence.Open(target)
	require.NoError(t, err)
	defer store.Close()
	after, err := evidence.Select(ctx, store, evidence.DefaultRule(), req)
	require.NoError(t, err)
	require.True(t, after.Degraded)
	require.Contains(t, after.Reason, report.SHA256)
	require.Contains(t, after.Reason, "rejected:"+version)
}
