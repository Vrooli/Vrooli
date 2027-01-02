package main

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/gorilla/mux"
)

type envEntry struct {
	Name  string `json:"name"`
	ID    string `json:"id,omitempty"`
	value string
}

var envKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,199}$`)

// Deliberately parse data, never shell syntax. Expose the line number
// rather than a parser error containing the offending secret.
func parseEnvironment(source string) ([]envEntry, error) {
	if len(source) > 256*1024 {
		return nil, errors.New("invalid environment file size")
	}
	var entries []envEntry
	seen := map[string]bool{}
	for n, raw := range strings.Split(source, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		entry, ok := parseAssignment(line)
		if !ok || seen[entry.Name] || len(entries) >= 100 {
			return nil, fmt.Errorf("invalid assignment on line %d", n+1)
		}
		entries = append(entries, entry)
		seen[entry.Name] = true
	}
	if len(entries) == 0 {
		return nil, errors.New("at least one assignment is required")
	}
	return entries, nil
}

func (h *passwordManagerHandlers) importEnvironment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var input struct {
		Source     string `json:"source"`
		Commit     bool   `json:"commit"`
		Passphrase string `json:"passphrase"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, errors.New("invalid environment import request"))
		return
	}
	entries, err := parseEnvironment(input.Source)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if input.Commit {
		if err := h.manager.checkProof(r, "env.import", input.Passphrase); err != nil {
			writeVaultError(w, err)
			return
		}
		if err := h.commitEnvironment(r, entries); err != nil {
			writeVaultError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": entries, "committed": input.Commit})
}

func parseAssignment(line string) (envEntry, bool) {
	line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
	name, value, ok := strings.Cut(line, "=")
	name = strings.TrimSpace(name)
	value = strings.TrimSpace(value)
	if !ok || !envKey.MatchString(name) || value == "" || strings.ContainsAny(value, "\x00\r") {
		return envEntry{}, false
	}
	value, ok = parseLiteral(value)
	return envEntry{Name: name, value: value}, ok
}

func parseLiteral(value string) (string, bool) {
	if quote := value[0]; quote == '\'' || quote == '"' {
		if len(value) < 3 || value[len(value)-1] != quote {
			return "", false
		}
		value = value[1 : len(value)-1]
		if strings.ContainsRune(value, rune(quote)) || quote == '"' && strings.ContainsAny(value, "$\\`") {
			return "", false
		}
	} else if strings.ContainsAny(value, " \t#'\"$\\`") {
		return "", false
	}
	return value, true
}

func (h *passwordManagerHandlers) commitEnvironment(r *http.Request, entries []envEntry) error {
	workspace, actor := requestIdentity(r)
	vault := mux.Vars(r)["vault"]
	for i, entry := range entries {
		// An interrupted batch can be retried without duplicating entries.
		key := "env/" + h.manager.passwordFingerprint(vault+"\x00"+entry.Name+"\x00"+entry.value)
		item, err := h.manager.createItem(r.Context(), workspace, vault, actor, key, createItemInput{Type: "api_credential", Name: entry.Name, Who: itemWhoOnlyMe, Fields: map[string]string{"token": entry.value}})
		if err != nil {
			return err
		}
		record, err := h.manager.loadItemRecord(r.Context(), workspace, vault, item.ID)
		if err != nil {
			return err
		}
		fields, err := h.manager.decrypt(vault, item.ID, record.Ciphertext)
		if err != nil || record.Meta.Trashed || record.Meta.Who != itemWhoOnlyMe || record.Meta.Name != entry.Name || fields["token"] != entry.value {
			return errItemConflict
		}
		entries[i].ID = item.ID
	}
	return nil
}
