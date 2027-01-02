package catalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vrooli/cli-core/cliutil"
)

var mandateID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

const tempoPlanUsage = "treasury rail tempo-plan openrouter|firecrawl MANDATE [--store | --review] < input"

type requestPlan struct {
	ReviewRequested bool     `json:"review_requested,omitempty"`
	BudgetTarget    string   `json:"budget_target,omitempty"`
	Policy          string   `json:"spend_policy"`
	Targets         []string `json:"spend_targets"`
	Sample          uint64   `json:"sample_micro_ousd"`

	InputRef       string   `json:"input_ref"`
	Stored         bool     `json:"stored_by_command"`
	Register       []string `json:"register"`
	Propose        []string `json:"propose"`
	Settle         []string `json:"settle_after_approval"`
	DeliveryOption []string `json:"optional_private_delivery_flags"`
	ResultFile     string   `json:"private_result_filename"`
}

func makePlan(mandate, party, input string, price uint64) requestPlan {
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(mandate+"\n"+party+"\n"+input)))
	id := "mpp-" + digest
	ref := "vrooli/treasury/tempo-mpp/" + digest
	auth, settle := "auth-"+digest, "settle-"+digest
	instrument, _ := json.Marshal(map[string]string{"id": id, "rail": "tempo-mpp", "credential_reference": ref, "counterparty": party, "mandate_id": mandate})
	proposal, settlement := (cliutil.TreasurySpendIntent{AuthorizationID: auth, MandateID: mandate, AmountMinor: int64(price), Currency: "OUSD", Counterparty: party, AuthorizationIdempotencyKey: auth, SettlementID: settle, InstrumentID: id, SettlementIdempotencyKey: settle}).Targets()
	return requestPlan{InputRef: ref, Policy: "treasury-spending", Targets: []string{proposal, settlement}, Sample: price,
		Register:       []string{"treasury", "instrument", "register", "--instrument", string(instrument), "--json"},
		Propose:        []string{"treasury", "authorization", "propose", "--id", auth, "--idempotency-key", auth, "--mandate-id", mandate, "--amount-minor", strconv.FormatUint(price, 10), "--currency", "OUSD", "--counterparty", party, "--settlement-id", settle, "--instrument-id", id, "--settlement-idempotency-key", settle, "--json"},
		Settle:         []string{"treasury", "settlement", "report-outcome", "--authorization-id", auth, "--settlement-id", settle, "--instrument-id", id, "--idempotency-key", settle, "--json"},
		DeliveryOption: []string{"--delivery", "private-json"}, ResultFile: fmt.Sprintf("%x.json", sha256.Sum256([]byte(settle)))}
}

func tempoPlan(args []string) error {
	if len(args) < 2 || len(args) > 3 || len(args) == 3 && args[2] != "--store" && args[2] != "--review" || !mandateID.MatchString(args[1]) {
		return errors.New("usage: " + tempoPlanUsage)
	}
	review := len(args) == 3 && args[2] == "--review"
	session, budget := os.Getenv("VROOLI_AGENT_SESSION"), os.Getenv("TREASURY_BUDGET_ID")
	if review && (!mandateID.MatchString(budget) || (session != "" && !mandateID.MatchString(session))) {
		return errors.New("review requires a Vrooli agent session and TREASURY_BUDGET_ID naming one budget")
	}
	for _, offer := range trialOffers {
		if offer.Name != args[0] {
			continue
		}
		if review {
			access := currentRunAccess()
			session = access.selector
			if access.State != "identity_checked" {
				return fmt.Errorf("review not requested (%s). %s Check TREASURY_BUDGET_ID and the run session.", access.State, access.Next)
			}
		}
		if review || len(args) == 3 && args[2] == "--store" {
			if svc := liveTempoService(context.Background()); svc.Direct != "registered" {
				return fmt.Errorf("managed payment setup stopped before reading input (%s). %s", svc.Direct, svc.Next)
			}
		}
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 16387))
		defer clear(raw)
		input := strings.TrimSpace(string(raw))
		if err != nil || len(raw) > 16386 || len(input) == 0 || len(input) > 16384 || !utf8.Valid(raw) || strings.ContainsRune(input, 0) {
			return errors.New("provide a prompt or HTTPS URL on stdin, up to 16 KiB")
		}
		if offer.Name == "firecrawl" {
			u, err := url.Parse(input)
			if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Port() != "" || u.Fragment != "" {
				return errors.New("provide a public HTTPS page URL")
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		// Preview the public sample only. Exact input stays local until authorized dispatch.
		price, err := offer.preview(ctx)
		if err != nil {
			return err
		}
		endpoint, err := url.Parse(offer.URL)
		if err != nil {
			return errors.New("invalid configured endpoint")
		}
		plan := makePlan(args[1], endpoint.Hostname(), input, price)
		if review {
			plan.BudgetTarget = "treasury:budget/" + budget
			cmd := exec.CommandContext(ctx, "vrooli", plan.reviewArgs(session, args[1], endpoint.Hostname())...)
			// Keep the private consent URL separate from the machine-readable plan.
			cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
			if cmd.Run() != nil {
				return errors.New("review request unconfirmed. Check Agent Manager before retrying")
			}
			plan.ReviewRequested = true
		} else if len(args) == 3 {
			cmd := exec.CommandContext(ctx, "vrooli", "--json", "credentials", "provision", "--identity", plan.InputRef, "--field", "value")
			cmd.Stdin = bytes.NewReader(bytes.TrimSpace(raw))
			if cmd.Run() != nil {
				return errors.New("request storage unconfirmed. Check Credential Authority before proceeding")
			}
			plan.Stored = true
		}
		return json.NewEncoder(os.Stdout).Encode(plan)
	}
	return errors.New("unsupported Tempo provider")
}

// Only the two targets derived from this request and its budget are requested.
// Approval remains a separate authenticated operator action.
func (p requestPlan) reviewArgs(session, mandate, party string) []string {
	return []string{"agent", "authorize", session,
		"--policy", "treasury-wallet-reading", "--target", p.BudgetTarget,
		"--policy", p.Policy, "--target", p.Targets[0], "--target", p.Targets[1],
		"--expires-in", "1h", "--reason", fmt.Sprintf("Read the selected budget and request one %d micro-OUSD payment to %s under mandate %s. Approval replaces the session's current grant.", p.Sample, party, mandate)}
}
