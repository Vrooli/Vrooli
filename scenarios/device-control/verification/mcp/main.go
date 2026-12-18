// Command mcp exposes one anonymous page check over stdio. By default it is a
// client of the Device Control private OS socket. Explicit service mode
// supports retrieval, local rehearsal or one caller-authorized x402 check.
package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/vrooli/cli-core/mcpstdio"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

type object = map[string]any

const (
	tool          = "website-verification"
	readTool      = tool + "-result"
	quoteTool     = tool + "-quote"
	acceptTool    = tool + "-accept"
	repeatTool    = tool + "-repeat"
	orderTool     = tool + "-order"
	challengeTool = tool + "-site-challenge"
	walletTool    = tool + "-x402-challenge"
	preflightTool = tool + "-preflight"
)

type adapter struct {
	owner      contract.OwnerClient
	base       string
	client     *http.Client
	service    bool
	remote     bool
	purchase   *purchase
	readOnly   bool
	sandboxPin string
	resumable  bool
	imported   *ticket
	cap        int64
	seed       [32]byte
	tickets    map[string]ticket
}

func (a *adapter) derive(label, value string) string {
	h := hmac.New(sha256.New, a.seed[:])
	fmt.Fprint(h, label, "/", value)
	return hex.EncodeToString(h.Sum(nil))
}

func (a *adapter) serve(ctx context.Context, in io.Reader, out io.Writer) error {
	return mcpstdio.Server{
		Name: "device-control-verification", Version: "1.0.0",
		Tools: a.tools(), Call: a.call, MaxRequestBytes: maxRPCBytes, CallTimeout: time.Minute,
	}.Serve(ctx, in, out)
}

func (a *adapter) tools() []object {
	text := object{"type": "string", "minLength": 1, "maxLength": contract.MaxTextLength}
	id := object{"type": "string", "format": "uuid"}
	schema := func(fields object, required ...string) object {
		return object{"type": "object", "properties": fields, "required": append([]string{}, required...), "additionalProperties": false}
	}
	input := schema(object{
		"url":         object{"type": "string", "maxLength": contract.MaxURLLength, "description": "An approved anonymous HTTPS URL, fixture://healthy or fixture://broken."},
		"profile":     object{"type": "string", "enum": []string{"quick", "standard"}},
		"expect_text": text, "interaction": schema(object{"click": text, "expect_text": text}, "click", "expect_text"),
	}, "url", "profile")
	summary := "Run one local Chromium check. Quick covers desktop. Standard adds mobile emulation. Optional interaction must reveal new exact text."
	if a.service {
		summary = "Simulate one LPBS checkout and collect the verified report. No live payment. " + summary
	}
	if a.purchase != nil {
		summary = "Submit or recover the exact host-approved x402 check. Fresh checkout spends the wallet authorization. No other input or order is allowed."
		input["properties"].(object)["url"].(object)["description"] = "The exact HTTPS URL in the host plan."
	}
	views := []string{"desktop", "mobile"}
	if a.service {
		views = append(views, "archive")
	}
	get := object{"name": readTool, "description": "Read a report by id. Add viewport for its verified JPEG.", "inputSchema": schema(object{"id": id, "viewport": object{"type": "string", "enum": views}}, "id")}
	quote := object{"name": quoteTool, "description": "Read the current price and browser slots. This does not reserve capacity or place an order.", "inputSchema": schema(object{})}
	if a.readOnly {
		if a.imported == nil {
			return []object{quote}
		}
		return []object{quote, {"name": orderTool, "description": "Retrieve the previously authorized order configured by this client host.", "inputSchema": schema(object{})}, get}
	}
	action := object{"name": tool, "description": summary, "inputSchema": input}
	repeat := object{"name": repeatTool, "description": "Repeat one completed check with the same input and a fresh request key. Compare checks and screenshots.", "inputSchema": schema(object{"previous_id": id, "input": input}, "previous_id", "input")}
	tools := []object{action, get, repeat}
	if !a.service {
		return tools
	}
	challenge := object{"name": challengeTool, "description": "Request an expiring public site grant for one HTTPS check. Keep the same host key through preflight and checkout. No order.", "inputSchema": input}
	preflight := object{"name": preflightTool, "description": "Check the operator allowlist, available worker and site-published buyer grant. No browser job, order or reservation.", "inputSchema": input}
	accept := object{"name": acceptTool, "description": "Acknowledge a reviewed ZIP by report ID and digest.", "inputSchema": schema(object{
		"id": id, "result_sha256": object{"type": "string", "pattern": "^[a-f0-9]{64}$"},
	}, "id", "result_sha256")}
	if a.purchase == nil {
		return append(tools, quote, challenge, preflight, accept)
	}
	wallet := object{"name": walletTool, "description": "Prepare the exact challenge for the host wallet without submitting payment. Never take wallet data in chat.", "inputSchema": schema(object{})}
	recover := object{"name": orderTool, "description": "Recover this plan's existing settlement and report without submitting a payment.", "inputSchema": schema(object{})}
	tools = []object{quote, challenge, preflight, wallet, recover, get, accept}
	if a.purchase.wallet != "" {
		tools = append(tools, action)
	}
	return tools
}

