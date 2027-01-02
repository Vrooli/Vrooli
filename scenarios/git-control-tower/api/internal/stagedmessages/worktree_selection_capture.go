package stagedmessages

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"git-control-tower/internal/reviewjobs"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func queuedSnapshotDigest(snapshot *v1.StagedMessageSnapshot) (string, error) {
	type fileIdentity struct {
		Path, OldMode, NewMode, OldBlobID, NewBlobID, Status string
	}
	canonical := struct {
		RepositoryID, BaseHead string
		Files                  []fileIdentity
	}{RepositoryID: snapshot.GetRepositoryId(), BaseHead: snapshot.GetBaseHead()}
	for _, file := range snapshot.GetFiles() {
		canonical.Files = append(canonical.Files, fileIdentity{Path: file.GetPath(), OldMode: file.GetOldMode(), NewMode: file.GetNewMode(), OldBlobID: file.GetOldBlobId(), NewBlobID: file.GetNewBlobId(), Status: file.GetStatus()})
	}
	data, err := json.Marshal(canonical)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func (s *Service) QueueWorktreeSelection(ctx context.Context, repo, dir string, req *v1.QueueWorktreeSelectionRequest) (*v1.QueuedWorktreeSelection, error) {
	return s.queueWorktreeSelection(ctx, repo, dir, req, "")
}

func (s *Service) QueueWorktreeSelectionAuthorized(ctx context.Context, repo, dir string, req *v1.QueueWorktreeSelectionRequest, authorizedBy string) (*v1.QueuedWorktreeSelection, error) {
	return s.queueWorktreeSelection(ctx, repo, dir, req, authorizedBy)
}

func (s *Service) queueWorktreeSelection(ctx context.Context, repo, dir string, req *v1.QueueWorktreeSelectionRequest, authorizedBy string) (*v1.QueuedWorktreeSelection, error) {
	if req == nil || strings.TrimSpace(req.SelectionId) == "" || len(req.SelectionId) > 200 {
		return nil, fmt.Errorf("bounded selection id is required")
	}
	startMode := req.GetStartSuggestionMode()
	if startMode != v1.StagedMessageMode_STAGED_MESSAGE_MODE_UNSPECIFIED && startMode != v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK {
		return nil, fmt.Errorf("queue admission supports only explicit Quick suggestion authorization")
	}
	quick, stage := startMode == v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK, req.GetAuthorizeBackgroundStage()
	if (quick || stage) && strings.TrimSpace(authorizedBy) == "" {
		return nil, fmt.Errorf("background queue actions require verified human authorization")
	}
	if !quick && !stage && authorizedBy != "" {
		return nil, fmt.Errorf("Queue-only requests cannot attach background authorization")
	}
	if stage && req.GetSource() != v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE {
		return nil, fmt.Errorf("background stage requires a worktree selection")
	}
	if req.GetPreserveStagedCommitHead() && req.GetSource() != v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_HEAD_TO_INDEX {
		return nil, fmt.Errorf("preserving the current commit head requires a staged selection")
	}
	paths, err := normalizeWorktreePaths(req.Paths)
	if err != nil {
		return nil, err
	}
	entry := reviewjobs.WorktreeQueueEntry{
		ID: req.SelectionId, RepositoryID: repo, Paths: paths, Mode: int32(startMode),
		RequestKey: "selection:" + req.SelectionId, State: reviewjobs.WorktreeQueueQueued,
		SelectionID: req.SelectionId, SelectionSource: int32(req.Source),
	}
	if quick {
		entry.SuggestionAuthorizedBy = authorizedBy
	}
	if stage {
		entry.StageAuthorizedBy = authorizedBy
		if saved, found, err := s.store.ReplayStageCapture(ctx, entry); err != nil || found {
			if err != nil {
				return nil, err
			}
			return queuedSelection(saved), nil
		}
	}
	captured, _, err := s.captureQueuedSelection(ctx, repo, dir, paths, req.Source)
	if err != nil {
		return nil, err
	}
	input := DraftInput{FormatVersion: 2, Snapshot: captured.Snapshot, WorktreeCapture: true, CapturedWorktree: captured.Bytes, QueuedSelection: true, QueuedSource: req.Source}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxDraftInputBytes {
		return nil, fmt.Errorf("immutable selection exceeds %d bytes", MaxDraftInputBytes)
	}
	entry.SnapshotDigest, entry.SelectionPayload = captured.Snapshot.Digest, string(raw)
	if req.Source == v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_HEAD_TO_INDEX {
		if req.GetPreserveStagedCommitHead() {
			entry.State = reviewjobs.WorktreeQueueStaged
		} else {
			entry.State = reviewjobs.WorktreeQueueAwaitingUnstage
		}
	}
	var queued reviewjobs.WorktreeQueueEntry
	if req.GetPreserveStagedCommitHead() {
		queued, _, err = s.store.PrependCapturedCommitHead(ctx, entry)
	} else {
		queued, _, err = s.store.EnqueueCapturedSelection(ctx, entry)
	}
	if err != nil {
		return nil, err
	}
	return queuedSelection(queued), nil
}

func (s *Service) ExtendQueuedSelection(ctx context.Context, repo, dir string, req *v1.ExtendQueuedSelectionRequest) (*v1.QueuedWorktreeSelection, error) {
	return s.extendQueuedSelection(ctx, repo, dir, req, "")
}

func (s *Service) ExtendQueuedSelectionAuthorized(ctx context.Context, repo, dir string, req *v1.ExtendQueuedSelectionRequest, authorizedBy string) (*v1.QueuedWorktreeSelection, error) {
	return s.extendQueuedSelection(ctx, repo, dir, req, authorizedBy)
}

func (s *Service) extendQueuedSelection(ctx context.Context, repo, dir string, req *v1.ExtendQueuedSelectionRequest, authorizedBy string) (*v1.QueuedWorktreeSelection, error) {
	if req == nil || strings.TrimSpace(req.SelectionId) == "" || req.ExpectedSnapshotDigest == "" {
		return nil, fmt.Errorf("selection id and expected snapshot digest are required")
	}
	startMode := req.GetStartSuggestionMode()
	if startMode != v1.StagedMessageMode_STAGED_MESSAGE_MODE_UNSPECIFIED && startMode != v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK {
		return nil, fmt.Errorf("queue extension supports only explicit Quick suggestion authorization")
	}
	if startMode == v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK && strings.TrimSpace(authorizedBy) == "" {
		return nil, fmt.Errorf("Quick suggestion start requires verified human authorization")
	}
	if startMode == v1.StagedMessageMode_STAGED_MESSAGE_MODE_UNSPECIFIED && authorizedBy != "" {
		return nil, fmt.Errorf("Queue-only extension cannot attach suggestion authorization")
	}
	q, err := s.store.ListWorktreeQueue(ctx, repo)
	if err != nil {
		return nil, err
	}
	entry := findWorktreeQueueEntry(q.Entries, func(entry reviewjobs.WorktreeQueueEntry) bool {
		return entry.SelectionID == req.SelectionId
	})
	if entry == nil {
		return nil, ErrNotFound
	}
	if entry.SnapshotDigest != req.ExpectedSnapshotDigest {
		return nil, ErrConflict
	}
	if entry.SuggestionAuthorizedBy != "" && entry.Mode == int32(v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK) && startMode != v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK {
		return nil, fmt.Errorf("an authorized Quick selection can only be changed with a fresh explicit Quick authorization: %w", ErrConflict)
	}
	// Only a queue entry with no agent can absorb more files. Once a job
	// starts, the capture is immutable and the next files belong to the next
	// group.
	if entry.State != reviewjobs.WorktreeQueueQueued || entry.JobID != "" {
		return nil, ErrConflict
	}
	seen := make(map[string]struct{}, len(entry.Paths)+len(req.Paths))
	union := make([]string, 0, len(entry.Paths)+len(req.Paths))
	for _, path := range append(append([]string{}, entry.Paths...), req.Paths...) {
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		union = append(union, path)
	}
	union, err = normalizeWorktreePaths(union)
	if err != nil {
		return nil, err
	}
	if len(union) == len(entry.Paths) && startMode == v1.StagedMessageMode_STAGED_MESSAGE_MODE_UNSPECIFIED {
		return queuedSelection(*entry), nil
	}
	source := v1.WorktreeSelectionSource(entry.SelectionSource)
	captured, digest, err := s.captureQueuedSelection(ctx, repo, dir, union, source)
	if err != nil {
		return nil, err
	}
	input := DraftInput{FormatVersion: 2, Snapshot: captured.Snapshot, WorktreeCapture: true, CapturedWorktree: captured.Bytes, QueuedSelection: true, QueuedSource: source}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxDraftInputBytes {
		return nil, fmt.Errorf("immutable selection exceeds %d bytes", MaxDraftInputBytes)
	}
	updated, err := s.store.ExtendCapturedSelectionWithAuthorization(ctx, repo, entry.ID, entry.SnapshotDigest, union, digest, string(raw), int32(startMode), authorizedBy)
	if err != nil {
		return nil, err
	}
	for _, candidate := range updated.Entries {
		if candidate.ID == entry.ID {
			return queuedSelection(candidate), nil
		}
	}
	return nil, ErrNotFound
}

// captureQueuedSelection captures a selection twice and rejects a change
// between the two reads, so the queued bytes are immutable.
func (s *Service) captureQueuedSelection(ctx context.Context, repo, dir string, paths []string, source v1.WorktreeSelectionSource) (Captured, string, error) {
	var captured Captured
	var err error
	switch source {
	case v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE:
		captured, err = captureWorktreeSnapshotWithReader(ctx, repo, dir, paths, s.now, s.gitCommandReader())
	case v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_HEAD_TO_INDEX:
		captured, err = s.captureSelectedStaged(ctx, repo, dir, paths, true)
	default:
		return Captured{}, "", fmt.Errorf("selection source is required")
	}
	if err != nil {
		return Captured{}, "", err
	}
	if len(captured.Snapshot.Files) == 0 {
		return Captured{}, "", fmt.Errorf("selected snapshot is empty")
	}
	digest, err := queuedSnapshotDigest(captured.Snapshot)
	if err != nil {
		return Captured{}, "", err
	}
	captured.Snapshot.Digest = digest
	var current Captured
	if source == v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_HEAD_TO_INDEX {
		// The second pass only confirms the exact index identities. The first
		// capture already has the immutable bytes, so do not reread every blob.
		current, err = s.captureSelectedStaged(ctx, repo, dir, paths, false)
	} else {
		current, err = readWorktreeSnapshot(ctx, repo, dir, paths, nil, s.gitCommandReader(), false)
	}
	if err != nil {
		return Captured{}, "", err
	}
	currentDigest, err := queuedSnapshotDigest(current.Snapshot)
	if err != nil {
		return Captured{}, "", err
	}
	if currentDigest != digest {
		return Captured{}, "", fmt.Errorf("%w: selected content changed during queue capture", ErrConflict)
	}
	return captured, digest, nil
}

func (s *Service) captureSelectedStaged(ctx context.Context, repo, dir string, paths []string, captureContent bool) (Captured, error) {
	return s.captureSelectedStagedWithReader(ctx, repo, dir, paths, captureContent, s.gitCommandReader())
}

func (s *Service) captureSelectedStagedWithReader(ctx context.Context, repo, dir string, paths []string, captureContent bool, reader GitCommandReader) (Captured, error) {
	head, err := reader.Read(ctx, dir, nil, "rev-parse", "--verify", "HEAD")
	if err != nil {
		head = nil
	}
	baseHead := strings.TrimSpace(string(head))
	snap := &v1.StagedMessageSnapshot{RepositoryId: repo, BaseHead: baseHead}
	data := map[string]FileBytes{}
	total := 0
	args := []string{"diff", "--cached", "--raw", "--no-abbrev", "--no-renames", "--no-ext-diff", "--no-textconv", "-z"}
	if baseHead != "" {
		args = append(args, baseHead)
	}
	args = append(args, "--")
	args = append(args, paths...)
	raw, err := reader.Read(ctx, dir, nil, args...)
	if err != nil {
		return Captured{}, err
	}
	selected := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		selected[path] = struct{}{}
	}
	rows := bytes.Split(raw, []byte{0})
	for i := 0; i < len(rows) && len(rows[i]) > 0; i += 2 {
		if i+1 >= len(rows) {
			return Captured{}, fmt.Errorf("incomplete selected staged diff")
		}
		fields := strings.Fields(strings.TrimPrefix(string(rows[i]), ":"))
		path := string(rows[i+1])
		if len(fields) != 5 || !utf8.ValidString(path) {
			return Captured{}, fmt.Errorf("invalid selected staged diff entry")
		}
		if _, ok := selected[path]; !ok {
			return Captured{}, fmt.Errorf("git returned an unexpected selected staged path")
		}
		f := &v1.StagedMessageFile{Path: path, OldPath: path, OldMode: fields[0], NewMode: fields[1], OldBlobId: fields[2], NewBlobId: fields[3], Status: fields[4]}
		if zeroOID(f.OldBlobId) {
			f.OldBlobId = ""
			f.OldMode = ""
		}
		if zeroOID(f.NewBlobId) {
			f.NewBlobId = ""
			f.NewMode = ""
		}
		snap.Files = append(snap.Files, f)
		if f.NewBlobId == "" {
			continue // Staged deletion; it has no stage-0 index entry or new blob.
		}
	}
	if len(snap.Files) != len(paths) {
		return Captured{}, fmt.Errorf("selected paths are not all staged")
	}
	// Validate stage-0 index ownership in one Git process rather than one
	// process per path. This also rejects unresolved merge entries and catches
	// index changes between the diff and index reads.
	indexArgs := append([]string{"ls-files", "--stage", "-z", "--"}, paths...)
	indexRaw, err := reader.Read(ctx, dir, nil, indexArgs...)
	if err != nil {
		return Captured{}, err
	}
	indexEntries := make(map[string][]stagedIndexEntry, len(paths))
	for _, row := range bytes.Split(indexRaw, []byte{0}) {
		if len(row) == 0 {
			continue
		}
		meta, path, ok := strings.Cut(string(row), "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 || !utf8.ValidString(path) {
			return Captured{}, fmt.Errorf("invalid selected staged index entry")
		}
		if _, ok := selected[path]; !ok {
			return Captured{}, fmt.Errorf("git returned an unexpected staged index path")
		}
		indexEntries[path] = append(indexEntries[path], stagedIndexEntry{mode: fields[0], oid: fields[1], stage: fields[2]})
	}
	for _, file := range snap.Files {
		entries := indexEntries[file.Path]
		if file.NewBlobId == "" {
			if len(entries) != 0 {
				return Captured{}, fmt.Errorf("selected deletion %q changed in the index during capture", file.Path)
			}
			continue
		}
		if len(entries) != 1 || entries[0].stage != "0" || entries[0].oid != file.NewBlobId || entries[0].mode != file.NewMode {
			return Captured{}, fmt.Errorf("selected path %q has an unmerged or changed index entry", file.Path)
		}
	}
	if captureContent {
		var oids []string
		for _, file := range snap.Files {
			if file.OldBlobId != "" {
				oids = append(oids, file.OldBlobId)
			}
			if file.NewBlobId != "" {
				oids = append(oids, file.NewBlobId)
			}
		}
		blobs, sizes, readErr := readQueuedBlobsWithinWithReader(ctx, dir, oids, maxQueuedCaptureBytes, reader)
		if readErr != nil {
			return Captured{}, readErr
		}
		for _, file := range snap.Files {
			before, after := blobs[file.OldBlobId], blobs[file.NewBlobId]
			if total+sizes[file.OldBlobId]+sizes[file.NewBlobId] > maxQueuedCaptureBytes {
				return Captured{}, fmt.Errorf("selected staged content exceeds the %d MiB immutable queue capture limit", maxQueuedCaptureBytes>>20)
			}
			total += sizes[file.OldBlobId] + sizes[file.NewBlobId]
			file.Binary = isBinaryContent(after)
			data[file.Path] = FileBytes{Before: before, After: after}
		}
	}
	snap.CapturedAt = snapshotTime(s.now)
	snap.Digest, err = queuedSnapshotDigest(snap)
	if err != nil {
		return Captured{}, err
	}
	return Captured{Snapshot: snap, Bytes: data}, nil
}

