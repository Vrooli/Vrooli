package artifactcustody

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixtureIdentity() QualificationIdentity {
	return QualificationIdentity{Scenario: "landing-page-business-suite", ProfileID: "desktop-prod", CandidateCommit: "0123456789abcdef", ArtifactManifestDigest: "sha256:" + string(bytes.Repeat([]byte{'a'}, 64)), Target: "linux-x64", Channel: "stable", PolicyVersion: 3, CandidateID: "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 3}
}

type boundedReader struct {
	remaining  int64
	maxRequest int
}

func (r *boundedReader) Read(p []byte) (int, error) {
	if len(p) > r.maxRequest {
		r.maxRequest = len(p)
	}
	if r.remaining == 0 {
		return 0, io.EOF
	}
	n := len(p)
	if int64(n) > r.remaining {
		n = int(r.remaining)
	}
	for i := 0; i < n; i++ {
		p[i] = byte(i)
	}
	r.remaining -= int64(n)
	return n, nil
}

func TestImportStreamsLargeArtifactAndVerifies(t *testing.T) {
	root := t.TempDir()
	s, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	r := &boundedReader{remaining: 105 << 20}
	ref, err := s.Import(context.Background(), fixtureIdentity(), r, "")
	if err != nil {
		t.Fatal(err)
	}
	if ref.Size != 105<<20 {
		t.Fatalf("size=%d", ref.Size)
	}
	if r.maxRequest > 128<<10 {
		t.Fatalf("reader requested %d bytes at once", r.maxRequest)
	}
	rd, got, err := s.Open(ref.ObjectID)
	if err != nil {
		t.Fatal(err)
	}
	defer rd.Close()
	if got != ref {
		t.Fatal("reference changed")
	}
	n, err := io.Copy(io.Discard, rd)
	if err != nil || n != ref.Size {
		t.Fatalf("read %d bytes, err=%v", n, err)
	}
}

func TestImportRejectsDigestMismatch(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Import(context.Background(), fixtureIdentity(), bytes.NewReader([]byte("bytes")), "sha256:"+hex.EncodeToString(make([]byte, 32)))
	if err == nil {
		t.Fatal("expected mismatch")
	}
}

func TestReloadBindingAndRejectCandidateTargetMismatch(t *testing.T) {
	root := t.TempDir()
	s, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	id := fixtureIdentity()
	ref, err := s.Import(context.Background(), id, bytes.NewReader([]byte("appimage")), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err = New(root)
	if err != nil {
		t.Fatal(err)
	}
	found, err := s.Lookup(id.CandidateID, "linux-x64")
	if err != nil || found != ref {
		t.Fatalf("reload: ref=%+v err=%v", found, err)
	}
	changed := id
	mutations := []func(*QualificationIdentity){
		func(q *QualificationIdentity) { q.Scenario = "other-scenario" },
		func(q *QualificationIdentity) { q.ProfileID = "other-profile" },
		func(q *QualificationIdentity) { q.CandidateCommit = "fedcba9876543210" },
		func(q *QualificationIdentity) {
			q.ArtifactManifestDigest = "sha256:" + string(bytes.Repeat([]byte{'b'}, 64))
		},
		func(q *QualificationIdentity) { q.Channel = "beta" },
		func(q *QualificationIdentity) { q.PolicyVersion++ },
		func(q *QualificationIdentity) { q.DestinationRevisionID = "other-destination" },
		func(q *QualificationIdentity) { q.AuthorizationEpoch++ },
	}
	for i, mutate := range mutations {
		changed = id
		mutate(&changed)
		if _, err = s.Import(context.Background(), changed, bytes.NewReader([]byte("appimage")), ""); err == nil {
			t.Fatalf("identity mutation %d replaced binding", i)
		}
	}
	if _, err = s.Lookup(id.CandidateID, "linux-arm64"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wrong target lookup: %v", err)
	}
}

func TestPreapprovalQualificationCanBeImportedAndLaterPromoted(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	q := fixtureIdentity() // Deliberately contains no release ID or review key.
	bytesIn := []byte("exact preapproval AppImage")
	ref, err := s.Import(context.Background(), q, bytes.NewReader(bytesIn), "")
	if err != nil {
		t.Fatalf("preapproval import: %v", err)
	}
	if ref.Qualification != q || ref.Target != q.Target || ref.Size != int64(len(bytesIn)) || ref.SHA256 == "" {
		t.Fatalf("incomplete artifact binding: %+v", ref)
	}
	if _, err := s.AssociatePromotion("release-1", "wrong-candidate", q.DestinationRevisionID, q.AuthorizationEpoch, ref.ObjectID); err == nil {
		t.Fatal("mismatched promotion candidate accepted")
	}
	if _, err := s.AssociatePromotion("release-1", q.CandidateID, q.DestinationRevisionID, q.AuthorizationEpoch+1, ref.ObjectID); err == nil {
		t.Fatal("mismatched promotion authorization epoch accepted")
	}
	association, err := s.AssociatePromotion("release-1", q.CandidateID, q.DestinationRevisionID, q.AuthorizationEpoch, ref.ObjectID)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := New(s.root)
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := reloaded.AssociatePromotion("release-1", q.CandidateID, q.DestinationRevisionID, q.AuthorizationEpoch, ref.ObjectID)
	if err != nil || repeated != association {
		t.Fatalf("promotion reload/idempotency: %+v err=%v", repeated, err)
	}
	if _, err := reloaded.AssociatePromotion("release-1", q.CandidateID, "other-destination", q.AuthorizationEpoch, ref.ObjectID); err == nil {
		t.Fatal("release rebound to another destination")
	}
}

func TestOpaqueObjectLeaseProtectsArtifactUntilReleaseOrExpiry(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ref, err := s.Import(context.Background(), fixtureIdentity(), strings.NewReader("candidate"), "")
	if err != nil {
		t.Fatal(err)
	}
	lease, err := s.PinObject(ref.ObjectID, time.Hour)
	if err != nil || lease.ObjectID != ref.ObjectID {
		t.Fatalf("PinObject() = %+v, %v", lease, err)
	}
	if removed, err := s.PruneExpired(time.Nanosecond); err != nil || removed != 0 {
		t.Fatalf("prune while leased = %d, %v", removed, err)
	}
	if err := s.Release(lease.ID); err != nil {
		t.Fatal(err)
	}
	if removed, err := s.PruneExpired(time.Nanosecond); err != nil || removed != 1 {
		t.Fatalf("prune after release = %d, %v", removed, err)
	}
}

func TestLeaseProtectsUntilExpiryAndRelease(t *testing.T) {
	root := t.TempDir()
	s, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	ref, err := s.Import(context.Background(), fixtureIdentity(), bytes.NewReader([]byte("artifact")), "")
	if err != nil {
		t.Fatal(err)
	}
	lease, err := s.Pin(ref.Qualification.CandidateID, ref.Target, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.PruneExpired(0); err != nil || n != 0 {
		t.Fatalf("leased prune n=%d err=%v", n, err)
	}
	if err := s.Release(lease.ID); err != nil {
		t.Fatal(err)
	}
	lease, err = s.Pin(ref.Qualification.CandidateID, ref.Target, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Hour)
	if n, err := s.PruneExpired(0); err != nil || n != 1 {
		t.Fatalf("expired prune n=%d err=%v", n, err)
	}
	if _, _, err = s.Open(ref.ObjectID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired object still open: %v", err)
	}
	_ = lease
}

func TestPruningOneReferenceKeepsSharedContent(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	first := fixtureIdentity()
	ref1, err := s.Import(context.Background(), first, bytes.NewReader([]byte("same bytes")), "")
	if err != nil {
		t.Fatal(err)
	}
	second := fixtureIdentity()
	second.CandidateID = "candidate-2"
	second.Scenario = "other-scenario"
	ref2, err := s.Import(context.Background(), second, bytes.NewReader([]byte("same bytes")), "")
	if err != nil {
		t.Fatal(err)
	}
	if ref1.SHA256 != ref2.SHA256 {
		t.Fatal("content was not deduplicated by digest")
	}
	if _, err := s.Pin(second.CandidateID, "linux-x64", time.Hour); err != nil {
		t.Fatal(err)
	}
	if n, err := s.PruneExpired(0); err != nil || n != 1 {
		t.Fatalf("pruned unleased reference n=%d err=%v", n, err)
	}
	if _, _, err := s.Open(ref2.ObjectID); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Hour)
	if n, err := s.PruneExpired(0); err != nil || n != 1 {
		t.Fatalf("pruned after shared pin expiry n=%d err=%v", n, err)
	}
}

func TestDigestTamperRejected(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ref, err := s.Import(context.Background(), fixtureIdentity(), bytes.NewReader([]byte("trusted")), "")
	if err != nil {
		t.Fatal(err)
	}
	path := s.objectPath(ref.SHA256[7:])
	if err = os.WriteFile(path, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Open(ref.ObjectID); err == nil {
		t.Fatal("tampered bytes accepted")
	}
	if _, err = os.Stat(filepath.Join(s.root, "index.json")); err != nil {
		t.Fatal(err)
	}
}
