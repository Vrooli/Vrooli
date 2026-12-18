package sessions

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/nodereach"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/shared"
	"web-console/internal/backend"
	"web-console/internal/policy"
	"web-console/internal/sessionstore"
	"web-console/session"
)

type emptySessionManager struct{}

func (emptySessionManager) ReattachInterrupted(context.Context, sessionstore.Store, sessionstore.Metadata) (bool, error) {
	return false, nil
}

type remoteCreateErrorService struct {
	RemoteService
	err error
}

type listSessionManager struct {
	emptySessionManager
	sessions []*session.Session
}

func (m listSessionManager) List() []*session.Session { return m.sessions }

type remoteListService struct {
	RemoteService
	sessions []Session
}

func (r remoteListService) List(context.Context) ([]Session, error) { return r.sessions, nil }

func (r remoteCreateErrorService) Create(context.Context, CreateInput) (Session, error) {
	return Session{}, r.err
}

func (emptySessionManager) Create(context.Context, string, uint16, uint16, backend.ID, *policy.Policy) (*session.Session, error) {
	return nil, session.ErrBackendUnknown
}

func (emptySessionManager) CreateWithWorkingDir(context.Context, string, uint16, uint16, backend.ID, *policy.Policy, string) (*session.Session, error) {
	return nil, session.ErrBackendUnavailable
}

func (emptySessionManager) CreateWithOptions(context.Context, string, uint16, uint16, backend.ID, *policy.Policy, string, bool) (*session.Session, error) {
	return nil, session.ErrBackendUnavailable
}
func (emptySessionManager) Get(string) (*session.Session, bool)   { return nil, false }
func (emptySessionManager) List() []*session.Session              { return nil }
func (emptySessionManager) Delete(context.Context, string) error  { return nil }
func (emptySessionManager) Archive(context.Context, string) error { return nil }
func (emptySessionManager) RecoveryBackend(backend.ID) backend.ID { return backend.Persistent }
func (emptySessionManager) RecoveryProgress() session.RecoveryProgress {
	return session.RecoveryProgress{InProgress: true, Total: 1, StartedAt: time.Now()}
}

