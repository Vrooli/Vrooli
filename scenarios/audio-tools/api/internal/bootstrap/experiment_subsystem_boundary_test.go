//go:build !audio_lab

package bootstrap

import (
	"context"
	"encoding/json"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"audio-tools/internal/acceptance"
	"audio-tools/internal/conformance"
	"audio-tools/internal/modelcatalog"
	"audio-tools/internal/modelpromotion"
	trustfloor "audio-tools/internal/qualification"
	"audio-tools/internal/testutil/mocks"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
)

func TestProductExperimentProjectionsDoNotInitializeLabArtifacts(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	db, _, err := OpenDB(context.Background(), Env{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	ctx := context.Background()
	subsystem := buildExperimentSubsystem(ctx, Env{EnableLabAPI: false}, db, &mocks.FakeLogger{}, nil, nil, nil, nil, nil)
	require.Nil(t, subsystem.labRuntime, "product build must not construct lab service or worker dependencies")
	require.NotNil(t, subsystem.corpusCounter)
	require.NotNil(t, subsystem.experimentCounter)
	require.NotNil(t, subsystem.qualificationEvidence)

	now := time.Now().UTC()
	counts, err := subsystem.experimentCounter.CountCreatedInRange(ctx, now.Add(-time.Hour), now.Add(time.Hour))
	require.NoError(t, err)
	require.Zero(t, counts.Experiments)
	require.Zero(t, counts.Runs)
	clipCount, err := subsystem.corpusCounter.CountClipsCreatedInWindow(ctx, now.Add(-time.Hour), now.Add(time.Hour))
	require.NoError(t, err)
	require.Zero(t, clipCount)
	evidence, err := subsystem.qualificationEvidence.ListQualificationEvidence(ctx, trustfloor.QualificationEvidenceFilter{})
	require.NoError(t, err)
	require.Empty(t, evidence)

	catalog := modelcatalog.Default()
	model, ok := catalog.ByID("whisper-small")
	require.True(t, ok)
	run := conformance.Run{
		RunID: "fixture-paced-owner", Lane: conformance.LaneRealtime, DurationMs: trustfloor.MinimumRealtimeLatencyDuration,
		Turns: trustfloor.MinimumRealtimeLatencyAttempts, Code: conformance.Code{Server: "fixture-build"},
		Cell: conformance.Cell{EngineID: "whisper-local", ModelID: model.ID, Strategy: "passthrough"},
	}
	for _, name := range trustfloor.RealtimeLatencyAssertions() {
		run.Assertions = append(run.Assertions, conformance.Measured(name, true, "fixture observation"))
	}
	payload, err := acceptance.MachineJSON(run, "D1", acceptance.Cohort, acceptance.Policy, acceptance.ClaimsForRealtimeRun(run))
	require.NoError(t, err)
	var envelope map[string]any
	require.NoError(t, json.Unmarshal(payload, &envelope))
	envelope["browser_product_path"] = true
	payload, err = json.Marshal(envelope)
	require.NoError(t, err)
	owner := trustfloor.NewSQLiteEvidenceRepository(db, schedule.System())
	saved, err := owner.CreateQualificationEvidence(ctx, trustfloor.QualificationEvidence{
		ModelID: model.ID, EngineID: "whisper-local", Strategy: "passthrough", PolicyProfile: "default",
		Kind: trustfloor.QualificationBrowserProductPath, ArtifactRef: "fixture:latency", Passed: true, MachineJSON: payload,
	})
	require.NoError(t, err)
	resolver := modelpromotion.ExperimentResolver{Store: subsystem.qualificationEvidence, Catalog: catalog}
	receipt, err := resolver.ResolvePromotionReceipt(ctx, modelpromotion.FacetLatency, saved.ID, model)
	require.NoError(t, err)
	require.Equal(t, saved.ID, receipt.Reference)

	var artifactDirs []string
	require.NoError(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() && (entry.Name() == "corpus-blobs" || entry.Name() == "experiment-blobs") {
			artifactDirs = append(artifactDirs, path)
		}
		return nil
	}))
	require.Empty(t, artifactDirs, "product boot must not create lab artifact stores")
}
