package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"
)

func (h *passwordManagerHandlers) list(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	v := mux.Vars(r)["vault"]
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 || page > 2147483647 {
		page = 1
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 || limit > 100 {
		limit = 50
	}
	items, err := h.manager.listItems(r.Context(), workspace, v, r.URL.Query().Get("q"), r.URL.Query().Get("include_trashed") == "true", page, limit)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "page": maxInt(page, 1), "limit": maxInt(limit, 50)})
}

func (h *passwordManagerHandlers) get(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	item, err := h.manager.metadata(r.Context(), workspace, mux.Vars(r)["vault"], mux.Vars(r)["id"])
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *passwordManagerHandlers) history(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityAuditRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	vars := mux.Vars(r)
	records, err := h.manager.listHistory(r.Context(), workspace, vars["vault"], vars["id"])
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"history": records})
}

func decodeJSON(r *http.Request, dst any) error {
	return decodeBoundedJSON(r, dst, 1024*1024)
}

func decodeBoundedJSON(r *http.Request, dst any, maxBytes int) error {
	payload, err := io.ReadAll(io.LimitReader(r.Body, int64(maxBytes)+1))
	if err != nil {
		return err
	}
	if len(payload) > maxBytes {
		return fmt.Errorf("invalid request body: exceeds %d bytes", maxBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return errors.New("request body must contain one JSON value")
	}
	return nil
}

func (h *passwordManagerHandlers) create(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityItemWrite); err != nil {
		writeVaultError(w, err)
		return
	}
	var input createItemInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	item, err := h.manager.createItem(r.Context(), workspace, mux.Vars(r)["vault"], actor, r.Header.Get("Idempotency-Key"), input)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *passwordManagerHandlers) update(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityItemWrite); err != nil {
		writeVaultError(w, err)
		return
	}
	var input createItemInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	expected, _ := strconv.Atoi(r.Header.Get("If-Match"))
	if expected < 1 {
		writeVaultError(w, errors.New("If-Match must contain the current item revision"))
		return
	}
	workspace, actor := requestIdentity(r)
	item, err := h.manager.updateItem(r.Context(), workspace, mux.Vars(r)["vault"], actor, mux.Vars(r)["id"], expected, input)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// setItemWho turns the dial on one login: only_me, some_agents or every_agent.
func (h *passwordManagerHandlers) setItemWho(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityItemWrite); err != nil {
		writeVaultError(w, err)
		return
	}
	var input struct {
		Who string `json:"who"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	item, err := h.manager.setItemWho(r.Context(), workspace, mux.Vars(r)["vault"], actor, mux.Vars(r)["id"], input.Who)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *passwordManagerHandlers) trash(w http.ResponseWriter, r *http.Request) {
	h.setTrash(w, r, true)
}

func (h *passwordManagerHandlers) restore(w http.ResponseWriter, r *http.Request) {
	h.setTrash(w, r, false)
}

func (h *passwordManagerHandlers) setTrash(w http.ResponseWriter, r *http.Request, trashed bool) {
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityItemWrite); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	err := h.manager.setTrashed(r.Context(), workspace, mux.Vars(r)["vault"], mux.Vars(r)["id"], trashed)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: map[bool]string{true: "item.trash", false: "item.restore"}[trashed], ItemID: mux.Vars(r)["id"], Outcome: "success"})
	writeJSON(w, http.StatusOK, map[string]any{"id": mux.Vars(r)["id"], "trashed": trashed})
}

func (h *passwordManagerHandlers) assurance(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilitySecretReveal); err != nil {
		writeVaultError(w, err)
		return
	}
	var body struct {
		Passphrase    string `json:"passphrase"`
		Operation     string `json:"operation"`
		RequestDigest string `json:"request_digest"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	// Open mode has no proof to mint. Keep the response shape for clients
	// that always request assurance, without leaving a reusable strict token.
	if authorizationPolicy.Current().Open() {
		writeJSON(w, http.StatusCreated, map[string]any{"assurance_token": "open", "operation": body.Operation, "expires_at": time.Now().UTC()})
		return
	}
	if err := h.manager.verifyActionProof(r, body.Passphrase); err != nil {
		writeVaultError(w, err)
		return
	}
	token, expires, err := h.manager.issueAssurance(r.Context(), workspace, actor, body.Operation, body.RequestDigest)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	// A reveal followed by an edit needs only one password confirmation.
	if auth, ok := r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext); ok && auth.browserSession {
		s := &h.manager.personal
		s.mu.Lock()
		if session, exists := s.sessions[auth.browserDigest]; exists {
			session.verifiedUntil = time.Now().Add(5 * time.Minute)
			s.sessions[auth.browserDigest] = session
		}
		s.mu.Unlock()
	}
	writeJSON(w, http.StatusCreated, map[string]any{"assurance_token": token, "expires_at": expires, "operation": body.Operation})
}

// A passphrase checked on this request supplies fresh authentication
// for both enrolled local owners and federated workspace members.
func (p *PasswordManager) verifyActionProof(r *http.Request, passphrase string) error {
	auth, ok := r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext)
	if !ok || !supportedWorkspaceRole(auth.Role) || auth.PrincipalID == "" || !roleCapabilities[auth.Role][capabilitySecretReveal] {
		return errAssuranceRequired
	}
	return p.verifyAndRecordProof(r, "assurance.issue", passphrase)
}

func (h *passwordManagerHandlers) reveal(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilitySecretReveal); err != nil {
		writeVaultError(w, err)
		return
	}
	var body struct {
		AssuranceToken string   `json:"assurance_token"`
		RequestDigest  string   `json:"request_digest"`
		Fields         []string `json:"fields"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	vars := mux.Vars(r)
	fields, err := h.manager.reveal(r.Context(), workspace, vars["vault"], vars["id"], actor, body.AssuranceToken, body.RequestDigest, body.Fields)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item_id": vars["id"], "fields": fields, "secret_bearing": true})
}

func (h *passwordManagerHandlers) generate(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	var body struct {
		Length  int  `json:"length"`
		Upper   bool `json:"upper"`
		Lower   bool `json:"lower"`
		Digits  bool `json:"digits"`
		Symbols bool `json:"symbols"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeVaultError(w, err)
		return
	}
	if body.Length == 0 {
		body.Length = 24
	}
	if !body.Upper && !body.Lower && !body.Digits && !body.Symbols {
		body.Upper, body.Lower, body.Digits, body.Symbols = true, true, true, true
	}
	value, err := generatePassword(body.Length, body.Upper, body.Lower, body.Digits, body.Symbols)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"password": value, "length": len([]rune(value))})
}
