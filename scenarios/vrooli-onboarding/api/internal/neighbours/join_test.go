package neighbours

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/packages/node-bundle"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/computers"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var joinController = base64.StdEncoding.EncodeToString(make([]byte, 32))

func invitation(t *testing.T, edit func(*computersv1.JoinInvitation)) *computersv1.JoinInvitation {
	t.Helper()
	inv := &computersv1.JoinInvitation{
		ControlPlaneUrl: "https://desk.example.test", ControllerPublicKey: joinController,
		ReleaseVersion: "v1.2.3", InstallBaseUrl: "https://releases.example.test/v1.2.3/install",
		Profile: "minimal", Limit: "look-only", Scopes: nodejoin.InventoryScopes(),
		Components: []string{"vrooli-cli", "vrooli-bridge-cli", "vrooli-bridge-agent"}, Target: "unix",
	}
	if edit != nil {
		edit(inv)
	}
	return inv
}

func newJoiner(t *testing.T) (*Joiner, string) {
	t.Helper()
	dir := t.TempDir()
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	return &Joiner{
		StateDir: func() string { return dir },
		Release:  func() string { return "v1.2.3" },
		GOOS:     "linux",
		Now:      func() time.Time { return now },
		Agent: func(context.Context) (AgentInvocation, error) {
			return AgentInvocation{Path: "fixture-agent"}, nil
		},
	}, dir
}

func TestInvitationRequiresExactLimitedRoleAndLocalMatch(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	for name, edit := range map[string]func(*computersv1.JoinInvitation){
		"no controller":    func(i *computersv1.JoinInvitation) { i.ControllerPublicKey = "" },
		"bad controller":   func(i *computersv1.JoinInvitation) { i.ControllerPublicKey = "not-a-key" },
		"wildcard scope":   func(i *computersv1.JoinInvitation) { i.Scopes = []string{"*"} },
		"extra scope":      func(i *computersv1.JoinInvitation) { i.Scopes = append(i.Scopes, "other:read") },
		"production":       func(i *computersv1.JoinInvitation) { i.Profile = "production" },
		"full-control":     func(i *computersv1.JoinInvitation) { i.Limit = "full-control" },
		"missing agent":    func(i *computersv1.JoinInvitation) { i.Components = []string{"vrooli-cli"} },
		"no target":        func(i *computersv1.JoinInvitation) { i.Target = "" },
		"floating release": func(i *computersv1.JoinInvitation) { i.ReleaseVersion = "edge" },
		"expired": func(i *computersv1.JoinInvitation) {
			i.ExpiresAt = timestamppbAt(now.Add(-time.Second))
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := computers.NormalizeInvitation(invitation(t, edit), now); !computers.IsKind(err, computers.NotNow) {
				t.Fatalf("accepted %s: %v", name, err)
			}
		})
	}
	normalized, err := computers.NormalizeInvitation(invitation(t, nil), now)
	if err != nil || normalized.Profile != "minimal" || normalized.Limit != "look-only" || normalized.Target != "unix" {
		t.Fatalf("normalized = %+v, %v", normalized, err)
	}
	if err := normalized.CheckLocal(now, "windows", "v1.2.3"); !computers.IsKind(err, computers.NotNow) {
		t.Fatalf("Windows accepted a unix invitation: %v", err)
	}
	if err := normalized.CheckLocal(now, "linux", "v1.2.4"); !computers.IsKind(err, computers.NotNow) || !strings.Contains(err.Error(), "v1.2.3") {
		t.Fatalf("wrong release = %v", err)
	}
	if err := normalized.CheckLocal(now, "linux", ""); !computers.IsKind(err, computers.NotNow) {
		t.Fatalf("unsigned local release accepted: %v", err)
	}
}

func TestReviewReportsWrongOrMissingLocalReleaseWithoutReady(t *testing.T) {
	for name, release := range map[string]string{"missing": "", "wrong": "v1.1.0"} {
		t.Run(name, func(t *testing.T) {
			joiner, _ := newJoiner(t)
			joiner.Release = func() string { return release }
			review, err := joiner.Review(t.Context(), invitation(t, nil))
			if err != nil || review.Ready || review.Reason == "" {
				t.Fatalf("review = %+v, %v", review, err)
			}
			if name == "wrong" && (!strings.Contains(review.Reason, "v1.2.3") || !strings.Contains(review.Reason, "v1.1.0")) {
				t.Fatalf("wrong release reason = %q", review.Reason)
			}
		})
	}
}

