package stagedmessages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"git-control-tower/internal/reviewjobs"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

type concurrentAdmissionProvider struct {
	mu             sync.Mutex
	starts         int
	startKeys      []string
	executions     map[string]Execution
	firstStart     chan struct{}
	secondStart    chan struct{}
	releaseFirst   chan struct{}
	searchGate     chan struct{}
	searchArrivals int
	firstOnce      sync.Once
	secondOnce     sync.Once
	releaseOnce    sync.Once
}

func newConcurrentAdmissionProvider() *concurrentAdmissionProvider {
	return &concurrentAdmissionProvider{
		executions:   make(map[string]Execution),
		firstStart:   make(chan struct{}),
		secondStart:  make(chan struct{}),
		releaseFirst: make(chan struct{}),
	}
}

func (p *concurrentAdmissionProvider) Search(ctx context.Context, _ *v1.StagedMessageSnapshot) ([]*v1.StagedMessageContext, []*v1.Omission, error) {
	if p.searchGate == nil {
		return nil, nil, nil
	}
	p.mu.Lock()
	p.searchArrivals++
	arrivals := p.searchArrivals
	if arrivals == 2 {
		close(p.searchGate)
	}
	gate := p.searchGate
	p.mu.Unlock()
	select {
	case <-gate:
		return nil, nil, nil
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
}

func (p *concurrentAdmissionProvider) Start(ctx context.Context, _ DraftInput, key string) (Execution, error) {
	p.mu.Lock()
	p.starts++
	call := p.starts
	p.startKeys = append(p.startKeys, key)
	p.mu.Unlock()
	if call == 1 {
		p.firstOnce.Do(func() { close(p.firstStart) })
		select {
		case <-p.releaseFirst:
		case <-ctx.Done():
			return Execution{}, ctx.Err()
		}
	} else if call == 2 {
		p.secondOnce.Do(func() { close(p.secondStart) })
	}
	execution := Execution{ID: fmt.Sprintf("execution-%d", call), Status: "running"}
	p.mu.Lock()
	p.executions[execution.ID] = execution
	p.mu.Unlock()
	return execution, nil
}

func (p *concurrentAdmissionProvider) Get(_ context.Context, id string, _ DraftInput) (Execution, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	execution, ok := p.executions[id]
	if !ok {
		return Execution{}, errors.New("unknown fake execution")
	}
	return execution, nil
}

func (p *concurrentAdmissionProvider) Wait(ctx context.Context, id string, input DraftInput, _ time.Duration) (Execution, error) {
	return p.Get(ctx, id, input)
}

func (p *concurrentAdmissionProvider) Cancel(_ context.Context, id string, _ DraftInput) (Execution, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	execution, ok := p.executions[id]
	if !ok {
		return Execution{}, errors.New("unknown fake execution")
	}
	execution.Status = "cancelled"
	p.executions[id] = execution
	return execution, nil
}

func (p *concurrentAdmissionProvider) allowFirstStart() {
	p.releaseOnce.Do(func() { close(p.releaseFirst) })
}

func (p *concurrentAdmissionProvider) startCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.starts
}

