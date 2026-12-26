package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	postgres "github.com/vrooli/scenarios/api-library/api/internal/postgres"
	"github.com/vrooli/scenarios/api-library/api/internal/repository"
)

func catalogID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		catalogError(w, 400, "invalid API id")
		return "", false
	}
	return id.String(), true
}

func mutationResult(w http.ResponseWriter, err error) bool {
	var pg postgres.SQLStateError
	switch {
	case err == nil:
		invalidateSearchCache()
		return true
	case errors.Is(err, sql.ErrNoRows):
		catalogError(w, 404, "API not found")
	case errors.As(err, &pg) && pg.SQLState() == "23505":
		catalogError(w, 409, "API already exists")
	case errors.As(err, &pg) && (strings.HasPrefix(pg.SQLState(), "23") || strings.HasPrefix(pg.SQLState(), "22")):
		catalogError(w, 400, "invalid API fields")
	default:
		catalogError(w, 500, "failed to save API changes")
	}
	return false
}

// Missing fields retain the current value in the same SQL statement.
// Empty arrays intentionally clear a list, while absent lists preserve it.
type apiUpdate struct {
	Name             *string  `json:"name"`
	Provider         *string  `json:"provider"`
	Description      *string  `json:"description"`
	BaseURL          *string  `json:"base_url"`
	DocumentationURL *string  `json:"documentation_url"`
	PricingURL       *string  `json:"pricing_url"`
	Category         *string  `json:"category"`
	Status           *string  `json:"status"`
	AuthType         *string  `json:"auth_type"`
	Tags             []string `json:"tags"`
	Capabilities     []string `json:"capabilities"`
	SourceURL        *string  `json:"source_url"`
}

func updateAPIHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := catalogID(w, r)
	if !ok {
		return
	}
	var api apiUpdate
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if dec.Decode(&api) != nil || dec.Decode(new(any)) != io.EOF ||
		api.Name != nil && strings.TrimSpace(*api.Name) == "" || api.Provider != nil && strings.TrimSpace(*api.Provider) == "" {
		catalogError(w, 400, "invalid request body")
		return
	}
	if reflect.ValueOf(api).IsZero() {
		catalogError(w, 400, "no editable API fields")
		return
	}
	err := repository.New(db).UpdateAPI(r.Context(), id, repository.UpdateAPIFields{
		Name: api.Name, Provider: api.Provider, Description: api.Description, BaseURL: api.BaseURL,
		DocumentationURL: api.DocumentationURL, PricingURL: api.PricingURL, Category: api.Category,
		Status: api.Status, AuthType: api.AuthType, Tags: api.Tags, Capabilities: api.Capabilities, SourceURL: api.SourceURL,
	})
	if mutationResult(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func deleteAPIHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := catalogID(w, r)
	if !ok {
		return
	}
	err := repository.New(db).DeleteAPI(r.Context(), id)
	if mutationResult(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}