func TestReviewKeepsExistingControllerAndUnavailableSetupClear(t *testing.T) {
	joiner, dir := newJoiner(t)
	review, err := joiner.Review(t.Context(), invitation(t, nil))
	if err != nil || !review.Ready || review.AlreadyConnected || review.ControllerFingerprint == "" {
		t.Fatalf("fresh review = %+v, %v", review, err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nodestate.ControlPlaneKeyPath(dir), []byte(joinController), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nodestate.NodeIDPath(dir), []byte("node-1"), 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := joiner.Review(t.Context(), invitation(t, nil))
	if err != nil || !again.Ready || !again.AlreadyConnected || !again.ControllerMatches {
		t.Fatalf("same controller = %+v, %v", again, err)
	}
	other := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 32)))
	mismatch, err := joiner.Review(t.Context(), invitation(t, func(i *computersv1.JoinInvitation) { i.ControllerPublicKey = other }))
	if err != nil || mismatch.Ready || mismatch.ControllerMatches || !strings.Contains(mismatch.Reason, "another controller") {
		t.Fatalf("other controller = %+v, %v", mismatch, err)
	}
	if err := nodestate.LimitAccess(dir, nodestate.LevelOperate, "person", time.Now()); err != nil {
		t.Fatal(err)
	}
	broader, err := joiner.Review(t.Context(), invitation(t, nil))
	if err != nil || broader.Ready || !strings.Contains(broader.Reason, "broader access") {
		t.Fatalf("broader local limit = %+v, %v", broader, err)
	}
}

type fixtureProcess struct {
	reader  *io.PipeReader
	writer  *io.PipeWriter
	done    chan struct{}
	stopped chan struct{}
	mu      sync.Mutex
	stop    func()
}

func (p *fixtureProcess) write(t *testing.T, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = p.writer.Write(append(raw, '\n'))
}

func (p *fixtureProcess) finish() {
	_ = p.writer.Close()
	<-p.done
}

func processJoiner(t *testing.T, run func(*fixtureProcess, string)) (*Joiner, string) {
	t.Helper()
	joiner, dir := newJoiner(t)
	joiner.Run = func(ctx context.Context, _ string, _ []string) (io.ReadCloser, func() error, func(), error) {
		r, w := io.Pipe()
		p := &fixtureProcess{reader: r, writer: w, done: make(chan struct{}), stopped: make(chan struct{})}
		var once sync.Once
		stop := func() {
			once.Do(func() {
				_ = w.CloseWithError(io.EOF)
				close(p.stopped)
			})
		}
		p.stop = stop
		go func() { run(p, dir) }()
		wait := func() error {
			_, _ = io.Copy(io.Discard, r)
			close(p.done)
			return nil
		}
		return r, wait, stop, nil
	}
	return joiner, dir
}

func requestedEvent(words []string, until time.Time) map[string]any {
	return map[string]any{
		"event": "requested", "request_id": "req-1", "key_fingerprint": "a1b2c3",
		"confirmation_words": words, "expires_at": until.UTC().Format(time.RFC3339),
		"control_plane_public_key": joinController,
	}
}

