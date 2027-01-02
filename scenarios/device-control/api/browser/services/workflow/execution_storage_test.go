package workflow

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/executor"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/paths"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestRoutedExecutionStorage(t *testing.T) {
	primary, leased := t.TempDir(), t.TempDir()
	roots := filerouting.New(storage.Paths{DataDir: primary})
	require.NoError(t, roots.InstallTestRoots(storage.Paths{DataDir: leased}, "lease-a", time.Minute))
	routed, err := roots.PinTestRoots(coredb.WithTestModeRequest(context.Background(), "lease-a", func(context.Context) bool { return true }), "lease-a")
	require.NoError(t, err)
	provider := paths.BrowserRoots{Routes: roots}
	svc, repo, _ := newCompletionFixture(t, "saved", nil)
	svc.recordings = provider
	row := database.ExecutionIndex{ID: uuid.New(), WorkflowID: repo.workflow.ID, Status: database.ExecutionStatusRunning}
	require.NoError(t, svc.createExecution(routed, &row, &basexecution.Execution{WorkflowVersion: 7}))
	raw := filepath.Join(leased, "recordings", row.ID.String(), executionSnapshotFileName)
	if _, err := os.Stat(raw); err != nil {
		t.Error("routed receipt unavailable")
	}
	if _, err := os.Stat(filepath.Join(primary, "recordings")); !os.IsNotExist(err) {
		t.Error("a leased write or lock entered ordinary storage")
	}
	if _, err := svc.readExecutionSnapshot(context.Background(), &row); !errors.Is(err, database.ErrNotFound) {
		t.Error("ordinary context can see routed receipt")
	}
	receipt, err := svc.readExecutionSnapshot(routed, &row)
	require.NoError(t, err)
	require.EqualValues(t, 7, receipt.WorkflowVersion)
	if got := roots.LeaseStats(); got.TestRootWrites != 1 || got.PrimaryWritesDuringTestMode != 0 {
		t.Error("receipt was not attributed to its file lease")
	}
	video := filepath.Join(leased, "recordings", row.ID.String(), "artifacts", "videos", "test.webm")
	require.NoError(t, os.MkdirAll(filepath.Dir(video), 0700))
	require.NoError(t, os.WriteFile(video, []byte("video"), 0600))
	visible, err := svc.GetExecutionVideoArtifacts(routed, row.ID)
	require.NoError(t, err)
	if len(visible) != 1 {
		t.Error("routed video missing")
	}
	ordinary, err := svc.GetExecutionVideoArtifacts(context.Background(), row.ID)
	require.NoError(t, err)
	require.Empty(t, ordinary)
	out := t.TempDir()
	require.NoError(t, svc.exportVideoArtifacts(routed, row.ID, out))
	if _, err := os.Stat(filepath.Join(out, "videos", "test.webm")); err != nil {
		t.Error("routed video missing in export")
	}
	require.NoError(t, roots.ClearTestRoots("lease-a"))
	if _, err := svc.readExecutionSnapshot(routed, &row); err == nil {
		t.Error("stale lease read a receipt")
	}
	if err := svc.createExecution(routed, &database.ExecutionIndex{ID: uuid.New(), WorkflowID: repo.workflow.ID}, &basexecution.Execution{}); err == nil {
		t.Error("stale lease created another receipt")
	}
	if _, err := svc.GetExecutionVideoArtifacts(routed, row.ID); err == nil {
		t.Error("stale lease fell back to normal catalog")
	}
	if _, err := os.Stat(filepath.Join(primary, "recordings")); !os.IsNotExist(err) {
		t.Error("stale lease touched ordinary storage")
	}
}

