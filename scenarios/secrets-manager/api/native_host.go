package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

// Native-host requests are a deliberately smaller authority surface than the
// ordinary vault API. The transport token authenticates the installed host,
// while the owner token in Authorization authenticates the human session. A
// host without both credentials remains unavailable.
type nativeHostEnrollmentInput struct {
	ExtensionID string `json:"extension_id"`
	Origin      string `json:"origin"`
}

type nativeHostUnlockInput struct {
	Passphrase  string `json:"passphrase,omitempty"`
	ExtensionID string `json:"extension_id"`
	WorkspaceID string `json:"workspace_id"`
	GrantID     string `json:"grant_id"`
	Origin      string `json:"origin"`
	TabID       string `json:"tab_id"`
	FrameID     string `json:"frame_id"`
	DocumentID  string `json:"document_id"`
	ItemID      string `json:"item_id"`
	Revision    int    `json:"item_revision"`
	Field       string `json:"field"`
}

type nativeHostFillInput = nativeHostUnlockInput

type nativeHostMetadataInput struct {
	ExtensionID string `json:"extension_id"`
	WorkspaceID string `json:"workspace_id"`
	Origin      string `json:"origin"`
	TabID       string `json:"tab_id"`
	FrameID     string `json:"frame_id"`
	DocumentID  string `json:"document_id"`
}

type nativeHostMetadataRecord struct {
	HasCode  bool   `json:"hasCode,omitempty"`
	GrantID  string `json:"grant_id"`
	ItemID   string `json:"item_id"`
	VaultID  string `json:"vault_id,omitempty"`
	Name     string `json:"name"`
	Username string `json:"username,omitempty"`
	URI      string `json:"uri,omitempty"`
	Type     string `json:"type"`
	Revision int    `json:"revision"`
}

type nativeHostSaveInput struct {
	Kind        string `json:"kind,omitempty"`
	ExtensionID string `json:"extension_id"`
	WorkspaceID string `json:"workspace_id"`
	VaultID     string `json:"vault_id"`
	Origin      string `json:"origin"`
	TabID       string `json:"tab_id"`
	FrameID     string `json:"frame_id"`
	DocumentID  string `json:"document_id"`
	ItemID      string `json:"item_id"`
	Revision    int    `json:"item_revision"`
	Name        string `json:"name"`
	Username    string `json:"username"`
	URI         string `json:"uri"`
	Password    string `json:"password"`
	TOTP        string `json:"totp"`
}

func (h *passwordManagerHandlers) nativeHostRegisterRoutes(r *mux.Router) {
	r.HandleFunc("/native-host/after-save", h.afterNativeSave).Methods(http.MethodPost)
	r.HandleFunc("/native-host/drive", h.nativeDrive).Methods(http.MethodPost)
	r.HandleFunc("/native-host/window", h.nativeWindow).Methods(http.MethodPost)
	r.HandleFunc("/native-host/owner-use", h.nativeOwnerUse).Methods(http.MethodPost)
	r.HandleFunc("/native-host/enroll", h.nativeHostEnroll).Methods(http.MethodPost)
	r.HandleFunc("/native-host/unlock", h.nativeHostUnlock).Methods(http.MethodPost)
	r.HandleFunc("/native-host/fill", h.nativeHostFill).Methods(http.MethodPost)
	r.HandleFunc("/native-host/metadata", h.nativeHostMetadata).Methods(http.MethodPost)
	r.HandleFunc("/native-host/save", h.nativeHostSave).Methods(http.MethodPost)
	r.HandleFunc("/native-host/update", h.nativeHostUpdate).Methods(http.MethodPost)
	r.HandleFunc("/native-host/revoke", h.nativeHostRevoke).Methods(http.MethodPost)
}

func requireNativeHostTransport(r *http.Request) error {
	if pairedNativeHost(r) {
		return nil
	}
	expected, _ := configuredSecretsManagerNativeHostTransport()
	provided := strings.TrimSpace(r.Header.Get("X-Secrets-Manager-Native-Host-Token"))
	if expected == "" || provided == "" || subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) != 1 {
		return errAccessDenied
	}
	return nil
}

func (h *passwordManagerHandlers) requireNativeAccess(r *http.Request, capabilities ...workspaceCapability) error {
	if err := requireNativeHostTransport(r); err != nil {
		return err
	}
	if err := h.authorize(r); err != nil {
		return err
	}
	for _, capability := range capabilities {
		if err := requireCapability(r, capability); err != nil {
			return err
		}
	}
	return nil
}

var nativeExtensionID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

func validateNativeHostIdentity(extensionID, origin string) error {
	if !nativeExtensionID.MatchString(extensionID) {
		return errors.New("extension_id is invalid")
	}
	return validateNativeOrigin(origin)
}

func validateNativeOrigin(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("origin must be an absolute http(s) origin")
	}
	return nil
}

func nativeOriginMatches(approved, requested string) bool {
	if validateNativeOrigin(approved) != nil || validateNativeOrigin(requested) != nil {
		return false
	}
	a, errA := normalizeCredentialOrigin(approved)
	b, errB := normalizeCredentialOrigin(requested)
	return errA == nil && errB == nil && a == b
}

