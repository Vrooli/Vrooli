package main

import "net/http"

// A workspace-wide feed can refer to several vaults. While any of them is
// locked, callers can still use the count-only summary and Everyone out.
func (h *passwordManagerHandlers) authorizeWorkspaceDetails(r *http.Request) error {
	if err := h.authorize(r); err != nil {
		return err
	}
	workspace, _ := requestIdentity(r)
	return h.manager.checkWorkspaceLock(r.Context(), workspace)
}
