package stagedmessages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"git-control-tower/internal/reviewjobs"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
	"google.golang.org/protobuf/encoding/protojson"
)

type evidenceSnapshotFixture struct {
	snapshot   *v1.StagedMessageSnapshot
	identity   string
	largePatch bool
}

func (f *evidenceSnapshotFixture) Capture(context.Context, string, string) (Captured, error) {
	return Captured{Snapshot: f.snapshot}, nil
}

func (f *evidenceSnapshotFixture) Identity(context.Context, string, string) (string, error) {
	return f.identity, nil
}

func (f *evidenceSnapshotFixture) EvidenceFile(_ context.Context, _ string, file *v1.StagedMessageFile) (*v1.StagedMessageEvidenceFile, error) {
	patch := "--- before/" + file.Path + "\n+++ staged/" + file.Path + "\n-old immutable content\n+new immutable behavior\n"
	if f.largePatch {
		patch = strings.Repeat("large staged content\n", 5000)
	}
	return &v1.StagedMessageEvidenceFile{Path: file.Path, Patch: patch, CompletePatch: true, OldBlobId: file.OldBlobId, NewBlobId: file.NewBlobId}, nil
}

type evidenceRunnerFixture struct {
	fakeProvider
	s                      *Service
	execute                bool
	starts, authorizations int
	input                  DraftInput
}

type transientBlobReader struct {
	blobs             map[string][]byte
	failOperation     string
	failuresRemaining int
	failedReadOnce    bool
}

func (r *transientBlobReader) Read(_ context.Context, _ string, _ []byte, args ...string) ([]byte, error) {
	if len(args) != 3 || args[0] != "cat-file" {
		return nil, fmt.Errorf("unexpected immutable blob read: %q", strings.Join(args, " "))
	}
	if args[1] == r.failOperation && r.failuresRemaining > 0 {
		r.failedReadOnce = true
		r.failuresRemaining--
		return nil, errors.New("temporary object store read failure")
	}
	blob, ok := r.blobs[args[2]]
	if !ok {
		return nil, fmt.Errorf("unknown immutable blob %q", args[2])
	}
	switch args[1] {
	case "-s":
		return []byte(fmt.Sprint(len(blob))), nil
	case "blob":
		return append([]byte(nil), blob...), nil
	default:
		return nil, fmt.Errorf("unexpected immutable blob operation %q", args[1])
	}
}

func (p *evidenceRunnerFixture) Cancel(_ context.Context, id string, _ DraftInput) (Execution, error) {
	return Execution{ID: id, Status: "cancelled"}, nil
}

func (p *evidenceRunnerFixture) AuthorizeEvidence(_ context.Context, in DraftInput, _ string, execution string) error {
	p.authorizations++
	if execution != "deep-execution" || in.JobID == "" {
		return connect.NewError(connect.CodePermissionDenied, fmt.Errorf("foreign execution"))
	}
	return nil
}

func (p *evidenceRunnerFixture) Start(ctx context.Context, input DraftInput, _ string) (Execution, error) {
	p.starts++
	p.input = input
	if !p.execute {
		return Execution{ID: "deep-execution", Status: "running"}, nil
	}
	if input.FormatVersion == 4 {
		cursor := uint32(0)
		for {
			page, err := p.s.ReadEvidence(ctx, "repo", "fixture", &v1.ReadStagedMessageEvidenceRequest{JobId: input.JobID, SnapshotDigest: input.Snapshot.Digest, Cursor: cursor, InventoryOnly: true, MaxBytes: 49152}, "deep-execution")
			if err != nil {
				return Execution{}, err
			}
			if page.Complete {
				break
			}
			cursor = page.NextCursor
		}
	}
	cursor := uint32(0)
	for {
		page, err := p.s.ReadEvidence(ctx, "repo", "fixture", &v1.ReadStagedMessageEvidenceRequest{JobId: input.JobID, SnapshotDigest: input.Snapshot.Digest, Cursor: cursor, MaxBytes: 49152}, "deep-execution")
		if err != nil {
			return Execution{}, err
		}
		raw, _ := protojson.Marshal(page)
		if len(raw) > 49152 {
			return Execution{}, fmt.Errorf("page byte budget exceeded")
		}
		if page.Complete {
			break
		}
		if page.NextCursor <= cursor {
			return Execution{}, fmt.Errorf("page did not advance")
		}
		cursor = page.NextCursor
	}
	coverage := &v1.StagedMessageCoverage{TotalEdits: int32(len(input.Snapshot.Files)), MatchedEdits: int32(len(input.Snapshot.Files))}
	for _, file := range input.Snapshot.Files {
		coverage.CoveredPaths = append(coverage.CoveredPaths, file.Path)
	}
	result := &v1.StagedMessageSuggestion{Title: "Update behavior across the whole staged selection", Body: "Describe the changes across the complete staged selection.", Coverage: coverage}
	if input.FormatVersion == 4 {
		result.MessageScope = v1.StagedMessageScope_STAGED_MESSAGE_SCOPE_WHOLE_SELECTION
		result.MessageScopeExplanation = "Complete immutable inventory and all requested patches were supplied."
	}
	return Execution{ID: "deep-execution", Status: "succeeded", Result: result}, nil
}

