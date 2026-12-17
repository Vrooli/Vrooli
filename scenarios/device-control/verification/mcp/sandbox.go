package main

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/bundle"
)

const orderPath = "/api/v1/service-orders"

type terms struct {
	Offer    string `json:"offer_id"`
	Version  int    `json:"offer_version"`
	Amount   int64  `json:"amount_minor"`
	Currency string `json:"currency"`
}

func (t terms) valid() bool {
	return t.Offer == tool && t.Version == 1 && t.Amount > 0 && t.Currency == "USD"
}

type availability struct {
	terms
	Mode     string            `json:"mode"`
	Capacity contract.Capacity `json:"capacity"`
}

type order struct {
	terms
	ID             string         `json:"order_id"`
	Job            string         `json:"job_id"`
	Input          contract.Input `json:"job_input"`
	Mode           string         `json:"mode"`
	Door           string         `json:"door"`
	State          string         `json:"state"`
	VerificationID string         `json:"verification_id"`
}

type ticket struct {
	order       order
	proof, hash string
}

func (t ticket) summary(r contract.Report) object {
	return object{
		"mode": t.order.Mode, "order_id": t.order.ID, "job_id": t.order.Job,
		"amount_minor": t.order.Amount, "currency": t.order.Currency, "result_sha256": t.hash, "report": r,
	}
}

type result struct {
	report  contract.Report
	images  map[string][]byte
	archive []byte
	ticket  *ticket
}

func (r result) response(diff *contract.Comparison) object {
	payload := object{"report": r.report}
	if r.ticket != nil {
		payload = r.ticket.summary(r.report)
	} else if diff == nil {
		return content(r.report, r.report.Status == contract.Unavailable)
	}
	if diff != nil {
		payload["comparison"] = diff
	}
	return content(payload, r.report.Status == contract.Unavailable)
}

func (a *adapter) run(ctx context.Context, in contract.Input, key string) (*result, error) {
	if a.service {
		return a.checkout(ctx, in, key)
	}
	r, err := a.owner.Start(ctx, in, key)
	if err != nil {
		return nil, err
	}
	return &result{report: r}, nil
}

var proofPattern = regexp.MustCompile("^[0-9a-f]{64}$")

func buyerTicket(path, origin string) (*ticket, error) {
	var owner struct {
		Origin string `json:"origin"`
		Order  string `json:"order_id"`
		Proof  string `json:"buyer_proof"`
	}
	data, err := readBounded(path, maxControlBytes, true)
	if err != nil {
		return nil, errors.New("order file requires private permissions")
	}
	if strict(data, &owner) != nil || owner.Origin != origin || !contract.ValidID(owner.Order) || !proofPattern.MatchString(owner.Proof) {
		return nil, errors.New("order file does not match the service")
	}
	return &ticket{order: order{ID: owner.Order}, proof: owner.Proof}, nil
}

func (a *adapter) recoverOrder(ctx context.Context) (*result, error) {
	if a.imported == nil {
		return nil, errors.New("supply a buyer order file at launch")
	}
	t := *a.imported
	raw, err := a.request(ctx, "GET", orderPath+"/"+t.order.ID, nil, t.proof, jsonType, maxReportBytes)
	if err != nil {
		return nil, err
	}
	var o order
	if json.Unmarshal(raw, &o) != nil || o.ID != t.order.ID || !contract.ValidID(o.Job) || o.Input.Validate() != nil ||
		!o.terms.valid() || o.Mode != sandboxMode || o.State != "reconciled" {
		return nil, errors.New("order has no reconciled verification delivery")
	}
	t.order = o
	return a.collect(ctx, t)
}

func (a *adapter) quote(ctx context.Context) (availability, error) {
	var price availability
	raw, err := a.request(ctx, "GET", orderPath+"/availability?offer_id="+tool+"&offer_version=1", nil, "", jsonType, maxControlBytes)
	if err != nil {
		return price, err
	}
	if strict(raw, &price) != nil || !price.terms.valid() ||
		price.Mode != sandboxMode || !price.Capacity.Valid() {
		return price, errors.New("unexpected sandbox price or capacity")
	}
	return price, nil
}

func (a *adapter) canCheckout() error {
	if a.client == nil || a.base == "" {
		return errNoService
	}
	if a.readOnly || a.cap <= 0 {
		return errors.New("this service only permits quotes and retrieval. New checks require a local rehearsal with a host-approved --max-sandbox-usd-minor budget")
	}
	return nil
}

