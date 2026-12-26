// Package protectedbrowser calls the local Device Control protected browser transport.
// The caller supplies authorization. Device Control owns lease and document enforcement.
package protectedbrowser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/localhttp"
)

const (
	executionHeader = "X-BAS-Execution-ID"
	leaseHeader     = "X-BAS-Session-Lease-ID"
)

const sessionPath = localhttp.BaseURL + "/api/v1/browser/protected/session/"

type Client struct {
	httpClient *http.Client
}

// New routes only to the co-installed Device Control owner. Callers cannot
// redirect a protected form payload to a host, proxy or driver port.
func New() *Client {
	return &Client{httpClient: &http.Client{
		Transport:     localhttp.NewScenarioTransport("device-control", false),
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Session holds a private driver lease. This type is never returned
// by the agent browser API or serialized into workflow state.
type Session struct {
	sessionID   string
	executionID string
	leaseID     string
}

type Document struct {
	Origin     string `json:"origin"`
	DocumentID string `json:"document_id"`
}

type Field struct {
	Name     string `json:"name"`
	Selector string `json:"selector"`
	Value    string `json:"value,omitempty"`
}

type protectedField struct {
	Name     string  `json:"name"`
	Selector string  `json:"selector"`
	Value    *string `json:"value,omitempty"`
}

type protectedFieldsRequest struct {
	Origin     string           `json:"expected_origin"`
	DocumentID string           `json:"expected_document_id"`
	Fields     []protectedField `json:"fields"`
}

var ErrProtectedDriverOperation = errors.New("protected browser driver operation failed")

func (c *Client) Open(ctx context.Context, expiresAt time.Time) (Session, error) {
	executionID := uuid.NewString()
	request := map[string]any{
		"execution_id":         executionID,
		"workflow_id":          uuid.NewString(),
		"protected_expires_at": expiresAt.UTC().Format(time.RFC3339Nano),
		"session_options": map[string]any{
			"viewport":        map[string]int{"width": 1280, "height": 720},
			"browser_backend": "managed", "reuse_mode": "fresh", "frame_scale": "css",
		},
	}
	var response struct {
		SessionID string `json:"session_id"`
		LeaseID   string `json:"lease_id"`
		Reused    bool   `json:"reused"`
	}
	if err := c.protectedRequest(ctx, Session{}, http.MethodPost, "start", request, &response); err != nil {
		return Session{}, err
	}
	if response.Reused || !validSessionID.MatchString(response.SessionID) || response.LeaseID == "" {
		return Session{}, ErrProtectedDriverOperation
	}
	return Session{sessionID: response.SessionID, executionID: executionID, leaseID: response.LeaseID}, nil
}

func (c *Client) Navigate(ctx context.Context, session Session, targetURL string) (Document, error) {
	return c.readDocument(ctx, session, http.MethodPost, "/navigate", map[string]string{"url": targetURL})
}

func (c *Client) Observe(ctx context.Context, session Session) (Document, error) {
	return c.readDocument(ctx, session, http.MethodGet, "/observation", nil)
}

func (c *Client) readDocument(ctx context.Context, session Session, method, suffix string, input any) (Document, error) {
	var response struct {
		SessionID string `json:"session_id"`
		Document
	}
	if err := c.protectedSessionRequest(ctx, session, method, suffix, input, &response); err != nil {
		return Document{}, err
	}
	if response.SessionID != session.sessionID || response.Origin == "" || response.DocumentID == "" {
		return Document{}, ErrProtectedDriverOperation
	}
	return response.Document, nil
}

func (c *Client) Fill(ctx context.Context, session Session, document Document, fields []Field) error {
	return c.writeFields(ctx, session, "fill", document, fields)
}

func (c *Client) Clear(ctx context.Context, session Session, document Document, fields []Field) error {
	selectors := make([]Field, len(fields))
	for i, field := range fields {
		selectors[i] = Field{Name: field.Name, Selector: field.Selector}
	}
	return c.writeFields(ctx, session, "clear", document, selectors)
}

type Submission string

const (
	SubmissionDispatched Submission = "dispatched"
	SubmissionRefused    Submission = "refused"
	SubmissionUncertain  Submission = "uncertain"
)

type Confirmation string

const (
	ConfirmationMatched   Confirmation = "matched"
	ConfirmationAbsent    Confirmation = "absent"
	ConfirmationUncertain Confirmation = "uncertain"
)

// Confirm observes one preselected marker. The response carries no page data.
func (c *Client) Confirm(ctx context.Context, session Session, origin, selector string) Confirmation {
	request := map[string]string{"expected_origin": origin, "success_selector": selector}
	var receipt struct {
		Status  string `json:"status"`
		Class   string `json:"operation_class"`
		Matched *bool  `json:"matched"`
	}
	if err := c.protectedSessionRequest(ctx, session, http.MethodPost, "/confirm", request, &receipt); err != nil ||
		receipt.Status != "observed" || receipt.Class != "protected_confirm" || receipt.Matched == nil {
		return ConfirmationUncertain
	}
	if *receipt.Matched {
		return ConfirmationMatched
	}
	return ConfirmationAbsent
}

// Submit dispatches a protected form once. An unrecognized or missing reply
// leaves the effect uncertain and cannot justify a repeat submission.
func (c *Client) Submit(ctx context.Context, session Session, document Document, selector string) Submission {
	if !session.valid() {
		return SubmissionRefused
	}
	request := struct {
		Origin     string `json:"expected_origin"`
		DocumentID string `json:"expected_document_id"`
		Selector   string `json:"submit_selector"`
	}{document.Origin, document.DocumentID, selector}
	var receipt struct {
		Status string `json:"status"`
		Class  string `json:"operation_class"`
	}
	status, err := c.protectedExchange(ctx, session, http.MethodPost,
		session.sessionID+"/submit", request, &receipt)
	if err == nil && receipt.Class == "protected_submit" {
		switch {
		case status == http.StatusOK && receipt.Status == "submitted":
			return SubmissionDispatched
		case status == http.StatusConflict && receipt.Status == "refused":
			return SubmissionRefused
		}
	}
	return SubmissionUncertain
}

func (c *Client) writeFields(ctx context.Context, session Session, mode string, document Document, fields []Field) error {
	requestFields := make([]protectedField, 0, len(fields))
	for _, field := range fields {
		requestField := protectedField{Name: field.Name, Selector: field.Selector}
		if mode == "fill" {
			value := field.Value
			requestField.Value = &value
		}
		requestFields = append(requestFields, requestField)
	}
	request := protectedFieldsRequest{Origin: document.Origin, DocumentID: document.DocumentID, Fields: requestFields}
	var receipt struct {
		Status        string   `json:"status"`
		Class         string   `json:"operation_class"`
		AffectedCount int      `json:"affected_count"`
		Fields        []string `json:"fields"`
		Document
	}
	if err := c.protectedSessionRequest(ctx, session, http.MethodPost, "/"+mode, request, &receipt); err != nil {
		return err
	}
	if receipt.Status != "ok" || receipt.Class != "protected_"+mode || receipt.Document != document ||
		receipt.AffectedCount != len(fields) || !slices.EqualFunc(receipt.Fields, fields, func(name string, field Field) bool {
		return name == field.Name
	}) {
		return ErrProtectedDriverOperation
	}
	return nil
}

func (c *Client) Close(ctx context.Context, session Session) error {
	if !session.valid() {
		return ErrProtectedDriverOperation
	}
	var response struct {
		Success bool `json:"success"`
		Error   struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	request := map[string]string{"execution_id": session.executionID, "lease_id": session.leaseID}
	status, err := c.protectedExchange(ctx, session, http.MethodPost, session.sessionID+"/close", request, &response)
	if err != nil {
		return ErrProtectedDriverOperation
	}
	if status == http.StatusNotFound && response.Error.Code == "SESSION_NOT_FOUND" {
		return nil // The driver confirmed this execution lease is no longer held.
	}
	if status != http.StatusOK || !response.Success || response.Error.Code != "" {
		return ErrProtectedDriverOperation
	}
	return nil
}

// The session ID is exactly one unescaped path segment, never a relative path.
var validSessionID = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")

func (s Session) valid() bool {
	return validSessionID.MatchString(s.sessionID) && s.executionID != "" && s.leaseID != ""
}

func (c *Client) protectedSessionRequest(ctx context.Context, session Session, method, suffix string, input, output any) error {
	if !session.valid() {
		return ErrProtectedDriverOperation
	}
	return c.protectedRequest(ctx, session, method, session.sessionID+suffix, input, output)
}

func (c *Client) protectedRequest(ctx context.Context, session Session, method, path string, input, output any) error {
	status, err := c.protectedExchange(ctx, session, method, path, input, output)
	if err != nil || status != http.StatusOK {
		return ErrProtectedDriverOperation
	}
	return nil
}

func (c *Client) protectedExchange(ctx context.Context, session Session, method, path string, input, output any) (int, error) {
	if c == nil || c.httpClient == nil || c.httpClient.Transport == nil {
		return 0, ErrProtectedDriverOperation
	}
	var err error
	var payload []byte
	if input != nil {
		payload, err = json.Marshal(input)
		if err != nil {
			return 0, ErrProtectedDriverOperation
		}
		defer clear(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, sessionPath+path, bytes.NewReader(payload))
	if err != nil {
		return 0, ErrProtectedDriverOperation
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if session.valid() {
		req.Header.Set(executionHeader, session.executionID)
		req.Header.Set(leaseHeader, session.leaseID)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, ErrProtectedDriverOperation
	}
	defer resp.Body.Close()
	if output != nil {
		const maxProtectedResponse = 16 << 10
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxProtectedResponse+1))
		if err != nil || len(raw) > maxProtectedResponse || json.Unmarshal(raw, output) != nil {
			return resp.StatusCode, ErrProtectedDriverOperation
		}
	}
	return resp.StatusCode, nil
}

// CountRecords returns only the bounded count computed inside the driver.
func (c *Client) CountRecords(ctx context.Context, session Session, path string) (int, error) {
	var receipt struct {
		Class string `json:"operation_class"`
		Count *int   `json:"record_count"`
	}
	if err := c.protectedSessionRequest(ctx, session, http.MethodPost, "/count-records", map[string]string{"path": path}, &receipt); err != nil || receipt.Class != "protected_record_count" || receipt.Count == nil || *receipt.Count < 0 || *receipt.Count > 10000 {
		return 0, ErrProtectedDriverOperation
	}
	return *receipt.Count, nil
}