func continuationFixture(t *testing.T, count int) (*Service, *reviewjobs.Store, *evidenceSnapshotFixture, *evidenceRunnerFixture, reviewjobs.Job) {
	t.Helper()
	s, store, _, _ := serviceFixture(t)
	snapshot := &v1.StagedMessageSnapshot{RepositoryId: "repo", Digest: "immutable-complete-subject"}
	coverage := &v1.StagedMessageCoverage{Partial: true, TotalEdits: int32(count), MatchedEdits: 26}
	for i := 0; i < count; i++ {
		path := fmt.Sprintf("scenarios/scope-%02d/file-%04d.go", i%12, i)
		file := &v1.StagedMessageFile{Path: path, EditCount: 1, OldBlobId: fmt.Sprintf("%040x", i+1), NewBlobId: fmt.Sprintf("%040x", i+count+1)}
		if i >= 64 {
			file.OmissionReason = "omitted by quick sample"
		}
		snapshot.Files = append(snapshot.Files, file)
		if i < 26 {
			coverage.CoveredPaths = append(coverage.CoveredPaths, path)
		} else {
			coverage.UncoveredPaths = append(coverage.UncoveredPaths, path)
		}
	}
	input := DraftInput{FormatVersion: 2, Snapshot: snapshot, OperatorNote: "Preserve this original intent", Contexts: []*v1.StagedMessageContext{{Id: "source-1", Revision: "revision-1"}}}
	raw, _ := json.Marshal(input)
	result, _ := protojson.Marshal(&v1.StagedMessageSuggestion{Title: "Previous partial draft", Body: "Describe the behavior shown by the original staged sample.", Coverage: coverage, SourceIds: []string{"source-1"}})
	previous, _, err := store.Create(t.Context(), reviewjobs.Job{ID: "previous-draft", IdempotencyKey: "previous", InputDigest: digest(raw), InputJSON: string(raw), Operation: operation, RepositoryID: "repo", ResultRef: "original-collection", State: reviewjobs.Succeeded, ResultJSON: string(result)})
	if err != nil {
		t.Fatal(err)
	}
	fixture := &evidenceSnapshotFixture{snapshot: snapshot, identity: snapshot.Digest}
	p := &evidenceRunnerFixture{execute: true}
	s.snapshots = fixture
	s.provider = p
	p.s = s
	return s, store, fixture, p, previous
}

func TestDeepContinuationExaminesBeyondQuickSampleAndRetainsOriginalIntent(t *testing.T) {
	for _, count := range []int{285, 4096} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			s, store, _, runner, prior := continuationFixture(t, count)
			req := &v1.StartStagedMessageRequest{ContinuationOfJobId: prior.ID, SnapshotDigest: "immutable-complete-subject", RequestKey: "explicit-deep"}
			job, err := s.Start(t.Context(), "repo", "fixture", req)
			if err != nil || job.Status != "succeeded" {
				t.Fatalf("deep result: %v %v", job, err)
			}
			if len(job.Result.Coverage.CoveredPaths) != count || job.Result.Coverage.Partial || job.EvidenceFilesRead != uint32(count-26) || runner.authorizations == 0 || runner.input.OperatorNote != "Preserve this original intent" || len(runner.input.Contexts) != 1 {
				t.Fatalf("deep evidence/intent lost: covered=%d read=%d authorizations=%d", len(job.Result.Coverage.CoveredPaths), job.EvidenceFilesRead, runner.authorizations)
			}
			old, err := store.Get(t.Context(), prior.ID)
			if err != nil || old.ResultJSON != prior.ResultJSON || old.State != reviewjobs.Succeeded {
				t.Fatal("previous draft changed", err)
			}
			again, err := s.Start(t.Context(), "repo", "fixture", req)
			if err != nil || again.Id != job.Id || runner.starts != 1 {
				t.Fatal("same-key continuation launched again", err)
			}
			t.Logf("files=%d fully supplied remaining=%d owner starts=%d", count, job.EvidenceFilesRead, runner.starts)
		})
	}
}

