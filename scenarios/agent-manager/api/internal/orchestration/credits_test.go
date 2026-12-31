package orchestration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"
	"agent-manager/internal/rolepolicy"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/cliutil"
)

// creditsDoor is a made-up website: it gives out keys, spends nothing and counts.
type creditsDoor struct {
	*httptest.Server
	issued, returned int
	refuses          bool
}

func newCreditsDoor(t *testing.T) *creditsDoor {
	t.Helper()
	door := &creditsDoor{}
	door.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer parent-test-only" {
			t.Error("it is asked with another key than the permission's")
		}
		switch {
		case r.Method == http.MethodDelete:
			door.returned++
			w.WriteHeader(http.StatusNoContent)
		case door.refuses:
			w.WriteHeader(http.StatusPaymentRequired)
		default:
			door.issued++
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "child", "key": "child-test-only", "expires_at": time.Now().Add(10 * time.Minute).Unix()})
		}
	}))
	t.Cleanup(door.Close)
	return door
}

func (d *creditsDoor) permission() cliutil.CodingBackupRecord {
	return cliutil.CodingBackupRecord{Owner: "owner", BaseURL: d.URL, ParentID: "parent", ParentKey: "parent-test-only", Consent: cliutil.CodingBackupConsent{
		Harness: "opencode", Account: "account", Model: "maker/model", MaxCredits: 500, ExpiresAt: time.Now().Add(time.Hour), FromStart: true,
	}}
}

func runInRole(role string) *domain.Run {
	return &domain.Run{ID: uuid.New(), OwnerSubject: "owner", ResolvedConfig: &domain.RunConfig{RunnerType: domain.RunnerTypeOpenCode, PolicySnapshot: &domain.ExecutionPolicySnapshot{RoleRef: role}}}
}

func openCodeStart() *runner.LaunchRequest {
	return &runner.LaunchRequest{Args: []string{"run", "--model", "openrouter/other/model"}, Env: []string{"PATH=/bin"}}
}

