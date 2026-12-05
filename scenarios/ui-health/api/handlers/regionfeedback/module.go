package regionfeedback

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"ui-health/internal/module"
	domain "ui-health/internal/regionfeedback"

	"github.com/gorilla/mux"
	"github.com/santhosh-tekuri/jsonschema/v5"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

const intakePath = "/api/v1/ux/region-feedback"
const schemaURI = "https://vrooli.local/schemas/ux-region-feedback-v1.schema.json"
const ownerCorrectionPath = intakePath + "/owners/{owner}/corrections/{correctionID}"
const ownerCorrectionsPath = intakePath + "/owners/{owner}/corrections"
const ownerReadPath = ownerCorrectionPath + "/read"
const ownerAckPath = ownerCorrectionPath + "/ack"

var scenarioSlug = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
var correctionIDPath = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
var sha256Digest = regexp.MustCompile(`^[0-9a-f]{64}$`)

type handler struct {
	repo   *domain.Repository
	schema *jsonschema.Schema
}

// LoadSharedSchema compiles the canonical schema file in ui-health/docs. The
// HTTP implementation has no copied or separately maintained field list.
func LoadSharedSchema(path string) (*jsonschema.Schema, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(schemaURI, bytes.NewReader(data)); err != nil {
		return nil, err
	}
	return c.Compile(schemaURI)
}

func validBundlePath(value any) bool {
	p, ok := value.(string)
	if !ok || p == "" || strings.HasPrefix(p, "/") || strings.ContainsAny(p, `\\?#:`) {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return false
		}
	}
	return path.Clean(p) == p && p != "."
}

func validEvidencePaths(event map[string]any) bool {
	capture, _ := event["capture"].(map[string]any)
	image, _ := capture["image"].(map[string]any)
	region, _ := event["region"].(map[string]any)
	crop, _ := region["crop"].(map[string]any)
	return validBundlePath(image["path"]) && validBundlePath(crop["path"])
}

// validEvidenceIdentity checks relationships that JSON Schema cannot express:
// a served-page origin must name its capture, and a normalized region must
// fit entirely inside that capture.
func validEvidenceIdentity(event map[string]any) bool {
	capture, _ := event["capture"].(map[string]any)
	origin, _ := event["origin"].(map[string]any)
	if capture == nil || origin == nil {
		return false
	}
	if origin["kind"] == "served-page" && origin["id"] != capture["id"] {
		return false
	}
	region, _ := event["region"].(map[string]any)
	if region == nil {
		return false
	}
	text, textOK := event["text"].(string)
	label, labelOK := region["label"].(string)
	if !textOK || strings.TrimSpace(text) == "" || !labelOK || strings.TrimSpace(label) == "" {
		return false
	}
	bounds, _ := region["bounds"].(map[string]any)
	if bounds == nil {
		return false
	}
	x, xOK := bounds["x"].(float64)
	y, yOK := bounds["y"].(float64)
	width, widthOK := bounds["width"].(float64)
	height, heightOK := bounds["height"].(float64)
	return xOK && yOK && widthOK && heightOK && x >= 0 && y >= 0 && width > 0 && height > 0 && x+width <= 1 && y+height <= 1
}

// rejectDuplicateKeys avoids ambiguous JSON where different decoders may pick
// different values for the same contract identity.
func rejectDuplicateKeys(body []byte) error {
	d := json.NewDecoder(bytes.NewReader(body))
	var readValue func() error
	readValue = func() error {
		tok, err := d.Token()
		if err != nil {
			return err
		}
		delim, ok := tok.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]struct{}{}
			for d.More() {
				keyToken, err := d.Token()
				if err != nil {
					return err
				}
				key, ok := keyToken.(string)
				if !ok {
					return errors.New("object key is not a string")
				}
				if _, exists := seen[key]; exists {
					return errors.New("duplicate object key")
				}
				seen[key] = struct{}{}
				if err := readValue(); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		case '[':
			for d.More() {
				if err := readValue(); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		default:
			return errors.New("unexpected JSON delimiter")
		}
	}
	if err := readValue(); err != nil {
		return err
	}
	var trailing any
	if err := d.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("multiple JSON values")
	}
	return nil
}

func Module(db *sql.DB, schema *jsonschema.Schema) module.Module {
	h := &handler{repo: domain.NewRepository(db), schema: schema}
	return module.Module{
		Name: "regionfeedback",
		Mount: func(r *mux.Router) {
			r.HandleFunc(intakePath, h.accept).Methods(http.MethodPost)
			r.HandleFunc(ownerCorrectionsPath, h.listOwnerCorrections).Methods(http.MethodGet)
			r.HandleFunc(ownerReadPath, h.readOwnerCorrection).Methods(http.MethodPost)
			r.HandleFunc(ownerAckPath, h.acknowledgeOwnerCorrection).Methods(http.MethodPost)
		},
		Endpoints: Endpoints,
	}
}

