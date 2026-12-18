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
		ID: "coding_backup_restart", Path: "/api/v1/coding-backup/restart", Method: "POST",
		Summary:     "Restart a session using an eligible backup source",
		Description: "Starts a replacement local session from a bounded summary, leaving the original session available for reference.",
		Category:    "coding_backup",
		Request: &module.Schema{Type: "object", Properties: map[string]string{
			"session_id": "string", "source": "credits | subscription", "harness": "string (optional)",
		}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "name": "string"}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_body", Description: "Restart body is not valid JSON"},
			{Status: 413, Code: "request_too_large", Description: "Restart body exceeds the allowed size"},
			{Status: 400, Code: "invalid_argument", Description: "A session or valid backup source is required"},
			{Status: 401, Code: "unauthorized", Description: "A signed-in owner is required"},
			{Status: 404, Code: "session_not_found", Description: "The requested session is unavailable to this owner"},
			{Status: 409, Code: "session_state_conflict", Description: "The session is not eligible for this backup restart"},
			{Status: 503, Code: "dependency_unavailable", Description: "Session storage or creation is unavailable"},
		},
		RESTException: module.BrowserRESTException("Coding backup remains a browser REST surface while its handlers are migrated."),
	},
}