func TestAuthorizedQueueAdmissionsOverlapReplayOnceAndRemainCancellable(t *testing.T) {
	service, _, _, _, db := serviceFixtureWithDB(t)
	dir := t.TempDir()
	paths := []string{"src/independent.go"}
	for i := 0; i < 75; i++ {
		paths = append(paths, fmt.Sprintf("src/batch/file-%02d.go", i))
	}
	blobs := make(map[string][]byte, len(paths))
	for i, path := range paths {
		content := fmt.Sprintf("fixture bytes %d\n", i)
		writeQueueReproductionFixture(t, dir, path, content)
		blob, err := gitBlobID("sha1", []byte(content))
		if err != nil {
			t.Fatal(err)
		}
		blobs[blob] = []byte(content)
	}
	reader := &repositorySnapshotGitFake{
		head: []byte("base-head\n"), blobs: blobs,
		untracked: []byte(strings.Join(paths, "\x00") + "\x00"),
	}
	service.snapshots = GitSnapshotter{Reader: reader}
	provider := newConcurrentAdmissionProvider()
	provider.searchGate = make(chan struct{})
	service.provider = provider
	groups := [][]string{paths[:1], paths[1:]}
	selections := make([]*v1.QueuedWorktreeSelection, 0, len(groups))
	for i, group := range groups {
		selection, err := service.QueueWorktreeSelectionAuthorized(t.Context(), "repo", dir, &v1.QueueWorktreeSelectionRequest{
			SelectionId: fmt.Sprintf("concurrent-quick-%d", i),
			Source:      v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE,
			Paths:       group, StartSuggestionMode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK,
		}, "operator-17")
		if err != nil {
			t.Fatalf("persist authorized selection %d: %v", i, err)
		}
		selections = append(selections, selection)
	}
	if provider.startCount() != 0 {
		t.Fatal("admission started work before the server progression pass")
	}
	store, err := reviewjobs.New(db)
	if err != nil {
		t.Fatal(err)
	}
	service = New(store, GitSnapshotter{Reader: reader}, nil, provider)

	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	type admissionResult struct {
		started int
		err     error
	}
	done := make(chan admissionResult, 1)
	go func() {
		started, err := service.StartAuthorizedSuggestionAdmissions(ctx, func(context.Context, string) (string, error) { return dir, nil })
		done <- admissionResult{started: started, err: err}
	}()

	awaitSignal(t, ctx, provider.firstStart, "first provider admission")
	awaitSignal(t, ctx, provider.secondStart, "second provider admission while first is blocked")
	if provider.startCount() != 2 {
		t.Fatalf("independent second group did not reach provider while first was blocked: starts=%d", provider.startCount())
	}

	queue, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil || len(queue.Entries) != 2 {
		t.Fatalf("queue entries after concurrent admission=%+v err=%v", queue.Entries, err)
	}
	jobs, err := store.List(ctx)
	if err != nil || len(jobs) != 2 {
		t.Fatalf("expected one durable job per disjoint selection: jobs=%+v err=%v", jobs, err)
	}
	var secondJob reviewjobs.Job
	for _, job := range jobs {
		if job.ExecutionID == "execution-2" {
			secondJob = job
		}
	}
	if secondJob.ID == "" {
		t.Fatalf("second provider admission has no durable job: %+v", jobs)
	}
	cancelled, err := service.Job(ctx, "repo", dir, secondJob.ID, "", "cancel", 0)
	if err != nil || cancelled.GetStatus() != string(reviewjobs.Cancelled) {
		t.Fatalf("concurrent admission cancellation failed: result=%+v err=%v", cancelled, err)
	}
	provider.allowFirstStart()
	result := <-done
	if result.err != nil || result.started != 2 {
		t.Fatalf("admission pass result=%d err=%v", result.started, result.err)
	}
	if provider.startCount() != 2 {
		t.Fatalf("same-key replay or cancellation duplicated provider starts: %d", provider.startCount())
	}

	startedAgain, err := service.StartAuthorizedSuggestionAdmissions(ctx, func(context.Context, string) (string, error) { return dir, nil })
	if err != nil || startedAgain != 0 {
		t.Fatalf("durable recovery replay found completed admissions: started=%d err=%v", startedAgain, err)
	}
	queue, err = store.ListWorktreeQueue(ctx, "repo")
	if err != nil {
		t.Fatal(err)
	}
	for _, selection := range selections {
		key := authorizedQuickRequestKey("repo", selection.GetSelectionId(), selection.GetSnapshotDigest())
		entry := findWorktreeQueueEntry(queue.Entries, func(entry reviewjobs.WorktreeQueueEntry) bool {
			return entry.SelectionID == selection.GetSelectionId()
		})
		if entry == nil || entry.JobID == "" || entry.SnapshotDigest != selection.GetSnapshotDigest() ||
			entry.SuggestionAuthorizedBy != "operator-17" || !sameWorktreePathSet(entry.Paths, selection.GetPaths()) {
			t.Fatalf("reopened queue job lost the exact authorized subject for %q: %+v", selection.GetSelectionId(), entry)
		}
		replayed, startErr := service.StartQueuedSelection(ctx, "repo", dir, &v1.StartQueuedSelectionRequest{
			RepositoryId: "repo", SelectionId: selection.GetSelectionId(), SnapshotDigest: selection.GetSnapshotDigest(),
			RequestKey: key, Mode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK,
		})
		if startErr != nil || replayed.GetId() != entry.JobID {
			t.Fatalf("same-key admission replay failed for %q: job=%+v err=%v", selection.GetSelectionId(), replayed, startErr)
		}
	}
	jobs, err = store.List(ctx)
	if err != nil || len(jobs) != 2 || provider.startCount() != 2 {
		t.Fatalf("same-key replay did not preserve exactly two logical jobs: jobs=%+v starts=%d err=%v", jobs, provider.startCount(), err)
	}
}

