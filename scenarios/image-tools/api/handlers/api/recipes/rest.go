package recipes

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai"
	"google.golang.org/protobuf/encoding/protojson"
	"image-tools/internal/httpx"
	internaljobs "image-tools/internal/jobs"
	internallibrary "image-tools/internal/library"
)

func (c *Coordinator) create(w http.ResponseWriter, r *http.Request) {
	ownerKey, ok := recipeOwner(w, r, internallibrary.WriteCapability)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var input struct {
		OperationID string          `json:"operation_id"`
		PresetID    string          `json:"preset_id"`
		Params      json.RawMessage `json:"params"`
		WidthIn     float64         `json:"width_in"`
		HeightIn    float64         `json:"height_in"`
	}
	if err := dec.Decode(&input); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "invalid recipe request")
		return
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "request must contain exactly one JSON object")
		return
	}
	req := CreateRequest{OperationID: input.OperationID, PresetID: input.PresetID, WidthIn: input.WidthIn, HeightIn: input.HeightIn}
	if len(input.Params) > 0 && string(input.Params) != "null" {
		req.Params = &aiv1.AIParams{}
		if err := protojson.Unmarshal(input.Params, req.Params); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "params must be AIParams protojson")
			return
		}
	}
	recipe, err := c.CreateOwned(r.Context(), ownerKey, req)
	if err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, recipe)
}

func (c *Coordinator) read(w http.ResponseWriter, r *http.Request) {
	ownerKey, ok := recipeOwner(w, r, internallibrary.ReadCapability)
	if !ok {
		return
	}
	recipe, err := c.GetOwned(r.Context(), ownerKey, mux.Vars(r)["id"])
	if errors.Is(err, internaljobs.ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, "recipe was not found")
		return
	}
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "could not read recipe")
		return
	}
	writeJSON(w, http.StatusOK, recipe)
}

func (c *Coordinator) retry(w http.ResponseWriter, r *http.Request) {
	ownerKey, ok := recipeOwner(w, r, internallibrary.WriteCapability)
	if !ok {
		return
	}
	index, err := strconv.Atoi(mux.Vars(r)["stage"])
	if err != nil || index < 0 {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "stage must be a non-negative integer")
		return
	}
	recipe, err := c.RetryOwned(r.Context(), ownerKey, mux.Vars(r)["id"], index)
	if errors.Is(err, internaljobs.ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, "recipe was not found")
		return
	}
	if err != nil {
		httpx.WriteError(w, http.StatusConflict, httpx.CodeInvalidRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, recipe)
}

func recipeOwner(w http.ResponseWriter, r *http.Request, capability string) (string, bool) {
	owner, err := internallibrary.OwnerKey(r.Context(), capability)
	if err == nil {
		return owner, true
	}
	status := http.StatusForbidden
	if errors.Is(err, internallibrary.ErrUnauthenticated) {
		status = http.StatusUnauthorized
	}
	http.Error(w, err.Error(), status)
	return "", false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
