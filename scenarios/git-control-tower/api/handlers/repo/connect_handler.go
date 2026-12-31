// Package repo (handlers) implements the RepoService Connect-RPC
// service. It carries the complete repository-status contract consumed by
// the UI status model and CLI repo-status command, plus typed mutations.
package repo

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"

	"git-control-tower/internal/repo"

	repov1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/repo"
	repoconnect "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/repo/repo_v1connect"
)

// Server implements repoconnect.RepoServiceHandler.
type Server struct {
	getPushRecovery               func(context.Context, *repov1.GetPushRecoveryRequest) (*repov1.PushRecoveryArtifact, error)
	preparePushRecovery           func(context.Context, *repov1.PreparePushRecoveryRequest) (*repov1.PushRecoveryArtifact, error)
	inspectPushSafety             func(context.Context, *repov1.InspectPushSafetyRequest) (*repov1.PushSafetyReport, error)
	svc                           *repo.Service
	logger                        interface{ Printf(string, ...any) }
	listRepositories              func(context.Context, *repov1.ListRepositoriesRequest) (*repov1.ListRepositoriesResponse, error)
	getActiveRepository           func(context.Context, *repov1.GetActiveRepositoryRequest) (*repov1.GetActiveRepositoryResponse, error)
	setActiveRepository           func(context.Context, *repov1.SetActiveRepositoryRequest) (*repov1.RepoMutationResponse, error)
	openRepository                func(context.Context, *repov1.OpenRepositoryRequest) (*repov1.RepoMutationResponse, error)
	cloneRepository               func(context.Context, *repov1.CloneRepositoryRequest) (*repov1.RepoMutationResponse, error)
	removeRepository              func(context.Context, *repov1.RemoveRepositoryRequest) (*repov1.RemoveRepositoryResponse, error)
	getRepoStatus                 func(context.Context, *repov1.GetRepoStatusRequest) (*repov1.GetRepoStatusResponse, error)
	getRepoChangeMetrics          func(context.Context, *repov1.GetRepoChangeMetricsRequest) (*repov1.GetRepoChangeMetricsResponse, error)
	getRepoStatusCacheMetrics     func(context.Context, *repov1.GetRepoStatusCacheMetricsRequest) (*repov1.GetRepoStatusCacheMetricsResponse, error)
	getRepoDiff                   func(context.Context, *repov1.GetRepoDiffRequest) (*repov1.GetRepoDiffResponse, error)
	getRepoGroups                 func(context.Context, *repov1.GetRepoGroupsRequest) (*repov1.GetRepoGroupsResponse, error)
	getSyncStatus                 func(context.Context, *repov1.GetSyncStatusRequest) (*repov1.GetSyncStatusResponse, error)
	getRepoStats                  func(context.Context, *repov1.GetRepoStatsRequest) (*repov1.GetRepoStatsResponse, error)
	getRepoHistory                func(context.Context, *repov1.GetRepoHistoryRequest) (*repov1.GetRepoHistoryResponse, error)
	getApprovedChanges            func(context.Context, *repov1.GetApprovedChangesRequest) (*repov1.GetApprovedChangesResponse, error)
	getProvenance                 func(context.Context, *repov1.GetProvenanceRequest) (*repov1.GetProvenanceResponse, error)
	getBlame                      func(context.Context, *repov1.GetBlameRequest) (*repov1.GetBlameResponse, error)
	searchProvenance              func(context.Context, *repov1.SearchProvenanceRequest) (*repov1.SearchProvenanceResponse, error)
	getFiles                      func(context.Context, *repov1.GetFilesRequest) (*repov1.GetFilesResponse, error)
	getDirectoryContents          func(context.Context, *repov1.GetDirectoryContentsRequest) (*repov1.GetDirectoryContentsResponse, error)
	getRelatedFiles               func(context.Context, *repov1.GetRelatedFilesRequest) (*repov1.GetRelatedFilesResponse, error)
	searchContent                 func(context.Context, *repov1.SearchContentRequest) (*repov1.SearchContentResponse, error)
	deletePath                    func(context.Context, *repov1.DeletePathRequest) (*repov1.DeletePathResponse, error)
	saveFileContent               func(context.Context, *repov1.SaveFileContentRequest) (*repov1.SaveFileContentResponse, error)
	discardFiles                  func(context.Context, *repov1.DiscardFilesRequest) (*repov1.DiscardFilesResponse, error)
	ignorePath                    func(context.Context, *repov1.IgnorePathRequest) (*repov1.IgnorePathResponse, error)
	pushToRemote                  func(context.Context, *repov1.PushToRemoteRequest) (*repov1.PushToRemoteResponse, error)
	pullFromRemote                func(context.Context, *repov1.PullFromRemoteRequest) (*repov1.PullFromRemoteResponse, error)
	runUpstreamAction             func(context.Context, *repov1.RunUpstreamActionRequest) (*repov1.RunUpstreamActionResponse, error)
	getGroupingRules              func(context.Context, *repov1.GetGroupingRulesRequest) (*repov1.GroupingRulesResponse, error)
	saveGroupingRules             func(context.Context, *repov1.SaveGroupingRulesRequest) (*repov1.GroupingRulesResponse, error)
	getGitignoreHealth            func(context.Context, *repov1.GetGitignoreHealthRequest) (*repov1.GitignoreHealthResponse, error)
	moveGitignoreEntry            func(context.Context, *repov1.MoveGitignoreEntryRequest) (*repov1.MoveGitignoreEntryResponse, error)
	getTrackedBinaries            func(context.Context, *repov1.GetTrackedBinariesRequest) (*repov1.TrackedBinariesResponse, error)
	untrackBinary                 func(context.Context, *repov1.UntrackBinaryRequest) (*repov1.UntrackBinaryResponse, error)
	getPrecommitConfig            func(context.Context, *repov1.GetPrecommitConfigRequest) (*repov1.PrecommitConfigResponse, error)
	savePrecommitConfig           func(context.Context, *repov1.SavePrecommitConfigRequest) (*repov1.PrecommitConfigResponse, error)
	runPrecommit                  func(context.Context, *repov1.RunPrecommitRequest) (*repov1.PrecommitRunResponse, error)
	startPrecommitCandidateCheck  func(context.Context, *repov1.StartPrecommitCandidateCheckRequest) (*repov1.PrecommitCandidateCheckResponse, error)
	getPrecommitCandidateCheck    func(context.Context, *repov1.GetPrecommitCandidateCheckRequest) (*repov1.PrecommitCandidateCheckResponse, error)
	cancelPrecommitCandidateCheck func(context.Context, *repov1.CancelPrecommitCandidateCheckRequest) (*repov1.PrecommitCandidateCheckResponse, error)
	stageFiles                    func(context.Context, *repov1.StageFilesRequest) (*repov1.StageFilesResponse, error)
	unstageFiles                  func(context.Context, *repov1.UnstageFilesRequest) (*repov1.UnstageFilesResponse, error)
	createCommit                  func(context.Context, *repov1.CreateCommitRequest) (*repov1.CreateCommitResponse, error)
	getCommitAttempt              func(context.Context, *repov1.GetCommitAttemptRequest) (*repov1.GetCommitAttemptResponse, error)
	listCredentials               func(context.Context, *repov1.ListCredentialsRequest) (*repov1.CredentialsListResponse, error)
	saveCredential                func(context.Context, *repov1.SaveCredentialRequest) (*repov1.CredentialSaveResponse, error)
	deleteCredential              func(context.Context, *repov1.DeleteCredentialRequest) (*repov1.CredentialDeleteResponse, error)
	testCredential                func(context.Context, *repov1.TestCredentialRequest) (*repov1.CredentialTestResponse, error)
	updateRemoteURL               func(context.Context, *repov1.UpdateRemoteURLRequest) (*repov1.RemoteURLUpdateResponse, error)
	listSSHKeys                   func(context.Context, *repov1.ListSSHKeysRequest) (*repov1.SSHListKeysResponse, error)
	generateSSHKey                func(context.Context, *repov1.GenerateSSHKeyRequest) (*repov1.SSHGenerateKeyResponse, error)
	getSSHPublicKey               func(context.Context, *repov1.GetSSHPublicKeyRequest) (*repov1.SSHGetPublicKeyResponse, error)
	testSSHConnection             func(context.Context, *repov1.TestSSHConnectionRequest) (*repov1.SSHTestConnectionResponse, error)
	deleteSSHKey                  func(context.Context, *repov1.DeleteSSHKeyRequest) (*repov1.SSHDeleteKeyResponse, error)
}