func TestAuthorizedQueueAdmissionPassRotatesPastUnavailableRepositories(t *testing.T) {
	service, store, _, provider, _ := serviceFixtureWithDB(t)
	dir := t.TempDir()
	const path = "tail.txt"
	content := []byte("independent tail\n")
	writeQueueReproductionFixture(t, dir, path, string(content))
	blob, err := gitBlobID("sha1", content)
	if err != nil {
		t.Fatal(err)
	}
	service.snapshots = GitSnapshotter{Reader: &repositorySnapshotGitFake{
		head: []byte("base-head\n"), blobs: map[string][]byte{blob: content}, untracked: []byte(path + "\x00"),
	}}
	for i := 0; i <= maxAuthorizedSuggestionStartsPerPass; i++ {
		repo := fmt.Sprintf("repository-%02d", i)
		if _, err := service.QueueWorktreeSelectionAuthorized(t.Context(), repo, dir, &v1.QueueWorktreeSelectionRequest{
			SelectionId: fmt.Sprintf("selection-%02d", i), Paths: []string{path},
			Source:              v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE,
			StartSuggestionMode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK,
		}, "operator-17"); err != nil {
			t.Fatal(err)
		}
	}
	tail := fmt.Sprintf("repository-%02d", maxAuthorizedSuggestionStartsPerPass)
	unavailable := errors.New("fixture repository unavailable")
	resolve := func(_ context.Context, repo string) (string, error) {
		if repo == tail {
			return dir, nil
		}
		return "", unavailable
	}
	if started, err := service.StartAuthorizedSuggestionAdmissions(t.Context(), resolve); started != 0 || !errors.Is(err, unavailable) {
		t.Fatalf("first pass did not report the unavailable repositories: started=%d err=%v", started, err)
	}
	if started, err := service.StartAuthorizedSuggestionAdmissions(t.Context(), resolve); started != 1 || err != nil {
		t.Fatalf("second pass did not reach the independent tail: started=%d err=%v", started, err)
	}
	queue, err := store.ListWorktreeQueue(t.Context(), tail)
	if err != nil || len(queue.Entries) != 1 || queue.Entries[0].JobID == "" || provider.starts != 1 {
		t.Fatalf("tail admission is not durable or dispatched exactly once: queue=%+v starts=%d err=%v", queue, provider.starts, err)
	}
	if started, err := service.StartAuthorizedSuggestionAdmissions(t.Context(), resolve); started != 0 || !errors.Is(err, unavailable) {
		t.Fatalf("earlier selections were not reconsidered: started=%d err=%v", started, err)
	}
}

func TestSettleRecoversIndependentAdmissionsConcurrently(t *testing.T) {
	service, store, _, _, _ := serviceFixtureWithDB(t)
	dir := t.TempDir()
	provider := newConcurrentAdmissionProvider()
	service.provider = provider
	for i := 0; i < 2; i++ {
		input, err := json.Marshal(DraftInput{
			FormatVersion: 2, Mode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK,
			Snapshot:        &v1.StagedMessageSnapshot{RepositoryId: "repo", Digest: fmt.Sprintf("sha256:recovery-%d", i)},
			WorktreeCapture: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.Create(t.Context(), reviewjobs.Job{
			ID: fmt.Sprintf("recovery-job-%d", i), IdempotencyKey: fmt.Sprintf("recovery-key-%d", i),
			InputDigest: digest(input), InputJSON: string(input), Operation: operation, RepositoryID: "repo",
			PolicyVersion: "staged-message-worktree-v1", State: reviewjobs.Queued,
		}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	type settleResult struct {
		settled int
		err     error
	}
	done := make(chan settleResult, 1)
	go func() {
		settled, err := service.Settle(ctx, func(context.Context, string) (string, error) { return dir, nil })
		done <- settleResult{settled: settled, err: err}
	}()
	awaitSignal(t, ctx, provider.firstStart, "first recovered provider admission")
	awaitSignal(t, ctx, provider.secondStart, "second recovered provider admission while first is blocked")
	provider.allowFirstStart()
	result := <-done
	if result.err != nil || result.settled != 0 || provider.startCount() != 2 {
		t.Fatalf("independent durable recoveries did not complete their owner starts: settled=%d starts=%d err=%v", result.settled, provider.startCount(), result.err)
	}
	for i := 0; i < 2; i++ {
		job, err := store.Get(ctx, fmt.Sprintf("recovery-job-%d", i))
		if err != nil || job.State != reviewjobs.Running || job.ExecutionID == "" {
			t.Fatalf("recovered job %d was not durable: job=%+v err=%v", i, job, err)
		}
	}
}

func awaitSignal(t *testing.T, ctx context.Context, signal <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-signal:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for %s: %v", label, ctx.Err())
	}
}
