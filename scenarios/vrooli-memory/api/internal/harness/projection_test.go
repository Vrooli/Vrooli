package harness

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vrooli-memory/internal/ledgerclient"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	localdb "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/scheduletest"
	sourcerecall "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall"
	recallconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall/recall_v1connect"
	scopes "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes"
	scopesc "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes/scopesv1connect"
)

type fakeRecall struct {
	hits     []*sourcerecall.RecallHit
	err      error
	revision string
	request  *sourcerecall.WakeRequest
}

func (f *fakeRecall) Wake(_ context.Context, request *connect.Request[sourcerecall.WakeRequest]) (*connect.Response[sourcerecall.WakeResponse], error) {
	f.request = request.Msg
	if f.err != nil {
		return nil, f.err
	}
	response := connect.NewResponse(&sourcerecall.WakeResponse{Hits: f.hits})
	response.Header().Set(ledgerclient.RevisionHeader, f.revision)
	return response, nil
}

func (*fakeRecall) Recall(context.Context, *connect.Request[sourcerecall.RecallRequest]) (*connect.Response[sourcerecall.RecallResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, nil)
}

func (*fakeRecall) Zoom(context.Context, *connect.Request[sourcerecall.ZoomRequest]) (*connect.Response[sourcerecall.ZoomResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, nil)
}

func (*fakeRecall) ListSiblingEvents(context.Context, *connect.Request[sourcerecall.ListSiblingEventsRequest]) (*connect.Response[sourcerecall.ListSiblingEventsResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, nil)
}

var _ recallconnect.RecallServiceClient = (*fakeRecall)(nil)

func newProjectionTest(t *testing.T, wake recallconnect.RecallServiceClient, path string) (*Projector, *sql.DB) {
	return newProjectionTestAt(t, wake, path, scheduletest.New(time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)))
}

func newProjectionTestAt(t *testing.T, wake recallconnect.RecallServiceClient, path string, clk schedule.Clock) (*Projector, *sql.DB) {
	t.Helper()
	db := localdb.NewSQLite(t)
	_, err := db.Exec(Schema())
	require.NoError(t, err)
	p := NewProjectorWithClock(db, wake, clk)
	p.targets["claude-code"] = projectionTarget{Runtime: "claude-code", Path: path, Cap: 4096, LineCap: 12}
	return p, db
}

func TestProjectionTimestampUsesInjectedClock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MEMORY.md")
	instant := time.Date(2035, 2, 3, 4, 5, 6, 7, time.UTC)
	p, db := newProjectionTestAt(t, &fakeRecall{}, path, scheduletest.New(instant))
	defer db.Close()

	_, err := p.Project(context.Background(), "claude-code", false)
	require.NoError(t, err)
	var updatedAt string
	require.NoError(t, db.QueryRow(`SELECT updated_at FROM harness_projections WHERE runtime=?`, "claude-code").Scan(&updatedAt))
	require.Equal(t, instant.Format(time.RFC3339Nano), updatedAt)
}

func TestProjectionPersistsOnlyLiveLookup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MEMORY.md")
	wake := &fakeRecall{hits: []*sourcerecall.RecallHit{{Text: "remote durable memory"}}}
	p, db := newProjectionTest(t, wake, path)
	defer db.Close()
	result, err := p.Project(context.Background(), "claude-code", false)
	require.NoError(t, err)
	require.Contains(t, result.Content, "vrooli-memory recall wake")
	require.NotContains(t, result.Content, "remote durable memory")
	require.Nil(t, wake.request)
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(got), wakeStart)
}

func TestProjectionMigratesStaleBlockDuringOutage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MEMORY.md")
	original := generatedHeader + "# Unified Vrooli Memory\n\n" + wakeStart + "\n- last successful wake\n\n" + wakeEnd + "\n"
	require.NoError(t, os.WriteFile(path, []byte(original), 0o600))
	p, db := newProjectionTest(t, &fakeRecall{err: &ledgerclient.UnavailableError{Operation: "wake", Err: errors.New("source stopped")}}, path)
	defer db.Close()
	require.NoError(t, p.Migrate(t.Context(), "claude-code"))
	got, readErr := os.ReadFile(path)
	require.NoError(t, readErr)
	require.NotContains(t, string(got), "last successful wake")
	require.Contains(t, string(got), "vrooli-memory recall wake")
	_, err := p.Project(t.Context(), "claude-code", true)
	require.True(t, ledgerclient.IsUnavailable(err))
}

type revokedWakePolicy struct{ scopesc.ScopesServiceClient }

func (revokedWakePolicy) GetPolicy(_ context.Context, req *connect.Request[scopes.GetPolicyRequest]) (*connect.Response[scopes.GetPolicyResponse], error) {
	if req.Header().Get(ledgerclient.ExpectedOperationHeader) != recallconnect.RecallServiceWakeProcedure || req.Header().Get(ledgerclient.ExpectedRevisionHeader) != "1.2" {
		return nil, connect.NewError(connect.CodeInternal, errors.New("wake release omitted the source policy revision"))
	}
	return nil, connect.NewError(connect.CodeAborted, errors.New("fixture revoked the wake evidence"))
}