type stagedIndexEntry struct{ mode, oid, stage string }

// maxQueuedCaptureBytes bounds exact staged content independently of the much
// smaller explanatory evidence budget used by suggestion snapshots. Keeping
// this below the JSON input ceiling leaves room for base64 and file metadata.
const maxQueuedCaptureBytes = 12 << 20

func readQueuedBlobs(ctx context.Context, dir string, oids []string) (map[string][]byte, map[string]int, error) {
	return readQueuedBlobsWithin(ctx, dir, oids, maxQueuedCaptureBytes)
}

func readQueuedBlobsWithin(ctx context.Context, dir string, oids []string, budget int) (map[string][]byte, map[string]int, error) {
	return readQueuedBlobsWithinWithReader(ctx, dir, oids, budget, execGitCommandReader{})
}

func readQueuedBlobsWithinWithReader(ctx context.Context, dir string, oids []string, budget int, reader GitCommandReader) (map[string][]byte, map[string]int, error) {
	if len(oids) == 0 {
		return map[string][]byte{}, map[string]int{}, nil
	}
	batchInput, sizesByOID, err := inspectQueuedBlobInventoryWithReader(ctx, dir, oids, budget, reader)
	if err != nil {
		return nil, nil, err
	}
	output, err := reader.Read(ctx, dir, batchInput, "cat-file", "--batch")
	if err != nil {
		return nil, nil, err
	}
	blobs, err := decodeQueuedBlobBatch(output, oids, sizesByOID)
	if err != nil {
		return nil, nil, err
	}
	return blobs, sizesByOID, nil
}

