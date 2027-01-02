//go:build rehearsal && linux

package rehearsal

import (
	"context"
	"encoding/json"
	"fmt"
	"google.golang.org/protobuf/types/known/timestamppb"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	authv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
)

// startApp adds another real app to the person's computer.
func (t *town) startApp(app, command string) string {
	t.Helper()
	port := freePort(t)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	p := t.start(app, filepath.Join(t.home("home"), app), append(t.common("home", port), t.packaged()...), bin+"/"+command)
	t.healthy(p, base)
	t.publish("home", app, p.cmd.Process.Pid, map[string]int{"api": port})
	return base
}

// asAgent is a session on this computer, with the identity that Agent Manager
// here gives it. Nobody else knows that identity. The signed-in person's own
// session gets there as Web Console starts one: the sign-in service vouches for
// the person, for that session alone.
func (t *town) asAgent(agents string, persons bool) rentalconnect.RentalServiceClient {
	t.Helper()
	attach := must[*http.Request](t)(http.NewRequestWithContext(t.Context(), http.MethodPost, agents+"/api/v1/runs/attach", strings.NewReader(`{"harness_kind":"claude-code","harness_session_id":"`+uuid.NewString()+`"}`)))
	attach.Header.Set("Content-Type", "application/json")
	if persons {
		session := uuid.NewString()
		vouched := must[*connect.Response[authv1.MintSessionDelegationResponse]](t)(t.signIn.MintSessionDelegation(t.Context(), connect.NewRequest(&authv1.MintSessionDelegationRequest{AccessToken: t.bearer, WcSessionId: session, Resource: "agent-manager"})))
		attach.Header.Set("X-Human-Owner-Delegation", vouched.Msg.GetDelegationToken())
		attach.Header.Set("X-Wc-Session-Id", session)
	}
	got := must[*http.Response](t)(http.DefaultClient.Do(attach))
	defer got.Body.Close()
	raw := must[[]byte](t)(io.ReadAll(got.Body))
	var joined struct {
		Token string `json:"identity_token"`
	}
	if err := json.Unmarshal(raw, &joined); err != nil || joined.Token == "" {
		t.Fatalf("Agent Manager gives no identity: %s %.300s", got.Status, raw)
	}
	return rentalconnect.NewRentalServiceClient(http.DefaultClient, t.api, connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set("X-Agent-Identity-Token", joined.Token)
			return next(ctx, req)
		}
	})))
}

// dayPasses moves the time to answer one day back, in both records of it. No
// program here takes another clock.
func (t *town) dayPasses() {
	t.Helper()
	for app, order := range map[string]string{
		"treasury":        `UPDATE compute_spends SET expires_at=expires_at-86400 WHERE status='pending'`,
		"compute-manager": `UPDATE rental_operations SET detail_json=json_set(detail_json,'$.answer_by',strftime('%Y-%m-%dT%H:%M:%SZ',json_extract(detail_json,'$.answer_by'),'-1 day')) WHERE state=2`,
	} {
		db := t.database(app)
		done, err := db.ExecContext(t.Context(), order)
		check(t, err)
		if n, _ := done.RowsAffected(); n != 1 {
			t.Errorf("%d asks wait at %s, not 1", n, app)
		}
		check(t, db.Close())
	}
}

func dollars(cents int64) *sharedv1.Money {
	return &sharedv1.Money{Currency: "USD", Micros: cents * 10_000}
}