func TestARunOnCreditsHasItsOwnKeyAndGivesItBack(t *testing.T) {
	door := newCreditsDoor(t)
	record := door.permission()
	read := func(string, string) (cliutil.CodingBackupRecord, error) { return record, nil }
	for _, start := range []string{"the first start", "a follow-up"} {
		req, freed := openCodeStart(), false
		release, err := withCredits(runInRole(creditsRole), read, func(_ context.Context, req *runner.LaunchRequest) (func(), error) {
			// What prepares the start after this sees who really pays.
			if modelArgument(req.Args) != "vrooli-source/maker/model" {
				t.Errorf("%s uses %v", start, req.Args)
			}
			return func() { freed = true }, nil
		})(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		env := strings.Join(req.Env, "\n")
		if !strings.Contains(env, "=child-test-only") || !strings.Contains(env, door.URL) || strings.Contains(env, "parent-test-only") {
			t.Errorf("%s has %q", start, env)
		}
		if door.issued != door.returned+1 {
			t.Errorf("%s: %d keys given, %d back while it works", start, door.issued, door.returned)
		}
		release()
		if !freed || door.issued != door.returned {
			t.Errorf("%s: %d keys given, %d back at the end", start, door.issued, door.returned)
		}
	}
}

func TestWithoutAPermissionNothingStartsOnCredits(t *testing.T) {
	for name, change := range map[string]func(*domain.Run, *cliutil.CodingBackupRecord) error{
		"never given": func(_ *domain.Run, _ *cliutil.CodingBackupRecord) error { return errors.New("no such record") },
		"given only for when a plan ends": func(_ *domain.Run, r *cliutil.CodingBackupRecord) error {
			r.Consent.FromStart, r.Consent.Automatic = false, true
			return nil
		},
		"given for another agent":        func(_ *domain.Run, r *cliutil.CodingBackupRecord) error { r.Consent.Harness = "codex"; return nil },
		"given by somebody else":         func(_ *domain.Run, r *cliutil.CodingBackupRecord) error { r.Owner = "other"; return nil },
		"nobody known asked for the run": func(run *domain.Run, _ *cliutil.CodingBackupRecord) error { run.OwnerSubject = ""; return nil },
		"ended": func(_ *domain.Run, r *cliutil.CodingBackupRecord) error {
			r.Consent.ExpiresAt = time.Now().Add(-time.Second)
			return nil
		},
		"without a limit": func(_ *domain.Run, r *cliutil.CodingBackupRecord) error { r.Consent.MaxCredits = 0; return nil },
		"taken back":      func(_ *domain.Run, r *cliutil.CodingBackupRecord) error { r.RevocationPending = true; return nil },
	} {
		door := newCreditsDoor(t)
		run, record := runInRole(creditsRole), door.permission()
		failed := change(run, &record)
		req := openCodeStart()
		_, err := withCredits(run, func(string, string) (cliutil.CodingBackupRecord, error) { return record, failed }, func(context.Context, *runner.LaunchRequest) (func(), error) {
			t.Errorf("%s: it starts anyway, and another account pays", name)
			return nil, nil
		})(t.Context(), req)
		if !errors.Is(err, errCreditsNotAllowed) || door.issued != 0 {
			t.Errorf("%s: %d keys, %v", name, door.issued, err)
		}
	}
}

func TestAKeyForCreditsNeverStaysBehind(t *testing.T) {
	none := func(context.Context, *runner.LaunchRequest) (func(), error) { return nil, nil }
	fails := func(context.Context, *runner.LaunchRequest) (func(), error) { return nil, errors.New("no") }
	door := newCreditsDoor(t)
	record, reads := door.permission(), 0
	if _, err := withCredits(runInRole(creditsRole), func(string, string) (cliutil.CodingBackupRecord, error) { return record, nil }, fails)(t.Context(), openCodeStart()); err == nil {
		t.Error("a start that fails counts as started")
	}
	takenBack := func(string, string) (cliutil.CodingBackupRecord, error) {
		if reads++; reads == 2 {
			return cliutil.CodingBackupRecord{}, errors.New("gone")
		}
		return record, nil
	}
	if _, err := withCredits(runInRole(creditsRole), takenBack, none)(t.Context(), openCodeStart()); !errors.Is(err, errCreditsNotAllowed) {
		t.Errorf("taken back while it starts: %v", err)
	}
	if door.issued != 2 || door.returned != 2 {
		t.Errorf("%d keys given, %d back", door.issued, door.returned)
	}
	door.refuses = true
	if _, err := withCredits(runInRole(creditsRole), func(string, string) (cliutil.CodingBackupRecord, error) { return record, nil }, none)(t.Context(), openCodeStart()); err == nil {
		t.Error("it starts without credits")
	}
}

// Credits are never switched on by themselves: another way of working does not
// even look for a permission.
func TestOtherWaysOfWorkingNeverUseCredits(t *testing.T) {
	for _, role := range []string{"", "code.default", "code.default.opencode", "code.default.local"} {
		req, went := openCodeStart(), false
		_, err := withCredits(runInRole(role), func(string, string) (cliutil.CodingBackupRecord, error) {
			t.Errorf("%q looks for a permission", role)
			return cliutil.CodingBackupRecord{}, nil
		}, func(context.Context, *runner.LaunchRequest) (func(), error) { went = true; return nil, nil })(t.Context(), req)
		if err != nil || !went || len(req.Env) != 1 {
			t.Errorf("%q: %v, %v", role, req.Env, err)
		}
	}
}

// Without a valid permission no other agent, and so no other account, takes over.
func TestTheRoleOnCreditsHasOneAgent(t *testing.T) {
	revision, err := rolepolicy.Load(filepath.Join("..", "..", "..", "config", "role-policy-catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	if role := revision.Catalog().Roles[creditsRole]; len(role.Candidates) != 1 {
		t.Errorf("the role on credits is %+v", role)
	}
}
