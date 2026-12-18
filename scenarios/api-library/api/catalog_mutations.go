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
	"github.com/lib/pq"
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
	var pg *pq.Error
	switch {
	case err == nil:
		invalidateSearchCache()
		return true
	case errors.Is(err, sql.ErrNoRows):
		catalogError(w, 404, "API not found")
	case errors.As(err, &pg) && pg.Code == "23505":
		catalogError(w, 409, "API already exists")
	case errors.As(err, &pg) && (pg.Code.Class() == "23" || pg.Code.Class() == "22"):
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
	const query = `UPDATE apis SET
 name=COALESCE($2,name), provider=COALESCE($3,provider), description=COALESCE($4,description),
 base_url=COALESCE($5,base_url), documentation_url=COALESCE($6,documentation_url),
 pricing_url=COALESCE($7,pricing_url),category=COALESCE($8,category),status=COALESCE($9,status),
 auth_type=COALESCE($10,auth_type),tags=COALESCE($11,tags),capabilities=COALESCE($12,capabilities),
 source_url=COALESCE($13,source_url),updated_at=NOW() WHERE id=$1 RETURNING id`
	err := db.QueryRowContext(r.Context(), query, id, api.Name, api.Provider, api.Description, api.BaseURL, api.DocumentationURL, api.PricingURL, api.Category, api.Status, api.AuthType, pq.Array(api.Tags), pq.Array(api.Capabilities), api.SourceURL).Scan(&id)
	if mutationResult(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func deleteAPIHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := catalogID(w, r)
	if !ok {
		return
	}
	err := db.QueryRowContext(r.Context(), "DELETE FROM apis WHERE id=$1 RETURNING id", id).Scan(&id)
	if mutationResult(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}