func TestProjectionRevocationSuppressesLivePreview(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MEMORY.md")
	p, _ := newProjectionTest(t, &fakeRecall{hits: []*sourcerecall.RecallHit{{Text: "revoked wake material"}}, revision: "1.2"}, path)
	p.WithReadPolicy(revokedWakePolicy{})
	result, err := p.Project(t.Context(), "claude-code", true)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.Empty(t, result.Content)
	_, err = os.Stat(path)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestProjectionPreservesCuratedBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MEMORY.md")
	original := "# Curated\n\n" + wakeStart + "\nold\n" + wakeEnd + "\n## Tail\n"
	require.NoError(t, os.WriteFile(path, []byte(original), 0o600))
	p, db := newProjectionTest(t, &fakeRecall{hits: []*sourcerecall.RecallHit{{Text: "new generated memory"}}}, path)
	defer db.Close()
	_, err := p.Project(context.Background(), "claude-code", false)
	require.NoError(t, err)
	got, _ := os.ReadFile(path)
	require.Contains(t, string(got), "# Curated")
	require.Contains(t, string(got), "## Tail")
	require.Contains(t, string(got), "vrooli-memory recall wake")
	require.NotContains(t, string(got), "new generated memory")
	require.NotContains(t, string(got), "old\n")
}

func TestGeminiProjectionIsScopedToNativeMemorySection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "GEMINI.md")
	original := "# Curated instructions\n\n## Gemini Added Memories\nnative memory\n\n## Other content\npreserve this\n"
	require.NoError(t, os.WriteFile(path, []byte(original), 0o600))
	p, db := newProjectionTest(t, &fakeRecall{hits: []*sourcerecall.RecallHit{{Text: "generated memory"}}}, path)
	defer db.Close()
	p.targets["gemini"] = projectionTarget{Runtime: "gemini", Path: path, Section: "Gemini Added Memories", Cap: 4096, LineCap: 20}

	result, err := p.Project(context.Background(), "gemini", false)
	require.NoError(t, err)
	require.Contains(t, result.Content, "native memory")
	result, err = p.Project(context.Background(), "gemini", false)
	require.NoError(t, err)
	require.Contains(t, result.Content, "# Curated instructions")
	require.Contains(t, result.Content, "## Other content\npreserve this")
	require.Contains(t, result.Content, "native memory")
	require.Contains(t, result.Content, "vrooli-memory recall wake")
	require.NotContains(t, result.Content, "generated memory")
	require.Equal(t, 1, strings.Count(result.Content, wakeStart))
	sectionStart := strings.Index(result.Content, "## Gemini Added Memories")
	otherStart := strings.Index(result.Content, "## Other content")
	require.GreaterOrEqual(t, sectionStart, 0)
	require.Greater(t, otherStart, sectionStart)
	require.Less(t, strings.Index(result.Content, wakeStart), otherStart)
}

func TestProjectionTargetsExcludeCuratedInstructionFiles(t *testing.T) {
	db := localdb.NewSQLite(t)
	_, err := db.Exec(Schema())
	require.NoError(t, err)
	p := NewProjector(db, &fakeRecall{})
	defer db.Close()

	_, ok := p.Target("opencode")
	require.False(t, ok)
	codex, ok := p.Target("codex")
	require.True(t, ok)
	require.Contains(t, codex, filepath.Join(".codex", "memories"))
	require.NotContains(t, codex, "AGENTS.md")
}

func TestProjectionMigratesLegacyWholeFileProjection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MEMORY.md")
	legacy := legacyGeneratedHeader + "# Unified Vrooli Memory\n\n- stale generated entry\n"
	require.NoError(t, os.WriteFile(path, []byte(legacy), 0o600))
	p, db := newProjectionTest(t, &fakeRecall{hits: []*sourcerecall.RecallHit{{Text: "fresh generated memory"}}}, path)
	defer db.Close()

	result, err := p.Project(context.Background(), "claude-code", true)
	require.NoError(t, err)
	require.Contains(t, result.Content, "fresh generated memory")
	require.NotContains(t, result.Content, "stale generated entry")
	require.Equal(t, 1, strings.Count(result.Content, wakeStart))
	require.Equal(t, 1, strings.Count(result.Content, wakeEnd))
}

