// Package codingbackup describes the browser-facing coding-backup controls.
package codingbackup

import "web-console/internal/module"

// Endpoints documents the legacy REST surface until its handlers move into a
// mounted API module. The routes and descriptors stay together so the
// generated endpoint inventory remains the contract source for these actions.
var Endpoints = []module.EndpointDescriptor{
	{
		ID: "coding_backup_status", Path: "/api/v1/coding-backup", Method: "GET",
		Summary:     "Read coding backup eligibility and consent",
		Description: "Returns the current harness limit, saved owner consent, and the resulting backup decision. Session-specific status is limited to sessions owned by the signed-in user.",
		Category:    "coding_backup",
		Response: &module.Schema{Type: "object", Properties: map[string]string{
			"revocation_pending": "bool", "on_credits": "bool", "limit": "CodingLimit", "consent": "CodingBackupConsent | null", "decision": "string",
		}},
		Errors: []module.ErrorDesc{
			{Status: 401, Code: "unauthorized", Description: "A signed-in owner is required"},
			{Status: 404, Code: "session_not_found", Description: "The requested session is unavailable to this owner"},
			{Status: 503, Code: "dependency_unavailable", Description: "Session storage is unavailable"},
		},
		RESTException: module.BrowserRESTException("Coding backup remains a browser REST surface while its handlers are migrated."),
	},
	{
		ID: "coding_backup_consent", Path: "/api/v1/coding-backup", Method: "POST",
		Summary:     "Save owner-authorized coding backup consent",
		Description: "Stores bounded consent for a harness, credits account, model, spend cap, and expiry. Provider credentials and diagnostics are never returned.",
		Category:    "coding_backup",
		Request: &module.Schema{Type: "object", Properties: map[string]string{
			"harness": "string", "account": "string", "model": "string", "max_credits": "int64", "expires_at": "RFC3339 timestamp", "automatic": "bool",
		}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{
			"harness": "string", "account": "string", "model": "string", "max_credits": "int64", "expires_at": "RFC3339 timestamp", "automatic": "bool",
		}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_body", Description: "Consent body is not valid JSON"},
			{Status: 413, Code: "request_too_large", Description: "Consent body exceeds the allowed size"},
			{Status: 401, Code: "unauthorized", Description: "A signed-in owner is required"},
			{Status: 401, Code: "subscription_sign_in_required", Description: "Sign in to the subscription account before using credits"},
			{Status: 400, Code: "invalid_argument", Description: "Consent, account, or model is invalid or ineligible"},
			{Status: 403, Code: "permission_denied", Description: "Consent requires the signed-in owner"},
			{Status: 402, Code: "credits_required", Description: "The selected account cannot fund this operation"},
			{Status: 429, Code: "resource_limit_reached", Description: "The selected account reached a usage limit"},
			{Status: 404, Code: "session_not_found", Description: "The requested session is unavailable to this owner"},
			{Status: 502, Code: "credential_operation_failed", Description: "Credits eligibility could not be confirmed"},
			{Status: 503, Code: "credential_authority_unavailable", Description: "Consent could not be saved or prior backup keys could not be revoked"},
			{Status: 503, Code: "subscription_authority_unavailable", Description: "The subscription authority could not verify the account"},
		},
		RESTException: module.BrowserRESTException("Coding backup remains a browser REST surface while its handlers are migrated."),
	},
	{
		ID: "coding_backup_revoke", Path: "/api/v1/coding-backup", Method: "DELETE",
		Summary:     "Revoke coding backup consent",
		Description: "Revokes saved backup consent and prevents new backup launches while revocation is pending.",
		Category:    "coding_backup",
		Errors: []module.ErrorDesc{
			{Status: 401, Code: "unauthorized", Description: "A signed-in owner is required"},
			{Status: 404, Code: "session_not_found", Description: "The requested session is unavailable to this owner"},
			{Status: 503, Code: "credential_authority_unavailable", Description: "Backup key revocation is pending"},
		},
		RESTException: module.BrowserRESTException("Coding backup remains a browser REST surface while its handlers are migrated."),
	},
	{
		ID: "coding_backup_offer", Path: "/api/v1/coding-backup/offer", Method: "GET",
		Summary:     "Read the ways to continue a session after a plan limit",
		Description: "Composes the continuation offer for one owned session from its owners: the confirmed harness limit, model-policy routes the harness can reach, probed local runtimes, installed harnesses that can use credits, and the LPBS credit account, balance, caps, top-ups and plans. Routes are ranked by the policy in coding_continuation_policy.json; primary names the single recommended route. Prices and credit conversions come only from the live LPBS catalog.",
		Category:    "coding_backup",
		Response: &module.Schema{Type: "object", Properties: map[string]string{
			"state": "clear | limited | on_credits | revocation_pending", "harness": "string", "harness_name": "string", "limit": "CodingLimit",
			"primary": "route id", "routes": "ContinuationRoute[]", "credits": "CreditTerms | null", "consent": "CodingBackupConsent | null", "funding": "{route_id, state: awaiting | credited, cents, currency} | null",
		}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "A session is required"},
			{Status: 401, Code: "unauthorized", Description: "A signed-in owner is required"},
			{Status: 404, Code: "session_not_found", Description: "The requested session is unavailable to this owner"},
			{Status: 503, Code: "dependency_unavailable", Description: "Session storage is unavailable"},
		},
		RESTException: module.BrowserRESTException("Coding backup remains a browser REST surface while its handlers are migrated."),
	},
	{
		ID: "coding_backup_continue", Path: "/api/v1/coding-backup/continue", Method: "POST",
		Summary:     "Continue a session on one offered route",
		Description: "Re-derives the offer, accepts only a route it still contains, records the bounded credit consent the sheet stated when the route uses credits, and starts a replacement session from a bounded summary. The original session stays available. Idempotent per session and route.",
		Category:    "coding_backup",
		Request: &module.Schema{Type: "object", Properties: map[string]string{
			"session_id": "string", "route_id": "string", "cap_credits": "int64 (optional; one of the offered caps)", "automatic": "bool (optional)",
		}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "name": "string", "route_id": "string"}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_body", Description: "Continue body is not valid JSON"},
			{Status: 413, Code: "request_too_large", Description: "Continue body exceeds the allowed size"},
			{Status: 400, Code: "invalid_argument", Description: "A session is required or the cap is not one offered"},
			{Status: 401, Code: "unauthorized", Description: "A signed-in owner is required"},
			{Status: 401, Code: "subscription_sign_in_required", Description: "Sign in to Vrooli before continuing on credits"},
			{Status: 402, Code: "credits_required", Description: "The credits account cannot fund this continuation"},
			{Status: 404, Code: "session_not_found", Description: "The requested session is unavailable to this owner"},
			{Status: 409, Code: "session_state_conflict", Description: "The route is no longer offered or the session could not be started"},
			{Status: 503, Code: "dependency_unavailable", Description: "Session storage or creation is unavailable"},
			{Status: 503, Code: "credential_authority_unavailable", Description: "Credit consent could not be saved"},
		},
		RESTException: module.BrowserRESTException("Coding backup remains a browser REST surface while its handlers are migrated."),
	},
	{
		ID: "coding_backup_funding", Path: "/api/v1/coding-backup/funding", Method: "POST",
		Summary:     "Open checkout to fund a credit continuation",
		Description: "Validates the chosen top-up or plan against the live LPBS catalog, creates an LPBS checkout session for the signed-in business account, and remembers the pending purchase so the offer reports funding as credited once the balance rises. Returns only the checkout URL.",
		Category:    "coding_backup",
		Request: &module.Schema{Type: "object", Properties: map[string]string{
			"session_id": "string", "route_id": "string", "price_id": "string", "amount_cents": "int64 (variable top-ups only)",
		}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"url": "https checkout URL", "route_id": "string"}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_body", Description: "Funding body is not valid JSON"},
			{Status: 413, Code: "request_too_large", Description: "Funding body exceeds the allowed size"},
			{Status: 400, Code: "invalid_argument", Description: "The price or amount is not offered"},
			{Status: 401, Code: "unauthorized", Description: "A signed-in owner is required"},
			{Status: 401, Code: "subscription_sign_in_required", Description: "Sign in to Vrooli before adding credits"},
			{Status: 404, Code: "session_not_found", Description: "The requested session is unavailable to this owner"},
			{Status: 409, Code: "session_state_conflict", Description: "Credits are not offered for this session"},
			{Status: 502, Code: "upstream_failed", Description: "LPBS returned an unusable checkout URL"},
			{Status: 503, Code: "subscription_authority_unavailable", Description: "LPBS could not open checkout"},
		},
		RESTException: module.BrowserRESTException("Coding backup remains a browser REST surface while its handlers are migrated."),
	},
}
