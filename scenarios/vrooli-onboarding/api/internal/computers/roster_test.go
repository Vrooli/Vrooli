package computers

import (
	"context"
	"errors"
	"sync"
	"testing"

	"connectrpc.com/connect"
)

type rosterBridge struct {
	*street
	mu     sync.Mutex
	calls  int
	after  string
	cursor string
	err    error
}

func (b *rosterBridge) WatchRoster(_ context.Context, after string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls++
	b.after = after
	return b.cursor, b.err
}

func (b *rosterBridge) observed() (int, string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls, b.after
}

func TestWatchRosterUsesOptionalBridgeOnce(t *testing.T) {
	bridge := &rosterBridge{street: newStreet(), cursor: "lc1-next"}
	service := New(Config{Bridge: bridge})

	cursor, err := service.WatchRoster(context.Background(), "lc1-old")
	if err != nil {
		t.Fatalf("WatchRoster: %v", err)
	}
	if cursor != "lc1-next" {
		t.Fatalf("cursor = %q, want lc1-next", cursor)
	}
	calls, after := bridge.observed()
	if calls != 1 || after != "lc1-old" {
		t.Fatalf("calls = %d after = %q, want 1 and lc1-old", calls, after)
	}
}

func TestWatchRosterKeepsTypedBridgeError(t *testing.T) {
	bridge := &rosterBridge{street: newStreet(), err: connect.NewError(connect.CodePermissionDenied, errors.New("secret workspace"))}
	service := New(Config{Bridge: bridge})

	_, err := service.WatchRoster(context.Background(), "lc1-old")
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied (err=%v)", connect.CodeOf(err), err)
	}
	if calls, _ := bridge.observed(); calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestWatchRosterUnavailableWithoutOptionalBridge(t *testing.T) {
	var nilService *Service
	for name, service := range map[string]*Service{
		"nil service": nilService,
		"nil bridge":  New(Config{}),
		"stub bridge": New(Config{Bridge: newStreet()}),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := service.WatchRoster(context.Background(), "")
			if connect.CodeOf(err) != connect.CodeUnavailable {
				t.Fatalf("code = %v, want unavailable (err=%v)", connect.CodeOf(err), err)
			}
			if err.Error() != "unavailable: roster changes are not available" {
				t.Fatalf("error = %q, want clean unavailable", err.Error())
			}
		})
	}
}
