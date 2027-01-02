package orchestration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"testing"

	"agent-manager/internal/adapters/artifact"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/testutil"

	"github.com/google/uuid"
)

type verificationArtifactCollector struct {
	items       map[uuid.UUID]*artifact.Artifact
	content     map[uuid.UUID][]byte
	getCalls    int
	readCalls   int
	readFailure map[uuid.UUID]bool
	storeCalls  int
	storedReq   artifact.StoreRequest
}

func (c *verificationArtifactCollector) Store(_ context.Context, req artifact.StoreRequest) (*artifact.Artifact, error) {
	c.storeCalls++
	c.storedReq = req
	content, err := io.ReadAll(req.Content)
	if err != nil {
		return nil, err
	}
	id := uuid.New()
	hash := sha256.Sum256(content)
	stored := &artifact.Artifact{ID: id, RunID: req.RunID, Type: req.Type, Name: req.Name, ContentSize: int64(len(content)), Checksum: hex.EncodeToString(hash[:])}
	if c.items == nil {
		c.items = make(map[uuid.UUID]*artifact.Artifact)
	}
	if c.content == nil {
		c.content = make(map[uuid.UUID][]byte)
	}
	c.items[id], c.content[id] = stored, content
	return stored, nil
}

func TestStoreRunArtifactStoresExactBytesForActiveRunOnly(t *testing.T) {
	repos, _, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	taskID, runID := uuid.New(), uuid.New()
	if err := repos.Tasks.Create(t.Context(), &domain.Task{ID: taskID, Title: "store artifact", ScopePath: "."}); err != nil {
		t.Fatal(err)
	}
	if err := repos.Runs.Create(t.Context(), &domain.Run{ID: runID, TaskID: taskID, Status: domain.RunStatusRunning}); err != nil {
		t.Fatal(err)
	}
	collector := &verificationArtifactCollector{readFailure: map[uuid.UUID]bool{}}
	o := New(repos.Profiles, repos.Tasks, repos.Runs, WithArtifacts(collector))
	defer o.dispatcher.Close()
	content := []byte("exact\x00artifact\xff")
	stored, err := o.StoreRunArtifact(t.Context(), runID, StoreRunArtifactInput{Type: "validation", Name: "result.json", Content: content})
	if err != nil {
		t.Fatalf("StoreRunArtifact: %v", err)
	}
	wantHash := sha256.Sum256(content)
	if collector.storeCalls != 1 || collector.storedReq.RunID != runID || collector.storedReq.Name != "result.json" || collector.storedReq.Type != artifact.ArtifactTypeValidation || stored.ContentSize != int64(len(content)) || stored.SHA256 != hex.EncodeToString(wantHash[:]) || !bytes.Equal(collector.content[stored.ArtifactID], content) {
		t.Fatalf("stored ref=%+v request=%+v content=%q", stored, collector.storedReq, collector.content[stored.ArtifactID])
	}

	completedID := uuid.New()
	if err := repos.Runs.Create(t.Context(), &domain.Run{ID: completedID, TaskID: taskID, Status: domain.RunStatusComplete, Phase: domain.RunPhaseCompleted}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.StoreRunArtifact(t.Context(), completedID, StoreRunArtifactInput{Type: "log", Name: "done.log", Content: content}); err == nil {
		t.Fatal("completed run accepted artifact storage")
	}
	if collector.storeCalls != 1 {
		t.Fatalf("non-active run reached collector: stores=%d", collector.storeCalls)
	}
}

func TestStoreRunArtifactRejectsMalformedNamesTypesAndOversizedContentBeforeOwnerEffects(t *testing.T) {
	repos, _, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	taskID, runID := uuid.New(), uuid.New()
	if err := repos.Tasks.Create(t.Context(), &domain.Task{ID: taskID, Title: "store artifact", ScopePath: "."}); err != nil {
		t.Fatal(err)
	}
	if err := repos.Runs.Create(t.Context(), &domain.Run{ID: runID, TaskID: taskID, Status: domain.RunStatusRunning}); err != nil {
		t.Fatal(err)
	}
	collector := &verificationArtifactCollector{readFailure: map[uuid.UUID]bool{}}
	o := New(repos.Profiles, repos.Tasks, repos.Runs, WithArtifacts(collector))
	defer o.dispatcher.Close()
	for _, input := range []StoreRunArtifactInput{
		{Type: "diff", Name: "result.diff", Content: []byte("x")},
		{Type: "log", Name: "../run.log", Content: []byte("x")},
		{Type: "log", Name: "has space.log", Content: []byte("x")},
		{Type: "log", Name: "run.log", Content: bytes.Repeat([]byte("x"), MaxRunArtifactBytes+1)},
	} {
		if _, err := o.StoreRunArtifact(t.Context(), runID, input); err == nil {
			t.Fatalf("invalid input accepted: type=%q name=%q size=%d", input.Type, input.Name, len(input.Content))
		}
	}
	if collector.storeCalls != 0 {
		t.Fatalf("invalid request reached collector: stores=%d", collector.storeCalls)
	}
}
func (c *verificationArtifactCollector) Get(_ context.Context, id uuid.UUID) (*artifact.Artifact, error) {
	c.getCalls++
	return c.items[id], nil
}
func (c *verificationArtifactCollector) Read(_ context.Context, id uuid.UUID) (io.ReadCloser, error) {
	c.readCalls++
	if c.readFailure[id] {
		return nil, io.ErrUnexpectedEOF
	}
	return io.NopCloser(bytes.NewReader(c.content[id])), nil
}
func (c *verificationArtifactCollector) List(context.Context, uuid.UUID, artifact.ListOptions) ([]*artifact.Artifact, error) {
	panic("not used")
}
func (c *verificationArtifactCollector) Delete(context.Context, uuid.UUID) error { panic("not used") }
func (c *verificationArtifactCollector) DeleteByRun(context.Context, uuid.UUID) error {
	panic("not used")
}

func TestVerifyRunArtifactsChecksExactRunAndBoundedContent(t *testing.T) {
	repos, _, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	runID := uuid.New()
	taskID := uuid.New()
	if err := repos.Tasks.Create(t.Context(), &domain.Task{ID: taskID, Title: "verify artifacts", ScopePath: "."}); err != nil {
		t.Fatal(err)
	}
	if err := repos.Runs.Create(t.Context(), &domain.Run{ID: runID, TaskID: taskID, Status: domain.RunStatusComplete, Phase: domain.RunPhaseCompleted}); err != nil {
		t.Fatal(err)
	}
	content := []byte("stored artifact")
	hash := sha256.Sum256(content)
	goodID, mismatchID, otherID, oversizeID, unreadableID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	collector := &verificationArtifactCollector{
		items: map[uuid.UUID]*artifact.Artifact{
			goodID:       {ID: goodID, RunID: runID, ContentSize: int64(len(content))},
			mismatchID:   {ID: mismatchID, RunID: runID, ContentSize: int64(len(content))},
			otherID:      {ID: otherID, RunID: uuid.New(), ContentSize: int64(len(content))},
			oversizeID:   {ID: oversizeID, RunID: runID, ContentSize: MaxRunArtifactBytes + 1},
			unreadableID: {ID: unreadableID, RunID: runID, ContentSize: int64(len(content))},
		},
		content:     map[uuid.UUID][]byte{goodID: content, mismatchID: content, otherID: content, unreadableID: content},
		readFailure: map[uuid.UUID]bool{unreadableID: true},
	}
	o := New(repos.Profiles, repos.Tasks, repos.Runs, WithArtifacts(collector))
	defer o.dispatcher.Close()

	refs := []ArtifactVerificationRef{
		{ArtifactID: goodID, SHA256: hex.EncodeToString(hash[:])},
		{ArtifactID: mismatchID, SHA256: string(bytes.Repeat([]byte("0"), 64))},
		{ArtifactID: otherID, SHA256: hex.EncodeToString(hash[:])},
		{ArtifactID: uuid.New(), SHA256: hex.EncodeToString(hash[:])},
		{ArtifactID: oversizeID, SHA256: hex.EncodeToString(hash[:])},
		{ArtifactID: unreadableID, SHA256: hex.EncodeToString(hash[:])},
	}
	results, err := o.VerifyRunArtifacts(t.Context(), runID, refs)
	if err != nil {
		t.Fatalf("VerifyRunArtifacts: %v", err)
	}
	want := []ArtifactVerificationResult{
		{ArtifactID: goodID, Status: ArtifactVerificationVerified, ActualSHA256: hex.EncodeToString(hash[:]), ContentSize: int64(len(content))},
		{ArtifactID: mismatchID, Status: ArtifactVerificationMismatch, ActualSHA256: hex.EncodeToString(hash[:]), ContentSize: int64(len(content))},
		{ArtifactID: otherID, Status: ArtifactVerificationMismatch, Reason: ArtifactVerificationWrongRun},
		{ArtifactID: refs[3].ArtifactID, Status: ArtifactVerificationUnknown, Reason: ArtifactVerificationMissing},
		{ArtifactID: oversizeID, Status: ArtifactVerificationUnknown, Reason: ArtifactVerificationOversize},
		{ArtifactID: unreadableID, Status: ArtifactVerificationUnknown, Reason: ArtifactVerificationUnreadable},
	}
	if len(results) != len(want) {
		t.Fatalf("results len=%d want=%d", len(results), len(want))
	}
	for i := range want {
		if results[i] != want[i] {
			t.Errorf("result[%d]=%+v want %+v", i, results[i], want[i])
		}
	}
	if collector.readCalls != 3 {
		t.Fatalf("payload reads=%d; wrong-run, missing and oversize refs must not be read", collector.readCalls)
	}
}

func TestVerifyRunArtifactsFailsClosedForMissingRunAndExcessiveRefs(t *testing.T) {
	repos, _, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	collector := &verificationArtifactCollector{items: map[uuid.UUID]*artifact.Artifact{}, content: map[uuid.UUID][]byte{}, readFailure: map[uuid.UUID]bool{}}
	o := New(repos.Profiles, repos.Tasks, repos.Runs, WithArtifacts(collector))
	defer o.dispatcher.Close()
	valid := ArtifactVerificationRef{ArtifactID: uuid.New(), SHA256: string(bytes.Repeat([]byte("a"), 64))}
	if _, err := o.VerifyRunArtifacts(t.Context(), uuid.New(), []ArtifactVerificationRef{valid}); err == nil {
		t.Fatal("missing run was accepted")
	}
	if collector.getCalls != 0 {
		t.Fatalf("artifact lookup ran before run read: calls=%d", collector.getCalls)
	}
	if _, err := o.VerifyRunArtifacts(t.Context(), uuid.New(), make([]ArtifactVerificationRef, MaxRunArtifactVerificationRefs+1)); err == nil {
		t.Fatal("over-limit request was accepted")
	}
}