func TestPrivateProfileStaysInRunner(t *testing.T) {
	const sentinel = "only-in-runner-fixture"
	svc, repo, _ := newCompletionFixture(t, "saved", func(context.Context, executor.Request) error { return errors.New("fixture failure") })
	p := &basexecution.ExecutionParameters{BrowserProfile: &basbase.BrowserProfile{
		ExtraHeaders:  map[string]string{"Authorization": sentinel, "Cookie": sentinel, "X-Private-Unknown": sentinel},
		HeaderOrigins: []string{"https://fixture.invalid"},
		Proxy:         &basbase.ProxySettings{Enabled: proto.Bool(true), Server: proto.String("https://" + sentinel + "@fixture.invalid"), Username: proto.String(sentinel), Password: proto.String(sentinel)},
	}}
	row := database.ExecutionIndex{ID: uuid.New(), WorkflowID: repo.workflow.ID, Status: database.ExecutionStatusFailed}
	receipt := &basexecution.Execution{WorkflowVersion: 1, Parameters: p}
	ctx := context.Background()
	require.NoError(t, svc.createExecution(ctx, &row, receipt))
	if p.BrowserProfile.GetExtraHeaders()["Cookie"] != sentinel || p.BrowserProfile.GetProxy().GetPassword() != sentinel {
		t.Error("filter mutated the active browser request")
	}
	file := executionSnapshotPath(testExecutionRoot(t, svc), row.ID)
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	if bytes.Contains(raw, []byte(sentinel)) {
		t.Error("private browser input stored in receipt")
	}
	// Simulate a previous version's private receipt, without migrating it.
	previous, err := protojson.Marshal(&basexecution.Execution{WorkflowVersion: 1, Parameters: p, ExecutionId: row.ID.String(), WorkflowId: row.WorkflowID.String()})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(file, previous, 0600))
	hydrated, err := svc.HydrateExecutionProto(ctx, &row)
	require.NoError(t, err)
	if strings.Contains(hydrated.String(), sentinel) {
		t.Error("private browser input returned by execution details")
	}
	after, err := os.ReadFile(file)
	require.NoError(t, err)
	if !bytes.Equal(after, previous) {
		t.Error("legacy receipt was rewritten")
	}
}

func testExecutionRoot(t *testing.T, svc *WorkflowService) string {
	t.Helper()
	root, err := svc.executionRoot(context.Background())
	require.NoError(t, err)
	return root
}

func TestResumePrivateHeadersRequireFreshRun(t *testing.T) {
	const marker = "synthetic-private-profile-value"
	seen := false
	svc, repo, _ := newCompletionFixture(t, "saved", func(_ context.Context, req executor.Request) error {
		seen = req.BrowserProfile != nil && req.BrowserProfile.ExtraHeaders["X-Private-Fixture"] == marker
		return errors.New("fixture failure")
	})
	id := prepareResumableMetadataFixture(t, svc, repo, &basexecution.ExecutionParameters{BrowserProfile: &basbase.BrowserProfile{
		HeaderOrigins: []string{"https://fixture.invalid"}, ExtraHeaders: map[string]string{"X-Private-Fixture": marker},
	}})
	require.True(t, seen)
	raw, err := os.ReadFile(executionSnapshotPath(testExecutionRoot(t, svc), id))
	require.NoError(t, err)
	if bytes.Contains(raw, []byte(marker)) {
		t.Fatal("private header entered the saved receipt")
	}
	svc.executor = completionExecutor(func(_ context.Context, _ executor.Request) error {
		t.Error("private inputs silently replayed or dropped")
		return nil
	})
	_, err = svc.ResumeExecution(context.Background(), id, nil)
	require.ErrorIs(t, err, ErrExecutionNotResumable)
	require.Equal(t, id, repo.index.ID)
}

