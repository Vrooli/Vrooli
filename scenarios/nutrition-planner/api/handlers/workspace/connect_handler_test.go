package workspace

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace"
	internal "nutrition-planner/internal/workspace"
)

type stubWorkspaceService struct {
	createInput internal.CreateInput
	create      internal.Workspace
	createErr   error
	list        []internal.Workspace
	listErr     error
	gotID       string
	gotOwner    string
	get         internal.Workspace
	getErr      error
}

func (s *stubWorkspaceService) Create(_ context.Context, in internal.CreateInput) (internal.Workspace, error) {
	s.createInput = in
	return s.create, s.createErr
}
func (s *stubWorkspaceService) List(_ context.Context, owner string) ([]internal.Workspace, error) {
	s.gotOwner = owner
	return s.list, s.listErr
}
func (s *stubWorkspaceService) Get(_ context.Context, id, owner string) (internal.Workspace, error) {
	s.gotID, s.gotOwner = id, owner
	return s.get, s.getErr
}

func TestConnectHandlerCreateWorkspaceMapsValidationAndInternalErrors(t *testing.T) {
	var logs bytes.Buffer
	h := NewConnectHandler(&stubWorkspaceService{createErr: internal.ErrInvalid{Field: "name", Reason: "must not be empty"}}, log.New(&logs, "", 0))
	_, err := h.CreateWorkspace(context.Background(), connect.NewRequest(&v1.CreateWorkspaceRequest{Name: "  ", IdempotencyKey: "key"}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid create code = %v, want InvalidArgument", connect.CodeOf(err))
	}
	if logs.Len() != 0 {
		t.Fatalf("validation error unexpectedly logged: %q", logs.String())
	}

	backendErr := errors.New("database unavailable")
	h = NewConnectHandler(&stubWorkspaceService{createErr: backendErr}, log.New(&logs, "", 0))
	_, err = h.CreateWorkspace(context.Background(), connect.NewRequest(&v1.CreateWorkspaceRequest{Name: "Kitchen"}))
	if connect.CodeOf(err) != connect.CodeInternal || !errors.Is(err, backendErr) {
		t.Fatalf("backend create error = %v, want wrapped Internal error", err)
	}
	if !strings.Contains(logs.String(), "workspace create: database unavailable") {
		t.Fatalf("backend failure was not logged: %q", logs.String())
	}
}

func TestConnectHandlerCreateWorkspaceUsesLocalOwnerAndConvertsWorkspace(t *testing.T) {
	created := internal.Workspace{
		ID: "workspace-1", Name: "Kitchen", OwnerSubject: internal.LocalOwnerSubject, Revision: 3,
		CreatedAt: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 11, 30, 13, 0, 0, 0, time.UTC),
	}
	service := &stubWorkspaceService{create: created}
	h := NewConnectHandler(service, nil)
	response, err := h.CreateWorkspace(context.Background(), connect.NewRequest(&v1.CreateWorkspaceRequest{Name: "Kitchen", IdempotencyKey: "request-1"}))
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}
	if service.createInput != (internal.CreateInput{Name: "Kitchen", OwnerSubject: internal.LocalOwnerSubject, IdempotencyKey: "request-1"}) {
		t.Fatalf("create input = %#v", service.createInput)
	}
	got := response.Msg.GetWorkspace()
	if got.GetId() != created.ID || got.GetName() != created.Name || got.GetOwnerSubject() != internal.LocalOwnerSubject || got.GetRevision() != 3 {
		t.Fatalf("created proto = %#v", got)
	}
	if !got.GetCreatedAt().AsTime().Equal(created.CreatedAt) || !got.GetUpdatedAt().AsTime().Equal(created.UpdatedAt) {
		t.Fatalf("created timestamps = %v, %v", got.GetCreatedAt(), got.GetUpdatedAt())
	}
}

func TestConnectHandlerListWorkspacesMapsServiceError(t *testing.T) {
	backendErr := errors.New("read failed")
	h := NewConnectHandler(&stubWorkspaceService{listErr: backendErr}, nil)
	_, err := h.ListWorkspaces(context.Background(), connect.NewRequest(&v1.ListWorkspacesRequest{}))
	if connect.CodeOf(err) != connect.CodeInternal || !errors.Is(err, backendErr) {
		t.Fatalf("ListWorkspaces() error = %v, want wrapped Internal error", err)
	}
}

func TestConnectHandlerGetWorkspaceMapsServiceErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code connect.Code
	}{
		{name: "not found", err: internal.ErrNotFound{ID: "missing"}, code: connect.CodeNotFound},
		{name: "forbidden", err: internal.ErrForbidden{ID: "foreign"}, code: connect.CodePermissionDenied},
		{name: "internal", err: errors.New("read failed"), code: connect.CodeInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := &stubWorkspaceService{getErr: tt.err}
			h := NewConnectHandler(service, nil)
			_, err := h.GetWorkspace(context.Background(), connect.NewRequest(&v1.GetWorkspaceRequest{Id: "requested"}))
			if connect.CodeOf(err) != tt.code || !errors.Is(err, tt.err) {
				t.Fatalf("GetWorkspace() error = %v, want %v wrapping %v", err, tt.code, tt.err)
			}
			if service.gotID != "requested" || service.gotOwner != internal.LocalOwnerSubject {
				t.Fatalf("service lookup = (%q, %q)", service.gotID, service.gotOwner)
			}
		})
	}
}

func TestConnectHandlerGetWorkspaceConvertsWorkspace(t *testing.T) {
	w := internal.Workspace{
		ID: "workspace-2", Name: "Home", OwnerSubject: internal.LocalOwnerSubject, Revision: 2,
		CreatedAt: time.Date(2026, 10, 1, 9, 30, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 10, 2, 9, 30, 0, 0, time.UTC),
	}
	service := &stubWorkspaceService{get: w}
	h := NewConnectHandler(service, nil)
	response, err := h.GetWorkspace(context.Background(), connect.NewRequest(&v1.GetWorkspaceRequest{Id: w.ID}))
	if err != nil {
		t.Fatalf("GetWorkspace() error = %v", err)
	}
	got := response.Msg.GetWorkspace()
	if got.GetId() != w.ID || got.GetName() != w.Name || got.GetOwnerSubject() != w.OwnerSubject || got.GetRevision() != w.Revision {
		t.Fatalf("workspace proto = %#v", got)
	}
	if !got.GetCreatedAt().AsTime().Equal(w.CreatedAt) || !got.GetUpdatedAt().AsTime().Equal(w.UpdatedAt) {
		t.Fatalf("workspace timestamps = %v, %v", got.GetCreatedAt(), got.GetUpdatedAt())
	}
}
