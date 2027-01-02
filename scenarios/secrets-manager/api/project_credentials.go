package main

import (
	"context"
	"net/http"
	"strings"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
)

// The product shows the declared host credential inventory. Resolve and
// provision stay with the host authority, so rotations never create vault copies.
// In open testing mode the row also carries the credential value so the operator
// can see and manage everything; in strict mode the value is left empty.
type projectCredential struct {
	Consumers  []string `json:"consumers,omitempty"`
	Identity   string   `json:"identity"`
	Field      string   `json:"field"`
	Label      string   `json:"label"`
	Required   bool     `json:"required"`
	Configured bool     `json:"configured"`
	State      string   `json:"state"`
	Provider   string   `json:"provider,omitempty"`
	Value      string   `json:"value,omitempty"`
	// Attention is the informational status flag declared on the credential.
	// It is display metadata only: nothing here rotates, purges or deletes a
	// credential because it is set.
	Attention string `json:"attention,omitempty"`
}

// projectCredentialInventory lists the declared host credentials. When
// includeValues is set (open testing mode) the value of every configured
// credential is resolved from the host authority and returned alongside the
// metadata. In strict mode the values stay out of the response.
func projectCredentialInventory(ctx context.Context, client credentialclient.Client, includeValues bool) ([]projectCredential, error) {
	refs, err := client.List(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]projectCredential, 0, len(refs))
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row := projectCredential{Consumers: uniqueStrings(ref.ConsumerRefs), Identity: ref.LogicalID, Field: ref.Field, Label: ref.Label, Required: ref.Required, Attention: ref.Attention, State: "unavailable"}
		status, err := client.Status(ctx, ref.LogicalID, ref.Field)
		if err == nil {
			row.Provider = status.Provider
			row.Configured = status.Configured
			if status.ProviderState == "available" && status.ProviderDetail == "" {
				row.State = "missing"
				if status.Configured {
					row.State = "configured"
				}
			}
		}
		if includeValues && row.Configured {
			if value, resolveErr := client.Resolve(ctx, ref.LogicalID, ref.Field); resolveErr == nil {
				row.Value = value
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// hostCredentialClient opens the same inventory the CLI prints with
// `secrets-manager credentials list`: every declared address across the project,
// scenario and resource manifests, plus the managed host entries. The client can
// resolve a value from the host authority in-process; callers decide whether to
// include it (open testing mode) or keep the response metadata only.
func hostCredentialClient() (credentialclient.Client, error) {
	authority, err := credentialauthority.Default()
	if err != nil {
		return nil, err
	}
	root := getVrooliRoot()
	return credentialclient.NewClient(credentialclient.ClientOptions{
		Authority:   authority,
		Root:        root,
		Descriptors: func() ([]credentialclient.CredentialRef, error) { return credentialclient.DiscoverDescriptors(root) },
	})
}

// hostCredentialInventory is the full host inventory shared by the
// operator-facing surfaces. In open testing mode it includes every configured
// credential's value; in strict mode it is metadata only. It degrades to an
// empty list when the host authority is unavailable.
func hostCredentialInventory(ctx context.Context) ([]projectCredential, error) {
	client, err := hostCredentialClient()
	if err != nil {
		return nil, err
	}
	return projectCredentialInventory(ctx, client, authorizationPolicy.Current().Open())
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
	// The host credential authority is independent of the personal vault, so a
	// locked personal vault does not hide the project keys here.
	if rows, listErr := hostCredentialInventory(r.Context()); listErr == nil {
		writeJSON(w, http.StatusOK, map[string]any{"credentials": rows})
		return
	}
	http.Error(w, "Project credential inventory unavailable", http.StatusServiceUnavailable)
}

type projectCredentialValueInput struct {
	Identity string `json:"identity"`
	Field    string `json:"field"`
	Value    string `json:"value"`
}

// projectCredentialProvision writes a value to the host authority. It is a
// package variable so tests can prove the handler wiring without touching the
// real machine authority.
var projectCredentialProvision = secretsProvision

// setProjectCredentialValue writes one host credential value back to the host
// authority. Open testing mode lets any caller reaching the surface do this;
// in strict mode the surrounding owner-auth boundary still applies. There is no
// extra reveal ceremony or owner dial: the operator can see and change values.
func (h *passwordManagerHandlers) setProjectCredentialValue(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var input projectCredentialValueInput
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	if strings.TrimSpace(input.Identity) == "" || strings.TrimSpace(input.Field) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "identity and field are required"})
		return
	}
	if err := projectCredentialProvision(r.Context(), input.Identity, input.Field, input.Value); err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"identity": input.Identity, "field": input.Field, "status": "configured"})
}
