package channelmanager

import (
	"time"

	"github.com/vrooli/vrooli/packages/proto/contracts/placement"
)

// A diagnostic for a frozen observation. Never a release decision or an
// instruction to contact a buyer. Check the alternative before changing spend.
type Experiment struct {
	Code        string     `json:"code"`
	Because     string     `json:"because"`
	Check       string     `json:"check"`
	Alternative string     `json:"alternative"`
	RecheckAt   *time.Time `json:"recheckAt,omitempty"`
}
type WindowChecks struct {
	Week   Experiment `json:"week"`
	Cohort Experiment `json:"cohort"`
	Month  Experiment `json:"month"`
}

// NextChecks is derived, never persisted in the report or added to its totals.
// Use the original clock when replaying history. The UI labels historical advice.
func (c SiteComparison) NextChecks() map[string]WindowChecks {
	r := c.Report
	if len(c.Bindings) != len(c.Query.Links) || r.Check(c.Query, r.Observed) != nil {
		return nil
	}
	out := make(map[string]WindowChecks, len(r.Releases))
	for i, x := range r.Releases {
		start := c.Query.Links[i].Published
		// A first-week visit can still buy during its own seven-day follow-up.
		out[x.Key] = WindowChecks{Week: c.nextCheck(x.Week, start.Add(7*24*time.Hour)), Cohort: c.nextCheck(x.Cohort, start.Add(14*24*time.Hour)), Month: c.nextCheck(x.Month, start.Add(30*24*time.Hour))}
	}
	return out
}

func (c SiteComparison) nextCheck(w placement.Window, end time.Time) Experiment {
	r := c.Report
	complete := func(stage string) bool {
		for _, s := range r.Coverage {
			if s.Stage == stage {
				return s.State == "complete"
			}
		}
		return false
	}
	if r.TouchConflicts > 0 || r.PaymentConflicts > 0 {
		return Experiment{Code: "reconcile", Because: "More than one link or payment record could claim the same result.", Check: "Reconcile the conflicting receipts before comparing films.", Alternative: "Leave ambiguous orders unattributed. Compare only independently verified visits."}
	}
	for _, m := range w.Amounts {
		if s := m.Settlement; s != nil {
			for _, a := range []placement.Adjustment{s.Initial, s.Renewals} {
				if a.Refunded > 0 || a.Disputes > 0 || a.Pending > 0 || a.Losses > 0 {
					return Experiment{Code: "reversal", Because: "There is a refund, pending refund, dispute or loss on an order or renewal.", Check: "Compare the published promise with the delivered entitlement and the reversal receipt.", Alternative: "If the customer got what the film promised, check for billing or cancellation errors before changing the message."}
				}
			}
		}
	}
	if !w.Elapsed {
		return Experiment{Code: "observe", Because: "The observation window is still open.", Check: "Keep the current cut fixed until the window closes.", Alternative: "Use the time to replay the checkout and first task privately.", RecheckAt: &end}
	}
	if w.Sessions == 0 {
		if !complete("visits") {
			return Experiment{Code: "verify_visits", Because: "No eligible visit is recorded and collection is incomplete.", Check: "Trace one excluded test visit from the published destination to the site report.", Alternative: "If tracking works, compare verified reach with visits before changing the hook."}
		}
		return Experiment{Code: "distribution", Because: "The site recorded no eligible visits for the complete window.", Check: "Check the post’s visibility and link placement.", Alternative: "If it reached the intended audience, compare two private openings with the same offer."}
	}
	if w.Starters == 0 {
		if !complete("checkout") {
			return Experiment{Code: "verify_checkout", Because: "Visits are present but checkout coverage is incomplete.", Check: "Verify that a test checkout start reaches the site report.", Alternative: "If collection works, watch where a first-time visitor stops on the offer page."}
		}
		return Experiment{Code: "offer", Because: "Eligible visits reached the site. None started checkout.", Check: "See if a first-time visitor can find the offer and explain what they get.", Alternative: "If the offer is clear, test whether the visitor can complete the first product task."}
	}
	if w.Buyers == 0 {
		if !complete("payments") {
			return Experiment{Code: "verify_payments", Because: "Checkout starts are present but payment coverage is incomplete.", Check: "Reconcile delayed and unmatched confirmations before calling this abandonment.", Alternative: "If the receipts agree, replay checkout on the affected device."}
		}
		return Experiment{Code: "checkout", Because: "Checkout started without a recorded purchase in the window.", Check: "Replay the path from checkout to confirmation in a private test.", Alternative: "If the path works, compare the terms shown in checkout with the original offer."}
	}
	if w.MatchedOffer != nil && *w.MatchedOffer != w.Orders {
		return Experiment{Code: "offer_binding", Because: "An order differs from the linked offer.", Check: "Compare the order line with the price on the published link.", Alternative: "Keep other purchases separate from sales of the advertised offer."}
	}
	for _, m := range w.Amounts {
		if m.Settlement == nil || !complete("settlement") {
			return Experiment{Code: "settlement", Because: "Revenue after reversals is still uncertain.", Check: "Check settlement coverage and costs before comparing returns.", Alternative: "Until the ledger is complete, report gross orders by currency and leave profit unknown."}
		}
	}
	if w.MatchedOffer == nil {
		return Experiment{Code: "offer_binding", Because: "A visit led to a sale. The link did not specify a price.", Check: "Identify which offer the initial order actually purchased.", Alternative: "If the offer cannot be verified, keep the order at bundle level and test a price-specific link privately."}
	}
	return Experiment{Code: "activation", Because: "A matched order alone cannot tell us whether a customer used the product.", Check: "Look for a verified first task linked to this order.", Alternative: "If the first task is confirmed, look for a voluntary return on a different day before repeating the campaign."}
}
