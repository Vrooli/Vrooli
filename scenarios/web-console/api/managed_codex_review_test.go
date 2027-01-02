package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
	"web-console/backends/codex"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/sessionstore"
)

const reviewFixtureDescriptor = `{"agent":"codex","launchMode":"codex_app_server","controlsVersion":1,"approvalPolicy":"never","sandbox":"workspace-write","networkAccessDisabled":true}`

type reviewFixtureClient struct {
	admit func(managedReviewAdmissionKey) (*managedReviewAdmission, error)
	arm   func(managedReviewTimerCoordinates, string) (managedReviewTimerOutcome, error)
}

func (f reviewFixtureClient) ReviewAdmission(_ context.Context, key managedReviewAdmissionKey) (*managedReviewAdmission, error) {
	return f.admit(key)
}

func (f reviewFixtureClient) ArmReviewTimer(_ context.Context, coordinates managedReviewTimerCoordinates, objective string) (managedReviewTimerOutcome, error) {
	return f.arm(coordinates, objective)
}

func TestManagedReviewToolCreateRequiresExactOwnerAdmission(t *testing.T) {
	stop := errors.New("fixture stops before process spawn")
	for _, scenario := range []string{"ordinary", "ordinary child", "missing admission", "matched", "stale", "wrong role", "foreign"} {
		t.Run(scenario, func(t *testing.T) {
			r := newManagedCodexRegistry(sessionstore.NewInMemory())
			ordinaryStarted, reviewStarted, checks := false, false, 0
			r.start = func(context.Context, string, string, string, string, string, []string, []string) (*codex.ManagedOwner, error) {
				ordinaryStarted = true
				return nil, stop
			}
			r.startReview = func(context.Context, string, string, string, string, string, []string, codex.DynamicToolCatalog, ...string) (*codex.ManagedOwner, error) {
				reviewStarted = true
				return nil, stop
			}
			r.reviewOwner = reviewFixtureClient{admit: func(key managedReviewAdmissionKey) (*managedReviewAdmission, error) {
				checks++
				if scenario == "missing admission" {
					return nil, nil
				}
				if scenario == "stale" {
					key.Fingerprint = "stale"
				}
				kind := researchReviewManagerAdmission
				if scenario == "wrong role" {
					kind = "research-desk-worker"
				}
				return &managedReviewAdmission{Key: key, Kind: kind}, nil
			}}
			in := sessionsH.CreateInput{RequestedSessionID: uuid.NewString(), RequestFingerprint: "immutable-create", AgentType: "codex",
				LaunchMode: "codex_app_server", Origin: "programmatic", LaunchDescriptorJSON: reviewFixtureDescriptor}
			ctx := t.Context()
			if scenario != "ordinary" && scenario != "ordinary child" {
				in.ManagedToolProfile = sessionstore.ManagedToolProfileResearchReview
			}
			if scenario != "ordinary" {
				in.Owner, in.AgentRunIdentityToken = "agent-manager", "fixture-child"
				service := identity.Principal{Kind: identity.ActorService, Subject: "agent-manager", Verified: true, Source: identity.SourceScenarioAuthenticator}
				if scenario == "foreign" {
					service.Subject = "foreign"
				}
				ctx = identity.WithPrincipal(ctx, service)
				if !sessionsH.StageSessionRunIdentity(in.RequestedSessionID, in.AgentRunIdentityToken) {
					t.Fatal("could not stage fixture identity")
				}
			}
			_, err := r.Create(ctx, in)
			if !(scenario == "ordinary" || scenario == "ordinary child" || scenario == "matched") {
				wantChecks := 1
				if scenario == "foreign" {
					wantChecks = 0
				}
				if err == nil || ordinaryStarted || reviewStarted || checks != wantChecks {
					t.Fatalf("stale admission reached a provider: %v", err)
				}
				return
			}
			wantReview := scenario == "matched"
			wantChecks := 0
			if wantReview {
				wantChecks = 1
			}
			if !errors.Is(err, stop) || reviewStarted != wantReview || ordinaryStarted == wantReview || checks != wantChecks {
				t.Fatalf("launch ordinary=%t review=%t checks=%d error=%v", ordinaryStarted, reviewStarted, checks, err)
			}
		})
	}
}

