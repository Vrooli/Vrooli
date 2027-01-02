// Package testutil builds HTTP requests for API Library handler tests.
package testutil

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"

	"github.com/gorilla/mux"
)

// Request represents an HTTP test request
type Request struct {
	Method      string
	Path        string
	Body        interface{}
	URLVars     map[string]string
	QueryParams map[string]string
	Headers     map[string]string
}

// NewRequest builds an HTTP test request
func NewRequest(req Request) (*httptest.ResponseRecorder, *http.Request, error) {
	body, err := requestBody(req.Body)
	if err != nil {
		return nil, nil, err
	}
	httpReq := httptest.NewRequest(req.Method, req.Path, body)
	httpReq = applyRequestMetadata(httpReq, req)
	return httptest.NewRecorder(), httpReq, nil
}

func requestBody(value any) (io.Reader, error) {
	if value == nil {
		return nil, nil
	}
	var body []byte
	switch v := value.(type) {
	case string:
		body = []byte(v)
	case []byte:
		body = v
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal request body: %v", err)
		}
		body = encoded
	}
	return bytes.NewReader(body), nil
}

func applyRequestMetadata(httpReq *http.Request, req Request) *http.Request {
	if req.Headers != nil {
		for key, value := range req.Headers {
			httpReq.Header.Set(key, value)
		}
	}

	// Set default content type for POST/PUT requests with body
	if req.Body != nil && httpReq.Header.Get("Content-Type") == "" {
		httpReq.Header.Set("Content-Type", "application/json")
	}

	if req.URLVars != nil {
		httpReq = mux.SetURLVars(httpReq, req.URLVars)
	}
	if req.QueryParams != nil {
		q := httpReq.URL.Query()
		for key, value := range req.QueryParams {
			q.Set(key, value)
		}
		httpReq.URL.RawQuery = q.Encode()
	}
	return httpReq
}