func TestEvidenceReadsContinueBeyondFormerReceiptLimit(t *testing.T) {
	s, _, snapshot, runner, prior := continuationFixture(t, 300)
	runner.execute = false
	job, err := s.Start(t.Context(), "repo", "fixture", &v1.StartStagedMessageRequest{ContinuationOfJobId: prior.ID, SnapshotDigest: snapshot.identity, RequestKey: "many-evidence-pages"})
	if err != nil || job.Status != "running" {
		t.Fatalf("start evidence reader job: %+v %v", job, err)
	}
	for index := uint32(0); index < 257; index++ {
		page, readErr := s.ReadEvidence(t.Context(), "repo", "fixture", &v1.ReadStagedMessageEvidenceRequest{
			JobId: job.Id, SnapshotDigest: snapshot.identity, MaxBytes: 1024, FileIds: []uint32{index + 1},
		}, "deep-execution")
		if readErr != nil {
			t.Fatalf("read immutable file %d after %d prior pages: %v", index+1, index, readErr)
		}
		if len(page.Files) != 1 || page.Files[0].FileId != index+1 {
			t.Fatalf("targeted evidence page %d was not retained: %+v", index+1, page)
		}
	}
	eligible, err := s.EvidenceEligibility(t.Context(), job.Id, "repo", snapshot.identity, "deep-execution")
	if err != nil || len(eligible) != 257 {
		t.Fatalf("receipt evidence lost after many pages: eligible=%d err=%v", len(eligible), err)
	}
}

func TestDirectDeepAdmissionStartsFromImmutableCollectionWithoutParent(t *testing.T) {
	s, store, _, _ := serviceFixture(t)
	snapshot := &v1.StagedMessageSnapshot{RepositoryId: "repo", Digest: "initial-deep-subject"}
	for i := 0; i < 285; i++ {
		path := fmt.Sprintf("scenarios/scope-%02d/file-%04d.go", i%12, i)
		file := &v1.StagedMessageFile{Path: path, EditCount: 1, OldBlobId: fmt.Sprintf("%040x", i+1), NewBlobId: fmt.Sprintf("%040x", i+286)}
		if i >= 64 {
			file.OmissionReason = "representative detail omitted by quick collection"
		}
		snapshot.Files = append(snapshot.Files, file)
	}
	reader := &evidenceSnapshotFixture{snapshot: snapshot, identity: snapshot.Digest}
	provider := &evidenceRunnerFixture{execute: true}
	s.snapshots, s.provider = reader, provider
	provider.s = s
	collection, err := s.Collect(t.Context(), "repo", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	request := &v1.StartStagedMessageRequest{CollectionId: collection.Id, SnapshotDigest: snapshot.Digest, RequestKey: "initial-deep", Mode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP}
	job, err := s.Start(t.Context(), "repo", "fixture", request)
	if err != nil || job.Status != "succeeded" {
		t.Fatalf("initial deep admission: job=%v err=%v", job, err)
	}
	if job.ContinuationOfJobId != "" || len(job.Result.Coverage.CoveredPaths) != len(snapshot.Files) || job.EvidenceFilesRead != uint32(len(snapshot.Files)) || provider.input.FormatVersion != 4 || provider.input.Mode != v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP || provider.input.ContinuationOfJobID != "" || provider.input.PriorResult != nil {
		t.Fatalf("initial deep evidence was not parent-free and job-bound: job=%v input=%+v", job, provider.input)
	}
	stored, err := store.Get(t.Context(), job.Id)
	if err != nil || stored.InputDigest != digest([]byte(stored.InputJSON)) || stored.InputJSON == "" {
		t.Fatalf("immutable initial-deep input was not durably bound: %v", err)
	}
	again, err := s.Start(t.Context(), "repo", "fixture", request)
	if err != nil || again.Id != job.Id || provider.starts != 1 {
		t.Fatalf("same-key deep retry launched another execution: job=%v starts=%d err=%v", again, provider.starts, err)
	}
	quickCollision := *request
	quickCollision.Mode = v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK
	if _, err = s.Start(t.Context(), "repo", "fixture", &quickCollision); !errors.Is(err, ErrConflict) {
		t.Fatalf("same request key crossed investigation mode: %v", err)
	}
}

func TestDeepContinuationRejectsDriftChangedIntentAndUnissuedCoverage(t *testing.T) {
	s, _, snapshot, runner, prior := continuationFixture(t, 285)
	req := &v1.StartStagedMessageRequest{ContinuationOfJobId: prior.ID, SnapshotDigest: snapshot.identity, RequestKey: "deep"}
	snapshot.identity = "drifted"
	if _, err := s.Start(t.Context(), "repo", "fixture", req); err == nil || runner.starts != 0 {
		t.Fatal("drift started work")
	}
	snapshot.identity = req.SnapshotDigest
	req.OperatorNote = "different motivation"
	if _, err := s.Start(t.Context(), "repo", "fixture", req); err == nil {
		t.Fatal("continuation replaced original intent")
	}
	req.OperatorNote = ""
	runner.execute = false
	job, err := s.Start(t.Context(), "repo", "fixture", req)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.ReadEvidence(t.Context(), "repo", "fixture", &v1.ReadStagedMessageEvidenceRequest{JobId: job.Id, SnapshotDigest: req.SnapshotDigest}, "foreign-execution")
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatal("foreign workflow read evidence", err)
	}
	input := runner.input
	result := &v1.StagedMessageSuggestion{Title: "Invented full result", Coverage: &v1.StagedMessageCoverage{TotalEdits: 285, MatchedEdits: 285}}
	for _, file := range input.Snapshot.Files {
		result.Coverage.CoveredPaths = append(result.Coverage.CoveredPaths, file.Path)
	}
	if err := validateResult(input, result); err == nil {
		t.Fatal("never-supplied patches counted as covered")
	}
	// Cancellation changes lifecycle while the old draft remains independently
	// stored; receipt writes never revive it or overwrite lifecycle revisions.
	cancelled, err := s.Job(t.Context(), "repo", "fixture", job.Id, "", "cancel", time.Second)
	if err != nil || cancelled.Status != "cancelled" || cancelled.Result != nil {
		t.Fatal("cancellation did not preserve terminal result boundary", err)
	}
}

