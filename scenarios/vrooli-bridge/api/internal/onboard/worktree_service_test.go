package onboard_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"vrooli-bridge/internal/onboard"
	"vrooli-bridge/internal/onboard/mocks"

	"github.com/vrooli/api-core/schedule"

	"github.com/stretchr/testify/require"
)

// workingTreeService wires a service with the working-tree seams (snapshot source
// + node-revision recorder) in addition to the standard fakes.
func workingTreeService(
	repo *mocks.FakeRepository,
	driver *mocks.FakeSSHDriver,
	issuer *mocks.FakeCodeIssuer,
	confirmer *mocks.FakeOnlineConfirmer,
	src *mocks.FakeWorkingTreeSource,
	rec *mocks.FakeNodeRevisionRecorder,
	res onboard.RevisionResolver,
) onboard.Service {
	return onboard.NewService(repo, driver, issuer, confirmer, schedule.System(),
		onboard.WithRevisionResolver(res),
		onboard.WithWorkingTreeSource(src),
		onboard.WithArtifactBuilder(&mocks.FakeArtifactBuilder{}),
		onboard.WithNodeRevisionRecorder(rec),
		onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
	)
}

const wtBase = "e767613fcadeadbeef00000000000000000000ff"

func TestStart_WorkingTreeShipsTreeAndRecordsDirtyProvenance(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{
		RunBootstrapMarkers: successMarkers(testNodeID),
		SyncTreeResult:      onboard.SyncResult{BytesTransferred: 4096, ResolvedDestDir: "/home/deploy/vrooli"},
	}
	issuer := &mocks.FakeCodeIssuer{Code: testCode}
	confirmer := &mocks.FakeOnlineConfirmer{Online: true}
	src := &mocks.FakeWorkingTreeSource{Snapshot_: onboard.WorkingTreeSnapshot{
		BaseHEAD: wtBase,
		Digest:   "digestcafebabe1234",
		RepoDir:  "/cp/repo",
		Files:    []string{"AGENTS.md", "scenarios/vrooli-bridge/bootstrap/bootstrap.sh"},
	}}
	rec := &mocks.FakeNodeRevisionRecorder{}
	// The resolver returns the base HEAD; the calledWorkingTree/calledResolve flags
	// prove which pipeline the service chose.
	res := &fakeRevResolver{resolved: wtBase}
	svc := workingTreeService(repo, driver, issuer, confirmer, src, rec, res)

	in := validInput()
	in.SourceMode = onboard.SourceModeWorkingTree
	in.TargetRevision = "" // default to CP HEAD via the resolver

	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)

	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StatePaired, op.State)

	// The resolver's working-tree pipeline ran, not the pinned one.
	require.True(t, res.calledWorkingTree, "working-tree mode must use ResolveWorkingTree")
	require.False(t, res.calledResolve, "working-tree mode must NOT call the pinned Resolve")

	// The tree was snapshotted and shipped exactly once, with the enumerated files.
	require.Equal(t, 1, src.Calls)
	require.Equal(t, 1, driver.SyncTreeCalls)
	require.Equal(t, src.Snapshot_.Files, driver.CapturedSyncTree.Files)
	require.Equal(t, "/cp/repo", driver.CapturedSyncTree.RepoDir)
	require.Equal(t, 1, driver.DetectPlatformCalls)
	require.Equal(t, 1, driver.PushArtifactsCalls)

	// The staged program is asked about exactly the files that arrived, so work
	// the node already held of its own cannot make a faithful delivery look
	// wrong (2026-12-31: 18 stale generated protos on a node did).
	require.Equal(t, 1, driver.BuiltFromCalls)
	require.Equal(t, src.Snapshot_.Files, driver.BuiltFromFiles)

	// Dirty provenance is persisted on the op: source mode, base, digest, and a
	// TargetRevision that renders "<base>+dirty".
	require.Equal(t, onboard.SourceModeWorkingTree, op.SourceMode)
	require.Equal(t, wtBase, op.BaseRevision)
	require.Equal(t, "digestcafebabe1234", op.WorkingTreeDigest)
	require.Equal(t, wtBase+"+dirty", op.TargetRevision)

	// The bootstrap was pointed at the pre-synced tree (never a clone), with the
	// resolved dest and the digest, and --revision carrying the base (not +dirty).
	require.Contains(t, driver.CapturedArgs, "--source-dir")
	require.Contains(t, driver.CapturedArgs, "/home/deploy/vrooli")
	require.Contains(t, driver.CapturedArgs, "--source-digest")
	require.Contains(t, driver.CapturedArgs, "digestcafebabe1234")
	require.Contains(t, driver.CapturedArgs, wtBase)
	require.Contains(t, driver.CapturedArgs, "--vrooli-bin")
	require.Contains(t, driver.CapturedArgs, "/tmp/artifacts/vrooli")
	require.Contains(t, driver.CapturedArgs, "--bridge-cli")
	require.Contains(t, driver.CapturedArgs, "--agent-bin")

	// A sync-tree step event was persisted.
	_, events, err := svc.GetOp(context.Background(), dec.OpID)
	require.NoError(t, err)
	sawSync := false
	for _, ev := range events {
		if ev.StepID == onboard.StepSyncTree && ev.Status == onboard.StepStatusOK {
			sawSync = true
		}
	}
	require.True(t, sawSync, "expected a sync-tree OK step event")

	// The node record was stamped with the dirty provenance.
	require.Equal(t, 1, rec.Calls)
	require.Equal(t, testNodeID, rec.LastNodeID)
	require.Equal(t, wtBase+"+dirty", rec.LastRevision)
}