// Recover the buyer-bound order before quoting. A completed delivery must
// survive an unavailable quote, a withdrawn grant or a drained worker.
func (a *adapter) checkout(ctx context.Context, in contract.Input, key string) (*result, error) {
	if err := a.canCheckout(); err != nil {
		return nil, err
	}
	proof := a.derive("buyer", key)
	var current order
	step := func(path string, payload []byte) error {
		raw, err := a.request(ctx, "POST", path, payload, proof, jsonType, maxReportBytes)
		if err != nil {
			return err
		}
		var next order
		if json.Unmarshal(raw, &next) != nil || !contract.ValidID(next.ID) || !contract.ValidID(next.Job) ||
			!next.terms.valid() || next.Amount > a.cap || (current.Offer != "" && next.terms != current.terms) ||
			next.Mode != sandboxMode || next.Door != "mcp" || next.Input.Validate() != nil || next.Input.Fingerprint() != in.Fingerprint() ||
			(current.ID != "" && (current.ID != next.ID || current.Job != next.Job)) {
			return errors.New("sandbox order did not match the requested verification")
		}
		current = next
		return nil
	}
	lookup, _ := json.Marshal(object{"idempotency_key": key})
	if err := step(orderPath+"/recover", lookup); err != nil && !errors.Is(err, errNotFound) {
		return nil, err
	}
	if current.ID == "" || current.State == "created" {
		price, err := a.quote(ctx)
		if err != nil {
			return nil, err
		}
		if price.Amount > a.cap || (current.ID != "" && current.terms != price.terms) {
			return nil, errors.New("sandbox quote changed or exceeds the launch budget")
		}
		if price.Capacity.Status != contract.Ready {
			return nil, errors.New("browser capacity " + price.Capacity.Status + ", retry with the same key")
		}
		current.terms = price.terms
		body, _ := json.Marshal(object{"offer_id": tool, "offer_version": 1, "door": "mcp", "idempotency_key": key, "job_input": in})
		if err := step(orderPath, body); err != nil {
			return nil, err
		}
	}
	base := orderPath + "/" + current.ID
	switch current.State {
	case "authorized", "verified", "capture_pending":
		if err := step(base+"/verify-capture", nil); err != nil {
			return nil, err
		}
	}
	if current.State == "captured" || current.State == "ledger_pending" {
		if err := step(base+"/reconcile", nil); err != nil {
			return nil, err
		}
	}
	if current.State != "reconciled" {
		return nil, errors.New("sandbox order has no reconciled delivery")
	}
	return a.collect(ctx, ticket{proof: proof, order: current})
}

func (a *adapter) collect(ctx context.Context, t ticket) (*result, error) {
	raw, err := a.request(ctx, "GET", orderPath+"/"+t.order.ID+"/result", nil, t.proof, "application/zip", bundle.MaxBytes)
	if err != nil {
		return nil, err
	}
	digest := contract.Digest(raw)
	if t.hash != "" && t.hash != digest {
		return nil, bundle.ErrInvalid
	}
	report, images, err := bundle.Read(raw, t.order.Input, t.order.VerificationID, contract.Digest([]byte(t.proof)))
	if err != nil {
		return nil, err
	}
	t.hash = digest
	a.tickets[report.ID] = t
	return &result{report: report, images: images, archive: raw, ticket: &t}, nil
}

func (a *adapter) accept(ctx context.Context, id, hash string) (object, error) {
	t, ok := a.tickets[id]
	if !ok || hash != t.hash {
		return nil, errors.New("review the exact delivered ZIP before acceptance")
	}
	body, _ := json.Marshal(object{"result_sha256": hash})
	raw, err := a.request(ctx, "POST", orderPath+"/"+t.order.ID+"/accept", body, t.proof, jsonType, maxReceiptBytes)
	if err != nil {
		return nil, err
	}
	var receipt struct {
		Order string `json:"order_id"`
		Hash  string `json:"result_sha256"`
		ID    string `json:"receipt_id"`
		Mode  string `json:"mode"`
	}
	if json.Unmarshal(raw, &receipt) != nil || receipt.Order != t.order.ID || receipt.Hash != hash || receipt.ID == "" || receipt.Mode != sandboxMode {
		return nil, errors.New("sandbox acceptance receipt did not match delivery")
	}
	return content(receipt, false), nil
}