func TestManagedReviewToolRecoveryRequiresExactGenerationAndFreshIdentity(t *testing.T) {
	for _, scenario := range []string{"missing", "stale", "matched"} {
		t.Run(scenario, func(t *testing.T) {
			store := sessionstore.NewInMemory()
			row := sessionstore.Metadata{ID: "review", Owner: "agent-manager", CreateFingerprint: "immutable-create", NativeOwner: "original-generation",
				NativeThreadID: "original-thread", ManagedToolProfile: sessionstore.ManagedToolProfileResearchReview, LaunchMode: sessionstore.LaunchModeCodexAppServer, Status: sessionstore.StatusLive, LaunchDescriptorJSON: reviewFixtureDescriptor}
			if err := store.Save(t.Context(), row); err != nil {
				t.Fatal(err)
			}
			r := newManagedCodexRegistry(store)
			r.resume = func(context.Context, string, string, string, string, string, string, []string, []string) (*codex.ManagedOwner, error) {
				t.Fatal("managed review attempted ordinary recovery")
				return nil, nil
			}
			resumed := false
			r.resumeReview = func(_ context.Context, _, owner, _, _, thread, _ string, env []string, _ codex.DynamicToolCatalog, _ ...string) (*codex.ManagedOwner, error) {
				resumed = true
				if owner == row.NativeOwner || thread != row.NativeThreadID || len(env) != 1 || env[0] != "VROOLI_AGENT_IDENTITY_TOKEN=fresh" {
					t.Fatalf("wrong recovery coordinates or child handoff")
				}
				return nil, errors.New("fixture stops before provider recovery")
			}
			if scenario != "missing" {
				r.reviewOwner = reviewFixtureClient{admit: func(key managedReviewAdmissionKey) (*managedReviewAdmission, error) {
					if key.SessionID != row.ID || key.Fingerprint != row.CreateFingerprint || key.PriorOwner != row.NativeOwner || key.ThreadID != row.NativeThreadID {
						t.Fatalf("wrong owner admission key: %+v", key)
					}
					if scenario == "stale" {
						key.PriorOwner = "foreign-generation"
					}
					return &managedReviewAdmission{Key: key, Kind: researchReviewManagerAdmission, RecoveryIdentity: "fresh"}, nil
				}}
			}
			if err := r.Recover(t.Context()); err != nil || resumed != (scenario == "matched") {
				t.Fatalf("recovered=%t err=%v", resumed, err)
			}
		})
	}
}

func TestManagedReviewCallbackOnlyUsesAdmittedProviderCoordinatesAndActiveObjective(t *testing.T) {
	entry := managedCodexEntry{session: sessionsH.Session{ID: "session", CreateFingerprint: "create", NativeOwner: "owner", NativeThreadID: "thread"},
		reviewKey: managedReviewAdmissionKey{SessionID: "session", Fingerprint: "create"}}
	call := codex.DynamicToolCall{ThreadID: "thread", TurnID: "turn", CallID: "call", Name: reviewRegistrationTool, Arguments: json.RawMessage(`{}`)}
	want := managedReviewTimerCoordinates{"session", "owner", "thread", "turn", "call"}
	registrations := 0
	client := reviewFixtureClient{arm: func(got managedReviewTimerCoordinates, objective string) (managedReviewTimerOutcome, error) {
		registrations++
		if got != want {
			t.Fatalf("callback = %+v, want %+v", got, want)
		}
		if objective != "commission review" {
			t.Fatalf("native objective = %q", objective)
		}
		return managedReviewTimerOutcome{State: "park_confirmed", IntentKey: "intent-key", ParkReceipt: &managedReviewTimerParkReceipt{Producer: "review-timer", Key: "2030-01-01T00:00:00Z", Deadline: time.Date(2030, 1, 1, 0, 30, 0, 0, time.UTC), RegisteredAt: time.Date(2029, 12, 31, 23, 59, 0, 0, time.UTC)}}, nil
	}}
	outcome, err := armManagedReviewTimer(t.Context(), client, entry, "owner", call, "commission review")
	if err != nil || outcome.State != "park_confirmed" || outcome.ParkReceipt == nil || outcome.ParkReceipt.Key != "2030-01-01T00:00:00Z" {
		t.Fatalf("outcome=%+v error=%v", outcome, err)
	}
	if outcome, err := armManagedReviewTimer(t.Context(), client, entry, "stale", call, "commission review"); err != nil || outcome.State != "failure" {
		t.Fatalf("stale owner result=%+v error=%v", outcome, err)
	}
	call.Arguments = json.RawMessage(`{"call_id":"foreign"}`)
	if outcome, err := armManagedReviewTimer(t.Context(), client, entry, "owner", call, "commission review"); err != nil || outcome.State != "failure" || registrations != 1 {
		t.Fatalf("tool argument affected callback registration: outcome=%+v error=%v", outcome, err)
	}
}

func TestManagedReviewTimerTypedUnknownAndNoPendingNeverClaimArmed(t *testing.T) {
	for _, state := range []string{"no_pending", "unknown", "failure"} {
		t.Run(state, func(t *testing.T) {
			entry := managedCodexEntry{session: sessionsH.Session{ID: "session", CreateFingerprint: "create", NativeOwner: "owner", NativeThreadID: "thread"}, reviewKey: managedReviewAdmissionKey{SessionID: "session", Fingerprint: "create"}}
			call := codex.DynamicToolCall{ThreadID: "thread", TurnID: "turn", CallID: "call", Name: reviewRegistrationTool, Arguments: json.RawMessage(`{}`)}
			client := reviewFixtureClient{arm: func(managedReviewTimerCoordinates, string) (managedReviewTimerOutcome, error) {
				return managedReviewTimerOutcome{State: state, Reason: "source state"}, nil
			}}
			got, err := armManagedReviewTimer(t.Context(), client, entry, "owner", call, "commission review")
			if err != nil || got.State != state || got.ParkReceipt != nil || strings.Contains(formatManagedReviewTimerOutcome(got), "park_confirmed") {
				t.Fatalf("outcome=%+v error=%v", got, err)
			}
		})
	}
}