func (h *handler) listOwnerCorrections(w http.ResponseWriter, r *http.Request) {
	owner := mux.Vars(r)["owner"]
	_, ok := h.authorizedOwner(w, r, owner, "read")
	if !ok {
		return
	}
	limit := 25
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			http.Error(w, "limit must be an integer from 1 to 100", http.StatusBadRequest)
			return
		}
		limit = parsed
	}
	page, err := h.repo.ListOwnerCorrections(r.Context(), owner, r.URL.Query().Get("cursor"), limit)
	if errors.Is(err, domain.ErrInvalidOwnerCursor) {
		http.Error(w, "cursor is invalid", http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, "unable to list owner corrections", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(page)
}

func (h *handler) authorizedOwner(w http.ResponseWriter, r *http.Request, owner, action string) (identity.Principal, bool) {
	if !scenarioSlug.MatchString(owner) {
		http.NotFound(w, r)
		return identity.Principal{}, false
	}
	principal, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		http.Error(w, "verified owner identity required", http.StatusUnauthorized)
		return identity.Principal{}, false
	}
	if _, err := authn.RequireCapability(r.Context(), owner+":"+action); err != nil {
		http.Error(w, "owner scenario capability required", http.StatusForbidden)
		return identity.Principal{}, false
	}
	return principal, true
}