// inspectQueuedBlobInventory validates object identities and enforces the
// aggregate immutable-capture budget before Git returns any blob contents.
func inspectQueuedBlobInventory(ctx context.Context, dir string, oids []string, budget int) ([]byte, map[string]int, error) {
	return inspectQueuedBlobInventoryWithReader(ctx, dir, oids, budget, execGitCommandReader{})
}

func inspectQueuedBlobInventoryWithReader(ctx context.Context, dir string, oids []string, budget int, reader GitCommandReader) ([]byte, map[string]int, error) {
	input := make([]byte, 0, len(oids)*42)
	for _, oid := range oids {
		input = append(input, oid...)
		input = append(input, '\n')
	}
	checked, err := reader.Read(ctx, dir, input, "cat-file", "--batch-check=%(objectname) %(objecttype) %(objectsize)")
	if err != nil {
		return nil, nil, err
	}
	checks := bytes.Split(bytes.TrimSpace(checked), []byte{'\n'})
	if len(checks) != len(oids) {
		return nil, nil, fmt.Errorf("git returned an incomplete staged blob inventory")
	}
	sizesByOID := make(map[string]int, len(oids))
	var batchInput []byte
	total := 0
	for index, row := range checks {
		size, sizeErr := queuedBlobInventorySize(row, oids[index], budget-total)
		if sizeErr != nil {
			return nil, nil, sizeErr
		}
		total += size
		sizesByOID[oids[index]] = size
		batchInput = append(batchInput, oids[index]...)
		batchInput = append(batchInput, '\n')
	}
	return batchInput, sizesByOID, nil
}