func TestStart_PinnedModeNeverShipsTree(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	src := &mocks.FakeWorkingTreeSource{}
	rec := &mocks.FakeNodeRevisionRecorder{}
	res := &fakeRevResolver{resolved: "1111111111111111111111111111111111111111"}
	svc := workingTreeService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, src, rec, res)

	in := validInput()
	in.SourceMode = onboard.SourceModePinned

	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StatePaired, op.State)

	require.True(t, res.calledResolve, "pinned mode uses the pinned Resolve")
	require.False(t, res.calledWorkingTree)
	require.Equal(t, 0, src.Calls, "pinned mode must not snapshot the working tree")
	require.Equal(t, 0, driver.SyncTreeCalls, "pinned mode must not ship a tree")
	require.Equal(t, 1, driver.DetectPlatformCalls, "pinned mode still detects the target to select its native bootstrap")
	require.Equal(t, 0, driver.PushArtifactsCalls, "pinned mode does not ship the live tree and this fake offers no pinned tree")
	require.NotContains(t, driver.CapturedArgs, "--source-dir")
	require.Equal(t, onboard.SourceModePinned, op.SourceMode)
	require.Empty(t, op.WorkingTreeDigest)
	// Pinned mode still stamps the node with the pinned commit.
	require.Equal(t, "1111111111111111111111111111111111111111", rec.LastRevision)
}

func TestStart_WorkingTreeWithoutSourceIsRefused(t *testing.T) {
	// No WorkingTreeSource wired: a working-tree request must fail loudly at Start
	// rather than silently degrading to a pinned clone.
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	res := &fakeRevResolver{resolved: wtBase}
	svc := onboard.NewService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
		onboard.WithRevisionResolver(res), onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}))

	in := validInput()
	in.SourceMode = onboard.SourceModeWorkingTree
	_, err := svc.Start(context.Background(), in)
	require.Error(t, err)
	var invalid onboard.ErrInvalid
	require.ErrorAs(t, err, &invalid)
	require.Equal(t, "source_mode", invalid.Field)
}

type pinnedTreeStub struct {
	mu             sync.Mutex
	snapshotCalls  int
	materializeHit int
	cleanupCalls   int
	revision       string
	dir            string
	err            error
}

