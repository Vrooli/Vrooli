package main

import (
	"context"
	"errors"
	"net/http"
	"time"
)

func (h *passwordManagerHandlers) nativeHostMetadata(w http.ResponseWriter, r *http.Request) {
	if err := h.requireNativeAccess(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	var input nativeHostMetadataInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := validateNativeHostMetadataInput(input); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	if input.WorkspaceID != workspace || !h.manager.nativeHostEnrolled(r.Context(), workspace, actor, input.ExtensionID, input.Origin) {
		writeVaultError(w, errAccessDenied)
		return
	}
	items, err := h.manager.nativeMetadataForOrigin(r.Context(), workspace, actor, input.Origin)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "native_host.metadata", Outcome: "success", Detail: "credential-free origin-bound account metadata"})
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "origin": input.Origin})
}

func (p *PasswordManager) nativeMetadataForOrigin(ctx context.Context, workspace, actor, origin string) ([]nativeHostMetadataRecord, error) {
	grants, err := p.listGrants(ctx, workspace)
	if err != nil {
		return nil, err
	}
	items := []nativeHostMetadataRecord{}
	seen := make(map[[2]string]bool)
	for _, g := range grants {
		if !p.nativeGrantAllows(ctx, g, actor, g.ItemID, origin) {
			continue
		}
		candidates, err := p.nativeGrantCandidates(ctx, workspace, g)
		if err != nil {
			return nil, err
		}
		for _, item := range candidates {
			key := [2]string{g.ID, item.ID}
			if seen[key] || !nativeItemMatches(item, origin) || p.brokerOnly(ctx, workspace, item.ID) {
				continue
			}
			seen[key] = true
			items = append(items, nativeHostMetadataRecord{GrantID: g.ID, ItemID: item.ID, VaultID: item.VaultID, Name: item.Name, Username: item.Username, URI: item.URI, Type: item.Type, Revision: item.Revision})
		}
	}
	return items, nil
}

func (p *PasswordManager) nativeGrantCandidates(ctx context.Context, workspace string, g grantRecord) ([]VaultItem, error) {
	if g.ItemID != "" {
		item, err := p.metadata(ctx, workspace, g.VaultID, g.ItemID)
		if err != nil {
			return nil, nil
		}
		return []VaultItem{item}, nil
	}
	const size = 100
	var items []VaultItem
	for page := 1; ; page++ {
		batch, err := p.listItems(ctx, workspace, g.VaultID, "", false, page, size)
		if err != nil {
			return nil, err
		}
		items = append(items, batch...)
		if len(batch) < size {
			return items, nil
		}
	}
}

func (h *passwordManagerHandlers) nativeHostSave(w http.ResponseWriter, r *http.Request) {
	h.nativeHostWriteItem(w, r, false)
}

func (h *passwordManagerHandlers) nativeHostUpdate(w http.ResponseWriter, r *http.Request) {
	h.nativeHostWriteItem(w, r, true)
}

func (h *passwordManagerHandlers) nativeHostWriteItem(w http.ResponseWriter, r *http.Request, update bool) {
	if err := h.requireNativeAccess(r, capabilityItemWrite); err != nil {
		writeVaultError(w, err)
		return
	}
	var input nativeHostSaveInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := validateNativeHostSaveInput(input, update); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	if input.WorkspaceID != workspace || !h.manager.nativeHostEnrolled(r.Context(), workspace, actor, input.ExtensionID, input.Origin) {
		writeVaultError(w, errAccessDenied)
		return
	}
	item, err := h.manager.writeBrowserItem(r.Context(), workspace, actor, input, update)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if !update && item.VaultID == "personal" {
		key := [2]string{workspace, input.ExtensionID}
		h.manager.nativeSaves.Store(key, nativeSaveReceipt{Actor: actor, Item: item.ID, Revision: item.Revision, Origin: input.Origin, Tab: input.TabID, Document: input.DocumentID, Until: time.Now().Add(time.Minute)})
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: map[bool]string{true: "native_host.update", false: "native_host.save"}[update], ItemID: item.ID, Outcome: "success", Detail: "explicit origin-bound browser write"})
	writeJSON(w, map[bool]int{true: http.StatusOK, false: http.StatusCreated}[update], nativeHostMetadataRecord{ItemID: item.ID, VaultID: item.VaultID, Name: item.Name, Username: item.Username, URI: item.URI, Type: item.Type, Revision: item.Revision})
}

func (p *PasswordManager) writeBrowserItem(ctx context.Context, workspace, actor string, in nativeHostSaveInput, update bool) (VaultItem, error) {
	if in.TOTP != "" {
		return VaultItem{}, errors.New("set up sign-in codes in the vault")
	}
	item := createItemInput{Type: "login", Name: in.Name, Username: in.Username, URI: in.URI, Fields: map[string]string{"password": in.Password}}
	if !update && in.Kind == "api_credential" {
		item.Type = "api_credential"
		item.Fields = map[string]string{"token": in.Password}
	} else if in.Kind != "" && in.Kind != "login" {
		return VaultItem{}, errAccessDenied
	}
	if !update {
		return p.createItem(ctx, workspace, in.VaultID, actor, "", item)
	}
	return p.updateBrowserLogin(ctx, workspace, actor, in, item)
}

