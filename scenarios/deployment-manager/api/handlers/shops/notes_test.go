package shops

import (
	"connectrpc.com/connect"
	"context"
	"deployment-manager/readiness"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release"
	desk "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release/release_v1connect"
	"strings"
	"testing"
)

type notesDesk struct {
	desk.ReleaseDeskServiceClient
	pins     *pb.OpenDeskRequest
	snapshot *pb.ReleaseDesk
	evidence *pb.ReadAreaEvidenceRequest
}

func (s *notesDesk) OpenDesk(_ context.Context, r *connect.Request[pb.OpenDeskRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	s.pins = r.Msg
	return connect.NewResponse(s.snapshot), nil
}
func (s *notesDesk) ReadAreaEvidence(_ context.Context, r *connect.Request[pb.ReadAreaEvidenceRequest]) (*connect.Response[pb.ReadAreaEvidenceResponse], error) {
	s.evidence = r.Msg
	commits := []*pb.ReleaseEvidenceCommit{}
	for n, title := range []string{"fix(other): unexpected", "feat: unclear scope", "feat(editor): export reports", "docs(editor): release process", "fix(editor): secret token", "fix(editor): export reports", "perf(editor): open files faster", "fix(editor): keep draft changes", "feat(editor): fourth item"} {
		commits = append(commits, &pb.ReleaseEvidenceCommit{Commit: strings.Repeat(string(rune('0'+n)), 40), Title: title})
	}
	return connect.NewResponse(&pb.ReadAreaEvidenceResponse{Commits: commits}), nil
}

func TestNotesPinnedToReviewedChanges(t *testing.T) {
	d := noteDraft{Base: strings.Repeat("1", 40), Head: strings.Repeat("2", 40)}
	s := &notesDesk{snapshot: &pb.ReleaseDesk{Id: "desk", RepositoryId: "repo", Base: &pb.ReleaseRefPin{Commit: d.Base}, Head: &pb.ReleaseRefPin{Commit: d.Head}, MergeBase: d.Base, MergeState: "fast_forward", Areas: []*pb.ReleaseAreaRow{
		{Kind: "scenario", Path: "scenarios/editor-extended", Key: "wrong"},
		{Kind: "scenario", Path: "scenarios/editor", Key: "correct"},
	}}}
	if err := d.compare(t.Context(), s, "editor"); err != nil {
		t.Fatal(err)
	}
	if s.pins.BaseRef != d.Base || s.pins.HeadRef != d.Head || s.evidence == nil || s.evidence.AreaKey != "correct" || s.evidence.ExpectedHead != d.Head || s.evidence.ExpectedMergeBase != d.Base || s.evidence.RepositoryId != "repo" || s.evidence.Kind != "commits" {
		t.Fatal(s.pins, s.evidence)
	}
	if len(d.Lines) != 3 || d.Lines[0].Text != "Export reports." || d.Lines[0].Commit != strings.Repeat("2", 40) || d.Lines[1].Text != "Open files faster." || d.Lines[2].Text != "Keep draft changes." {
		t.Fatal(d.Lines)
	}
	s.evidence = nil
	s.snapshot.MergeState = "diverged"
	if d.compare(t.Context(), s, "editor") == nil || s.evidence != nil {
		t.Fatal("used divergent changes")
	}
	s.snapshot.MergeState = "fast_forward"
	s.snapshot.Head.Commit = d.Base
	if d.compare(t.Context(), s, "editor") == nil || s.evidence != nil {
		t.Fatal("used moved comparison")
	}
}

func TestNotesRequireSameApprovedAppAndProfile(t *testing.T) {
	q := noteRequest{Profile: "profile", App: "editor", Approval: "approval"}
	review := &readiness.Review{Status: readiness.ReviewApproved, Key: q.Approval, Identity: readiness.ReviewIdentity{Scenario: q.App, ProfileID: q.Profile, Channel: "stable", Targets: []string{"linux-x64"}}}
	if !q.matches(review) {
		t.Fatal("rejected approved version")
	}
	for _, bad := range []noteRequest{{"other", q.Profile, q.Approval, ""}, {q.App, "other", q.Approval, ""}, {q.App, q.Profile, "other", ""}} {
		if bad.matches(review) {
			t.Fatal("crossed app or review", bad)
		}
	}
	review.Status = readiness.ReviewPromoted
	if q.matches(review) {
		t.Fatal("reuse of published review")
	}
}