func (p *pinnedTreeStub) Snapshot(context.Context, *onboard.NodePlatform) (onboard.WorkingTreeSnapshot, func(), error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.snapshotCalls++
	return onboard.WorkingTreeSnapshot{}, nil, errors.New("pinned mode must not snapshot the working tree")
}

func (p *pinnedTreeStub) Materialize(_ context.Context, revision string) (string, func(), error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.materializeHit++
	p.revision = revision
	if p.err != nil {
		return "", nil, p.err
	}
	return p.dir, func() {
		p.mu.Lock()
		p.cleanupCalls++
		p.mu.Unlock()
	}, nil
}

func (p *pinnedTreeStub) counts() (snapshot, materialize, cleanup int, revision string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.snapshotCalls, p.materializeHit, p.cleanupCalls, p.revision
}

func pinnedService(repo *mocks.FakeRepository, driver *mocks.FakeSSHDriver, source *pinnedTreeStub, builder *mocks.FakeArtifactBuilder, resolver onboard.RevisionResolver) onboard.Service {
	return onboard.NewService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
		onboard.WithRevisionResolver(resolver),
		onboard.WithWorkingTreeSource(source),
		onboard.WithArtifactBuilder(builder),
		onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
	)
}

func TestStart_PinnedModeTransfersPrebuiltArtifactsForResolvedRevision(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	source := &pinnedTreeStub{dir: "/tmp/clean-pinned-tree"}
	builder := &mocks.FakeArtifactBuilder{}
	revision := "2222222222222222222222222222222222222222"
	res := &fakeRevResolver{resolved: revision}
	svc := pinnedService(repo, driver, source, builder, res)

	in := validInput()
	in.SourceMode = onboard.SourceModePinned
	in.TargetRevision = ""
	in.SetupPreset = "presence"

	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StatePaired, op.State)

	snapshotCalls, materializeCalls, cleanupCalls, seenRevision := source.counts()
	require.Equal(t, 0, snapshotCalls)
	require.Equal(t, 1, materializeCalls)
	require.Equal(t, revision, seenRevision)
	require.Equal(t, 1, builder.Calls)
	require.Equal(t, "/tmp/clean-pinned-tree", builder.Last.RepoDir)
	require.Equal(t, revision, builder.Last.CacheKey)
	require.Equal(t, onboard.NodePlatform{OS: "linux", Arch: "amd64"}, builder.Last.Target)
	require.Equal(t, 1, driver.PushArtifactsCalls)
	require.Contains(t, driver.CapturedArgs, "--vrooli-bin")
	require.Contains(t, driver.CapturedArgs, "/tmp/artifacts/vrooli")
	require.Contains(t, driver.CapturedArgs, "--bridge-cli")
	require.Contains(t, driver.CapturedArgs, "--agent-bin")
	require.NotContains(t, driver.CapturedArgs, "--source-dir")
	require.Eventually(t, func() bool {
		_, _, cleanup, _ := source.counts()
		return cleanup == 1
	}, time.Second, 10*time.Millisecond)
	_ = cleanupCalls
}

func TestStart_PinnedLowResourceRequiresPrebuiltArtifacts(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	source := &pinnedTreeStub{err: errors.New("target commit is not available locally")}
	builder := &mocks.FakeArtifactBuilder{}
	revision := "3333333333333333333333333333333333333333"
	res := &fakeRevResolver{resolved: revision}
	svc := pinnedService(repo, driver, source, builder, res)

	in := validInput()
	in.SourceMode = onboard.SourceModePinned
	in.TargetRevision = ""
	in.SetupPreset = "presence"

	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StateFailed, op.State)
	require.Equal(t, onboard.FailurePrebuiltArtifacts, op.FailureReason)
	require.Equal(t, 0, builder.Calls)
	require.Equal(t, 0, driver.PushArtifactsCalls)

	_, events, eventErr := svc.GetOp(context.Background(), dec.OpID)
	require.NoError(t, eventErr)
	sawFailure := false
	for _, event := range events {
		if event.StepID == onboard.StepPrebuiltArtifacts && event.Status == onboard.StepStatusFailed {
			sawFailure = true
		}
	}
	require.True(t, sawFailure)
}

