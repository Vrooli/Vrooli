package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	"git-control-tower/internal/releasedesk"
	"git-control-tower/internal/reviewjobs"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release"
)

// Release Desk: compares two local branches and drafts release notes. Every
// method reads the repository through the read-only Git reader or writes
// only GCT's own database, except SaveReleaseFile, which is a human writer
// that creates one new, unstaged file behind a consumed mutation intent.
// Nothing here fetches, checks out, merges, commits, pushes or publishes.

const releaseSaveOperation = "repo.release.save"

func (s *Server) initReleaseDesk() {
	if s.db == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store, err := releasedesk.NewStore(ctx, s.db)
	if err != nil {
		log.Printf("release desk unavailable: %v", err)
		return
	}
	jobs, err := reviewjobs.New(s.db)
	if err != nil {
		log.Printf("release desk unavailable: %v", err)
		return
	}
	var provider releasedesk.Provider
	if agent := newReleaseDeskProvider(s); agent != nil {
		provider = newReleaseProgramProvider(agent)
	}
	var finder releasedesk.ContextFinder
	if c := newReleaseContext(s); c != nil {
		finder = c
	}
	s.releaseDesk = &releasedesk.Service{
		Concurrency: s.policy.ReleaseAreaConcurrency,
		Store:       store,
		Runner:      &releasedesk.Runner{Jobs: jobs, Provider: provider, Validate: releasedesk.ValidateResult, NewID: releasedesk.NewID},
		Git:         releasedesk.ExecReader{GitPath: "git"},
		Repos:       s.releaseRepo,
		Context:     finder,
		Publisher:   releasedesk.LockedPublisher{},
	}
}

// releaseRepo resolves a registered repository for the desk. The remote URL
// is read from local configuration only; it builds the compare link offline.
func (s *Server) releaseRepo(ctx context.Context, repoID string) (releasedesk.Repo, error) {
	record, err := s.mutationRepo(ctx, repoID)
	if err != nil {
		return releasedesk.Repo{}, err
	}
	remote := record.RemoteURL
	if s.git != nil {
		if url, err := s.git.GetRemoteURL(ctx, record.Path, "origin"); err == nil && strings.TrimSpace(url) != "" {
			remote = strings.TrimSpace(url)
		}
	}
	return releasedesk.Repo{ID: repositoryIDFor(record), Dir: record.Path, Name: record.Name, RemoteURL: remote}, nil
}

type releaseDeskConnectServer struct{ server *Server }

func (h releaseDeskConnectServer) svc(ctx context.Context, repoID string) (*releasedesk.Service, string, error) {
	if h.server == nil || h.server.releaseDesk == nil {
		return nil, "", connect.NewError(connect.CodeUnavailable, errors.New("release desk is unavailable"))
	}
	// An empty repository ID means the active repository, as in every other
	// GCT service; the desk is always keyed by the resolved ID.
	record, err := h.server.mutationRepo(ctx, repoID)
	if err != nil {
		return nil, "", connect.NewError(connect.CodeNotFound, err)
	}
	return h.server.releaseDesk, repositoryIDFor(record), nil
}

func releaseError(err error) error {
	if err == nil {
		return nil
	}
	var typed *connect.Error
	if errors.As(err, &typed) {
		return err
	}
	var input releasedesk.InputError
	switch {
	case errors.As(err, &input):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, releasedesk.ErrNotFound), errors.Is(err, sql.ErrNoRows):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, releasedesk.ErrConflict):
		return connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, releasedesk.ErrRefused):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err)
	}
	return connect.NewError(connect.CodeInternal, err)
}

func (h releaseDeskConnectServer) deskResponse(ctx context.Context, svc *releasedesk.Service, desk *releasedesk.Desk, snap *releasedesk.Snapshot, err error) (*connect.Response[pb.ReleaseDesk], error) {
	if err != nil {
		return nil, releaseError(err)
	}
	if snap == nil {
		desk, snap, err = svc.LoadDesk(ctx, desk.RepositoryID, desk.ID)
		if err != nil {
			return nil, releaseError(err)
		}
	}
	view, err := svc.DeskView(ctx, desk, snap)
	if err != nil {
		return nil, releaseError(err)
	}
	return connect.NewResponse(view), nil
}

