package runtimehandlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	runtimeapp "github.com/vrooli/vrooli/internal/app/runtime"
)

func TestPreflightReportsEveryBlockerAndNeverClaimsAnUnreadableQueueIsEmpty(t *testing.T) {
	old, oldAPI, oldMoves := openTasks, apiOf, movesOf
	t.Cleanup(func() { openTasks, apiOf, movesOf = old, oldAPI, oldMoves })
	root, home := t.TempDir(), t.TempDir()
	now := time.Date(2026, 12, 27, 16, 0, 0, 0, time.UTC)
	moves := &fakeMoves{planErr: errors.New("bad app list")}
	movesOf = func(string, string) modeMigration { return moves }
	apiOf = func(string, string) (ownAPI, error) { return nil, errors.New("invalid API port") }
	openTasks = func(ctx context.Context, h string, through time.Time) ([]runtimeapp.OpenTask, error) {
		if h != home || !through.Equal(now.Add(time.Hour)) {
			t.Fatal("incorrect horizon")
		}
		return nil, errors.New("invalid queue")
	}
	r := inspectUpgrade(t.Context(), root, home, now)
	var plain, encoded bytes.Buffer
	if err := r.write(&plain, false); err != nil {
		t.Fatal(err)
	}
	if err := r.write(&encoded, true); err != nil {
		t.Fatal(err)
	}
	if len(r.Blockers) != 3 || !strings.Contains(encoded.String(), "invalid API port") || strings.Contains(plain.String(), "Running or due") || !strings.Contains(plain.String(), "bad app list") || !strings.Contains(plain.String(), "invalid queue") || !strings.Contains(encoded.String(), `"tasks":null`) {
		t.Fatal(plain.String(), encoded.String())
	}
	openTasks = func(_ context.Context, _ string, through time.Time) ([]runtimeapp.OpenTask, error) {
		return []runtimeapp.OpenTask{{ID: "running", Running: true}, {ID: "later", NotBefore: through}}, nil
	}
	moves.planErr = nil
	apiOf = func(string, string) (ownAPI, error) { return rehearsedAPI{&rehearsal{}}, nil }
	r = inspectUpgrade(t.Context(), root, home, now)
	if len(r.Blockers) != 1 || len(r.Tasks) != 2 || r.Tasks[0].Earliest != nil || !r.Tasks[1].Earliest.Equal(r.QuietUntil) {
		t.Fatalf("%+v", r)
	}
	openTasks = func(context.Context, string, time.Time) ([]runtimeapp.OpenTask, error) { return nil, nil }
	r = inspectUpgrade(t.Context(), root, home, now)
	encoded.Reset()
	if err := r.write(&encoded, true); err != nil {
		t.Fatal(err)
	}
	if len(r.Blockers) != 0 || !json.Valid(encoded.Bytes()) || !strings.Contains(encoded.String(), `"tasks":[]`) {
		t.Fatal(encoded.String())
	}
}

func TestPreflightDoesNotAcceptEffectFlags(t *testing.T) {
	var out, errs bytes.Buffer
	handled, code := RunRootUpdateReadCommand([]string{"runtime", "update", "preflight", "--yes"}, &out, &errs)
	if !handled || code != 2 || out.Len() != 0 {
		t.Fatalf("handled %v, code %d, %s", handled, code, errs.String())
	}
}

func TestRebaselineDryRunRejectsMixedFlags(t *testing.T) {
	for _, args := range [][]string{{"--dry-run"}, {"candidate", "--dry-run", "--force", "--reason=test"}, {"candidate", "--force", "--dry-run"}} {
		var out bytes.Buffer
		_, code := RunRootUpdateEffectCommand(t.Context(), append([]string{"runtime", "update", "rebaseline"}, args...), &out, &out, nil)
		if code != 2 {
			t.Fatalf("%v returned %d: %s", args, code, out.String())
		}
	}
}

func TestRebaselineDryRunChecksBothRoutesAndReportsQueueBlockers(t *testing.T) {
	oldRoot, oldCheck, oldMoves, oldTasks := rebaselineRootFn, checkPreparedSameContractBundleFn, movesOf, openTasks
	t.Cleanup(func() {
		rebaselineRootFn, checkPreparedSameContractBundleFn, movesOf, openTasks = oldRoot, oldCheck, oldMoves, oldTasks
	})
	movesOf = func(string, string) modeMigration {
		return &fakeMoves{}
	}
	helper := &fakeHelper{old: true}
	withHelper(t, helper)
	oldAPI := apiOf
	t.Cleanup(func() { apiOf = oldAPI })
	for _, route := range []string{"changed", "same", "busy", "installer refusal", "API configuration"} {
		api := &rehearsal{}
		apiOf = func(string, string) (ownAPI, error) {
			if route == "API configuration" {
				return nil, errors.New("missing service manifest")
			}
			return rehearsedAPI{api}, nil
		}
		checked := false
		openTasks = func(context.Context, string, time.Time) ([]runtimeapp.OpenTask, error) {
			if route == "busy" {
				return nil, errors.New("queue unavailable")
			}
			return nil, nil
		}
		rebaselineRootFn = func(_ context.Context, _ string, request runtimeapp.RebaselineRequest) (runtimeapp.RebaselineResult, error) {
			if request.Preview == nil || request.Confirm != nil || request.BeforeEffects != nil || request.AfterActivation != nil {
				t.Fatal("dry run failed to isolate preview")
			}
			if route == "changed" {
				request.Preview(runtimeapp.RebaselinePlan{RetainedDir: "/uncreated"})
				return runtimeapp.RebaselineResult{}, nil
			}
			return runtimeapp.RebaselineResult{}, runtimeapp.ErrRebaselineNotRequired
		}
		checkPreparedSameContractBundleFn = func(string, string, string, string, func() error) error {
			checked = true
			if route == "installer refusal" {
				return errors.New("bad installer")
			}
			return nil
		}
		var out bytes.Buffer
		code := previewRootRebaseline(t.Context(), t.TempDir(), runtimeapp.RebaselineRequest{Candidate: "/bundle/vrooli"}, &out, &out)
		if len(api.did) > 0 || (route == "API configuration" && !strings.Contains(out.String(), "missing service manifest")) {
			t.Fatalf("API: %v %s", api.did, out.String())
		}
		if route == "changed" && (!strings.Contains(out.String(), "temporary storage") || strings.Contains(out.String(), "/uncreated") || strings.Contains(out.String(), "Stored-state changes:")) {
			t.Fatal(out.String())
		}
		if (code == 0) != (route == "changed" || route == "same") || checked != (route != "changed") || helper.asked+helper.runs > 0 {
			t.Fatalf("%s: code %d checked %v helper %+v %s", route, code, checked, helper, out.String())
		}
	}
}
