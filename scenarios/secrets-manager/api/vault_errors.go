package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

// Match wrapped errors in priority order, including errors.Join.
var vaultResponses = []struct {
	cause  error
	status int
	code   string
}{
	{errDailyLimit, http.StatusTooManyRequests, "daily_limit_reached"},
	{errVaultLocked, http.StatusLocked, "vault_locked"},
	{errVaultKeyMissing, http.StatusServiceUnavailable, "recovery_required"},
	{errItemConflict, http.StatusConflict, "revision_conflict"},
	{errDecisionConflict, http.StatusConflict, "decision_conflict"},
	{errRecoveryEpochConflict, http.StatusConflict, "recovery_epoch_conflict"},
	{errAssuranceRequired, http.StatusPreconditionRequired, "assurance_required"},
	{errAccessDenied, http.StatusForbidden, "access_denied"},
	{errOwnerAuthMissing, http.StatusServiceUnavailable, "owner_auth_unconfigured"},
	{errWorkspaceEnrolled, http.StatusConflict, "workspace_already_enrolled"},
	{errMemberExists, http.StatusConflict, "workspace_member_exists"},
	{sql.ErrNoRows, http.StatusNotFound, "not_found"},
}

func vaultErrorResponse(err error) (int, string) {
	for _, entry := range vaultResponses {
		if errors.Is(err, entry.cause) {
			return entry.status, entry.code
		}
	}
	for _, invalid := range []string{"required", "unsupported", "must be", "invalid"} {
		if strings.Contains(err.Error(), invalid) {
			return http.StatusBadRequest, "invalid_request"
		}
	}
	return http.StatusInternalServerError, "internal_error"
}

func writeVaultError(w http.ResponseWriter, err error) {
	status, code := vaultErrorResponse(err)
	writeJSON(w, status, map[string]any{"error": code, "message": err.Error()})
}
