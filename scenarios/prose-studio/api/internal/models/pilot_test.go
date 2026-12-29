package models

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Opt-in, offline preparation of a retained, isolated reviewed corpus. No
// automatic authorization, execution, voting or catalog promotion.
func TestPrepareReviewedPilot(t *testing.T) {
	source := os.Getenv("PROSE_STUDIO_PILOT_SAMPLES")
	if source == "" {
		t.Skip("requires explicitly reviewed pilot samples")
	}
	require.NotEqual(t, "off", os.Getenv("PROSE_STUDIO_TRAINING"))
	parent := os.Getenv("PROSE_STUDIO_PILOT_DIR")
	require.True(t, filepath.IsAbs(parent))
	raw, err := os.ReadFile(source)
	require.NoError(t, err)
	var fields []SampleFields
	require.NoError(t, json.Unmarshal(raw, &fields))
	var rows []Sample
	for i, field := range fields {
		row := Sample{ID: fmt.Sprintf("passage-%d", i), Revision: 1, SampleFields: field}
		require.NoError(t, row.validate())
		rows = append(rows, row)
	}
	require.Empty(t, audit(rows))
	root, err := os.MkdirTemp(parent, "studio-pilot-")
	require.NoError(t, err)
	t.Log("retaining isolated Forge pilot", root)
	for _, name := range []string{"models", "toolchain"} {
		require.NoError(t, os.Symlink(filepath.Join(forgeRoot(), name), filepath.Join(root, name)))
	}
	t.Setenv("MODEL_FORGE_ROOT", root)
	t.Setenv("MODEL_FORGE_DATA_ROOT", filepath.Join(root, "datasets"))
	run := newForgeRunner()
	file, err := freeze(t.Context(), run, Corpus{ID: "reviewed-pilot"}, rows)
	require.NoError(t, err)
	bases := writingBases()
	require.NotEmpty(t, bases)
	job, err := createTrainingJob(t.Context(), run, file, bases[0], os.Getenv("PROSE_STUDIO_FORGE_RECIPE"))
	require.NoError(t, err)
	id := job["jobId"].(string)
	plan, err := loadEvaluationPlan(id, job["plan"].(string))
	require.NoError(t, err)
	require.Equal(t, ".safetensors", filepath.Ext(plan.Base.Files[0].Path))
	receipt, err := (trainingStore{forge: run}).status(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, plan.SHA, receipt.SHA)
	preview, err := run(t.Context(), "jobs", "run", "--id", id, "--dry-run", "--verify-digests", "--json")
	require.NoError(t, err)
	var dry struct {
		SHA string `json:"plan_sha256"`
	}
	require.NoError(t, json.Unmarshal(preview, &dry))
	require.Equal(t, plan.SHA, dry.SHA)
	t.Log("job", id, "dry run plan sha256", plan.SHA)
	t.Log("recipe", job["recipe"], "base", job["base"], "tokenization", encode(job["tokenization"]))
	t.Log("evaluation memory bytes", plan.Capacity.RAM, plan.Capacity.VRAM)
}

func TestRecordedEvaluationUsesLedgerDecision(t *testing.T) {
	for _, decision := range []string{"rejected", "evaluated", "exported"} {
		store := trainingStore{forge: func(_ context.Context, _ ...string) ([]byte, error) {
			return json.Marshal(jobRecord{ID: "guide", SHA: checksum("plan"), State: decision})
		}}
		state, message, next := store.recordedEvaluation(t.Context(), "guide")
		if decision == "exported" {
			require.Equal(t, "unverified", state)
		} else {
			require.Equal(t, decision, state)
		}
		if decision == "rejected" {
			require.Zero(t, next)
			require.Contains(t, message, "unchanged")
		}
	}
}

func TestWeightIdentityBeforeLicense(t *testing.T) {
	dir := t.TempDir()
	var files []object
	for _, name := range []string{"LICENSE", "config.json", "shard-1.safetensors", "shard-2.safetensors"} {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte(name), 0600))
		files = append(files, object{"path": path, "sha256": checksum(name), "bytes": len(name)})
	}
	var receipt acquisition
	require.NoError(t, json.Unmarshal([]byte(encode(object{"files": files})), &receipt))
	pins := receipt.localFiles(dir)
	require.Len(t, pins, 4)
	require.Equal(t, checksum("shard-1.safetensors"), pins[0]["sha256"])
	require.Equal(t, checksum("shard-2.safetensors"), pins[1]["sha256"])
	require.Equal(t, checksum("LICENSE"), pins[2]["sha256"])
}

func TestReplayRejectsChangedIdentityAndText(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("requires Python 3")
	}
	// No model import, network or GPU is needed to exercise the receipt checks.
	code := evaluator + `
import copy
reference = dict(job_id='guide', case_manifest_sha256='cases', candidate_digest='adapter',
                 base_digest='weights', grader_revision='v1',
                 cases=[dict(case_id='one',base_output='a',candidate_output='b')])
assert check_replay(reference,reference)['different_pairs']==1
for defect in ('digest','answer','duplicate'):
    actual=copy.deepcopy(reference)
    if defect=='digest':
        actual['base_digest']='other'
    elif defect=='answer':
        actual['cases'][0]['candidate_output']='changed'
    else:
        actual['cases']*=2
    try:
        check_replay(reference,actual)
    except ValueError:
        continue
    raise AssertionError(defect)
`
	cmd := exec.CommandContext(t.Context(), python, "-I", "-c", "import sys; exec(sys.stdin.read(), {'__name__':'test'})")
	cmd.Stdin = strings.NewReader(code)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}
