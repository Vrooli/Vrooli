package main

import (
	"context"
	"net/http"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
)

// The product shows declarations from the project manifest. Resolve and
// provision stay with the host authority, so rotations never create vault copies.
type projectCredential struct {
	Consumers []string `json:"consumers,omitempty"`
	Identity  string   `json:"identity"`
	Field     string   `json:"field"`
	Label     string   `json:"label"`
	Required  bool     `json:"required"`
	State     string   `json:"state"`
}

func projectCredentialInventory(ctx context.Context, client credentialclient.Client) ([]projectCredential, error) {
	refs, err := client.List(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]projectCredential, 0, len(refs))
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row := projectCredential{Consumers: uniqueStrings(ref.ConsumerRefs), Identity: ref.LogicalID, Field: ref.Field, Label: ref.Label, Required: ref.Required, State: "unavailable"}
		status, err := client.Status(ctx, ref.LogicalID, ref.Field)
		if err == nil && status.ProviderState == "available" && status.ProviderDetail == "" {
			row.State = "missing"
			if status.Configured {
				row.State = "configured"
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (h *passwordManagerHandlers) projectCredentials(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	vault, err := h.manager.ensureVault(r.Context(), workspace, "personal")
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if vault.Status != "unlocked" {
		writeVaultError(w, errVaultLocked)
		return
	}
	authority, err := credentialauthority.Default()
	if err == nil {
		scope := credentialclient.Scope{IncludeProject: true, Scenarios: []string{}, Resources: []string{}}
		client, clientErr := credentialclient.NewClient(credentialclient.ClientOptions{Authority: authority, Root: getVrooliRoot(), DescriptorScope: &scope})
		if clientErr == nil {
			if rows, listErr := projectCredentialInventory(r.Context(), client); listErr == nil {
				writeJSON(w, http.StatusOK, map[string]any{"credentials": rows})
				return
			}
		}
	}
	http.Error(w, "Project credential inventory unavailable", http.StatusServiceUnavailable)
}
