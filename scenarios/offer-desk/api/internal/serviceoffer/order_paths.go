package serviceoffer

import "encoding/json"

// orderPaths describes only the LPBS rehearsal operations that exist. The
// proposed public service and checkout paths are discovery metadata.
func orderPaths(offer Record) map[string]any {
	type object = map[string]any
	const base = "/api/v1/service-orders"
	response := func(description string) object {
		return object{"200": object{"description": description}}
	}
	fixed := func(value any) object { return object{"const": value} }
	body := func(schema object) object {
		return object{"required": true, "content": object{"application/json": object{"schema": schema}}}
	}
	query := func(name string, value any) object {
		return object{"name": name, "in": "query", "required": true, "schema": fixed(value)}
	}
	var input object
	_ = json.Unmarshal(offer.IntakeSchema, &input) // Project has validated the object schema.
	input["additionalProperties"] = false
	door := fixed(DoorBrowserAgent)
	if offer.ID == "website-verification" {
		doors := []string{DoorBrowser, DoorBrowserAgent, DoorMCP, DoorAgentManager}
		if supportedSandboxDoor(offer, DoorX402) {
			doors = append(doors, DoorX402)
		}
		door = object{"enum": doors}
	}
	properties := object{
		"offer_id": fixed(offer.ID), "offer_version": fixed(offer.Version), "door": door,
		"idempotency_key": object{"type": "string", "minLength": 1}, "job_input": input,
	}
	post := object{
		"operationId": offer.MCPToolName, "summary": offer.Summary,
		"x-vrooli-offer-id": offer.ID, "x-vrooli-price-id": offer.X402PriceID, "x-vrooli-payment-mode": "test",
		"requestBody": body(object{"type": "object", "additionalProperties": false,
			"required": []string{"offer_id", "offer_version", "door", "idempotency_key", "job_input"}, "properties": properties}),
		"responses": response("Authorized sandbox order and job identifiers"),
	}
	paths := object{
		base + "/offer": object{"get": object{
			"operationId": "quote", "security": []any{},
			"parameters": []any{query("offer_id", offer.ID), query("offer_version", offer.Version)},
			"responses":  response("Staged price in minor currency units"),
		}},
		base: object{"post": post},
	}
	if offer.ID != "website-verification" {
		return paths
	}
	retention := object{"X-Verification-Retention-Hours": object{"schema": fixed(offer.Delivery.RetrievalHours), "description": "Retrieval hours from the first seller reconciliation"}}
	expiry := object{"schema": object{"type": "string", "format": "date-time"}, "description": "Exclusive UTC retrieval deadline once reconciled"}
	gone := object{"description": "The private evidence has expired or been removed"}
	offerOp := paths[base+"/offer"].(object)["get"].(object)
	offerOp["responses"].(object)["200"].(object)["headers"] = retention
	paths[base+"/availability"] = object{"get": object{
		"operationId": "verificationCapacity", "security": []any{},
		"summary":    "Read the staged quote and current verifier slots without creating an order",
		"parameters": []any{query("offer_id", offer.ID), query("offer_version", offer.Version)},
		"responses": object{
			"200": object{"description": "Sandbox observation only. A slot is not reserved.", "headers": retention, "content": object{"application/json": object{"schema": object{
				"type": "object", "additionalProperties": false,
				"required": []string{"offer_id", "offer_version", "amount_minor", "currency", "mode", "capacity"},
				"properties": object{
					"offer_id": fixed(offer.ID), "offer_version": fixed(offer.Version), "mode": fixed("sandbox"),
					"amount_minor": fixed(offer.ProposedPrice.AmountMinor), "currency": fixed(offer.ProposedPrice.Currency),
					"capacity": object{"type": "object", "additionalProperties": false, "required": []string{"status", "available", "slots"}, "properties": object{
						"status": object{"enum": []string{"ready", "busy", "unavailable"}}, "available": object{"type": "integer", "minimum": 0}, "slots": object{"type": "integer", "minimum": 0},
					}},
				},
			}}}},
			"404": object{"description": "Offer version unavailable for test checkout"},
			"503": object{"description": "Authoritative quote unavailable"},
		},
	}}
	// Site authorization never receives a payment or allocates an order. Its
	// bearer proof is the same private namespace used for the later order.
	siteBody := body(object{
		"type": "object", "additionalProperties": false,
		"required": []string{"offer_id", "offer_version", "job_input"},
		"properties": object{
			"offer_id": fixed(offer.ID), "offer_version": fixed(offer.Version),
			"job_input": object{"allOf": []any{input, object{"properties": object{"url": object{"pattern": "^https://"}}}}},
		},
	})
	hash := object{"type": "string", "pattern": "^[a-f0-9]{64}$"}
	site := func(name, summary string, fields object) object {
		responseFields := object{"offer_id": fixed(offer.ID), "offer_version": fixed(offer.Version), "mode": fixed("sandbox")}
		required := []string{"offer_id", "offer_version", "mode"}
		for _, key := range []string{"path", "grant", "status", "reason"} {
			if value, ok := fields[key]; ok {
				responseFields[key] = value
				required = append(required, key)
			}
		}
		return object{"post": object{
			"operationId": name, "summary": summary, "requestBody": siteBody,
			"responses": object{
				"200": object{"description": "Sandbox observation without an order or payment", "content": object{
					"application/json": object{"schema": object{"type": "object", "additionalProperties": false, "required": required, "properties": responseFields}},
				}},
				"400": object{"description": "Require one HTTPS job without payment information"},
				"403": object{"description": "Missing or invalid buyer proof"},
				"503": object{"description": "Quote or verification authority unavailable"},
			},
		}}
	}
	paths[base+"/site-challenge"] = site("verificationSiteChallenge", "Prepare a one-hour public grant for this buyer and exact check", object{
		"path": object{"type": "string", "pattern": "^/[.]well-known/vrooli-website-verification/[a-f0-9]{64}[.]json$"},
		"grant": object{"type": "object", "additionalProperties": false, "required": []string{"version", "binding", "input_sha256", "expires_at"},
			"properties": object{"version": fixed(1), "binding": hash, "input_sha256": hash, "expires_at": object{"type": "string", "format": "date-time"}}},
	})
	paths[base+"/preflight"] = site("verificationSitePreflight", "Check the approved origin, current public grant and worker availability", object{
		"status": object{"enum": []string{"ready", "denied", "busy", "unavailable"}}, "reason": object{"type": "string"},
	})
	paths[base+"/recover"] = object{"post": object{
		"operationId": "recoverVerificationOrder",
		"summary":     "Read the original order with its buyer proof and request key after a lost reply",
		"requestBody": body(object{"type": "object", "additionalProperties": false, "required": []string{"idempotency_key"},
			"properties": object{"idempotency_key": properties["idempotency_key"]}}),
		"responses": object{
			"200": object{"description": "Original private order including its job input. No reservation, execution or payment.", "headers": object{"X-Verification-Expires-At": expiry}},
			"410": gone,
			"400": object{"description": "Expected a single order key without payment data"},
			"403": object{"description": "Missing or invalid buyer proof"},
			"404": object{"description": "No order matches both the buyer and the key"},
			"503": object{"description": "Order storage unavailable. Retry the same lookup."},
		},
	}}
	properties["agent_manager_run_id"] = object{"type": "string", "format": "uuid", "description": "Required only for agent_manager_x402."}
	post["parameters"] = []any{object{"name": "Payment-Signature", "in": "header", "schema": object{"type": "string"}, "description": "Both x402 doors return Payment-Required before a signature is supplied. The direct x402 door takes no Agent Manager run ID and executes and settles in one signed retry."}}
	headers := func(name, description string) object {
		return object{name: object{"schema": object{"type": "string"}, "description": description}}
	}
	responses := post["responses"].(object)
	responses["402"] = object{"description": "Test x402 challenge or refused payment", "headers": headers("Payment-Required", "Base64 x402 v2 requirements on an unsigned checkout.")}
	responses["200"] = object{"description": "Direct x402 returns a settled sandbox order. Other doors return authorization. Call reconcile before retrieving the private ZIP.", "headers": headers("Payment-Response", "Base64 x402 v2 receipt on a confirmed settlement only.")}
	responses["503"] = object{"description": "Keep the original buyer proof, request key and signature. Recover the order before retrying the identical signed request."}
	for _, op := range []struct{ suffix, method, name, description string }{
		{"", "get", "getOrder", "Buyer-bound order status"},
		{"/verify-capture", "post", "verifyCapture", "Run the job and capture only a complete, verified report"},
		{"/cancel", "post", "cancelVerification", "Void an authorized order before verification commits. A pending capture cannot be canceled."},
		{"/refund-review", "post", "requestRefundReview", "Record a seller review request for a confirmed sandbox x402 capture"},
		{"/refund", "post", "refundLocalTest", "Offset a local test capture only. The x402 doors cannot transfer a refund."},
		{"/reconcile", "post", "reconcile", "Link the accepted seller posting"},
		{"/result", "get", "result", "Private ZIP with X-Content-SHA256"},
		{"/accept", "post", "accept", "Acknowledge the issued ZIP digest"},
	} {
		operation := object{"operationId": op.name, "responses": response(op.description)}
		if op.name == "requestRefundReview" {
			operation["responses"] = object{
				"200": object{"description": "Seller review complete. manual_return_required or declined. No funds moved and no reversal was booked."},
				"202": object{"description": "One durable sandbox request for review. No funds moved and no refund was granted."},
				"409": object{"description": "No confirmed x402 capture"},
			}
		}
		if op.name == "accept" {
			operation["requestBody"] = body(object{"type": "object", "additionalProperties": false, "required": []string{"result_sha256"},
				"properties": object{"result_sha256": object{"type": "string", "pattern": "^[0-9a-f]{64}$"}}})
		}
		responses := operation["responses"].(object)
		responses["410"] = gone
		if op.name == "getOrder" || op.name == "reconcile" {
			responses["200"].(object)["headers"] = object{"X-Verification-Expires-At": expiry}
		}
		paths[base+"/{order_id}"+op.suffix] = object{
			"parameters": []any{object{"name": "order_id", "in": "path", "required": true, "schema": object{"type": "string", "format": "uuid"}}},
			op.method:    operation,
		}
	}
	result := paths[base+"/{order_id}/result"].(object)
	result["get"].(object)["responses"] = object{
		"200": object{"description": "Buyer-only ZIP, available for 24 hours after reconciliation", "headers": object{
			"X-Content-SHA256":          object{"schema": object{"type": "string", "pattern": "^[0-9a-f]{64}$"}},
			"X-Verification-Checks":     object{"schema": object{"type": "string"}, "description": "Checks passed over total"},
			"X-Verification-Expires-At": expiry,
		}},
		"409": object{"description": "No reconciled delivery"},
		"410": gone,
		"422": object{"description": "The verified bytes are unavailable. Preserve the receipt and request seller review."},
	}
	result["delete"] = object{"operationId": "eraseVerification", "summary": "Revoke the buyer delivery and remove its evidence. Accounting receipts remain.", "responses": object{
		"200": object{"description": "Original worker and seller evidence removed"},
		"202": object{"description": "Buyer access closed. Worker cleanup awaits confirmation."},
		"403": object{"description": "Invalid buyer proof"},
		"409": object{"description": "Unresolved order. Cancel an unverified authorization or recover settlement before deletion."},
	}}
	return paths
}