func (h *handler) readOwnerCorrection(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	owner, id := vars["owner"], vars["correctionID"]
	principal, ok := h.authorizedOwner(w, r, owner, "read")
	if !ok {
		return
	}
	if !correctionIDPath.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	receipt, err := h.repo.ReadOwnerCorrection(r.Context(), owner, id, principal.Subject)
	if errors.Is(err, domain.ErrOwnerCorrectionNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "unable to read owner correction", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(receipt)
}

func (h *handler) acknowledgeOwnerCorrection(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	owner, id := vars["owner"], vars["correctionID"]
	principal, ok := h.authorizedOwner(w, r, owner, "write")
	if !ok {
		return
	}
	if !correctionIDPath.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	if r.ContentLength > 4096 {
		http.Error(w, "receipt digest request too large", http.StatusRequestEntityTooLarge)
		return
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, 4097))
	decoder.DisallowUnknownFields()
	var request struct {
		EventSHA256 string `json:"event_sha256"`
	}
	if err := decoder.Decode(&request); err != nil || !sha256Digest.MatchString(request.EventSHA256) {
		http.Error(w, "event_sha256 must be a lowercase SHA-256 digest", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}
	receipt, err := h.repo.AcknowledgeOwnerCorrection(r.Context(), owner, id, principal.Subject, request.EventSHA256)
	switch {
	case errors.Is(err, domain.ErrOwnerCorrectionNotFound):
		http.NotFound(w, r)
		return
	case errors.Is(err, domain.ErrOwnerDigestConflict):
		http.Error(w, "event digest does not match the queued correction", http.StatusConflict)
		return
	case errors.Is(err, domain.ErrOwnerReadRequired):
		http.Error(w, "read this correction before acknowledging it", http.StatusConflict)
		return
	case errors.Is(err, domain.ErrOwnerAlreadyAcknowledged):
		http.Error(w, "this correction already has an owner acknowledgment", http.StatusConflict)
		return
	case err != nil:
		http.Error(w, "unable to acknowledge owner correction", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(receipt)
}

func (h *handler) accept(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > 65536 {
		http.Error(w, "event exceeds 64 KiB", http.StatusRequestEntityTooLarge)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 65537))
	if err != nil {
		http.Error(w, "unable to read event", http.StatusBadRequest)
		return
	}
	if len(body) > 65536 {
		http.Error(w, "event exceeds 64 KiB", http.StatusRequestEntityTooLarge)
		return
	}
	if err := rejectDuplicateKeys(body); err != nil {
		http.Error(w, "event must use unambiguous JSON object keys", http.StatusBadRequest)
		return
	}
	var event map[string]any
	d := json.NewDecoder(bytes.NewReader(body))
	if err := d.Decode(&event); err != nil || event == nil {
		http.Error(w, "event must be a JSON object", http.StatusBadRequest)
		return
	}
	var extra any
	if err := d.Decode(&extra); !errors.Is(err, io.EOF) {
		http.Error(w, "event must contain one JSON value", http.StatusBadRequest)
		return
	}
	if err := h.schema.Validate(event); err != nil {
		http.Error(w, "event does not match ux-region-feedback/v1 correction schema", http.StatusBadRequest)
		return
	}
	if !validEvidencePaths(event) {
		http.Error(w, "evidence paths must stay inside the capture bundle", http.StatusBadRequest)
		return
	}
	if !validEvidenceIdentity(event) {
		http.Error(w, "origin and region bounds must match the captured evidence", http.StatusBadRequest)
		return
	}
	receipt, replay, err := h.repo.Accept(r.Context(), event)
	if errors.Is(err, domain.ErrIdempotencyConflict) {
		http.Error(w, "correction_id conflicts with an existing event", http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, "unable to persist correction", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if replay {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusAccepted)
	}
	_ = json.NewEncoder(w).Encode(receipt)
}

var Endpoints = []module.EndpointDescriptor{{
	ID: "regionfeedback_accept_correction", Path: intakePath, Method: http.MethodPost,
	Summary:     "Queue a private local UX region correction for its exact owner and EX1",
	Description: "Validates the shared ux-region-feedback/v1 schema, then persists idempotent owner and private EX1 queue records with a receipt.",
	Category:    "regionfeedback", RESTException: &module.RESTException{Reason: module.RESTReasonBrowserSurface, Note: "Accepts the shared browser correction contract and returns a durable local receipt."},
	Response: &module.Schema{Type: "object", Properties: map[string]string{"schema": "string", "correction_id": "string", "owner_scenario": "string", "corpus": "string", "status": "string", "received_at": "string", "event_sha256": "string", "correction": "object"}},
	Examples: []module.Example{{Name: "Submit local correction", Curl: "curl http://localhost:${API_PORT}/api/v1/ux/region-feedback -H 'Content-Type: application/json' --data-binary @correction.json"}},
}, {
	ID: "regionfeedback_list_owner_corrections", Path: ownerCorrectionsPath, Method: http.MethodGet,
	Summary:       "List private corrections for their owning scenario",
	Description:   "Requires the verified caller's exact <owner>:read capability. Returns a bounded keyset-paginated inbox without changing read state.",
	Category:      "regionfeedback",
	RESTException: &module.RESTException{Reason: module.RESTReasonBrowserSurface, Note: "Owner-filtered JSON inbox with stable cursor/status semantics for the authenticated local scenario owner client."},
	Response:      &module.Schema{Type: "object", Properties: map[string]string{"corrections": "array<OwnerCorrection>", "next_cursor": "string"}},
}, {
	ID: "regionfeedback_read_owner_correction", Path: ownerReadPath, Method: http.MethodPost,
	Summary:       "Read a private correction for its owning scenario",
	Description:   "Requires the verified caller's exact <owner>:read capability. Explicitly records the actor's read of the immutable correction and returns the durable receipt.",
	Category:      "regionfeedback",
	RESTException: &module.RESTException{Reason: module.RESTReasonBrowserSurface, Note: "Returns the exact private correction with a durable authenticated owner read receipt."},
	Response:      &module.Schema{Type: "object", Properties: map[string]string{"schema": "string", "correction_id": "string", "owner_scenario": "string", "event_sha256": "string", "correction": "object", "queued_at": "string", "age_seconds": "integer", "read_by": "string", "read_at": "string", "status": "string", "acknowledged_by": "string", "acknowledged_at": "string"}},
}, {
	ID: "regionfeedback_ack_owner_correction", Path: ownerAckPath, Method: http.MethodPost,
	Summary:       "Acknowledge a correction already read by this owner actor",
	Description:   "Requires the verified caller's exact <owner>:write capability and the digest returned by its read. The idempotent response preserves correction provenance.",
	Category:      "regionfeedback",
	Request:       &module.Schema{Type: "object", Properties: map[string]string{"event_sha256": "lowercase SHA-256 digest"}},
	RESTException: &module.RESTException{Reason: module.RESTReasonBrowserSurface, Note: "Acknowledges an exact owner-read correction through a local JSON endpoint with explicit conflict status."},
	Response:      &module.Schema{Type: "object", Properties: map[string]string{"schema": "string", "correction_id": "string", "owner_scenario": "string", "event_sha256": "string", "correction": "object", "queued_at": "string", "age_seconds": "integer", "read_by": "string", "read_at": "string", "status": "string", "acknowledged_by": "string", "acknowledged_at": "string"}},
}}