func queuedBlobInventorySize(row []byte, expectedOID string, remainingBytes int) (int, error) {
	fields := strings.Fields(string(row))
	if len(fields) != 3 || fields[0] != expectedOID || fields[1] != "blob" {
		return 0, fmt.Errorf("selected staged content contains an unsupported Git object")
	}
	size, err := strconv.Atoi(fields[2])
	if err != nil || size < 0 || size > remainingBytes {
		return 0, fmt.Errorf("selected staged content exceeds the %d MiB immutable queue capture limit", maxQueuedCaptureBytes>>20)
	}
	return size, nil
}

// decodeQueuedBlobBatch verifies every response header, body length, separator,
// and trailing byte before returning immutable captured contents.
func decodeQueuedBlobBatch(output []byte, oids []string, sizesByOID map[string]int) (map[string][]byte, error) {
	reader := bufio.NewReader(bytes.NewReader(output))
	blobs := make(map[string][]byte, len(oids))
	for _, oid := range oids {
		blob, err := readQueuedBlob(reader, oid, sizesByOID[oid])
		if err != nil {
			return nil, err
		}
		blobs[oid] = blob
	}
	if _, err := reader.ReadByte(); err != io.EOF {
		return nil, fmt.Errorf("staged blob capture contains trailing data")
	}
	return blobs, nil
}