// A page can replace the password, but cannot overwrite the existing code
// setup or move the account to a different saved address.
func (p *PasswordManager) updateBrowserLogin(ctx context.Context, workspace, actor string, in nativeHostSaveInput, item createItemInput) (VaultItem, error) {
	prior, err := p.metadata(ctx, workspace, in.VaultID, in.ItemID)
	if err != nil || prior.Type != "login" || !nativeItemMatches(prior, in.Origin) {
		return VaultItem{}, errAccessDenied
	}
	fields, err := p.nativeFields(ctx, workspace, in.VaultID, in.ItemID, in.Revision)
	if err != nil {
		return VaultItem{}, err
	}
	fields["password"] = in.Password
	item.Fields = fields
	item.Folder, item.Tags, item.Favorite = prior.Folder, prior.Tags, prior.Favorite
	item.URI = prior.URI
	if item.Username == "" {
		item.Username = prior.Username
	}
	return p.updateItem(ctx, workspace, in.VaultID, actor, in.ItemID, in.Revision, item)
}

func (h *passwordManagerHandlers) nativeHostRevoke(w http.ResponseWriter, r *http.Request) {
	if err := h.requireNativeAccess(r, capabilityMemberManage); err != nil {
		writeVaultError(w, err)
		return
	}
	var input nativeHostEnrollmentInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := validateNativeHostIdentity(input.ExtensionID, input.Origin); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	if err := h.manager.revokeNativeHost(r.Context(), workspace, input.ExtensionID, input.Origin); err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "native_host.revoke", Outcome: "success", Detail: "extension enrollment revoked"})
	writeJSON(w, http.StatusOK, map[string]any{"extension_id": input.ExtensionID, "status": "revoked"})
}

// Only a new, unchanged item may be undone or shared directly after a save.
// The receipt holds no credential and disappears when the process stops.
type nativeSaveReceipt struct {
	Actor, Item, Origin, Tab, Document string
	Revision                           int
	Until                              time.Time
}

type nativeSaveAction struct {
	nativeHostMetadataInput
	Item     string `json:"item_id"`
	Revision int    `json:"item_revision"`
	Action   string `json:"action"`
	Proof    string `json:"passphrase"`
}

func (saved nativeSaveReceipt) matches(in nativeSaveAction, actor string) bool {
	return saved.Actor == actor && saved.Item == in.Item && saved.Revision == in.Revision && saved.Origin == in.Origin && saved.Tab == in.TabID && saved.Document == in.DocumentID && in.FrameID == "frame-0" && time.Now().Before(saved.Until)
}

func (h *passwordManagerHandlers) afterNativeSave(w http.ResponseWriter, r *http.Request) {
	if h.requireNativeAccess(r, capabilityItemWrite) != nil || requireApprover(r) != nil {
		writeVaultError(w, errAccessDenied)
		return
	}
	var in nativeSaveAction
	if err := decodeJSON(r, &in); err != nil {
		writeVaultError(w, err)
		return
	}
	ws, actor := requestIdentity(r)
	p := h.manager
	key := [2]string{ws, in.ExtensionID}
	previous, _ := p.nativeSaves.Load(key)
	saved, ok := previous.(nativeSaveReceipt)
	if !ok || ws != in.WorkspaceID || !saved.matches(in, actor) || !p.nativeHostEnrolled(r.Context(), ws, actor, in.ExtensionID, in.Origin) {
		writeVaultError(w, errAccessDenied)
		return
	}
	if err := p.applyNativeSaveAction(r, actor, in); err != nil {
		writeVaultError(w, err)
		return
	}
	p.nativeSaves.CompareAndDelete(key, saved)
	writeJSON(w, http.StatusOK, map[string]string{"action": in.Action})
}

func (p *PasswordManager) applyNativeSaveAction(r *http.Request, actor string, in nativeSaveAction) error {
	ctx, ws := r.Context(), in.WorkspaceID
	if err := p.nativeVaultAvailable(ctx, ws, "personal"); err != nil {
		return err
	}
	item, err := p.metadata(ctx, ws, "personal", in.Item)
	if err != nil || item.Revision != in.Revision || item.Who != itemWhoOnlyMe || !nativeItemMatches(item, in.Origin) {
		return errAccessDenied
	}
	switch in.Action {
	case "undo":
		if err = p.setTrashedAtRevision(ctx, ws, "personal", item.ID, true, item.Revision); err != nil {
			return err
		}
		p.recordAudit(ctx, auditEvent{WorkspaceID: ws, ActorID: actor, Action: "item.trash", ItemID: item.ID, Outcome: "success", Detail: "Undid browser save"})
		return nil
	case itemWhoSomeAgents:
		return p.shareSavedKey(r, actor, item, in.Proof)
	default:
		return errAccessDenied
	}
}

func (p *PasswordManager) shareSavedKey(r *http.Request, actor string, item VaultItem, proof string) error {
	ws, _ := requestIdentity(r)
	if item.Type != "api_credential" || p.brokerOnly(r.Context(), ws, item.ID) {
		return errAccessDenied
	}
	if err := p.checkProof(r, "native_host.share", proof); err != nil {
		return err
	}
	_, err := p.setItemWhoAtRevision(r.Context(), ws, "personal", actor, item.ID, itemWhoSomeAgents, item.Revision)
	return err
}