// Deps wires dependencies.
type Deps struct {
	GetPushRecovery               func(context.Context, *repov1.GetPushRecoveryRequest) (*repov1.PushRecoveryArtifact, error)
	PreparePushRecovery           func(context.Context, *repov1.PreparePushRecoveryRequest) (*repov1.PushRecoveryArtifact, error)
	InspectPushSafety             func(context.Context, *repov1.InspectPushSafetyRequest) (*repov1.PushSafetyReport, error)
	Service                       *repo.Service
	Logger                        interface{ Printf(string, ...any) }
	ListRepositories              func(context.Context, *repov1.ListRepositoriesRequest) (*repov1.ListRepositoriesResponse, error)
	GetActiveRepository           func(context.Context, *repov1.GetActiveRepositoryRequest) (*repov1.GetActiveRepositoryResponse, error)
	SetActiveRepository           func(context.Context, *repov1.SetActiveRepositoryRequest) (*repov1.RepoMutationResponse, error)
	OpenRepository                func(context.Context, *repov1.OpenRepositoryRequest) (*repov1.RepoMutationResponse, error)
	CloneRepository               func(context.Context, *repov1.CloneRepositoryRequest) (*repov1.RepoMutationResponse, error)
	RemoveRepository              func(context.Context, *repov1.RemoveRepositoryRequest) (*repov1.RemoveRepositoryResponse, error)
	GetRepoStatus                 func(context.Context, *repov1.GetRepoStatusRequest) (*repov1.GetRepoStatusResponse, error)
	GetRepoChangeMetrics          func(context.Context, *repov1.GetRepoChangeMetricsRequest) (*repov1.GetRepoChangeMetricsResponse, error)
	GetRepoStatusCacheMetrics     func(context.Context, *repov1.GetRepoStatusCacheMetricsRequest) (*repov1.GetRepoStatusCacheMetricsResponse, error)
	GetRepoDiff                   func(context.Context, *repov1.GetRepoDiffRequest) (*repov1.GetRepoDiffResponse, error)
	GetRepoGroups                 func(context.Context, *repov1.GetRepoGroupsRequest) (*repov1.GetRepoGroupsResponse, error)
	GetSyncStatus                 func(context.Context, *repov1.GetSyncStatusRequest) (*repov1.GetSyncStatusResponse, error)
	GetRepoStats                  func(context.Context, *repov1.GetRepoStatsRequest) (*repov1.GetRepoStatsResponse, error)
	GetRepoHistory                func(context.Context, *repov1.GetRepoHistoryRequest) (*repov1.GetRepoHistoryResponse, error)
	GetApprovedChanges            func(context.Context, *repov1.GetApprovedChangesRequest) (*repov1.GetApprovedChangesResponse, error)
	GetProvenance                 func(context.Context, *repov1.GetProvenanceRequest) (*repov1.GetProvenanceResponse, error)
	GetBlame                      func(context.Context, *repov1.GetBlameRequest) (*repov1.GetBlameResponse, error)
	SearchProvenance              func(context.Context, *repov1.SearchProvenanceRequest) (*repov1.SearchProvenanceResponse, error)
	GetFiles                      func(context.Context, *repov1.GetFilesRequest) (*repov1.GetFilesResponse, error)
	GetDirectoryContents          func(context.Context, *repov1.GetDirectoryContentsRequest) (*repov1.GetDirectoryContentsResponse, error)
	GetRelatedFiles               func(context.Context, *repov1.GetRelatedFilesRequest) (*repov1.GetRelatedFilesResponse, error)
	SearchContent                 func(context.Context, *repov1.SearchContentRequest) (*repov1.SearchContentResponse, error)
	DeletePath                    func(context.Context, *repov1.DeletePathRequest) (*repov1.DeletePathResponse, error)
	SaveFileContent               func(context.Context, *repov1.SaveFileContentRequest) (*repov1.SaveFileContentResponse, error)
	DiscardFiles                  func(context.Context, *repov1.DiscardFilesRequest) (*repov1.DiscardFilesResponse, error)
	IgnorePath                    func(context.Context, *repov1.IgnorePathRequest) (*repov1.IgnorePathResponse, error)
	PushToRemote                  func(context.Context, *repov1.PushToRemoteRequest) (*repov1.PushToRemoteResponse, error)
	PullFromRemote                func(context.Context, *repov1.PullFromRemoteRequest) (*repov1.PullFromRemoteResponse, error)
	RunUpstreamAction             func(context.Context, *repov1.RunUpstreamActionRequest) (*repov1.RunUpstreamActionResponse, error)
	GetGroupingRules              func(context.Context, *repov1.GetGroupingRulesRequest) (*repov1.GroupingRulesResponse, error)
	SaveGroupingRules             func(context.Context, *repov1.SaveGroupingRulesRequest) (*repov1.GroupingRulesResponse, error)
	GetGitignoreHealth            func(context.Context, *repov1.GetGitignoreHealthRequest) (*repov1.GitignoreHealthResponse, error)
	MoveGitignoreEntry            func(context.Context, *repov1.MoveGitignoreEntryRequest) (*repov1.MoveGitignoreEntryResponse, error)
	GetTrackedBinaries            func(context.Context, *repov1.GetTrackedBinariesRequest) (*repov1.TrackedBinariesResponse, error)
	UntrackBinary                 func(context.Context, *repov1.UntrackBinaryRequest) (*repov1.UntrackBinaryResponse, error)
	GetPrecommitConfig            func(context.Context, *repov1.GetPrecommitConfigRequest) (*repov1.PrecommitConfigResponse, error)
	SavePrecommitConfig           func(context.Context, *repov1.SavePrecommitConfigRequest) (*repov1.PrecommitConfigResponse, error)
	RunPrecommit                  func(context.Context, *repov1.RunPrecommitRequest) (*repov1.PrecommitRunResponse, error)
	StartPrecommitCandidateCheck  func(context.Context, *repov1.StartPrecommitCandidateCheckRequest) (*repov1.PrecommitCandidateCheckResponse, error)
	GetPrecommitCandidateCheck    func(context.Context, *repov1.GetPrecommitCandidateCheckRequest) (*repov1.PrecommitCandidateCheckResponse, error)
	CancelPrecommitCandidateCheck func(context.Context, *repov1.CancelPrecommitCandidateCheckRequest) (*repov1.PrecommitCandidateCheckResponse, error)
	StageFiles                    func(context.Context, *repov1.StageFilesRequest) (*repov1.StageFilesResponse, error)
	UnstageFiles                  func(context.Context, *repov1.UnstageFilesRequest) (*repov1.UnstageFilesResponse, error)
	CreateCommit                  func(context.Context, *repov1.CreateCommitRequest) (*repov1.CreateCommitResponse, error)
	GetCommitAttempt              func(context.Context, *repov1.GetCommitAttemptRequest) (*repov1.GetCommitAttemptResponse, error)
	ListCredentials               func(context.Context, *repov1.ListCredentialsRequest) (*repov1.CredentialsListResponse, error)
	SaveCredential                func(context.Context, *repov1.SaveCredentialRequest) (*repov1.CredentialSaveResponse, error)
	DeleteCredential              func(context.Context, *repov1.DeleteCredentialRequest) (*repov1.CredentialDeleteResponse, error)
	TestCredential                func(context.Context, *repov1.TestCredentialRequest) (*repov1.CredentialTestResponse, error)
	UpdateRemoteURL               func(context.Context, *repov1.UpdateRemoteURLRequest) (*repov1.RemoteURLUpdateResponse, error)
	ListSSHKeys                   func(context.Context, *repov1.ListSSHKeysRequest) (*repov1.SSHListKeysResponse, error)
	GenerateSSHKey                func(context.Context, *repov1.GenerateSSHKeyRequest) (*repov1.SSHGenerateKeyResponse, error)
	GetSSHPublicKey               func(context.Context, *repov1.GetSSHPublicKeyRequest) (*repov1.SSHGetPublicKeyResponse, error)
	TestSSHConnection             func(context.Context, *repov1.TestSSHConnectionRequest) (*repov1.SSHTestConnectionResponse, error)
	DeleteSSHKey                  func(context.Context, *repov1.DeleteSSHKeyRequest) (*repov1.SSHDeleteKeyResponse, error)
}