func TestAdapterErrorAndRemotePaths(t *testing.T) {
	ctx := context.Background()
	a := &Adapter{Manager: emptySessionManager{}}
	if _, err := a.Create(ctx, CreateInput{Backend: "standard", Policy: Policy{Mode: "bad"}, HasPolicy: true}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("invalid policy: %v", err)
	}
	if _, err := a.Create(ctx, CreateInput{TargetID: "node"}); !errors.Is(err, ErrRemoteUnavailable) {
		t.Fatalf("remote without service: %v", err)
	}
	remoteAdapter := &Adapter{Manager: emptySessionManager{}, Remote: remoteCreateErrorService{err: fmt.Errorf("PTY spawn failed: %w", &nodereach.Error{
		Kind:  nodereach.ErrMissingScope,
		Node:  "node-secret-id",
		Scope: "vrooli-bridge:write",
		Err:   errors.New("Bridge rejected session handshake"),
	})}}
	if _, err := remoteAdapter.Create(ctx, CreateInput{TargetID: "node"}); !errors.Is(err, ErrTargetUnavailable) {
		t.Fatalf("remote missing scope classification: %v", err)
	} else if strings.Contains(err.Error(), "node-secret-id") || strings.Contains(err.Error(), "Bridge rejected") {
		t.Fatalf("remote error leaked internal details: %v", err)
	}
	for _, test := range []struct {
		name string
		err  error
		want error
	}{
		{name: "unknown node", err: fmt.Errorf("%w: node-secret-id", ErrTargetNotFound), want: ErrTargetNotFound},
		{name: "offline node", err: fmt.Errorf("%w: private detail", ErrTargetUnavailable), want: ErrTargetUnavailable},
		{name: "expired authorization", err: &nodereach.Error{Kind: nodereach.ErrMissingReauth, Node: "node-secret-id"}, want: ErrTargetUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			adapter := &Adapter{Manager: emptySessionManager{}, Remote: remoteCreateErrorService{err: test.err}}
			_, got := adapter.Create(ctx, CreateInput{TargetID: "node"})
			if !errors.Is(got, test.want) {
				t.Fatalf("error = %v, want %v", got, test.want)
			}
			if strings.Contains(got.Error(), "node-secret-id") || strings.Contains(got.Error(), "private detail") {
				t.Fatalf("error leaked internal details: %v", got)
			}
		})
	}
	if _, err := a.Get(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing get: %v", err)
	}
	if stat := a.RecoveryStatus(ctx); !stat.InProgress || stat.Total != 1 || stat.StartedAtUnixMs == 0 {
		t.Fatalf("recovery: %+v", stat)
	}
	if _, err := a.GetArchiveRetention(ctx); err != nil {
		t.Fatal(err)
	}
	if rows, err := a.ListArchived(ctx); err != nil || rows != nil {
		t.Fatalf("archived nil store: %v %v", rows, err)
	}
	if rows, err := a.ListRecoverable(ctx); err != nil || rows != nil {
		t.Fatalf("recoverable nil store: %v %v", rows, err)
	}
	if err := a.DismissRecoverable(ctx, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("dismiss nil store: %v", err)
	}
	if _, err := a.Recover(ctx, RecoverInput{ID: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("recover nil store: %v", err)
	}
	if _, err := a.GetPolicy(ctx, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("policy missing: %v", err)
	}
	if _, err := a.UpdatePolicy(ctx, "x", Policy{Mode: "never"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("policy update missing: %v", err)
	}
	if err := a.Archive(ctx, "x"); !errors.Is(err, ErrInternal) {
		t.Fatalf("archive nil store: %v", err)
	}
	if err := a.Unarchive(ctx, "x"); !errors.Is(err, ErrInternal) {
		t.Fatalf("unarchive nil store: %v", err)
	}
	if _, err := a.PruneArchive(ctx, false); err != nil {
		t.Fatal(err)
	}
	_ = sessionstore.StatusLive
}

func TestAdapterListProjectsRemoteSessionOnceWithTarget(t *testing.T) {
	ctx := context.Background()
	remoteID := "remote-session"
	target := &sharedv1.Target{Id: "node-1", Label: "Build node"}
	manager := listSessionManager{sessions: []*session.Session{
		{ID: "local-session", Shell: "/bin/bash", Backend: backend.Standard},
		{ID: remoteID, Shell: "/bin/bash", Backend: backend.Remote},
	}}
	adapter := &Adapter{
		Manager: manager,
		Remote:  remoteListService{sessions: []Session{{ID: remoteID, Shell: "/bin/bash", Backend: "remote", Target: target}}},
	}

	got, err := adapter.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("List returned %d sessions, want the local and one remote session: %+v", len(got), got)
	}
	var remoteCount int
	for _, item := range got {
		if item.ID == remoteID {
			remoteCount++
			if item.Target == nil || item.Target.Id != target.Id {
				t.Fatalf("remote session target = %+v, want %q", item.Target, target.Id)
			}
		}
	}
	if remoteCount != 1 {
		t.Fatalf("remote session appeared %d times, want once", remoteCount)
	}
}

// A timed-out durable lookup must never become a successful session response
// with silently missing owner/lifecycle metadata.
type foundSessionManager struct{ emptySessionManager }

func (foundSessionManager) Get(id string) (*session.Session, bool) {
	return &session.Session{ID: id}, true
}

type failedGetSessionStore struct {
	sessionstore.Store
	err error
}

func (s failedGetSessionStore) Get(context.Context, string) (sessionstore.Metadata, error) {
	return sessionstore.Metadata{}, s.err
}

func TestGetRefusesUnavailableOwnerMetadata(t *testing.T) {
	for _, failure := range []error{context.DeadlineExceeded, context.Canceled, errors.New("database unavailable")} {
		t.Run(failure.Error(), func(t *testing.T) {
			a := &Adapter{Manager: foundSessionManager{}, Store: failedGetSessionStore{err: failure}}
			got, err := a.Get(context.Background(), "live-session")
			if !errors.Is(err, ErrUnavailable) || !errors.Is(err, failure) || got.ID != "" {
				t.Fatalf("Get returned partial owner proof: session=%+v error=%v", got, err)
			}
		})
	}
}