func TestImmutableEvidenceReadsPinnedBlobsAfterIndexAndWorktreeDrift(t *testing.T) {
	dir := t.TempDir()
	beforeData := []byte("old immutable content\n")
	stagedData := []byte("staged immutable behavior\n")
	laterData := []byte("later changed index\n")
	binaryData := []byte("binary\x00content")
	largeData := []byte(strings.Repeat("x", maxFileBytes+1))
	before, _ := gitBlobID("sha1", beforeData)
	staged, _ := gitBlobID("sha1", stagedData)
	laterBlob, _ := gitBlobID("sha1", laterData)
	binaryBlob, _ := gitBlobID("sha1", binaryData)
	largeBlob, _ := gitBlobID("sha1", largeData)
	reader := immutableBlobGitFake{before: beforeData, staged: stagedData, laterBlob: laterData, binaryBlob: binaryData, largeBlob: largeData}
	snapshotter := GitSnapshotter{Reader: reader}
	evidence, err := snapshotter.EvidenceFile(t.Context(), dir, &v1.StagedMessageFile{Path: "file.txt", OldBlobId: before, NewBlobId: staged, OldMode: "100644", NewMode: "100644"})
	if err != nil || !evidence.CompletePatch || !strings.Contains(evidence.Patch, "staged immutable behavior") || strings.Contains(evidence.Patch, "later changed index") {
		t.Fatalf("immutable blob read substituted later index bytes: %v %v", evidence, err)
	}
	modeOnly, err := snapshotter.EvidenceFile(t.Context(), dir, &v1.StagedMessageFile{Path: "renamed.txt", OldPath: "file.txt", OldBlobId: staged, NewBlobId: staged, OldMode: "100644", NewMode: "100755"})
	if err != nil || !modeOnly.CompletePatch || modeOnly.OldPath != "file.txt" || !strings.Contains(modeOnly.Patch, "new mode 100755") {
		t.Fatal("mode/rename metadata omitted", modeOnly, err)
	}
	for _, blob := range []string{binaryBlob, largeBlob} {
		limited, err := snapshotter.EvidenceFile(t.Context(), dir, &v1.StagedMessageFile{Path: "limited", NewBlobId: blob, NewMode: "100644"})
		if err != nil || limited.CompletePatch || limited.Patch != "" || limited.OmissionReason == "" {
			t.Fatal("unreadable whole file claimed as evidence", limited, err)
		}
	}
}

