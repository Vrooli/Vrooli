package wire_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"

	"research-desk/handlers/activityapi"
	"research-desk/handlers/launchapi"
	"research-desk/handlers/operatorapi"
	"research-desk/internal/authority"
	"research-desk/internal/home"
	"research-desk/internal/wire"
)

var (
	agent = provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "run-7"}
	// An agent identity that was offered but could not be verified.
	unverified = provenance.Provenance{Actor: provenance.ActorOperator, VerificationStatus: provenance.VerificationUnavailable}
)

type receiptPairVerifier struct {
	proof *cliutil.VerifyPairResult
}

func (v receiptPairVerifier) Verify(string) (*cliutil.VerifyResult, error) {
	return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{
		RunID: "admitted-agent", Subject: "operator-account", Scopes: []string{"research-desk:read"}, ExpiresAt: time.Now().Add(time.Hour).Unix(),
	}}, nil
}

func (v receiptPairVerifier) VerifyPair(context.Context, string, string) (*cliutil.VerifyPairResult, error) {
	return v.proof, nil
}

func TestEffectAuthorityJoinsTheBaselineActorWithThePairedGrant(t *testing.T) {
	expires := time.Now().Add(time.Hour)
	grant, err := json.Marshal(identity.OperationGrant{ID: "approved-grant", Approver: "operator-account", ExpiresAt: expires,
		Operations: []string{"research.launch"}, Targets: []string{"research-desk:commission/one"}})
	if err != nil {
		t.Fatal(err)
	}
	verifier := receiptPairVerifier{proof: &cliutil.VerifyPairResult{Valid: true, Operation: &cliutil.VerifyResult{
		Valid: true, Claims: &cliutil.VerifiedClaims{RunID: "proof-only-run", Subject: "operator-account", ExpiresAt: expires.Unix(),
			Scopes: []string{"research-desk:write"}, Meta: map[string]string{"operation_grant": string(grant)}},
	}}}
	var authority *home.EffectAuthority
	h := provenance.Middleware(verifier)(authn.Middleware(authn.Config{})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		authority, err = wire.AdmitResearchEffect(r.Context(), "research.launch", "one", time.Now)
	})))
	req := httptest.NewRequest(http.MethodPost, "http://localhost/launch", nil)
	req.Header.Set(cliutil.HeaderAgentIdentityToken, "baseline-bearer")
	req.Header.Set(cliutil.HeaderAgentOperationToken, "proof-bearer")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if err != nil || authority == nil || authority.ActorID != "admitted-agent" || authority.GrantID != "approved-grant" ||
		authority.Target != "research-desk:commission/one" || authority.Source != "agent_provenance" {
		t.Fatalf("effect authority = %+v, %v", authority, err)
	}
	got, _ := json.Marshal(authority)
	for _, withheld := range []string{"baseline-bearer", "proof-bearer", "proof-only-run", "operator-account"} {
		if strings.Contains(string(got), withheld) {
			t.Fatalf("effect authority retained %q", withheld)
		}
	}
}

// Who may act for the operator.
func TestOnlyACallerWithoutAnAgentOrServiceIdentityActsForTheOperator(t *testing.T) {
	bg := context.Background()
	for name, ctx := range map[string]context.Context{
		"verified agent":          provenance.NewContext(bg, agent),
		"unverifiable agent":      provenance.NewContext(bg, unverified),
		"service principal":       identity.WithPrincipal(bg, identity.Principal{Kind: identity.ActorService, Subject: "agent-manager", Verified: true}),
		"agent principal (authn)": identity.WithPrincipal(bg, identity.Principal{Kind: identity.ActorAgent, Subject: "run-7", Owner: "operator", Verified: true}),
	} {
		if err := wire.Caller(ctx); !errors.Is(err, wire.ErrNotOperator) {
			t.Errorf("%s: may act for the operator (%v)", name, err)
		}
	}
	for name, ctx := range map[string]context.Context{
		"local shell, no token": provenance.NewContext(bg, provenance.Provenance{Actor: provenance.ActorOperator, VerificationStatus: provenance.VerificationAbsent}),
		"verified human":        identity.WithPrincipal(bg, identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true}),
	} {
		if err := wire.Caller(ctx); err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
	}
}