func TestManagedReviewTimerArmsBeforeProviderToolResultReturns(t *testing.T) {
	var sent strings.Builder
	client := codex.NewClient(testWriteCloser{&sent}, strings.NewReader("{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"goal\":{\"threadId\":\"thread\",\"objective\":\"commission review\",\"status\":\"active\"}}}\n"))
	catalog, err := managedReviewToolCatalog()
	if err != nil {
		t.Fatal(err)
	}
	owner, err := codex.NewManagedOwnerWithToolCatalog(client, "owner", "thread", catalog)
	if err != nil {
		t.Fatal(err)
	}
	if !owner.MarkTurnStarted("thread", "turn") {
		t.Fatal("could not mark active provider turn")
	}
	entry := managedCodexEntry{session: sessionsH.Session{ID: "session", CreateFingerprint: "create", NativeOwner: "owner", NativeThreadID: "thread"}, owner: owner, reviewKey: managedReviewAdmissionKey{SessionID: "session", Fingerprint: "create"}}
	var armCalls int
	r := &managedCodexRegistry{entries: map[string]managedCodexEntry{"session": entry}, reviewOwner: reviewFixtureClient{arm: func(coordinates managedReviewTimerCoordinates, objective string) (managedReviewTimerOutcome, error) {
		armCalls++
		if coordinates != (managedReviewTimerCoordinates{"session", "owner", "thread", "turn", "call"}) || objective != "commission review" {
			t.Fatalf("action binding=%+v objective=%q", coordinates, objective)
		}
		if strings.Contains(sent.String(), "\"id\":\"request-1\"") {
			t.Fatal("provider tool result was written before Agent Manager's in-turn action returned")
		}
		return managedReviewTimerOutcome{State: "no_pending", Reason: "no review is queued"}, nil
	}}}
	params := json.RawMessage("{\"threadId\":\"thread\",\"turnId\":\"turn\",\"callId\":\"call\",\"tool\":\"arm_managed_review_timer\",\"arguments\":{}}")
	r.handleProviderRequest("session", owner, codex.Message{ID: json.RawMessage("\"request-1\""), Method: "item/tool/call", Params: params})
	if armCalls != 1 || !bytes.Contains([]byte(sent.String()), []byte("\"id\":\"request-1\",\"result\"")) || !strings.Contains(sent.String(), "no_pending") {
		t.Fatalf("synchronous tool result not returned after action: calls=%d wire=%s", armCalls, sent.String())
	}
}

func TestManagedReviewHTTPCallbackUsesDedicatedPeerBearerAndExactParkReceipt(t *testing.T) {
	count := 0
	coordinates := managedReviewTimerCoordinates{"session", "generation", "thread", "turn", "call"}
	deadline := time.Date(2030, 1, 1, 0, 30, 0, 0, time.UTC)
	registered := time.Date(2029, 12, 31, 23, 59, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer dedicated-peer" || r.URL.Path != managedReviewTimerCallbackPath {
			t.Errorf("unexpected owner callback: %s %s", r.Method, r.URL.Path)
			return
		}
		var body struct {
			managedReviewTimerCoordinates
			GoalObjective string `json:"goal_objective"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.managedReviewTimerCoordinates != coordinates || body.GoalObjective != "review" {
			t.Errorf("unexpected active timer callback: %+v", body)
		}
		w.WriteHeader(http.StatusOK)
		data, _ := json.Marshal(managedReviewTimerOutcome{State: "park_confirmed", IntentKey: "fixture", ParkReceipt: &managedReviewTimerParkReceipt{Producer: "review-timer", Key: "2030-01-01T00:00:00Z", Deadline: deadline, RegisteredAt: registered}})
		_, _ = w.Write(data)
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := managedReviewHTTPClient{baseURL: base, transport: server.Client()}
	if outcome, err := client.ArmReviewTimer(t.Context(), coordinates, "review"); err != nil || outcome.State != "failure" {
		t.Fatalf("owner identity missing result=%+v error=%v", outcome, err)
	}
	client.token = func(context.Context) (string, error) { return "dedicated-peer", nil }
	outcome, err := client.ArmReviewTimer(t.Context(), coordinates, "review")
	if err != nil || outcome.State != "park_confirmed" || outcome.IntentKey != "fixture" || outcome.ParkReceipt == nil || outcome.ParkReceipt.Deadline != deadline || outcome.ParkReceipt.RegisteredAt != registered || count != 1 {
		t.Fatalf("callback count=%d outcome=%+v error=%v", count, outcome, err)
	}
}
