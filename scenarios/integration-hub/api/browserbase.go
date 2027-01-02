package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/browserbase"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/provenance"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func (h *Hub) browserGrantVersion(ctx context.Context, ref string) (string, error) {
	store, ok := h.credentials.(interface {
		activeReferenceVersion(context.Context, string, string) (string, error)
	})
	if !ok {
		return "", browserbase.ErrUnavailable
	}
	return store.activeReferenceVersion(ctx, ref, credentialField)
}

// Saving a key is not permission to use it. An independent human must
// explicitly bind the current version to Device Control on this computer.
func (h *Hub) prepareBrowserGrant(ctx context.Context, record *ConnectionRecord, req *commonv1.ConnectionMutationRequest, add bool) error {
	if req.GetBindingScenarioSlug() != browserbase.Scenario || req.GetBindingContext() != browserbase.Binding || !(browserbase.Request{ConnectionID: record.ID}).Valid() || req.GetConnectorId() != "browserbase" || !matchesProvider(*record, record.Owner, record.ID, "browserbase") {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("explicit local Device Control binding required"))
	}
	if !add {
		clearBrowserGrant(record)
		return nil
	}
	if len(req.RequiredScopes) != 1 || req.RequiredScopes[0] != browserbase.Scope {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("browser session scope required"))
	}
	version, err := h.browserGrantVersion(ctx, record.CredentialAuthorityRef)
	if err != nil || version == "" {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("check stored key first"))
	}
	if record.BrowserGrantID == "" || record.CredentialVersion != version {
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return connect.NewError(connect.CodeInternal, errors.New("binding identity unavailable"))
		}
		record.BrowserGrantID = hex.EncodeToString(nonce[:])
	}
	record.CredentialVersion = version
	return nil
}

func clearBrowserGrant(record *ConnectionRecord) {
	if record.ConnectorID == "browserbase" {
		record.BrowserGrantID = ""
		record.Bindings = nil
	}
}

func (h *Hub) resolveBrowserGrant(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !localhttp.IsOwner(r.Context()) || provenance.FromContext(r.Context()).IsAgent() {
		http.Error(w, "private owner required", http.StatusForbidden)
		return
	}
	var input browserbase.Request
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	decoder.DisallowUnknownFields()
	if r.Method != http.MethodPost || r.URL.RawQuery != "" || decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || !input.Valid() {
		http.Error(w, "invalid Browserbase request", http.StatusBadRequest)
		return
	}
	g, ok := h.browserGrant(r.Context(), input.ConnectionID)
	if !ok {
		http.Error(w, "connection unavailable", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(g)
}

func (h *Hub) browserGrant(ctx context.Context, id string) (browserbase.Grant, bool) {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	var selected ConnectionRecord
	for key, record := range h.store.data.Connections {
		if record.ID != id || record.Owner == "" || !connectionConnected(record) || record.BrowserGrantID == "" || !matchesProvider(record, record.Owner, id, "browserbase") || key != connectionStoreKey(record.Owner, id) {
			continue
		}
		if !slices.ContainsFunc(record.Bindings, func(binding *commonv1.ConnectionBinding) bool {
			return binding.GetScenarioSlug() == browserbase.Scenario && binding.GetContext() == browserbase.Binding
		}) || validateRequiredScopes(record, []string{browserbase.Scope}, true) != nil {
			continue
		}
		// A local operator can only choose an unambiguous, explicitly shared ID.
		if selected.ID != "" {
			return browserbase.Grant{}, false
		}
		selected = record
	}
	if selected.ID == "" {
		return browserbase.Grant{}, false
	}
	grant := browserbase.Grant{ConnectionID: id, OwnerDigest: scopedDigest(selected.Owner), ID: selected.BrowserGrantID, Version: selected.CredentialVersion}
	ref, err := grant.Reference()
	if err != nil || ref != selected.CredentialAuthorityRef {
		return browserbase.Grant{}, false
	}
	version, err := h.browserGrantVersion(ctx, ref)
	if err != nil || version != grant.Version {
		return browserbase.Grant{}, false
	}
	return grant, true
}