// An agent spends what a person allowed it, asks for more, and takes a no, or
// no answer, for a no.
func TestAnAgentAsks(real *testing.T) {
	p := person{town: buildTown(real, true)}
	p.hands = byAPI{p.town}
	p.mayRent()
	agents := p.startApp("agent-manager", "agent-manager-api")
	p.startApp("treasury", "treasury-api")
	agent, nobodys := p.asAgent(agents, true), p.asAgent(agents, false)

	asksAs := func(agent rentalconnect.RentalServiceClient, c *rentalv1.Change) (*rentalv1.Operation, *rentalv1.Review, error) {
		p.Helper()
		seen := must[*connect.Response[rentalv1.ReviewChangeResponse]](p)(agent.ReviewChange(p.Context(), connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: c}))).Msg.GetReview()
		made, err := agent.ApplyChange(p.Context(), connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: seen.GetDigest(), IdempotencyKey: uuid.NewString()}))
		if err != nil {
			return nil, seen, err
		}
		return made.Msg.GetOperation(), seen, nil
	}
	asks := func(c *rentalv1.Change) (*rentalv1.Operation, *rentalv1.Review, error) {
		p.Helper()
		return asksAs(agent, c)
	}
	allowed := func() *accountsv1.AgentAllowance {
		p.Helper()
		all := must[*connect.Response[accountsv1.ListAgentAllowancesResponse]](p)(p.accounts.ListAgentAllowances(p.Context(), connect.NewRequest(&accountsv1.ListAgentAllowancesRequest{}))).Msg
		if len(all.GetAllowances()) != 1 {
			p.Fatalf("the page lists %v", all)
		}
		return all.GetAllowances()[0]
	}
	answer := func(op *rentalv1.Operation, yes bool) error {
		_, err := p.rentals.AnswerRequest(p.Context(), connect.NewRequest(&rentalv1.AnswerRequestRequest{OperationId: op.GetId(), Approve: yes}))
		return err
	}
	servers := func() int { return len(p.cloud(hetzner).Machines) }
	cheap, dear := rent(small, "Tests", time.Hour), rent("hetzner/fsn1/ccx23", "Voice model", 24*time.Hour)

	unknown, _, err := asks(cheap)
	check(p, err)
	if unknown.GetState() != rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER || servers() != 0 {
		p.Errorf("nobody allowed this agent anything, and with %d servers there is %v", servers(), unknown)
	}
	check(p, answer(unknown, false))
	_, err = p.accounts.SetAgentAllowance(p.Context(), connect.NewRequest(&accountsv1.SetAgentAllowanceRequest{AgentId: "sessions:claude-code", Enabled: true, Weekly: dollars(400), AskAbove: dollars(50)}))
	check(p, err)

	if op, _, err := asksAs(nobodys, cheap); err == nil {
		p.Errorf("a session that belongs to nobody rented: %v", op)
	} else if strings.Contains(err.Error(), "does not answer") {
		p.Errorf("Treasury answers that it doesn't know whose session this is, and the agent hears %q", err)
	}
	op, _, err := asks(cheap)
	check(p, err)
	p.until("what it may rent without asking", 30*time.Second, func() bool { return servers() == 1 })
	if spent := allowed().GetSpentThisWeek().GetMicros(); spent <= 0 {
		p.Errorf("it rented, and %d counts against it", spent)
	}
	before, first := allowed().GetSpentThisWeek().GetMicros(), op.GetComputerId()

	waits := func(what string) (*rentalv1.Operation, *rentalv1.Review) {
		p.Helper()
		had := servers()
		op, seen, err := asks(dear)
		check(p, err)
		if op.GetState() != rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER || !op.GetAnswerBy().IsValid() || op.GetAskedBy() == "" {
			p.Fatalf("%s: it asks for more than it may, and that is %v", what, op)
		}
		if now := servers(); now != had {
			p.Errorf("%s: it was rented before anybody answered", what)
		}
		return op, seen
	}
	no, _ := waits("to be refused")
	check(p, answer(no, false))
	p.until("the no to be a no", 30*time.Second, func() bool {
		return p.operation(no.GetId()).GetState() == rentalv1.OperationState_OPERATION_STATE_REFUSED
	})
	if err := answer(no, true); err == nil {
		p.Error("a no could be turned into a yes")
	}
	if now := allowed().GetSpentThisWeek().GetMicros(); now != before || servers() != 1 {
		p.Errorf("after a no, %d counts against it, not %d, and %d servers exist", now, before, servers())
	}

	yes, seen := waits("to be allowed")
	check(p, answer(yes, true))
	p.until("what was allowed", 30*time.Second, func() bool { return servers() == 2 })
	if now := allowed().GetSpentThisWeek().GetMicros(); now-before < seen.GetAtMost().GetMicros() {
		p.Errorf("it may cost %v, and only %d counts against the agent", seen.GetAtMost(), now-before)
	}

	// What never started gives the agent its money back.
	before = allowed().GetSpentThisWeek().GetMicros()
	tonight := rent(small, "Tonight", 5*time.Hour)
	tonight.GetRent().StartAt = timestamppb.New(time.Now().Add(6 * time.Hour))
	held, _, err := asks(tonight)
	check(p, err)
	if now := allowed().GetSpentThisWeek().GetMicros(); held.GetState() != rentalv1.OperationState_OPERATION_STATE_HELD || now <= before {
		p.Errorf("a rental for tonight is %v, and %d counts against the agent, after %d", held.GetState(), now, before)
	}
	_, err = agent.CancelOperation(p.Context(), connect.NewRequest(&rentalv1.CancelOperationRequest{Id: held.GetId()}))
	check(p, err)
	if now := allowed().GetSpentThisWeek().GetMicros(); now != before {
		p.Errorf("the rental was called off before it started, and %d still counts against the agent, not %d", now, before)
	}

	// Nobody answers. A day passes in both records of it.
	late, _ := waits("to be left alone")
	p.dayPasses()
	p.until("no answer to be a no", 60*time.Second, func() bool {
		return p.operation(late.GetId()).GetState() == rentalv1.OperationState_OPERATION_STATE_REFUSED
	})
	if err := answer(late, true); err == nil || servers() != 2 {
		p.Errorf("a yes after the day was over rented it: %v, %d servers", err, servers())
	}

	came := int64(0)
	for _, id := range []string{first, p.operation(yes.GetId()).GetComputerId()} {
		p.do(endNow(id))
		cost := p.receipt(id, time.Minute).GetCost()
		in := float64(cost.GetMicros())
		if cost.GetCurrency() == "EUR" {
			in *= dollarsPerEuro
		}
		// Treasury counts whole cents, rounded up.
		came += int64(math.Ceil(in/10_000)) * 10_000
	}
	// What ended early counts as what it cost, not as what it could have.
	counted := func() int64 { return allowed().GetSpentThisWeek().GetMicros() }
	for end := time.Now().Add(time.Minute); counted() > came && time.Now().Before(end); {
		pause()
	}
	if now := counted(); now <= 0 || now > came {
		p.Errorf("both rentals ended and cost %d, and %d counts against the agent", came, now)
	}
	p.agree()
}