func TestStartDisplaysWordsAndConnectsOnlyAfterVerifiedApproval(t *testing.T) {
	release := make(chan struct{})
	written := make(chan struct{})
	joiner, dir := processJoiner(t, func(p *fixtureProcess, dir string) {
		until := time.Date(2026, 12, 29, 12, 15, 0, 0, time.UTC)
		p.write(t, requestedEvent([]string{"lamp", "river", "seven"}, until))
		close(written)
		<-release
		_ = os.MkdirAll(dir, 0o700)
		_ = os.WriteFile(nodestate.ControlPlaneKeyPath(dir), []byte(joinController), 0o600)
		_ = os.WriteFile(nodestate.NodeIDPath(dir), []byte("node-9"), 0o600)
		p.write(t, map[string]any{"event": "approved", "node_id": "node-9", "control_plane_public_key": joinController})
		p.writer.Close()
	})
	started, err := joiner.Start(t.Context(), invitation(t, nil))
	if err != nil || started.RequestID != "req-1" || len(started.Words) != 3 || started.State != computersv1.JoinState_JOIN_STATE_WAITING {
		t.Fatalf("started = %+v, %v", started, err)
	}
	if limit, err := nodestate.ReadAccessLimit(dir); err != nil || limit == nil || limit.Level != nodestate.LevelLook {
		t.Fatalf("look-only limit was not kept before joining: %+v, %v", limit, err)
	}
	waiting, err := joiner.Get(t.Context(), started.ID)
	if err != nil || waiting.State != computersv1.JoinState_JOIN_STATE_WAITING || waiting.Connected {
		t.Fatalf("waiting = %+v, %v", waiting, err)
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for {
		got, err := joiner.Get(t.Context(), started.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.State == computersv1.JoinState_JOIN_STATE_APPROVED && got.Connected {
			if got.NodeID != "node-9" || got.ControllerPublicKey != joinController {
				t.Fatalf("approved = %+v", got)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("never connected: %+v", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestApprovedJoinReconnectsExistingUserServiceAndSurfacesFailure(t *testing.T) {
	for _, tc := range []struct {
		name      string
		reconnect error
		connected bool
	}{{"activated", nil, true}, {"service missing", errors.New("no existing service"), false}} {
		t.Run(tc.name, func(t *testing.T) {
			release := make(chan struct{})
			joiner, _ := processJoiner(t, func(p *fixtureProcess, dir string) {
				p.write(t, requestedEvent([]string{"lamp", "river", "seven"}, time.Date(2026, 12, 29, 12, 15, 0, 0, time.UTC)))
				<-release
				_ = os.MkdirAll(dir, 0o700)
				_ = os.WriteFile(nodestate.ControlPlaneKeyPath(dir), []byte(joinController), 0o600)
				_ = os.WriteFile(nodestate.NodeIDPath(dir), []byte("node-9"), 0o600)
				p.write(t, map[string]any{"event": "approved", "node_id": "node-9", "control_plane_public_key": joinController})
				p.writer.Close()
			})
			var seen computers.JoinInvitation
			calls := 0
			joiner.Reconnect = func(_ context.Context, inv computers.JoinInvitation) error {
				calls++
				seen = inv
				return tc.reconnect
			}
			started, err := joiner.Start(t.Context(), invitation(t, nil))
			if err != nil {
				close(release)
				t.Fatal(err)
			}
			close(release)
			deadline := time.Now().Add(2 * time.Second)
			for {
				got, err := joiner.Get(t.Context(), started.ID)
				if err == nil && got.State == computersv1.JoinState_JOIN_STATE_APPROVED && got.Connected == tc.connected {
					if tc.connected && got.NodeID != "node-9" {
						t.Fatalf("approved = %+v", got)
					}
					if !tc.connected && !strings.Contains(got.Detail, "existing user-scoped Bridge agent service") {
						t.Fatalf("failure detail = %+v", got)
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("never reached expected reconnect state: %+v", got)
				}
				time.Sleep(5 * time.Millisecond)
			}
			if calls != 1 || seen.ControlPlaneURL != "https://desk.example.test" || seen.ControllerPublicKey != joinController {
				t.Fatalf("reconnect calls=%d invitation=%+v", calls, seen)
			}
		})
	}
}

func TestRefusalExpiryMismatchAndCancelStayDistinct(t *testing.T) {
	for name, answer := range map[string]map[string]any{
		"refused":  {"event": "failed", "code": "rejected", "detail": "no"},
		"expired":  {"event": "failed", "code": "expired", "detail": "late"},
		"mismatch": {"event": "failed", "code": "mismatch", "detail": "wrong"},
	} {
		t.Run(name, func(t *testing.T) {
			release := make(chan struct{})
			joiner, _ := processJoiner(t, func(p *fixtureProcess, dir string) {
				p.write(t, requestedEvent([]string{"lamp", "river", "seven"}, time.Date(2026, 12, 29, 12, 15, 0, 0, time.UTC)))
				<-release
				p.write(t, answer)
				p.writer.Close()
			})
			started, err := joiner.Start(t.Context(), invitation(t, nil))
			if err != nil {
				t.Fatal(err)
			}
			close(release)
			want := map[string]computersv1.JoinState{
				"refused": computersv1.JoinState_JOIN_STATE_REFUSED, "expired": computersv1.JoinState_JOIN_STATE_EXPIRED, "mismatch": computersv1.JoinState_JOIN_STATE_FAILED,
			}[name]
			deadline := time.Now().Add(time.Second)
			for {
				got, _ := joiner.Get(t.Context(), started.ID)
				if got.State == want && got.Detail != "" && !got.Connected {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("%s = %+v", name, got)
				}
				time.Sleep(5 * time.Millisecond)
			}
		})
	}
	t.Run("cancel", func(t *testing.T) {
		joiner, _ := processJoiner(t, func(p *fixtureProcess, dir string) {
			p.write(t, requestedEvent([]string{"lamp", "river", "seven"}, time.Date(2026, 12, 29, 12, 15, 0, 0, time.UTC)))
			<-p.stopped
		})
		started, err := joiner.Start(t.Context(), invitation(t, nil))
		if err != nil {
			t.Fatal(err)
		}
		if err := joiner.Cancel(t.Context(), started.ID); err != nil {
			t.Fatal(err)
		}
		got, err := joiner.Get(t.Context(), started.ID)
		if err != nil || got.State != computersv1.JoinState_JOIN_STATE_CANCELLED || !strings.Contains(got.Detail, "stopped") {
			t.Fatalf("cancelled = %+v, %v", got, err)
		}
	})
}

func TestJoinFailureEvidenceSurvivesRestartWithoutLeakingAgentOutput(t *testing.T) {
	for name, tc := range map[string]struct {
		event map[string]any
		want  computersv1.JoinState
		text  string
	}{
		"mismatch":    {event: map[string]any{"event": "failed", "code": "mismatch", "detail": "wrong"}, want: computersv1.JoinState_JOIN_STATE_FAILED, text: "same release"},
		"unavailable": {event: map[string]any{"event": "failed", "code": "unavailable", "detail": "private socket detail"}, want: computersv1.JoinState_JOIN_STATE_FAILED, text: "browser sign-in page"},
		"login":       {event: map[string]any{"event": "failed", "code": "login", "detail": "private sign in"}, want: computersv1.JoinState_JOIN_STATE_FAILED, text: "web page"},
		"unreachable": {event: map[string]any{"event": "failed", "code": "unreachable", "detail": "private route"}, want: computersv1.JoinState_JOIN_STATE_FAILED, text: "could not be reached in time"},
		"refused":     {event: map[string]any{"event": "failed", "code": "refused", "detail": "private address"}, want: computersv1.JoinState_JOIN_STATE_FAILED, text: "connection was refused"},
		"untrusted":   {event: map[string]any{"event": "failed", "code": "untrusted", "detail": "private cert"}, want: computersv1.JoinState_JOIN_STATE_FAILED, text: "redirected somewhere else"},
		"legacy":      {event: map[string]any{"event": "failed", "code": "old_unknown_cause", "detail": "private legacy"}, want: computersv1.JoinState_JOIN_STATE_FAILED, text: "same network"},
		"rejected":    {event: map[string]any{"event": "failed", "code": "rejected", "detail": "no"}, want: computersv1.JoinState_JOIN_STATE_REFUSED, text: "exact invitation"},
		"expired":     {event: map[string]any{"event": "failed", "code": "expired", "detail": "late"}, want: computersv1.JoinState_JOIN_STATE_EXPIRED, text: "new invitation"},
	} {
		t.Run(name, func(t *testing.T) {
			joiner, dir := processJoiner(t, func(p *fixtureProcess, _ string) {
				p.write(t, requestedEvent([]string{"lamp", "river", "seven"}, time.Date(2026, 12, 29, 12, 15, 0, 0, time.UTC)))
				p.write(t, tc.event)
				p.writer.Close()
			})
			started, err := joiner.Start(t.Context(), invitation(t, nil))
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(time.Second)
			for {
				got, _ := joiner.Get(t.Context(), started.ID)
				if got.State == tc.want && got.Detail != "" {
					if strings.Contains(got.Detail, "private socket detail") || !strings.Contains(got.Detail, tc.text) {
						t.Fatalf("detail = %q", got.Detail)
					}
					next := &Joiner{
						StateDir: func() string { return dir },
						Release:  func() string { return "v1.2.3" },
						GOOS:     "linux",
						Now:      func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) },
					}
					again, err := next.Get(t.Context(), started.ID)
					if err != nil || again.State != got.State || again.Detail != got.Detail || again.Connected {
						t.Fatalf("recovered = %+v, %v (wanted %+v)", again, err, got)
					}
					return
				}
				if time.Now().After(deadline) {
					t.Fatalf("%s never failed: %+v", name, got)
				}
				time.Sleep(5 * time.Millisecond)
			}
		})
	}
}

func TestUnreachablePrivateLanJoinShowsLocalAddressOnlyInMemory(t *testing.T) {
	release := make(chan struct{})
	joiner, dir := processJoiner(t, func(p *fixtureProcess, _ string) {
		p.write(t, requestedEvent([]string{"lamp", "river", "seven"}, time.Date(2026, 12, 29, 12, 15, 0, 0, time.UTC)))
		<-release
		p.write(t, map[string]any{"event": "failed", "code": "unreachable", "detail": "private"})
		p.writer.Close()
	})
	local := "192.168.1.50"
	calls := 0
	joiner.LocalAddress = func(_ context.Context, target string) (string, error) {
		calls++
		if target != "192.168.1.20" {
			t.Fatalf("lookup target = %q", target)
		}
		return local, nil
	}
	inv := invitation(t, func(i *computersv1.JoinInvitation) { i.ControlPlaneUrl = "https://192.168.1.20:8443" })
	started, err := joiner.Start(t.Context(), inv)
	if err != nil {
		t.Fatal(err)
	}
	close(release)
	deadline := time.Now().Add(time.Second)
	for {
		got, _ := joiner.Get(t.Context(), started.ID)
		if got.State == computersv1.JoinState_JOIN_STATE_FAILED && strings.Contains(got.Detail, local) {
			if !strings.Contains(got.Detail, "suggested address") {
				t.Fatalf("detail = %q", got.Detail)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("never showed local suggestion: %+v", got)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if calls != 1 {
		t.Fatalf("lookup calls = %d", calls)
	}
	local = "192.168.1.51"
	again, err := joiner.Get(t.Context(), started.ID)
	if err != nil || !strings.Contains(again.Detail, local) || strings.Contains(again.Detail, "192.168.1.50") {
		t.Fatalf("re-evaluated = %+v, %v", again, err)
	}
	records, err := joiner.readRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "192.168.1.5") {
		t.Fatalf("persisted local address: %s", raw)
	}
	next := &Joiner{
		StateDir: func() string { return dir }, Release: func() string { return "v1.2.3" }, GOOS: "linux",
		Now: func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) },
		LocalAddress: func(context.Context, string) (string, error) {
			t.Fatal("recovery must not recompute a stale address")
			return "", nil
		},
	}
	recovered, err := next.Get(t.Context(), started.ID)
	if err != nil || recovered.State != computersv1.JoinState_JOIN_STATE_FAILED || strings.Contains(recovered.Detail, "192.168.1.5") {
		t.Fatalf("recovered = %+v, %v", recovered, err)
	}
}

func TestLocalLanSuggestionPolicies(t *testing.T) {
	for name, tc := range map[string]struct {
		url   string
		local string
		err   error
		want  bool
		calls bool
	}{
		"ipv4-mapped controller": {url: "https://[::ffff:192.168.1.20]", local: "192.168.1.50"},
		"credential in URL":      {url: "https://someone@192.168.1.20", local: "192.168.1.50"},
		"invalid scheme":         {url: "file://192.168.1.20", local: "192.168.1.50"},
		"ipv4-mapped suggestion": {url: "https://192.168.1.20", local: "::ffff:192.168.1.50", calls: true},
		"private local":          {url: "https://192.168.1.20:8443", local: "192.168.1.50", want: true, calls: true},
		"rfc1918 ten":            {url: "https://10.0.0.9", local: "10.0.0.5", want: true, calls: true},
		"public controller":      {url: "https://8.8.8.8", local: "192.168.1.50"},
		"host controller":        {url: "https://desk.example.test", local: "192.168.1.50"},
		"ipv6 controller":        {url: "https://[fd00::1]:443", local: "192.168.1.50"},
		"same as controller":     {url: "https://192.168.1.20", local: "192.168.1.20", calls: true},
		"loopback local":         {url: "https://192.168.1.20", local: "127.0.0.1", calls: true},
		"public local":           {url: "https://192.168.1.20", local: "8.8.8.8", calls: true},
		"unusable local":         {url: "https://192.168.1.20", local: "not-an-address", calls: true},
		"lookup failed":          {url: "https://192.168.1.20", local: "192.168.1.50", err: errors.New("no route"), calls: true},
	} {
		t.Run(name, func(t *testing.T) {
			called := false
			joiner := &Joiner{LocalAddress: func(context.Context, string) (string, error) {
				called = true
				return tc.local, tc.err
			}}
			got := joiner.withLocalSuggestion(t.Context(), "base", tc.url)
			if called != tc.calls {
				t.Fatalf("lookup called = %v, want %v", called, tc.calls)
			}
			if strings.Contains(got, tc.local) != tc.want {
				t.Fatalf("detail = %q, want suggestion %v", got, tc.want)
			}
			if tc.want && !strings.Contains(got, "before allowing a connection") {
				t.Fatalf("detail lacks owner review: %q", got)
			}
			if !tc.want && got != "base" {
				t.Fatalf("detail = %q, want fallback base", got)
			}
		})
	}
}

func TestWrongControllerWordsNeverStart(t *testing.T) {
	joiner, _ := processJoiner(t, func(p *fixtureProcess, dir string) {
		event := requestedEvent([]string{"lamp", "river", "seven"}, time.Date(2026, 12, 29, 12, 15, 0, 0, time.UTC))
		event["control_plane_public_key"] = base64.StdEncoding.EncodeToString([]byte(strings.Repeat("b", 32)))
		p.write(t, event)
	})
	if _, err := joiner.Start(t.Context(), invitation(t, nil)); !computers.IsKind(err, computers.NotNow) || !strings.Contains(err.Error(), "did not match") {
		t.Fatalf("wrong controller = %v", err)
	}
}

func TestRestartReportsDurableApprovalOrSafeNextStepWithoutStartingAnotherProcess(t *testing.T) {
	restarted := func(t *testing.T) (string, *Joiner, string) {
		t.Helper()
		release := make(chan struct{})
		old, dir := processJoiner(t, func(p *fixtureProcess, _ string) {
			p.write(t, requestedEvent([]string{"lamp", "river", "seven"}, time.Date(2026, 12, 29, 12, 15, 0, 0, time.UTC)))
			<-release
			_ = p.writer.Close()
		})
		started, err := old.Start(t.Context(), invitation(t, nil))
		if err != nil {
			t.Fatal(err)
		}
		close(release)
		called := 0
		next := &Joiner{
			StateDir: func() string { return dir },
			Release:  func() string { return "v1.2.3" },
			GOOS:     "linux",
			Now:      func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) },
			Agent:    func(context.Context) (AgentInvocation, error) { return AgentInvocation{Path: "fixture-agent"}, nil },
			Run: func(context.Context, string, []string) (io.ReadCloser, func() error, func(), error) {
				called++
				return nil, nil, nil, errors.New("a restart must not start another agent")
			},
		}
		return started.ID, next, dir
	}
	approve := func(t *testing.T, dir string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(nodestate.ControlPlaneKeyPath(dir), []byte(joinController), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(nodestate.NodeIDPath(dir), []byte("node-9"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("missing progress is honest and can be stopped", func(t *testing.T) {
		id, next, _ := restarted(t)
		got, err := next.Get(t.Context(), id)
		if err != nil || got.State != computersv1.JoinState_JOIN_STATE_FAILED || got.Connected || !strings.Contains(got.Detail, "restarted") || !strings.Contains(got.Detail, "Review the invitation") {
			t.Fatalf("missing progress = %+v, %v", got, err)
		}
		if err := next.Cancel(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		stopped, err := next.Get(t.Context(), id)
		if err != nil || stopped.State != computersv1.JoinState_JOIN_STATE_CANCELLED || stopped.Connected {
			t.Fatalf("stopped = %+v, %v", stopped, err)
		}
		if err := next.Cancel(t.Context(), id); !computers.IsKind(err, computers.NotNow) {
			t.Fatalf("second cancel = %v", err)
		}
	})
	t.Run("a durable approved agent is reported and cannot be cancelled", func(t *testing.T) {
		id, next, dir := restarted(t)
		approve(t, dir)
		got, err := next.Get(t.Context(), id)
		if err != nil || got.State != computersv1.JoinState_JOIN_STATE_APPROVED || !got.Connected || got.NodeID != "node-9" || got.Detail != joinKeptDetail {
			t.Fatalf("recovered approval = %+v, %v", got, err)
		}
		if err := next.Cancel(t.Context(), id); !computers.IsKind(err, computers.NotNow) || !strings.Contains(err.Error(), "already finished") {
			t.Fatalf("cancel approved = %v", err)
		}
	})
}

func TestStartReusesOneWaitingAttemptAndRefusesASecondController(t *testing.T) {
	joiner, dir := newJoiner(t)
	runs := 0
	joiner.Run = func(_ context.Context, _ string, args []string) (io.ReadCloser, func() error, func(), error) {
		runs++
		expected := joinController
		for i, arg := range args {
			if arg == "--expected-controller-key" && i+1 < len(args) {
				expected = args[i+1]
			}
		}
		r, w := io.Pipe()
		p := &fixtureProcess{reader: r, writer: w, done: make(chan struct{}), stopped: make(chan struct{})}
		var once sync.Once
		stop := func() {
			once.Do(func() {
				_ = w.CloseWithError(io.EOF)
				close(p.stopped)
			})
		}
		wait := func() error {
			_, _ = io.Copy(io.Discard, r)
			close(p.done)
			return nil
		}
		go func() {
			event := requestedEvent([]string{"lamp", "river", "seven"}, time.Date(2026, 12, 29, 12, 15, 0, 0, time.UTC))
			event["control_plane_public_key"] = expected
			p.write(t, event)
			<-p.stopped
		}()
		return r, wait, stop, nil
	}
	started, err := joiner.Start(t.Context(), invitation(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(filepath.Join(dir, "join-attempts.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"lamp", "river", "seven", started.Words[0], "https://", "minimal", "look-only"} {
		if strings.Contains(string(saved), secret) {
			t.Fatalf("join record kept extra invite data %q: %s", secret, saved)
		}
	}
	again, err := joiner.Start(t.Context(), invitation(t, nil))
	if err != nil || again.ID != started.ID || again.RequestID != started.RequestID || runs != 1 {
		t.Fatalf("repeat start = %+v, %v; runs = %d", again, err, runs)
	}
	other := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 32)))
	if _, err := joiner.Start(t.Context(), invitation(t, func(i *computersv1.JoinInvitation) { i.ControllerPublicKey = other })); !computers.IsKind(err, computers.NotNow) || !strings.Contains(err.Error(), "already waiting") || runs != 1 {
		t.Fatalf("second controller = %v; runs = %d", err, runs)
	}
	if err := joiner.Cancel(t.Context(), started.ID); err != nil {
		t.Fatal(err)
	}
	next, err := joiner.Start(t.Context(), invitation(t, func(i *computersv1.JoinInvitation) { i.ControllerPublicKey = other }))
	if err != nil || next.ID == started.ID || runs != 2 {
		t.Fatalf("start after stop = %+v, %v; runs = %d", next, err, runs)
	}
	_ = joiner.Cancel(t.Context(), next.ID)
}

func timestamppbAt(at time.Time) *timestamppb.Timestamp { return timestamppb.New(at) }

func TestExecutableUsesWindowsFileIdentityAndKeepsPOSIXBit(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "vrooli-bridge-agent.exe")
	if err := os.WriteFile(file, []byte("agent"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	if !executable("windows", file) {
		t.Fatal("Windows-like file without owner execute bit was refused")
	}
	if executable("linux", file) {
		t.Fatal("POSIX file without owner execute bit was accepted")
	}
	if executable("windows", dir) || executable("windows", filepath.Join(dir, "missing.exe")) {
		t.Fatal("directory or missing file was accepted as an agent")
	}
	if err := os.Chmod(file, 0o755); err != nil {
		t.Fatal(err)
	}
	if !executable("linux", file) {
		t.Fatal("executable POSIX file was refused")
	}
}

func writeJoinFullReceipt(t *testing.T, home, version string) (string, string) {
	t.Helper()
	installDir := filepath.Join(home, "release")
	if err := os.MkdirAll(installDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sourceRoot := filepath.Join(home, ".vrooli", "src", strings.Repeat("b", 64), "Vrooli")
	receipt := repocontract.ReleaseReceipt{
		SchemaVersion: repocontract.ReleaseReceiptSchemaVersion, Channel: repocontract.ChannelRelease,
		Version: version, Revision: strings.Repeat("a", 40), SourceDigest: strings.Repeat("b", 64),
		InstallDir: installDir, BinaryPath: filepath.Join(installDir, "vrooli.exe"),
		SourceRoot: sourceRoot, RunsFrom: sourceRoot,
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	path := repocontract.ReleaseReceiptPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, agentName := nodebundle.Paths(nodebundle.Target{OS: "windows", Arch: runtime.GOARCH}, false)
	agentPath := filepath.Join(installDir, agentName)
	if err := os.WriteFile(agentPath, []byte("agent"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(agentPath, 0o600); err != nil {
		t.Fatal(err)
	}
	return installDir, agentPath
}

func TestWindowsAgentUsesValidatedFullReleaseOutsideSourceTree(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_ROOT", "")
	_, agentPath := writeJoinFullReceipt(t, home, "v1.2.3")
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	joiner := &Joiner{
		StateDir: func() string { return t.TempDir() },
		Home:     func() (string, error) { return home, nil },
		Release:  func() string { return "v1.2.3" },
		GOOS:     "windows",
		Now:      func() time.Time { return now },
	}
	got, err := joiner.agent(t.Context())
	if err != nil || got.Path != agentPath || len(got.Prefix) != 0 {
		t.Fatalf("full release agent = %+v, %v", got, err)
	}
	review, err := joiner.Review(t.Context(), invitation(t, func(i *computersv1.JoinInvitation) { i.Target = "windows" }))
	if err != nil || !review.Ready || review.Reason != "" {
		t.Fatalf("full release review = %+v, %v", review, err)
	}
}

func TestWindowsAgentUsesOnlyVerifiedMatchingRelease(t *testing.T) {
	home := t.TempDir()
	managedDir := filepath.Join(home, ".vrooli", "managed", strings.Repeat("b", 64))
	if err := os.MkdirAll(managedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	_, _, agentName := nodebundle.Paths(nodebundle.Target{OS: "windows", Arch: runtime.GOARCH}, false)
	managedAgent := filepath.Join(managedDir, agentName)
	if err := os.WriteFile(managedAgent, []byte("managed-agent"), 0o600); err != nil {
		t.Fatal(err)
	}
	fallbackDir := nodebundle.RuntimeBinDir(home)
	if err := os.MkdirAll(fallbackDir, 0o700); err != nil {
		t.Fatal(err)
	}
	fallbackAgent := filepath.Join(fallbackDir, agentName)
	if err := os.WriteFile(fallbackAgent, []byte("fallback-agent"), 0o644); err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("c", 64)
	joinerFor := func(resolved installation.JoinRuntime, ok bool, err error) *Joiner {
		return &Joiner{
			StateDir: func() string { return t.TempDir() },
			Home:     func() (string, error) { return home, nil },
			Release:  func() string { return "v1.2.3" },
			GOOS:     "windows",
			Now:      func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) },
			Runtime: func(context.Context, string) (installation.JoinRuntime, bool, error) {
				return resolved, ok, err
			},
		}
	}
	t.Run("matching managed selection", func(t *testing.T) {
		got, err := joinerFor(installation.JoinRuntime{
			Release: "v1.2.3", InstallDir: managedDir, AgentSHA256: sha, Managed: true,
		}, true, nil).agent(t.Context())
		if err != nil || got.Path != managedAgent || len(got.Prefix) != 1 || got.Prefix[0] != nodestate.ManagedConnectionPrefix+sha {
			t.Fatalf("managed agent = %+v, %v", got, err)
		}
	})
	for name, tc := range map[string]struct {
		resolved installation.JoinRuntime
		ok       bool
		err      error
	}{
		"damaged selection": {
			resolved: installation.JoinRuntime{Managed: true}, ok: true, err: errors.New("damaged managed runtime"),
		},
		"wrong release": {
			resolved: installation.JoinRuntime{Release: "v1.1.0", InstallDir: managedDir, AgentSHA256: sha, Managed: true}, ok: true,
		},
		"missing agent digest": {
			resolved: installation.JoinRuntime{Release: "v1.2.3", InstallDir: managedDir, Managed: true}, ok: true,
		},
		"missing managed agent": {
			resolved: installation.JoinRuntime{Release: "v1.2.3", InstallDir: filepath.Join(home, "absent"), AgentSHA256: sha, Managed: true}, ok: true,
		},
		"no release selection": {
			resolved: installation.JoinRuntime{}, ok: false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := joinerFor(tc.resolved, tc.ok, tc.err).agent(t.Context())
			if err == nil || got.Path != "" {
				t.Fatalf("unexpected fallback agent = %+v, %v", got, err)
			}
		})
	}
	t.Run("wrong full release does not use runtime bin fallback", func(t *testing.T) {
		writeJoinFullReceipt(t, home, "v1.1.0")
		joiner := &Joiner{
			StateDir: func() string { return t.TempDir() },
			Home:     func() (string, error) { return home, nil },
			Release:  func() string { return "v1.2.3" },
			GOOS:     "windows",
			Now:      func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) },
		}
		got, err := joiner.agent(t.Context())
		if err == nil || got.Path != "" {
			t.Fatalf("wrong release used %+v, %v; fallback was %s", got, err, fallbackAgent)
		}
	})
}

func TestPOSIXAgentUsesRuntimeBinExecutableBit(t *testing.T) {
	home := t.TempDir()
	_, _, agentName := nodebundle.Paths(nodebundle.Target{OS: "linux", Arch: runtime.GOARCH}, false)
	dir := nodebundle.RuntimeBinDir(home)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, agentName)
	if err := os.WriteFile(path, []byte("agent"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	joiner := &Joiner{
		StateDir: func() string { return t.TempDir() },
		Home:     func() (string, error) { return home, nil },
		Release:  func() string { return "v1.2.3" },
		GOOS:     "linux",
		Now:      func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) },
	}
	if got, err := joiner.agent(t.Context()); err == nil || got.Path != "" {
		t.Fatalf("POSIX non-executable agent = %+v, %v", got, err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := joiner.agent(t.Context()); err != nil || got.Path != path || len(got.Prefix) != 0 {
		t.Fatalf("POSIX executable agent = %+v, %v", got, err)
	}
}

func TestWindowsAgentUsesVerifiedFullSetupIdentityAndChecksInvitation(t *testing.T) {
	home := t.TempDir()
	signedDir := filepath.Join(home, "full-setup-bin")
	if err := os.MkdirAll(signedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	_, _, agentName := nodebundle.Paths(nodebundle.Target{OS: "windows", Arch: runtime.GOARCH}, false)
	signedAgent := filepath.Join(signedDir, agentName)
	if err := os.WriteFile(signedAgent, []byte("signed-agent"), 0o600); err != nil {
		t.Fatal(err)
	}
	fallbackDir := nodebundle.RuntimeBinDir(home)
	if err := os.MkdirAll(fallbackDir, 0o700); err != nil {
		t.Fatal(err)
	}
	fallbackAgent := filepath.Join(fallbackDir, agentName)
	if err := os.WriteFile(fallbackAgent, []byte("fallback-agent"), 0o644); err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("f", 64)
	identity := installation.JoinRuntime{
		Release: "v1.2.3", InstallDir: signedDir, AgentPath: signedAgent, AgentSHA256: sha,
	}
	joinerFor := func(resolved installation.JoinRuntime) (*Joiner, *int) {
		runs := 0
		return &Joiner{
			StateDir: func() string { return t.TempDir() },
			Home:     func() (string, error) { return home, nil },
			Release:  func() string { return "v1.2.3" },
			GOOS:     "windows",
			Now:      func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) },
			Runtime: func(context.Context, string) (installation.JoinRuntime, bool, error) {
				return resolved, true, nil
			},
			Run: func(context.Context, string, []string) (io.ReadCloser, func() error, func(), error) {
				runs++
				return nil, nil, nil, errors.New("launch must not run for this test")
			},
		}, &runs
	}
	joiner, _ := joinerFor(identity)
	got, err := joiner.agent(t.Context())
	if err != nil || got.Path != signedAgent || len(got.Prefix) != 0 {
		t.Fatalf("verified full setup agent = %+v, %v; fallback was %s", got, err, fallbackAgent)
	}
	review, err := joiner.Review(t.Context(), invitation(t, func(i *computersv1.JoinInvitation) { i.Target = "windows" }))
	if err != nil || !review.Ready || review.Reason != "" {
		t.Fatalf("full setup review = %+v, %v", review, err)
	}
	// The launch identity must match the invitation's release even when the
	// display release fixture agrees with the invitation.
	wrong := identity
	wrong.Release = "v1.1.0"
	joiner, runs := joinerFor(wrong)
	review, err = joiner.Review(t.Context(), invitation(t, func(i *computersv1.JoinInvitation) { i.Target = "windows" }))
	if err != nil || review.Ready || review.Reason == "" {
		t.Fatalf("wrong launch identity review = %+v, %v", review, err)
	}
	if _, err := joiner.Start(t.Context(), invitation(t, func(i *computersv1.JoinInvitation) { i.Target = "windows" })); err == nil {
		t.Fatal("wrong launch identity started a join")
	}
	if *runs != 0 {
		t.Fatalf("wrong launch identity ran the agent %d times", *runs)
	}
}

func TestPairRequestUsesPrivateLANTLSOnlyForSupportedWindowsAgentWithApprovedKey(t *testing.T) {
	key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	inv := computers.JoinInvitation{ControlPlaneURL: "https://192.168.1.20:18767", ControllerPublicKey: key}
	windows := &Joiner{GOOS: "windows"}
	managed := AgentInvocation{Path: "agent", Prefix: []string{nodestate.ManagedConnectionPrefix + strings.Repeat("d", 64)}}
	args := windows.pairRequestArgs(managed, "state", inv)
	wantPrefix := []string{nodestate.ManagedConnectionPrefix + strings.Repeat("d", 64), "--pair-request", "--pair-request-events"}
	if !slices.Equal(args[:len(wantPrefix)], wantPrefix) || !slices.Contains(args, "--expected-controller-key") || !slices.Contains(args, key) || !slices.Contains(args, "--lan-tls") {
		t.Fatalf("windows private LAN TLS args = %v", args)
	}
	if got := (&Joiner{GOOS: "linux"}).pairRequestArgs(AgentInvocation{Path: "agent"}, "state", inv); slices.Contains(got, "--lan-tls") {
		t.Fatalf("unix agent opted into --lan-tls: %v", got)
	}
	if got := windows.pairRequestArgs(AgentInvocation{Path: "agent"}, "state", computers.JoinInvitation{ControlPlaneURL: inv.ControlPlaneURL}); slices.Contains(got, "--lan-tls") {
		t.Fatalf("missing controller key opted into --lan-tls: %v", got)
	}
	for _, endpoint := range []string{
		"http://192.168.1.20:18767",
		"https://192.168.1.20:8443",
		"https://desk.example.test:18767",
		"https://8.8.8.8:18767",
	} {
		ordinary := inv
		ordinary.ControlPlaneURL = endpoint
		if got := windows.pairRequestArgs(AgentInvocation{Path: "agent"}, "state", ordinary); slices.Contains(got, "--lan-tls") {
			t.Errorf("ordinary link %q opted into --lan-tls: %v", endpoint, got)
		}
	}
}