// Each procedure that acts for the operator refuses an agent through the
// mounted module, with the reason and what to do instead.
func TestEveryOperatorActionRefusesAnAgent(t *testing.T) {
	want := []string{"TestLaunch", "EnableSteering", "AddVerdict", "SetCourier", "TestCourier", "MarkSeen"}
	router := mux.NewRouter()
	launchapi.Module(launchapi.Deps{}).Mount(router)
	operatorapi.Module(operatorapi.Deps{}).Mount(router)
	asAgent := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		router.ServeHTTP(w, r.WithContext(provenance.NewContext(r.Context(), agent)))
	})
	var got []string
	for _, procedure := range append(slices.Clone(launchapi.OperatorProcedures), operatorapi.OperatorProcedures...) {
		got = append(got, procedure[strings.LastIndex(procedure, "/")+1:])
		req := httptest.NewRequest(http.MethodPost, procedure, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		asAgent.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), wire.OperatorAction) || !strings.Contains(rec.Body.String(), "run-7") {
			t.Errorf("%s: %d %s", procedure, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get(wire.FailureCauseHeader); got != string(wire.OperatorDecision) {
			t.Errorf("%s: cause = %q", procedure, got)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("operator actions = %v, want %v (reads, Build and Preflight stay open)", got, want)
	}
}

func TestResearchOperationRequiresPairedLiveGrantCoverage(t *testing.T) {
	for _, tc := range []struct {
		name, operation, target string
		expired, want           bool
	}{
		{"launch", "research.launch", "research-desk:commission/new", false, true},
		{"other target", "research.launch", "research-desk:commission/other", false, false},
		{"cross-rule control", "research.control", "research-desk:commission/new", false, false},
		{"superseded control", "research.control", "research-desk:commission/old", false, true},
		{"expired", "research.launch", "research-desk:commission/new", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expires := time.Now().Add(time.Hour)
			if tc.expired {
				expires = time.Now().Add(-time.Hour)
			}
			p := identity.Principal{Kind: identity.ActorAgent, Subject: "run-7", Verified: true, Scopes: []string{"research-desk:write"}, Grant: &identity.OperationGrant{
				ID: "approved", Approver: "operator", ExpiresAt: expires,
				Rules: []identity.OperationRule{
					{Operations: []string{"research.launch"}, Targets: []string{"research-desk:commission/new"}},
					{Operations: []string{"research.control"}, Targets: []string{"research-desk:commission/old"}},
				},
			}}
			ctx := identity.WithPrincipal(provenance.NewContext(context.Background(), agent), p)
			err := wire.ResearchOperation(ctx, tc.operation, strings.TrimPrefix(tc.target, "research-desk:commission/"))
			if (err == nil) != tc.want {
				t.Fatalf("authorization = %v, want allowed %v", err, tc.want)
			}
			if !tc.want && wire.FailureOf(err) != wire.OutsideScope {
				t.Fatalf("cause = %q, want outside_scope", wire.FailureOf(err))
			}
		})
	}
	ctx := provenance.NewContext(context.Background(), agent)
	err := wire.ResearchOperation(ctx, "research.launch", "new")
	if !errors.Is(err, authn.ErrOperation) || !strings.Contains(authn.RequestAuthority(err), "--policy research-management --target research-desk:commission/new") {
		t.Fatalf("missing grant must provide the canonical request: %v", err)
	}
	// Availability access cannot erase known agent attribution.
	ctx = identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorHuman, Verified: true, Scopes: []string{"*"}})
	if wire.ResearchOperation(ctx, "research.launch", "new") == nil {
		t.Fatal("ambient human principal authorized the agent")
	}
}

func TestOperationFailuresExposeTypedEvidence(t *testing.T) {
	ctx := provenance.NewContext(context.Background(), agent)
	run := identity.Principal{Kind: identity.ActorAgent, Subject: "run-7", Verified: true, Scopes: []string{"research-desk:write"}}
	for _, tc := range []struct {
		err   error
		code  connect.Code
		cause wire.FailureCause
	}{
		{wire.ResearchOperation(identity.WithPrincipal(ctx, run), "research.launch", "new"), connect.CodePermissionDenied, wire.GrantRequired},
		{wire.ResearchOperation(provenance.NewContext(ctx, unverified), "research.launch", "new"), connect.CodeUnavailable, wire.AuthorityUnavailable},
		{wire.AdmittedInfrastructureFailure("research.launch", "new", connect.NewError(connect.CodeUnavailable, errors.New("dependency offline"))), connect.CodeUnavailable, wire.InfrastructureFailure},
	} {
		got := wire.Error(nil, "launch", tc.err)
		var wireErr *connect.Error
		if !errors.As(got, &wireErr) || wireErr.Code() != tc.code ||
			wireErr.Meta().Get(wire.FailureCauseHeader) != string(tc.cause) ||
			wireErr.Meta().Get(wire.OperationHeader) != "research.launch" ||
			wireErr.Meta().Get(wire.TargetHeader) != "research-desk:commission/new" {
			t.Errorf("cause %q: wrong wire error or evidence: %+v", tc.cause, wireErr)
		}
	}
}