func validateNativeField(field string) error {
	switch strings.TrimSpace(field) {
	case "password", "username", "token", "api_key", "secret", "totp", "card":
		return nil
	default:
		return errors.New("field is not fillable through the native host")
	}
}

func (h *passwordManagerHandlers) nativeHostEnroll(w http.ResponseWriter, r *http.Request) {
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
	if err := h.manager.enrollNativeHost(r.Context(), workspace, actor, input.ExtensionID, input.Origin); err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "native_host.enroll", Outcome: "success", Detail: "extension origin enrolled"})
	writeJSON(w, http.StatusOK, map[string]any{"extension_id": input.ExtensionID, "origin": input.Origin, "workspace_id": workspace, "status": "enrolled"})
}

// Unlock and fill both recheck the current enrollment, grant and revision.
// A permission may change between the two native messages.
func (h *passwordManagerHandlers) readNativeRelease(r *http.Request, in *nativeHostUnlockInput) (grantRecord, error) {
	if err := h.requireNativeAccess(r, capabilitySecretReveal); err != nil {
		return grantRecord{}, err
	}
	if err := decodeJSON(r, in); err != nil {
		return grantRecord{}, err
	}
	if err := validateNativeHostInput(*in); err != nil {
		return grantRecord{}, err
	}
	workspace, actor := requestIdentity(r)
	p := h.manager
	if workspace != in.WorkspaceID || !p.nativeHostEnrolled(r.Context(), workspace, actor, in.ExtensionID, in.Origin) {
		return grantRecord{}, errAccessDenied
	}
	grant, err := p.getGrant(r.Context(), workspace, in.GrantID)
	if err != nil || !p.nativeGrantAllows(r.Context(), grant, actor, in.ItemID, in.Origin) {
		return grantRecord{}, errAccessDenied
	}
	return grant, nil
}

func (p *PasswordManager) nativeGrantAllows(ctx context.Context, g grantRecord, actor, itemID, origin string) bool {
	return grantAvailable(g) && nativeOriginMatches(g.Target, origin) && p.grantAllows(ctx, g, actor, itemID, "use", time.Now().UTC())
}

func (p *PasswordManager) nativeReleaseItem(ctx context.Context, vault string, in nativeHostUnlockInput) (VaultItem, error) {
	item, err := p.metadata(ctx, in.WorkspaceID, vault, in.ItemID)
	if err != nil || item.Revision != in.Revision {
		return VaultItem{}, errItemConflict
	}
	if !nativeItemMatches(item, in.Origin) || p.brokerOnly(ctx, in.WorkspaceID, item.ID) {
		return VaultItem{}, errAccessDenied
	}
	if err := p.nativeVaultAvailable(ctx, in.WorkspaceID, vault); err != nil {
		return VaultItem{}, err
	}
	return item, nil
}

func (h *passwordManagerHandlers) nativeHostUnlock(w http.ResponseWriter, r *http.Request) {
	var in nativeHostUnlockInput
	grant, err := h.readNativeRelease(r, &in)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if _, err = h.manager.nativeReleaseItem(r.Context(), grant.VaultID, in); err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "unlocked", "expires_at": time.Now().UTC().Add(2 * time.Minute), "item_id": in.ItemID, "revision": in.Revision, "field": in.Field})
}

func (p *PasswordManager) authorizeNativeCard(r *http.Request, grant grantRecord, item VaultItem, in nativeHostFillInput) error {
	_, actor := requestIdentity(r)
	if item.Type != "card" || grant.PrincipalType != "human" || grant.PrincipalID != actor || !grant.OneUse || grant.ItemID != in.ItemID || requireApprover(r) != nil || !strings.HasPrefix(in.Origin, "https://") {
		return errAccessDenied
	}
	return p.checkProof(r, "native_host.card", in.Passphrase)
}

func (h *passwordManagerHandlers) nativeHostFill(w http.ResponseWriter, r *http.Request) {
	var input nativeHostFillInput
	grant, err := h.readNativeRelease(r, &input)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	item, err := h.manager.nativeReleaseItem(r.Context(), grant.VaultID, input)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	if input.Field == "card" {
		if err := h.manager.authorizeNativeCard(r, grant, item, input); err != nil {
			writeVaultError(w, err)
			return
		}
	}
	value, err := h.manager.nativeCredential(r.Context(), workspace, grant.VaultID, input.ItemID, input.Revision, input.Field)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if grant.OneUse || grant.Rolling || grant.CreatedBy == "access-rule" {
		if err := h.manager.consumeGrantUse(r.Context(), workspace, grant.ID); err != nil {
			writeVaultError(w, errAccessDenied)
			return
		}
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "native_host.fill", ItemID: input.ItemID, Outcome: "success", Detail: "origin and revision bound field fill"})
	writeJSON(w, http.StatusOK, map[string]any{"credential": value, "field": input.Field, "item_id": input.ItemID, "revision": input.Revision})
}