// NewServer constructs a Server.
func NewServer(d Deps) *Server {
	if d.Logger == nil {
		d.Logger = quietLogger{}
	}
	return &Server{getPushRecovery: d.GetPushRecovery, preparePushRecovery: d.PreparePushRecovery, inspectPushSafety: d.InspectPushSafety, svc: d.Service, logger: d.Logger, listRepositories: d.ListRepositories, getActiveRepository: d.GetActiveRepository, setActiveRepository: d.SetActiveRepository, openRepository: d.OpenRepository, cloneRepository: d.CloneRepository, removeRepository: d.RemoveRepository, getRepoStatus: d.GetRepoStatus, getRepoChangeMetrics: d.GetRepoChangeMetrics, getRepoStatusCacheMetrics: d.GetRepoStatusCacheMetrics, getRepoDiff: d.GetRepoDiff, getRepoGroups: d.GetRepoGroups, getSyncStatus: d.GetSyncStatus, getRepoStats: d.GetRepoStats, getRepoHistory: d.GetRepoHistory, getApprovedChanges: d.GetApprovedChanges, getProvenance: d.GetProvenance, getBlame: d.GetBlame, searchProvenance: d.SearchProvenance, getFiles: d.GetFiles, getDirectoryContents: d.GetDirectoryContents, getRelatedFiles: d.GetRelatedFiles, searchContent: d.SearchContent, deletePath: d.DeletePath, saveFileContent: d.SaveFileContent, discardFiles: d.DiscardFiles, ignorePath: d.IgnorePath, pushToRemote: d.PushToRemote, pullFromRemote: d.PullFromRemote, runUpstreamAction: d.RunUpstreamAction, getGroupingRules: d.GetGroupingRules, saveGroupingRules: d.SaveGroupingRules, getGitignoreHealth: d.GetGitignoreHealth, moveGitignoreEntry: d.MoveGitignoreEntry, getTrackedBinaries: d.GetTrackedBinaries, untrackBinary: d.UntrackBinary, getPrecommitConfig: d.GetPrecommitConfig, savePrecommitConfig: d.SavePrecommitConfig, runPrecommit: d.RunPrecommit, startPrecommitCandidateCheck: d.StartPrecommitCandidateCheck, getPrecommitCandidateCheck: d.GetPrecommitCandidateCheck, cancelPrecommitCandidateCheck: d.CancelPrecommitCandidateCheck, stageFiles: d.StageFiles, unstageFiles: d.UnstageFiles, createCommit: d.CreateCommit, getCommitAttempt: d.GetCommitAttempt, listCredentials: d.ListCredentials, saveCredential: d.SaveCredential, deleteCredential: d.DeleteCredential, testCredential: d.TestCredential, updateRemoteURL: d.UpdateRemoteURL, listSSHKeys: d.ListSSHKeys, generateSSHKey: d.GenerateSSHKey, getSSHPublicKey: d.GetSSHPublicKey, testSSHConnection: d.TestSSHConnection, deleteSSHKey: d.DeleteSSHKey}
}