// An agent answers a needs-you item only under a research-decisions grant
// covering it; the answer then names the agent and the grant.
func TestResearchDecisionRequiresGrantCoverageAndNamesTheDelegate(t *testing.T) {
	grant := func(ops []string, targets []string, expires time.Time) identity.Principal {
		return identity.Principal{Kind: identity.ActorAgent, Subject: "run-7", Verified: true, Scopes: []string{"research-desk:write"}, Grant: &identity.OperationGrant{
			ID: "g-1", Approver: "operator", ExpiresAt: expires,
			Rules: []identity.OperationRule{{Operations: ops, Targets: targets}},
		}}
	}
	later, earlier := time.Now().Add(time.Hour), time.Now().Add(-time.Hour)
	for _, tc := range []struct {
		name  string
		p     identity.Principal
		owner string
		want  bool
	}{
		{"every item", grant([]string{"research.answer"}, []string{"research-desk:decision/*"}, later), "topic:debt-reduction", true},
		{"named item", grant([]string{"research.answer"}, []string{"research-desk:decision/topic:debt-reduction/DR4"}, later), "topic:debt-reduction", true},
		{"other item", grant([]string{"research.answer"}, []string{"research-desk:decision/topic:debt-reduction/DR5"}, later), "topic:debt-reduction", false},
		{"commission grant does not answer", grant([]string{"research.launch", "research.control"}, []string{"research-desk:*"}, later), "topic:debt-reduction", false},
		{"expired", grant([]string{"research.answer"}, []string{"research-desk:decision/*"}, earlier), "topic:debt-reduction", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := identity.WithPrincipal(provenance.NewContext(context.Background(), agent), tc.p)
			who, err := wire.ResearchDecision(ctx, tc.owner, "DR4")
			if (err == nil) != tc.want {
				t.Fatalf("authorization = %v, want allowed %v", err, tc.want)
			}
			if tc.want && (!strings.Contains(who, "run-7") || !strings.Contains(who, "g-1") || !strings.Contains(who, "approved by operator")) {
				t.Fatalf("delegation %q must name the agent, the grant and its approver", who)
			}
		})
	}
	// No grant: refused with the one request that would let it through.
	_, err := wire.ResearchDecision(provenance.NewContext(context.Background(), agent), "topic:debt-reduction", "DR4")
	if !errors.Is(err, authn.ErrOperation) || !strings.Contains(authn.RequestAuthority(err), "--policy research-decisions --target research-desk:decision/topic:debt-reduction/DR4") {
		t.Fatalf("missing grant must provide the canonical request: %v", err)
	}
	// The operator answers as before, with nothing added to the entry.
	operator := provenance.NewContext(context.Background(), provenance.Provenance{Actor: provenance.ActorOperator, VerificationStatus: provenance.VerificationAbsent})
	if who, err := wire.ResearchDecision(operator, "topic:debt-reduction", "DR4"); err != nil || who != "" {
		t.Fatalf("operator answer = %q, %v", who, err)
	}
	if got := home.WithDelegation("allow — Permit", ""); got != "allow — Permit" {
		t.Fatalf("operator body changed: %q", got)
	}
	if got := home.WithDelegation("allow — Permit", "agent run run-7 under the operator's operation grant g-1"); !strings.HasSuffix(got, "\nAnswered by: agent run run-7 under the operator's operation grant g-1") {
		t.Fatalf("delegated body = %q", got)
	}
}

