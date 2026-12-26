package main

import (
	"net/http"
	"strconv"
	"time"
)

func (h *passwordManagerHandlers) audit(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeWorkspaceDetails(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityAuditRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	page, err := strconv.ParseUint(r.URL.Query().Get("page"), 10, 31)
	if err != nil || page == 0 {
		page = 1
	}
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit < 1 || limit > 200 {
		limit = 100
	}
	events, err := h.manager.auditPage(r.Context(), workspace, int(page), limit)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events, "integrity": auditIntegritySummary(events), "page": page, "limit": limit})
}

func auditIntegritySummary(events []auditEvent) string {
	for _, event := range events {
		if event.IntegrityStatus == "tampered" {
			return "tampered"
		}
	}
	for _, event := range events {
		if event.IntegrityStatus == "unknown" {
			return "unknown"
		}
	}
	return "verified"
}

func (h *passwordManagerHandlers) auditExport(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeWorkspaceDetails(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityAuditRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	events, err := h.manager.listAudit(r.Context(), workspace)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="audit-export.json"`)
	writeJSON(w, http.StatusOK, map[string]any{
		"version":        1,
		"workspace_id":   workspace,
		"exported_at":    time.Now().UTC(),
		"integrity":      auditIntegritySummary(events),
		"events":         events,
		"payload_policy": "metadata_only",
	})
}