func (h releaseDeskConnectServer) OpenDesk(ctx context.Context, req *connect.Request[pb.OpenDeskRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	desk, snap, err := svc.OpenDesk(ctx, repoID, req.Msg.GetBaseRef(), req.Msg.GetHeadRef())
	return h.deskResponse(ctx, svc, desk, snap, err)
}

func (h releaseDeskConnectServer) GetDesk(ctx context.Context, req *connect.Request[pb.GetDeskRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	desk, snap, err := svc.Observe(ctx, repoID, req.Msg.GetDeskId())
	return h.deskResponse(ctx, svc, desk, snap, err)
}

func (h releaseDeskConnectServer) ListDesks(ctx context.Context, req *connect.Request[pb.ListDesksRequest]) (*connect.Response[pb.ListDesksResponse], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	desks, err := svc.ListDesks(ctx, repoID)
	if err != nil {
		return nil, releaseError(err)
	}
	out := &pb.ListDesksResponse{}
	for _, d := range desks {
		summary := &pb.ReleaseDeskSummary{Id: d.ID, BaseRef: d.BaseRef, HeadRef: d.HeadRef, UpdatedAt: d.UpdatedAt.UTC().Format(time.RFC3339), OpenedAt: d.OpenedAt.UTC().Format(time.RFC3339)}
		if _, snap, err := svc.LoadDesk(ctx, repoID, d.ID); err == nil {
			summary.HeadCommit = snap.Head.Commit
		}
		out.Desks = append(out.Desks, summary)
	}
	return connect.NewResponse(out), nil
}

func (h releaseDeskConnectServer) CheckDesk(ctx context.Context, req *connect.Request[pb.GetDeskRequest]) (*connect.Response[pb.DeskMovement], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	movement, err := svc.CheckDesk(ctx, repoID, req.Msg.GetDeskId())
	if err != nil {
		return nil, releaseError(err)
	}
	desk, _, err := svc.LoadDesk(ctx, repoID, req.Msg.GetDeskId())
	if err != nil {
		return nil, releaseError(err)
	}
	return connect.NewResponse(releasedesk.MovementView(desk, movement)), nil
}

func evidenceCommit(c releasedesk.Commit) *pb.ReleaseEvidenceCommit {
	return &pb.ReleaseEvidenceCommit{Commit: c.SHA, Title: c.Title, Author: c.Author, AuthoredAt: c.AuthoredAt, HasDescription: c.HasBody}
}

func (h releaseDeskConnectServer) ListMovedCommits(ctx context.Context, req *connect.Request[pb.GetDeskRequest]) (*connect.Response[pb.ListMovedCommitsResponse], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	commits, truncated, err := svc.MovedCommits(ctx, repoID, req.Msg.GetDeskId(), 200)
	if err != nil {
		return nil, releaseError(err)
	}
	out := &pb.ListMovedCommitsResponse{Truncated: truncated}
	for _, c := range commits {
		out.Commits = append(out.Commits, evidenceCommit(c))
	}
	return connect.NewResponse(out), nil
}

func (h releaseDeskConnectServer) RefreshDesk(ctx context.Context, req *connect.Request[pb.RefreshDeskRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	desk, snap, err := svc.RefreshDesk(ctx, repoID, req.Msg.GetDeskId(), req.Msg.GetExpectedRevision())
	return h.deskResponse(ctx, svc, desk, snap, err)
}

func (h releaseDeskConnectServer) GetArea(ctx context.Context, req *connect.Request[pb.GetAreaRequest]) (*connect.Response[pb.ReleaseArea], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	desk, snap, err := svc.LoadDesk(ctx, repoID, req.Msg.GetDeskId())
	if err != nil {
		return nil, releaseError(err)
	}
	area, err := svc.AreaView(ctx, desk, snap, req.Msg.GetAreaKey())
	if err != nil {
		return nil, releaseError(err)
	}
	return connect.NewResponse(area), nil
}

func (h releaseDeskConnectServer) ReadAreaEvidence(ctx context.Context, req *connect.Request[pb.ReadAreaEvidenceRequest]) (*connect.Response[pb.ReadAreaEvidenceResponse], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	_, snap, err := svc.LoadDesk(ctx, repoID, req.Msg.GetDeskId())
	if err != nil {
		return nil, releaseError(err)
	}
	if (req.Msg.ExpectedMergeBase != "" && req.Msg.ExpectedMergeBase != snap.MergeBase) || (req.Msg.ExpectedHead != "" && req.Msg.ExpectedHead != snap.Head.Commit) {
		return nil, connect.NewError(connect.CodeAborted, errors.New("the comparison was refreshed; reopen the net diff"))
	}
	if req.Msg.GetKind() == "patch" {
		patch, err := svc.FilePatch(ctx, snap, req.Msg.GetAreaKey(), req.Msg.GetFilePath())
		if err != nil {
			return nil, releaseError(err)
		}
		return connect.NewResponse(&pb.ReadAreaEvidenceResponse{Patch: patch}), nil
	}
	page, err := svc.AreaEvidence(snap, req.Msg.GetAreaKey(), req.Msg.GetKind(), req.Msg.GetPageToken(), int(req.Msg.GetPageSize()))
	if err != nil {
		return nil, releaseError(err)
	}
	out := &pb.ReadAreaEvidenceResponse{NextPageToken: page.NextToken, Total: int32(page.Total)}
	for _, f := range page.Files {
		out.Files = append(out.Files, &pb.ReleaseEvidenceFile{Path: f.Path, OldPath: f.OldPath, Status: f.Status, LinesAdded: f.Added, LinesRemoved: f.Removed, Binary: f.Binary})
	}
	for _, c := range page.Commits {
		out.Commits = append(out.Commits, evidenceCommit(c))
	}
	return connect.NewResponse(out), nil
}

func (h releaseDeskConnectServer) MarkArea(ctx context.Context, req *connect.Request[pb.MarkAreaRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	change := releasedesk.AreaMarkChange{Highlighted: req.Msg.Highlighted, Excluded: req.Msg.Excluded, ManualSummary: req.Msg.ManualSummary, ClearManual: req.Msg.GetClearManualSummary()}
	desk, err := svc.MarkArea(ctx, repoID, req.Msg.GetDeskId(), req.Msg.GetAreaKey(), change, req.Msg.GetExpectedRevision())
	return h.deskResponse(ctx, svc, desk, nil, err)
}

func (h releaseDeskConnectServer) UpdateThemes(ctx context.Context, req *connect.Request[pb.UpdateThemesRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	themes := make([]releasedesk.Theme, 0, len(req.Msg.GetThemes()))
	for _, t := range req.Msg.GetThemes() {
		themes = append(themes, releasedesk.Theme{ID: t.GetId(), Name: t.GetName(), Tagline: t.GetTagline(), AreaKeys: t.GetAreaKeys()})
	}
	desk, err := svc.UpdateThemes(ctx, repoID, req.Msg.GetDeskId(), themes, req.Msg.GetExpectedRevision())
	return h.deskResponse(ctx, svc, desk, nil, err)
}

func (h releaseDeskConnectServer) EditSection(ctx context.Context, req *connect.Request[pb.EditSectionRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	m := req.Msg
	desk, err := svc.EditSection(ctx, repoID, m.GetDeskId(), m.GetSectionId(), m.GetHeading(), m.GetMarkdown(), m.GetTitleOnly(), m.GetTitle(), m.GetExpectedRevision())
	return h.deskResponse(ctx, svc, desk, nil, err)
}

func (h releaseDeskConnectServer) ResolveSectionProposal(ctx context.Context, req *connect.Request[pb.ResolveSectionProposalRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	desk, err := svc.ResolveSectionProposal(ctx, repoID, req.Msg.GetDeskId(), req.Msg.GetSectionId(), req.Msg.GetAccept(), req.Msg.GetExpectedRevision())
	return h.deskResponse(ctx, svc, desk, nil, err)
}

func (h releaseDeskConnectServer) ResolvePrivacyFinding(ctx context.Context, req *connect.Request[pb.ResolvePrivacyFindingRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	if req.Msg.GetAction() == "keep" {
		if err := requireHumanPrincipal(ctx, "keep a flagged detail in release notes"); err != nil {
			return nil, connect.NewError(connect.CodePermissionDenied, err)
		}
	}
	desk, err := svc.ResolvePrivacyFinding(ctx, repoID, req.Msg.GetDeskId(), req.Msg.GetFindingId(), req.Msg.GetAction(), req.Msg.GetExpectedRevision())
	return h.deskResponse(ctx, svc, desk, nil, err)
}

func (h releaseDeskConnectServer) SetReleaseVersion(ctx context.Context, req *connect.Request[pb.SetReleaseVersionRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	desk, err := svc.SetReleaseVersion(ctx, repoID, req.Msg.GetDeskId(), req.Msg.GetVersion(), req.Msg.GetExpectedRevision())
	return h.deskResponse(ctx, svc, desk, nil, err)
}

func (h releaseDeskConnectServer) StartAreaSummaries(ctx context.Context, req *connect.Request[pb.StartAreaSummariesRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	keys := req.Msg.GetAreaKeys()
	desk, err := svc.StartAreaSummaries(ctx, repoID, req.Msg.GetDeskId(), req.Msg.GetRequestKey(), req.Msg.GetTier(), keys, len(keys) > 0)
	return h.deskResponse(ctx, svc, desk, nil, err)
}

func (h releaseDeskConnectServer) CancelAreaSummaries(ctx context.Context, req *connect.Request[pb.GetDeskRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	desk, err := svc.CancelAreaSummaries(ctx, repoID, req.Msg.GetDeskId())
	return h.deskResponse(ctx, svc, desk, nil, err)
}

func (h releaseDeskConnectServer) ProposeThemes(ctx context.Context, req *connect.Request[pb.ProposeThemesRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	desk, err := svc.ProposeThemes(ctx, repoID, req.Msg.GetDeskId(), req.Msg.GetRequestKey(), req.Msg.GetNote())
	return h.deskResponse(ctx, svc, desk, nil, err)
}

func (h releaseDeskConnectServer) WriteDraft(ctx context.Context, req *connect.Request[pb.WriteDraftRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	desk, err := svc.WriteDraft(ctx, repoID, req.Msg.GetDeskId(), req.Msg.GetRequestKey(), req.Msg.GetNote())
	return h.deskResponse(ctx, svc, desk, nil, err)
}

func (h releaseDeskConnectServer) RegenerateSection(ctx context.Context, req *connect.Request[pb.RegenerateSectionRequest]) (*connect.Response[pb.ReleaseDesk], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	desk, err := svc.RegenerateSection(ctx, repoID, req.Msg.GetDeskId(), req.Msg.GetSectionId(), req.Msg.GetRequestKey(), req.Msg.GetNote())
	return h.deskResponse(ctx, svc, desk, nil, err)
}

func (h releaseDeskConnectServer) GetHandoff(ctx context.Context, req *connect.Request[pb.GetDeskRequest]) (*connect.Response[pb.ReleaseHandoff], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	handoff, err := svc.Handoff(ctx, repoID, req.Msg.GetDeskId())
	if err != nil {
		return nil, releaseError(err)
	}
	return connect.NewResponse(handoff), nil
}

// SaveReleaseFile creates docs/releases/vX.Y.Z.md with the reviewed body. It
// is a human writer: a verified human principal, a consumed intent for
// repo.release.save, a passing privacy check on the exact reviewed body, and
// no existing file. The new file is never staged.
func (h releaseDeskConnectServer) SaveReleaseFile(ctx context.Context, req *connect.Request[pb.SaveReleaseFileRequest]) (*connect.Response[pb.SaveReleaseFileResponse], error) {
	svc, repoID, err := h.svc(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	if err := requireHumanPrincipal(ctx, "save release file"); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	result, err := h.server.runFileMutation(ctx, repoID, req.Msg.GetIntentId(), releaseSaveOperation, "save release file", func(writeCtx context.Context, repoPath string) (any, error) {
		if err := requireHumanMutation(writeCtx, "save release file"); err != nil {
			return nil, err
		}
		prepared, err := svc.PrepareReleaseFile(writeCtx, repoID, req.Msg.GetDeskId(), req.Msg.GetVersion(), req.Msg.GetExpectedBodyDigest())
		if err != nil {
			return nil, releaseError(err)
		}
		if filepath.Clean(repoPath) != filepath.Clean(prepared.Repo.Dir) {
			return nil, fmt.Errorf("the registered repository changed while saving")
		}
		if err := releasedesk.WriteReleaseFile(repoPath, prepared.Path, prepared.Content); err != nil {
			if errors.Is(err, releasedesk.ErrReleaseExists) {
				return nil, connect.NewError(connect.CodeAlreadyExists, err)
			}
			return nil, err
		}
		return &pb.SaveReleaseFileResponse{Path: prepared.Path, ContentHash: releasedesk.ContentDigest(prepared.Content), BytesWritten: int32(len(prepared.Content)), Staged: false, Timestamp: time.Now().UTC().Format(time.RFC3339)}, nil
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result.(*pb.SaveReleaseFileResponse)), nil
}