func TestStart_PinnedDevelopmentFallsBackToSourceBuildWhenArtifactsUnavailable(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	source := &pinnedTreeStub{err: errors.New("target commit is not available locally")}
	builder := &mocks.FakeArtifactBuilder{}
	revision := "4444444444444444444444444444444444444444"
	res := &fakeRevResolver{resolved: revision}
	svc := pinnedService(repo, driver, source, builder, res)

	in := validInput()
	in.SourceMode = onboard.SourceModePinned
	in.TargetRevision = ""
	in.SetupPreset = "development"

	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StatePaired, op.State)
	require.Equal(t, 0, builder.Calls)
	require.Equal(t, 0, driver.PushArtifactsCalls)
	require.NotContains(t, driver.CapturedArgs, "--vrooli-bin")

	_, events, eventErr := svc.GetOp(context.Background(), dec.OpID)
	require.NoError(t, eventErr)
	sawSkip := false
	for _, event := range events {
		if event.StepID == onboard.StepPrebuiltArtifacts && event.Status == onboard.StepStatusSkipped {
			sawSkip = true
		}
	}
	require.True(t, sawSkip)
}

// A computer without Go runs what it was given, so files and program go together.
func TestStart_WorkingTreeSendsFilesAndProgramTogetherOrNothing(t *testing.T) {
	broken := errors.New("syntax error")
	for name, tc := range map[string]struct {
		buildErr                 error
		buildErrTimes            int
		digests                  []string
		otherSource              int
		state                    onboard.State
		copies, ships, discarded int
	}{
		"both belong together":                          {state: onboard.StatePaired, copies: 1, ships: 1},
		"copied halfway through somebody's change":      {buildErr: broken, buildErrTimes: 1, digests: []string{"half", "whole"}, state: onboard.StatePaired, copies: 2, ships: 1},
		"these files don't build":                       {buildErr: broken, state: onboard.StateFailed, copies: 2},
		"other files each time, and none of them do":    {buildErr: broken, digests: []string{"1", "2", "3", "4"}, state: onboard.StateFailed, copies: 3},
		"other files arrived than those it is built of": {otherSource: 1, state: onboard.StateFailed, copies: 1, ships: 1, discarded: 1},
	} {
		t.Run(name, func(t *testing.T) {
			driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID), OtherSourceTimes: tc.otherSource}
			source := &mocks.FakeWorkingTreeSource{Digests: tc.digests, Snapshot_: onboard.WorkingTreeSnapshot{BaseHEAD: wtBase, Digest: "digest", RepoDir: "/cp/copy"}}
			svc := onboard.NewService(mocks.NewFakeRepository(), driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
				onboard.WithRevisionResolver(&fakeRevResolver{resolved: wtBase}),
				onboard.WithWorkingTreeSource(source),
				onboard.WithArtifactBuilder(&mocks.FakeArtifactBuilder{Err: tc.buildErr, ErrTimes: tc.buildErrTimes}),
				onboard.WithNodeRevisionRecorder(&mocks.FakeNodeRevisionRecorder{}),
				onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
			)
			in := validInput()
			in.SourceMode = onboard.SourceModeWorkingTree
			in.TargetRevision = ""
			dec, err := svc.Start(context.Background(), in)
			require.NoError(t, err)
			require.Equal(t, tc.state, waitTerminal(t, svc, dec.OpID).State)
			require.Equal(t, tc.copies, source.Calls)
			require.Equal(t, tc.copies, source.Released, "every copy is given back")
			require.Equal(t, tc.ships, driver.SyncTreeCalls)
			require.Equal(t, tc.discarded, driver.DiscardArtifactsCalls)
		})
	}
}
