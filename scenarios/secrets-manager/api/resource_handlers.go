package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
)

type ResourceHandlers struct {
	db *database.RoutedDB
}

func NewResourceHandlers(db *database.RoutedDB) *ResourceHandlers {
	return &ResourceHandlers{db: db}
}

// RegisterRoutes mounts resource intelligence endpoints under the provided router.
func (h *ResourceHandlers) RegisterRoutes(router *mux.Router) {
	router.HandleFunc("/{resource}", h.ResourceDetail).Methods("GET")
	router.HandleFunc("/{resource}/secrets/{secret}", h.ResourceSecretUpdate).Methods("PATCH")
}

func (h *ResourceHandlers) ResourceDetail(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	resource := vars["resource"]
	detail, err := fetchResourceDetail(r.Context(), h.db, resource)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to load resource detail: %v", err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(detail)
}

type resourceSecretUpdateRequest struct {
	Classification *string `json:"classification"`
	Description    *string `json:"description"`
	Required       *bool   `json:"required"`
	OwnerTeam      *string `json:"owner_team"`
	OwnerContact   *string `json:"owner_contact"`
}

func (h *ResourceHandlers) ResourceSecretUpdate(w http.ResponseWriter, r *http.Request) {
	if h.db == nil {
		http.Error(w, "database not ready", http.StatusServiceUnavailable)
		return
	}
	vars := mux.Vars(r)
	resource := vars["resource"]
	secretKey := vars["secret"]
	var req resourceSecretUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	query, args, err := req.updateStatement(resource, secretKey)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var secretID string
	if err := h.db.QueryRowContext(r.Context(), query, args...).Scan(&secretID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "secret not found", http.StatusNotFound)
			return
		}
		http.Error(w, fmt.Sprintf("failed to update secret: %v", err), http.StatusInternalServerError)
		return
	}
	secret, err := fetchSingleSecretDetail(r.Context(), h.db, resource, secretKey)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to fetch secret detail: %v", err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(secret)
}

// Only fields explicitly present in the patch participate. Column names
// are fixed here and every supplied value is passed as a bound argument.
func (req resourceSecretUpdateRequest) updateStatement(resource, secretKey string) (string, []any, error) {
	var updates []string
	var args []any
	set := func(column string, value any) {
		args = append(args, value)
		updates = append(updates, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if req.Classification != nil {
		value := strings.TrimSpace(*req.Classification)
		switch value {
		case "infrastructure", "service", "user":
			set("classification", value)
		case "":
			return "", nil, errors.New("classification cannot be empty")
		default:
			return "", nil, errors.New("invalid classification")
		}
	}
	if req.Description != nil {
		set("description", strings.TrimSpace(*req.Description))
	}
	if req.Required != nil {
		set("required", *req.Required)
	}
	if req.OwnerTeam != nil {
		set("owner_team", strings.TrimSpace(*req.OwnerTeam))
	}
	if req.OwnerContact != nil {
		set("owner_contact", strings.TrimSpace(*req.OwnerContact))
	}
	if len(updates) == 0 {
		return "", nil, errors.New("no updates provided")
	}
	idx := len(args) + 1
	query := fmt.Sprintf("UPDATE resource_secrets SET %s, updated_at = CURRENT_TIMESTAMP WHERE resource_name = $%d AND secret_key = $%d RETURNING id", strings.Join(updates, ", "), idx, idx+1)
	args = append(args, resource, secretKey)
	return query, args, nil
}