func readQueuedBlob(reader *bufio.Reader, expectedOID string, expectedSize int) ([]byte, error) {
	header, err := reader.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("incomplete staged blob capture")
	}
	fields := strings.Fields(header)
	if len(fields) != 3 || fields[0] != expectedOID || fields[1] != "blob" || fields[2] != strconv.Itoa(expectedSize) {
		return nil, fmt.Errorf("staged blob identity changed during capture")
	}
	blob := make([]byte, expectedSize)
	if _, err = io.ReadFull(reader, blob); err != nil {
		return nil, fmt.Errorf("incomplete staged blob content")
	}
	separator, err := reader.ReadByte()
	if err != nil || separator != '\n' {
		return nil, fmt.Errorf("invalid staged blob framing")
	}
	return blob, nil
}

func queuedSelection(e reviewjobs.WorktreeQueueEntry) *v1.QueuedWorktreeSelection {
	return &v1.QueuedWorktreeSelection{SelectionId: e.SelectionID, RepositoryId: e.RepositoryID, Source: v1.WorktreeSelectionSource(e.SelectionSource), Paths: append([]string(nil), e.Paths...), SnapshotDigest: e.SnapshotDigest, State: queuedSelectionState(e.State), FailureReason: e.FailureReason}
}

func queuedSelectionState(state reviewjobs.WorktreeQueueState) v1.QueuedWorktreeSelectionState {
	if state == reviewjobs.WorktreeQueueAwaitingUnstage {
		return v1.QueuedWorktreeSelectionState_QUEUED_WORKTREE_SELECTION_STATE_AWAITING_UNSTAGE
	}
	if state == reviewjobs.WorktreeQueueFailed {
		return v1.QueuedWorktreeSelectionState_QUEUED_WORKTREE_SELECTION_STATE_FAILED
	}
	if state == reviewjobs.WorktreeQueueStale {
		return v1.QueuedWorktreeSelectionState_QUEUED_WORKTREE_SELECTION_STATE_STALE
	}
	return v1.QueuedWorktreeSelectionState_QUEUED_WORKTREE_SELECTION_STATE_QUEUED
}
