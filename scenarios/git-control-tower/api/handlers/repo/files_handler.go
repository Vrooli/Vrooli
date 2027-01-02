package repo

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	repov1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/repo"
)

func (s *Server) GetFiles(ctx context.Context, req *connect.Request[repov1.GetFilesRequest]) (*connect.Response[repov1.GetFilesResponse], error) {
	if s.getFiles == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo files service is not configured"))
	}
	result, err := s.getFiles(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetDirectoryContents(ctx context.Context, req *connect.Request[repov1.GetDirectoryContentsRequest]) (*connect.Response[repov1.GetDirectoryContentsResponse], error) {
	if s.getDirectoryContents == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo directory service is not configured"))
	}
	result, err := s.getDirectoryContents(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) GetRelatedFiles(ctx context.Context, req *connect.Request[repov1.GetRelatedFilesRequest]) (*connect.Response[repov1.GetRelatedFilesResponse], error) {
	if s.getRelatedFiles == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo related-files service is not configured"))
	}
	result, err := s.getRelatedFiles(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) SearchContent(ctx context.Context, req *connect.Request[repov1.SearchContentRequest]) (*connect.Response[repov1.SearchContentResponse], error) {
	if s.searchContent == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo content-search service is not configured"))
	}
	result, err := s.searchContent(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) DeletePath(ctx context.Context, req *connect.Request[repov1.DeletePathRequest]) (*connect.Response[repov1.DeletePathResponse], error) {
	if s.deletePath == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo delete service is not configured"))
	}
	result, err := s.deletePath(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) SaveFileContent(ctx context.Context, req *connect.Request[repov1.SaveFileContentRequest]) (*connect.Response[repov1.SaveFileContentResponse], error) {
	if s.saveFileContent == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo file-content service is not configured"))
	}
	result, err := s.saveFileContent(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) DiscardFiles(ctx context.Context, req *connect.Request[repov1.DiscardFilesRequest]) (*connect.Response[repov1.DiscardFilesResponse], error) {
	if s.discardFiles == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo discard service is not configured"))
	}
	result, err := s.discardFiles(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}

func (s *Server) IgnorePath(ctx context.Context, req *connect.Request[repov1.IgnorePathRequest]) (*connect.Response[repov1.IgnorePathResponse], error) {
	if s.ignorePath == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repo ignore service is not configured"))
	}
	result, err := s.ignorePath(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}