// Through the mounted module, an agent with no grant is refused before any
// read and is told the exact request to make.
func TestAnswerWithoutAGrantExposesTheDecisionRequest(t *testing.T) {
	router := mux.NewRouter()
	operatorapi.Module(operatorapi.Deps{}).Mount(router)
	req := httptest.NewRequest(http.MethodPost, "/vrooli.research_desk.v1.operator.OperatorService/Answer", strings.NewReader(`{"commissionId":"topic:debt-reduction","itemId":"DR4","optionKey":"amend-sqlite"}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(provenance.NewContext(req.Context(), agent))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "--policy research-decisions --target research-desk:decision/topic:debt-reduction/DR4") {
		t.Fatalf("answer must return an actionable refusal before effects: %d %s", rec.Code, rec.Body.String())
	}
}

func TestDelegatedLaunchAndControlExposeCanonicalApprovalRequest(t *testing.T) {
	router := mux.NewRouter()
	launchapi.Module(launchapi.Deps{}).Mount(router)
	for _, method := range []string{"Launch", "Control"} {
		body := `{"commissionId":"new"}`
		wantPolicy := "research-management"
		if method == "Control" {
			body = `{"commissionId":"new","action":"CONTROL_ACTION_PAUSE"}`
		}
		req := httptest.NewRequest(http.MethodPost, "/vrooli.research_desk.v1.launch.LaunchService/"+method, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(provenance.NewContext(req.Context(), agent))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "--policy "+wantPolicy+" --target research-desk:commission/new") {
			t.Fatalf("%s must return an actionable shared refusal before effects: %d %s", method, rec.Code, rec.Body.String())
		}
	}
}

// The CLI manifest marks a command runnable by an agent exactly when the API
// lets an agent call it, so the two cannot drift: each bound procedure is
// called as an agent with no grant, and a refusal must be run_eligible false.
func TestTheManifestMarksEveryRefusedCommandNotRunnable(t *testing.T) {
	data, err := os.ReadFile("../../../cli/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Groups []struct {
			Commands []struct {
				Name    string `json:"name"`
				Binding struct {
					Service string `json:"service"`
					Method  string `json:"method"`
				} `json:"binding"`
				Governance struct {
					RunEligible bool `json:"run_eligible"`
				} `json:"governance"`
			} `json:"commands"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	activityapi.Module(activityapi.Deps{}).Mount(router)
	launchapi.Module(launchapi.Deps{}).Mount(router)
	operatorapi.Module(operatorapi.Deps{}).Mount(router)
	refused := func(procedure string) (refused bool) {
		// A handler with no dependencies panics once it is past the
		// refusal; that call was let through.
		defer func() {
			if recover() != nil {
				refused = false
			}
		}()
		body := `{"commissionId":"new"}`
		if strings.HasSuffix(procedure, "/Control") {
			body = `{"commissionId":"new","action":"CONTROL_ACTION_PAUSE"}`
		}
		req := httptest.NewRequest(http.MethodPost, procedure, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req.WithContext(provenance.NewContext(req.Context(), agent)))
		return rec.Code == http.StatusForbidden
	}
	checked := 0
	for _, g := range manifest.Groups {
		for _, c := range g.Commands {
			if c.Binding.Service == "" {
				continue
			}
			checked++
			if r := refused("/" + c.Binding.Service + "/" + c.Binding.Method); r == c.Governance.RunEligible {
				t.Errorf("%s: the API refuses an agent = %v, but run_eligible = %v", c.Name, r, c.Governance.RunEligible)
			}
		}
	}
	if checked < 20 {
		t.Fatalf("only %d bound commands checked", checked)
	}
}

func TestOwnerDelegationForCommission(t *testing.T) {
	if !authority.AllowsBaseline("research.launch", time.Now()) {
		t.Skip("additional approval required by current policy")
	}
	a := agent
	a.Subject = "owner"
	p := identity.Principal{Kind: identity.ActorAgent, Source: identity.SourceAgentProvenance, Verified: true, Subject: a.RunID, Owner: a.Subject, Scopes: []string{"research-desk:write"}, ExpiresAt: time.Now().Add(time.Hour)}
	ctx := func(p identity.Principal) context.Context {
		return identity.WithPrincipal(provenance.NewContext(t.Context(), a), p)
	}
	effect, owner, _, err := wire.AdmitManagedResearchLaunch(ctx(p), "one", time.Now)
	if err != nil || owner != "owner" || effect.ApprovalPolicy != "owner-delegation/v1" || effect.GrantID != "" || effect.ActorID != a.RunID {
		t.Fatalf("%+v %s %v", effect, owner, err)
	}
	if err := wire.ResearchOperation(ctx(p), "research.control", "one"); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"research.closeout", "research.answer", "research.commission"} {
		if wire.ResearchOperation(ctx(p), op, "one") == nil {
			t.Fatal(op)
		}
	}
	for _, change := range []func(*identity.Principal){
		func(p *identity.Principal) { p.Owner = "other" }, func(p *identity.Principal) { p.Scopes = nil }, func(p *identity.Principal) { p.ExpiresAt = time.Now() }, func(p *identity.Principal) { p.Subject = "different" },
	} {
		q := p
		change(&q)
		if wire.ResearchOperation(ctx(q), "research.launch", "one") == nil {
			t.Fatal("unexpected authorization")
		}
	}
}