func TestTransientImmutableBlobReadFailureDoesNotBecomeSuccessfulOmission(t *testing.T) {
	for _, failAt := range []string{"-s", "blob"} {
		for _, failures := range []int{1, immutableBlobReadAttempts} {
			t.Run(fmt.Sprintf("%s/failures-%d", failAt, failures), func(t *testing.T) {
				s, store, _, _ := serviceFixture(t)
				before := []byte("before\n")
				after := []byte("staged behavior\n")
				oldID, err := gitBlobID("sha1", before)
				if err != nil {
					t.Fatal(err)
				}
				newID, err := gitBlobID("sha1", after)
				if err != nil {
					t.Fatal(err)
				}
				snapshot := &v1.StagedMessageSnapshot{
					RepositoryId: "repo", Digest: "immutable-transient-read-subject",
					Files: []*v1.StagedMessageFile{{Path: "src/change.go", OldBlobId: oldID, NewBlobId: newID, OldMode: "100644", NewMode: "100644", Status: "M"}},
				}
				input := DraftInput{FormatVersion: 4, JobID: "transient-evidence-job", Mode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP, Snapshot: snapshot}
				raw, err := json.Marshal(input)
				if err != nil {
					t.Fatal(err)
				}
				_, _, err = store.Create(t.Context(), reviewjobs.Job{
					ID: input.JobID, IdempotencyKey: "transient-evidence-request", InputDigest: digest(raw), InputJSON: string(raw),
					Operation: operation, RepositoryID: "repo", ExecutionID: "deep-execution", State: reviewjobs.Running,
				})
				if err != nil {
					t.Fatal(err)
				}
				reader := &transientBlobReader{blobs: map[string][]byte{oldID: before, newID: after}, failOperation: failAt, failuresRemaining: failures}
				s.snapshots = GitSnapshotter{Reader: reader}
				request := &v1.ReadStagedMessageEvidenceRequest{JobId: input.JobID, SnapshotDigest: snapshot.Digest, FileIds: []uint32{1}, MaxBytes: 16384}
				page, err := s.ReadEvidence(t.Context(), "repo", "fixture", request, "deep-execution")
				if failures == immutableBlobReadAttempts {
					if connect.CodeOf(err) != connect.CodeUnavailable {
						t.Fatalf("persistent transient object failure was not retryable: %v", err)
					}
					eligible, eligibilityErr := s.EvidenceEligibility(t.Context(), input.JobID, "repo", snapshot.Digest, "deep-execution")
					if eligibilityErr != nil || len(eligible) != 0 {
						t.Fatalf("failed page read produced an evidence receipt: eligible=%v err=%v", eligible, eligibilityErr)
					}
					page, err = s.ReadEvidence(t.Context(), "repo", "fixture", request, "deep-execution")
				}
				if err != nil || len(page.Files) != 1 || !page.Files[0].CompletePatch || !strings.Contains(page.Files[0].Patch, "staged behavior") || !reader.failedReadOnce {
					t.Fatalf("bounded retry did not recover the same immutable patch: page=%+v err=%v", page, err)
				}
				eligible, err := s.EvidenceEligibility(t.Context(), input.JobID, "repo", snapshot.Digest, "deep-execution")
				if err != nil || !eligible[1] {
					t.Fatalf("successful retry did not persist its evidence receipt: eligible=%v err=%v", eligible, err)
				}
			})
		}
	}
}

func TestEvidencePageOmissionDoesNotIssueWholePatchCoverage(t *testing.T) {
	s, _, snapshot, runner, prior := continuationFixture(t, 285)
	runner.execute = false
	snapshot.largePatch = true
	job, err := s.Start(t.Context(), "repo", "fixture", &v1.StartStagedMessageRequest{ContinuationOfJobId: prior.ID, SnapshotDigest: snapshot.identity, RequestKey: "large-page"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.ReadEvidence(t.Context(), "repo", "fixture", &v1.ReadStagedMessageEvidenceRequest{JobId: job.Id, SnapshotDigest: snapshot.identity, MaxBytes: 1024}, "deep-execution")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := protojson.Marshal(page)
	if len(raw) > 1024 || len(page.Files) != 1 || page.Files[0].CompletePatch || page.Files[0].OmissionReason == "" || page.Files[0].Patch != "" || page.NextCursor <= 26 || page.Complete {
		t.Fatalf("oversized whole patch was silently clipped/credited: %v size=%d", page, len(raw))
	}
	ids, err := s.EvidenceEligibility(t.Context(), job.Id, "repo", snapshot.identity, "deep-execution")
	if err != nil || len(ids) != 0 {
		t.Fatal("omission produced coverage eligibility", ids, err)
	}
}