func TestExecutionDetailsExposeOnlyPublicSettings(t *testing.T) {
	const marker = "private-recovery-fixture"
	svc, repo, _ := newCompletionFixture(t, "saved", nil)
	row := database.ExecutionIndex{ID: uuid.New(), WorkflowID: repo.workflow.ID, Status: database.ExecutionStatusCompleted, ResultPath: marker}
	id := uuid.NewString()
	p := &basexecution.ExecutionParameters{
		StartUrl: proto.String(marker), Variables: map[string]string{"login": marker}, ProjectRoot: proto.String(marker), UserAgent: proto.String(marker),
		SessionProfileId: proto.String(marker), SaveSessionProfileId: proto.String(marker),
		InitialParams:  contracts.ToJsonValueMap(map[string]any{"input": marker}),
		InitialStore:   contracts.ToJsonValueMap(map[string]any{"token": marker}),
		Env:            contracts.ToJsonValueMap(map[string]any{"private": marker, "cl2_target_machine_id": "machine", "cl2_target_node_id": "node", "cl2_target_generation": int64(23)}),
		ArtifactConfig: &basexecution.ArtifactCollectionConfig{CollectScreenshots: proto.Bool(false)},
		BrowserProfile: &basbase.BrowserProfile{
			Fingerprint:      &basbase.FingerprintSettings{ViewportWidth: proto.Int32(1080), Locale: proto.String("de-DE"), UserAgent: proto.String(marker), Latitude: proto.Float64(33.125)},
			MotionPreference: proto.String("reduce"),
			ExtraHeaders:     map[string]string{"Authorization": marker}, HeaderOrigins: []string{marker}, Proxy: &basbase.ProxySettings{Password: proto.String(marker)},
			Simulation: &basbase.BrowserSimulation{CpuSlowdown: 4},
		},
	}
	old := &basexecution.Execution{
		ExecutionId: row.ID.String(), WorkflowId: row.WorkflowID.String(), WorkflowVersion: 4, Parameters: p,
		TriggerMetadata: &basexecution.TriggerMetadata{ScheduleId: &id, SourceIp: proto.String(marker), UserAgent: proto.String(marker)},
		Result:          &basexecution.ExecutionResult{Success: true, FinalUrl: proto.String(marker), ExtractedData: p.InitialParams},
	}
	path := executionSnapshotPath(testExecutionRoot(t, svc), row.ID)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	raw, err := protojson.Marshal(old)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, 0600))
	got, err := svc.HydrateExecutionProto(t.Context(), &row)
	require.NoError(t, err)
	if strings.Contains(got.String(), marker) || got.GetParameters().GetBrowserProfile().GetFingerprint().Latitude != nil {
		t.Error("private admission data entered the execution response")
	}
	require.Equal(t, id, got.GetTriggerMetadata().GetScheduleId())
	require.True(t, got.GetResult().GetSuccess())
	require.EqualValues(t, 4, got.GetWorkflowVersion())
	params := got.GetParameters()
	require.NotNil(t, params.GetArtifactConfig().CollectScreenshots)
	require.False(t, params.GetArtifactConfig().GetCollectScreenshots())
	require.Len(t, params.GetEnv(), 3)
	require.EqualValues(t, 23, params.GetEnv()["cl2_target_generation"].GetIntValue())
	require.Equal(t, "machine", params.GetEnv()["cl2_target_machine_id"].GetStringValue())
	require.Equal(t, "node", params.GetEnv()["cl2_target_node_id"].GetStringValue())
	profile := params.GetBrowserProfile()
	require.Equal(t, "reduce", profile.GetMotionPreference())
	require.EqualValues(t, 4, profile.GetSimulation().GetCpuSlowdown())
	require.Equal(t, "de-DE", profile.GetFingerprint().GetLocale())
	require.EqualValues(t, 1080, profile.GetFingerprint().GetViewportWidth())
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.True(t, bytes.Equal(raw, after), "reading a legacy receipt must leave the recovery data intact")
	for _, field := range []*string{&old.ExecutionId, &old.WorkflowId} {
		previous := *field
		*field = uuid.NewString()
		raw, err = protojson.Marshal(old)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, raw, 0600))
		visible, err := svc.HydrateExecutionProto(t.Context(), &row)
		require.NoError(t, err)
		require.Equal(t, row.ID.String(), visible.GetExecutionId())
		if visible.Parameters != nil || visible.WorkflowVersion != 0 || visible.Result != nil {
			t.Error("associated another execution's receipt with this record")
		}
		*field = previous
	}
}

func TestExecutionDetailsRequireCompleteScalarTargetIdentity(t *testing.T) {
	for _, env := range []map[string]any{
		{"cl2_target_machine_id": "machine", "cl2_target_node_id": "node"},
		{"cl2_target_machine_id": "machine", "cl2_target_node_id": "node", "cl2_target_generation": "private"},
		{"cl2_target_machine_id": map[string]any{"token": "private"}, "cl2_target_node_id": "node", "cl2_target_generation": int64(3)},
	} {
		require.Empty(t, publicExecutionParameters(&basexecution.ExecutionParameters{Env: contracts.ToJsonValueMap(env)}).Env)
	}
}
