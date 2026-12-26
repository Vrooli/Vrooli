package repo

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	repov1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/repo"
)

func (s *Server) GetGroupingRules(ctx context.Context, req *connect.Request[repov1.GetGroupingRulesRequest]) (*connect.Response[repov1.GroupingRulesResponse], error) {
	if s.getGroupingRules == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo grouping rules service is not configured"))
	}
	result, err := s.getGroupingRules(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) SaveGroupingRules(ctx context.Context, req *connect.Request[repov1.SaveGroupingRulesRequest]) (*connect.Response[repov1.GroupingRulesResponse], error) {
	if s.saveGroupingRules == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo grouping rules service is not configured"))
	}
	result, err := s.saveGroupingRules(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetGitignoreHealth(ctx context.Context, req *connect.Request[repov1.GetGitignoreHealthRequest]) (*connect.Response[repov1.GitignoreHealthResponse], error) {
	if s.getGitignoreHealth == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo gitignore health service is not configured"))
	}
	result, err := s.getGitignoreHealth(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) MoveGitignoreEntry(ctx context.Context, req *connect.Request[repov1.MoveGitignoreEntryRequest]) (*connect.Response[repov1.MoveGitignoreEntryResponse], error) {
	if s.moveGitignoreEntry == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo gitignore move service is not configured"))
	}
	result, err := s.moveGitignoreEntry(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetTrackedBinaries(ctx context.Context, req *connect.Request[repov1.GetTrackedBinariesRequest]) (*connect.Response[repov1.TrackedBinariesResponse], error) {
	if s.getTrackedBinaries == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo tracked binaries service is not configured"))
	}
	result, err := s.getTrackedBinaries(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) UntrackBinary(ctx context.Context, req *connect.Request[repov1.UntrackBinaryRequest]) (*connect.Response[repov1.UntrackBinaryResponse], error) {
	if s.untrackBinary == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo untrack binary service is not configured"))
	}
	result, err := s.untrackBinary(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetPrecommitConfig(ctx context.Context, req *connect.Request[repov1.GetPrecommitConfigRequest]) (*connect.Response[repov1.PrecommitConfigResponse], error) {
	if s.getPrecommitConfig == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo precommit service is not configured"))
	}
	result, err := s.getPrecommitConfig(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) SavePrecommitConfig(ctx context.Context, req *connect.Request[repov1.SavePrecommitConfigRequest]) (*connect.Response[repov1.PrecommitConfigResponse], error) {
	if s.savePrecommitConfig == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo precommit service is not configured"))
	}
	result, err := s.savePrecommitConfig(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) RunPrecommit(ctx context.Context, req *connect.Request[repov1.RunPrecommitRequest]) (*connect.Response[repov1.PrecommitRunResponse], error) {
	if s.runPrecommit == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo precommit service is not configured"))
	}
	result, err := s.runPrecommit(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) StartPrecommitCandidateCheck(ctx context.Context, req *connect.Request[repov1.StartPrecommitCandidateCheckRequest]) (*connect.Response[repov1.PrecommitCandidateCheckResponse], error) {
	if s.startPrecommitCandidateCheck == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("candidate check service is not configured"))
	}
	result, err := s.startPrecommitCandidateCheck(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetPrecommitCandidateCheck(ctx context.Context, req *connect.Request[repov1.GetPrecommitCandidateCheckRequest]) (*connect.Response[repov1.PrecommitCandidateCheckResponse], error) {
	if s.getPrecommitCandidateCheck == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("candidate check service is not configured"))
	}
	result, err := s.getPrecommitCandidateCheck(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) CancelPrecommitCandidateCheck(ctx context.Context, req *connect.Request[repov1.CancelPrecommitCandidateCheckRequest]) (*connect.Response[repov1.PrecommitCandidateCheckResponse], error) {
	if s.cancelPrecommitCandidateCheck == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("candidate check cancellation is not configured"))
	}
	result, err := s.cancelPrecommitCandidateCheck(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) CreateCommit(ctx context.Context, req *connect.Request[repov1.CreateCommitRequest]) (*connect.Response[repov1.CreateCommitResponse], error) {
	if s.createCommit == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo commit service is not configured"))
	}
	result, err := s.createCommit(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetCommitAttempt(ctx context.Context, req *connect.Request[repov1.GetCommitAttemptRequest]) (*connect.Response[repov1.GetCommitAttemptResponse], error) {
	if s.getCommitAttempt == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("commit attempt status is not configured"))
	}
	result, err := s.getCommitAttempt(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) StageFiles(ctx context.Context, req *connect.Request[repov1.StageFilesRequest]) (*connect.Response[repov1.StageFilesResponse], error) {
	if s.stageFiles == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo stage service is not configured"))
	}
	result, err := s.stageFiles(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) UnstageFiles(ctx context.Context, req *connect.Request[repov1.UnstageFilesRequest]) (*connect.Response[repov1.UnstageFilesResponse], error) {
	if s.unstageFiles == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo unstage service is not configured"))
	}
	result, err := s.unstageFiles(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) ListCredentials(ctx context.Context, req *connect.Request[repov1.ListCredentialsRequest]) (*connect.Response[repov1.CredentialsListResponse], error) {
	if s.listCredentials == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo credentials service is not configured"))
	}
	result, err := s.listCredentials(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) SaveCredential(ctx context.Context, req *connect.Request[repov1.SaveCredentialRequest]) (*connect.Response[repov1.CredentialSaveResponse], error) {
	if s.saveCredential == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo credential save service is not configured"))
	}
	result, err := s.saveCredential(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) DeleteCredential(ctx context.Context, req *connect.Request[repov1.DeleteCredentialRequest]) (*connect.Response[repov1.CredentialDeleteResponse], error) {
	if s.deleteCredential == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo credential delete service is not configured"))
	}
	result, err := s.deleteCredential(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) TestCredential(ctx context.Context, req *connect.Request[repov1.TestCredentialRequest]) (*connect.Response[repov1.CredentialTestResponse], error) {
	if s.testCredential == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo credential test service is not configured"))
	}
	result, err := s.testCredential(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) UpdateRemoteURL(ctx context.Context, req *connect.Request[repov1.UpdateRemoteURLRequest]) (*connect.Response[repov1.RemoteURLUpdateResponse], error) {
	if s.updateRemoteURL == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo remote URL service is not configured"))
	}
	result, err := s.updateRemoteURL(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) ListSSHKeys(ctx context.Context, req *connect.Request[repov1.ListSSHKeysRequest]) (*connect.Response[repov1.SSHListKeysResponse], error) {
	if s.listSSHKeys == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo SSH key service is not configured"))
	}
	result, err := s.listSSHKeys(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GenerateSSHKey(ctx context.Context, req *connect.Request[repov1.GenerateSSHKeyRequest]) (*connect.Response[repov1.SSHGenerateKeyResponse], error) {
	if s.generateSSHKey == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo SSH key generation service is not configured"))
	}
	result, err := s.generateSSHKey(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetSSHPublicKey(ctx context.Context, req *connect.Request[repov1.GetSSHPublicKeyRequest]) (*connect.Response[repov1.SSHGetPublicKeyResponse], error) {
	if s.getSSHPublicKey == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo SSH public key service is not configured"))
	}
	result, err := s.getSSHPublicKey(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) TestSSHConnection(ctx context.Context, req *connect.Request[repov1.TestSSHConnectionRequest]) (*connect.Response[repov1.SSHTestConnectionResponse], error) {
	if s.testSSHConnection == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo SSH connection service is not configured"))
	}
	result, err := s.testSSHConnection(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) DeleteSSHKey(ctx context.Context, req *connect.Request[repov1.DeleteSSHKeyRequest]) (*connect.Response[repov1.SSHDeleteKeyResponse], error) {
	if s.deleteSSHKey == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo SSH key deletion service is not configured"))
	}
	result, err := s.deleteSSHKey(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}