type quietLogger struct{}

func (quietLogger) Printf(string, ...any) {}

// NewHandler returns the procedure prefix and http.Handler for mounting.
// Extra connect.HandlerOption values (e.g. interceptors wired by main.go)
// are passed through to NewRepoServiceHandler.
func NewHandler(d Deps, opts ...connect.HandlerOption) (string, http.Handler) {
	return repoconnect.NewRepoServiceHandler(NewServer(d), opts...)
}

func (s *Server) ListRepositories(ctx context.Context, req *connect.Request[repov1.ListRepositoriesRequest]) (*connect.Response[repov1.ListRepositoriesResponse], error) {
	if s.listRepositories == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo registry service is not configured"))
	}
	result, err := s.listRepositories(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetActiveRepository(ctx context.Context, req *connect.Request[repov1.GetActiveRepositoryRequest]) (*connect.Response[repov1.GetActiveRepositoryResponse], error) {
	if s.getActiveRepository == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo registry service is not configured"))
	}
	result, err := s.getActiveRepository(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) SetActiveRepository(ctx context.Context, req *connect.Request[repov1.SetActiveRepositoryRequest]) (*connect.Response[repov1.RepoMutationResponse], error) {
	if s.setActiveRepository == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo registry service is not configured"))
	}
	result, err := s.setActiveRepository(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) OpenRepository(ctx context.Context, req *connect.Request[repov1.OpenRepositoryRequest]) (*connect.Response[repov1.RepoMutationResponse], error) {
	if s.openRepository == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo registry service is not configured"))
	}
	result, err := s.openRepository(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) CloneRepository(ctx context.Context, req *connect.Request[repov1.CloneRepositoryRequest]) (*connect.Response[repov1.RepoMutationResponse], error) {
	if s.cloneRepository == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo registry service is not configured"))
	}
	result, err := s.cloneRepository(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) RemoveRepository(ctx context.Context, req *connect.Request[repov1.RemoveRepositoryRequest]) (*connect.Response[repov1.RemoveRepositoryResponse], error) {
	if s.removeRepository == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo registry service is not configured"))
	}
	result, err := s.removeRepository(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetRepoStatus(ctx context.Context, req *connect.Request[repov1.GetRepoStatusRequest]) (*connect.Response[repov1.GetRepoStatusResponse], error) {
	if s.getRepoStatus != nil {
		result, err := s.getRepoStatus(ctx, req.Msg)
		if err != nil {
			return nil, err
		}
		return connect.NewResponse(result), nil
	}
	status, err := s.svc.GetRepoStatus(ctx, req.Msg.GetRepoPath())
	if err != nil {
		connectErr := repo.ToConnectError(err)
		if connect.CodeOf(connectErr) == connect.CodeInternal {
			s.logger.Printf("repo.GetRepoStatus: %v", err)
		}
		return nil, connectErr
	}
	return connect.NewResponse(&repov1.GetRepoStatusResponse{
		Branch:   status.Branch,
		Detached: status.Detached,
		Worktree: &repov1.WorktreeIdentity{
			IsLinkedWorktree:    status.Identity.IsLinkedWorktree,
			CommonRepoRoot:      status.Identity.CommonRepoRoot,
			WorktreeName:        status.Identity.WorktreeName,
			WorktreeHead:        status.Identity.WorktreeHead,
			LinkedWorktreeCount: int32(status.Identity.LinkedWorktreeCount),
		},
	}), nil
}

func (s *Server) GetRepoChangeMetrics(ctx context.Context, req *connect.Request[repov1.GetRepoChangeMetricsRequest]) (*connect.Response[repov1.GetRepoChangeMetricsResponse], error) {
	if s.getRepoChangeMetrics == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo change metrics service is not configured"))
	}
	result, err := s.getRepoChangeMetrics(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetRepoStatusCacheMetrics(ctx context.Context, req *connect.Request[repov1.GetRepoStatusCacheMetricsRequest]) (*connect.Response[repov1.GetRepoStatusCacheMetricsResponse], error) {
	if s.getRepoStatusCacheMetrics == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo status cache metrics service is not configured"))
	}
	result, err := s.getRepoStatusCacheMetrics(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetRepoDiff(ctx context.Context, req *connect.Request[repov1.GetRepoDiffRequest]) (*connect.Response[repov1.GetRepoDiffResponse], error) {
	if s.getRepoDiff == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo diff service is not configured"))
	}
	result, err := s.getRepoDiff(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetRepoGroups(ctx context.Context, req *connect.Request[repov1.GetRepoGroupsRequest]) (*connect.Response[repov1.GetRepoGroupsResponse], error) {
	if s.getRepoGroups == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo groups service is not configured"))
	}
	result, err := s.getRepoGroups(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetSyncStatus(ctx context.Context, req *connect.Request[repov1.GetSyncStatusRequest]) (*connect.Response[repov1.GetSyncStatusResponse], error) {
	if s.getSyncStatus == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo sync status service is not configured"))
	}
	result, err := s.getSyncStatus(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) PushToRemote(ctx context.Context, req *connect.Request[repov1.PushToRemoteRequest]) (*connect.Response[repov1.PushToRemoteResponse], error) {
	if s.pushToRemote == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo push service is not configured"))
	}
	result, err := s.pushToRemote(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) PullFromRemote(ctx context.Context, req *connect.Request[repov1.PullFromRemoteRequest]) (*connect.Response[repov1.PullFromRemoteResponse], error) {
	if s.pullFromRemote == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo pull service is not configured"))
	}
	result, err := s.pullFromRemote(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) RunUpstreamAction(ctx context.Context, req *connect.Request[repov1.RunUpstreamActionRequest]) (*connect.Response[repov1.RunUpstreamActionResponse], error) {
	if s.runUpstreamAction == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo upstream service is not configured"))
	}
	result, err := s.runUpstreamAction(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetRepoStats(ctx context.Context, req *connect.Request[repov1.GetRepoStatsRequest]) (*connect.Response[repov1.GetRepoStatsResponse], error) {
	if s.getRepoStats == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo stats service is not configured"))
	}
	result, err := s.getRepoStats(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetRepoHistory(ctx context.Context, req *connect.Request[repov1.GetRepoHistoryRequest]) (*connect.Response[repov1.GetRepoHistoryResponse], error) {
	if s.getRepoHistory == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo history service is not configured"))
	}
	result, err := s.getRepoHistory(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetApprovedChanges(ctx context.Context, req *connect.Request[repov1.GetApprovedChangesRequest]) (*connect.Response[repov1.GetApprovedChangesResponse], error) {
	if s.getApprovedChanges == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("approved changes service is not configured"))
	}
	result, err := s.getApprovedChanges(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetProvenance(ctx context.Context, req *connect.Request[repov1.GetProvenanceRequest]) (*connect.Response[repov1.GetProvenanceResponse], error) {
	if s.getProvenance == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("provenance service is not configured"))
	}
	result, err := s.getProvenance(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetBlame(ctx context.Context, req *connect.Request[repov1.GetBlameRequest]) (*connect.Response[repov1.GetBlameResponse], error) {
	if s.getBlame == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("blame service is not configured"))
	}
	result, err := s.getBlame(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) SearchProvenance(ctx context.Context, req *connect.Request[repov1.SearchProvenanceRequest]) (*connect.Response[repov1.SearchProvenanceResponse], error) {
	if s.searchProvenance == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("provenance search service is not configured"))
	}
	result, err := s.searchProvenance(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) InspectPushSafety(ctx context.Context, req *connect.Request[repov1.InspectPushSafetyRequest]) (*connect.Response[repov1.PushSafetyReport], error) {
	if s.inspectPushSafety == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("push safety is not configured"))
	}
	result, err := s.inspectPushSafety(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) PreparePushRecovery(ctx context.Context, req *connect.Request[repov1.PreparePushRecoveryRequest]) (*connect.Response[repov1.PushRecoveryArtifact], error) {
	if s.preparePushRecovery == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("push safety is not configured"))
	}
	result, err := s.preparePushRecovery(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetPushRecovery(ctx context.Context, req *connect.Request[repov1.GetPushRecoveryRequest]) (*connect.Response[repov1.PushRecoveryArtifact], error) {
	if s.getPushRecovery == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("push safety is not configured"))
	}
	r, e := s.getPushRecovery(ctx, req.Msg)
	if e != nil {
		return nil, e
	}
	return connect.NewResponse(r), nil
}