func TestProjectionRemovesLegacyPrefixBeforeExistingManagedBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MEMORY.md")
	legacy := legacyGeneratedHeader + "# Old generated content\n\n" + wakeStart + "\n- old wake\n" + wakeEnd + "\n"
	require.NoError(t, os.WriteFile(path, []byte(legacy), 0o600))
	p, db := newProjectionTest(t, &fakeRecall{}, path)
	defer db.Close()

	result, err := p.Project(context.Background(), "claude-code", true)
	require.NoError(t, err)
	require.NotContains(t, result.Content, "Old generated content")
	require.NotContains(t, result.Content, "old wake")
	require.Equal(t, 1, strings.Count(result.Content, wakeStart))
	require.Equal(t, 1, strings.Count(result.Content, wakeEnd))
}

func TestProjectionSplicedFileStaysWithinConsumerLineCeiling(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MEMORY.md")
	curated := "# Curated operator index\n\n- Keep this byte-for-byte\n"
	require.NoError(t, os.WriteFile(path, []byte(curated), 0o600))
	hits := make([]*sourcerecall.RecallHit, 0, 20)
	for i := 0; i < 20; i++ {
		hits = append(hits, &sourcerecall.RecallHit{Text: "generated memory entry"})
	}
	p, db := newProjectionTest(t, &fakeRecall{hits: hits}, path)
	defer db.Close()

	const consumerLineCeiling = 12
	p.targets["claude-code"] = projectionTarget{Runtime: "claude-code", Path: path, Cap: 4096, LineCap: consumerLineCeiling}
	result, err := p.Project(context.Background(), "claude-code", true)
	require.NoError(t, err)
	actualLines := strings.Count(result.Content, "\n")
	require.LessOrEqualf(t, actualLines, consumerLineCeiling, "spliced file rendered %d lines, ceiling is %d", actualLines, consumerLineCeiling)
}

func TestProjectionZeroHitWakeStillSplicesManagedBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MEMORY.md")
	p, db := newProjectionTest(t, &fakeRecall{}, path)
	defer db.Close()

	result, err := p.Project(context.Background(), "claude-code", true)
	require.NoError(t, err)
	require.Contains(t, result.Content, wakeStart)
	require.Contains(t, result.Content, wakeEnd)
	require.False(t, result.Overflow)
	require.LessOrEqual(t, result.SizeLines, int64(12))
}

func TestProjectionCountsOneAndTwoLineEntriesAsRenderedLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MEMORY.md")
	p, db := newProjectionTest(t, &fakeRecall{hits: []*sourcerecall.RecallHit{{Text: "one line"}, {Text: "first\nsecond"}}}, path)
	defer db.Close()

	result, err := p.Project(context.Background(), "claude-code", true)
	require.NoError(t, err)
	require.Contains(t, result.Content, "- one line\n\n")
	require.Contains(t, result.Content, "- first\nsecond\n\n")
	require.LessOrEqual(t, result.SizeLines, int64(12))
}

func TestProjectionLeavesCuratedRegionWhenItAlreadyExceedsCeiling(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MEMORY.md")
	curated := "# Curated\nline one\nline two\nline three\nline four\n"
	require.NoError(t, os.WriteFile(path, []byte(curated), 0o600))
	p, db := newProjectionTest(t, &fakeRecall{hits: []*sourcerecall.RecallHit{{Text: "must not fit"}}}, path)
	defer db.Close()
	p.targets["claude-code"] = projectionTarget{Runtime: "claude-code", Path: path, Cap: 4096, LineCap: 3}

	result, err := p.Project(context.Background(), "claude-code", false)
	require.NoError(t, err)
	require.True(t, result.Overflow)
	require.Equal(t, curated, strings.Split(result.Content, wakeStart)[0])
	require.NotContains(t, result.Content, "must not fit")
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, curated, strings.Split(string(got), wakeStart)[0])
}

func TestProjectionPassesRemainingRenderedLineBudgetToWake(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MEMORY.md")
	curated := "# Curated\nline one\nline two\n"
	require.NoError(t, os.WriteFile(path, []byte(curated), 0o600))
	wake := &fakeRecall{hits: []*sourcerecall.RecallHit{{Text: "one"}}}
	p, db := newProjectionTest(t, wake, path)
	defer db.Close()

	_, err := p.Project(context.Background(), "claude-code", true)
	require.NoError(t, err)
	require.NotNil(t, wake.request)
	require.Equal(t, int32(9), wake.request.GetLineBudget())
}

func TestProjectionRecordsSplicedFileMetrics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MEMORY.md")
	p, db := newProjectionTest(t, &fakeRecall{hits: []*sourcerecall.RecallHit{{Text: "durable"}}}, path)
	result, err := p.Project(context.Background(), "claude-code", false)
	require.NoError(t, err)
	defer db.Close()

	var bytes, lines int64
	err = db.QueryRow(`SELECT size_bytes,size_lines FROM harness_projections WHERE runtime=?`, "claude-code").Scan(&bytes, &lines)
	require.NoError(t, err)
	require.Equal(t, int64(len(result.Content)), bytes)
	require.Equal(t, result.SizeLines, lines)
	require.Equal(t, int64(len(result.Content)), result.SizeBytes)
}