func content(payload any, isError bool) object {
	text, _ := json.Marshal(payload)
	return object{"content": []object{{"type": "text", "text": string(text)}}, "structuredContent": payload, "isError": isError}
}

func strict(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return errors.New("invalid tool arguments")
	}
	return nil
}

func (a *adapter) call(ctx context.Context, q mcpstdio.Call) (object, error) {
	if a.service && a.client == nil {
		return nil, errNoService
	}
	args := q.Arguments
	switch q.Name {
	case walletTool:
		if a.purchase != nil && strict(args, &struct{}{}) == nil {
			review, err := a.walletChallenge(ctx)
			if err != nil {
				return nil, err
			}
			return content(review, false), nil
		}
	case tool, repeatTool, challengeTool, preflightTool:
		if q.Name == tool && a.purchase != nil && a.purchase.wallet == "" {
			return nil, errWalletRequired
		}
		if q.Name == repeatTool && a.purchase != nil {
			return nil, errors.New("a fresh paid check requires a separate host plan")
		}
		var repeat struct {
			PreviousID string          `json:"previous_id"`
			Input      json.RawMessage `json:"input"`
		}
		if q.Name == repeatTool {
			if strict(args, &repeat) != nil || !contract.ValidID(repeat.PreviousID) {
				return nil, errors.New("supply a previous id and identical input")
			}
			args = repeat.Input
		}
		in, err := contract.ParseInput(args)
		if err != nil {
			return nil, err
		}
		key, err := q.MetadataString("io.vrooli/idempotencyKey")
		if err != nil {
			return nil, err
		}
		if a.purchase != nil {
			if key == "" {
				key = a.purchase.Key
			}
			if !a.purchase.matches(in, key) {
				return nil, errors.New("check does not match the host plan")
			}
		}
		if a.service && !in.Fixture() && key == "" {
			return nil, errors.New("use the same host-supplied io.vrooli/idempotencyKey through site authorization and checkout")
		}
		if key == "" {
			key = "mcp:" + a.derive("request", string(q.ID))
		}
		if !contract.ValidKey(key) {
			return nil, errors.New("invalid idempotency key")
		}
		if q.Name == challengeTool || q.Name == preflightTool {
			return a.checkSite(ctx, in, key, q.Name == challengeTool)
		}
		var prior contract.Report
		if repeat.PreviousID != "" {
			if a.service {
				t, ok := a.tickets[repeat.PreviousID]
				if !ok {
					return nil, errors.New("previous order outside this MCP session")
				}
				delivery, err := a.collect(ctx, t)
				if err != nil {
					return nil, err
				}
				prior = delivery.report
			} else {
				prior, err = a.owner.Get(ctx, repeat.PreviousID)
			}
			if err != nil || !prior.ValidFor(in, prior.Key) || prior.Key == key {
				return nil, errors.New("repeat requires identical input, a completed result and a fresh key")
			}
		}
		r, err := a.run(ctx, in, key)
		if err != nil {
			return nil, err
		}
		if repeat.PreviousID != "" && (r.report.Status == contract.Passed || r.report.Status == contract.Failed) {
			diff, err := contract.Compare(prior, r.report)
			if err != nil {
				return nil, err
			}
			return r.response(&diff), nil
		}
		return r.response(nil), nil
	case orderTool:
		if p := a.purchase; p != nil && strict(args, &struct{}{}) == nil {
			r, err := a.serviceOrder(ctx, p.Input, p.Key, false)
			if err != nil {
				return nil, err
			}
			return r.response(nil), nil
		}
		if a.imported != nil && strict(args, &struct{}{}) == nil {
			r, err := a.recoverOrder(ctx)
			if err != nil {
				return nil, err
			}
			return r.response(nil), nil
		}
	case readTool:
		var request struct {
			ID   string `json:"id"`
			View string `json:"viewport"`
		}
		if strict(args, &request) != nil || !contract.ValidID(request.ID) {
			return nil, errors.New("provide the report id")
		}
		return a.read(ctx, request.ID, request.View)
	case quoteTool:
		if a.service && strict(args, &struct{}{}) == nil {
			price, err := a.quote(ctx)
			if err != nil {
				return nil, err
			}
			return content(price, false), nil
		}
	case acceptTool:
		if a.service && !a.readOnly {
			var request struct {
				ID   string `json:"id"`
				Hash string `json:"result_sha256"`
			}
			if err := strict(args, &request); err != nil {
				return nil, err
			}
			return a.accept(ctx, request.ID, request.Hash)
		}
	}
	return nil, errors.New("unsupported tool or input")
}
