package main

import (
	"errors"
	"io"
	"net/http"
	"sync"

	"buf.build/go/protovalidate"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	errorsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"web-console/internal/errorcontract"
)

const (
	clientFailureBodyLimit  = 2 << 10
	clientFailureEventLimit = 1024
)

// clientFailureEventCache suppresses duplicate outbox deliveries for the most
// recent 1024 event IDs handled by one API process. It is deliberately
// process-local: it needs no schema and bounds memory independently of traffic.
type clientFailureEventCache struct {
	mu    sync.Mutex
	ids   map[string]struct{}
	ring  [clientFailureEventLimit]string
	next  int
	count int
}

var (
	clientFailureValidatorOnce sync.Once
	clientFailureValidator     protovalidate.Validator
	clientFailureValidatorErr  error
)

func (c *clientFailureEventCache) seenOrAdd(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ids == nil {
		c.ids = make(map[string]struct{}, clientFailureEventLimit)
	}
	if _, exists := c.ids[id]; exists {
		return true
	}
	if c.count == clientFailureEventLimit {
		delete(c.ids, c.ring[c.next])
	} else {
		c.count++
	}
	c.ring[c.next] = id
	c.ids[id] = struct{}{}
	c.next = (c.next + 1) % clientFailureEventLimit
	return false
}

func registerClientFailureRoute(router *mux.Router, server *Server) {
	router.HandleFunc("/api/v1/client-failures", server.clientFailureHandler).Methods(http.MethodPost)
}

func (s *Server) clientFailureHandler(w http.ResponseWriter, r *http.Request) {
	if !webConsoleSameOrigin(w, r) {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, clientFailureBodyLimit))
	if err != nil {
		writeRequestBodyError(w, r, "client_failures.report", err)
		return
	}
	var report errorsv1.ClientFailureReport
	if err := protojson.Unmarshal(body, &report); err != nil {
		writeRequestBodyError(w, r, "client_failures.report", err)
		return
	}
	if err := validateClientFailure(&report); err != nil {
		var validationErr *protovalidate.ValidationError
		if errors.As(err, &validationErr) {
			writeRequestCatalogError(w, r, "client_failures.report", "invalid_argument", "Client failure report fields are invalid")
		} else {
			writeRequestCatalogError(w, r, "client_failures.report", "internal_error", "Failure report validation is unavailable")
		}
		return
	}
	if s.clientFailureEvents.seenOrAdd(report.GetEventId()) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	status := 0
	if report.Status != nil {
		status = int(report.GetStatus())
	}
	errorcontract.LogFailure(nil, nil, apihttp.APIFailure{
		Operation: report.GetOperation(), RequestID: report.GetRequestId(), Code: report.GetCode(),
		Category: apihttp.FailureCategory(report.GetCategory()), FailureStatus: status,
		Retry: report.GetRetry(), ResponseStatus: status, Transport: apihttp.FailureTransportBrowser,
		OperationID: report.GetOperationId(), ResourceID: report.GetResourceId(),
		ClientEventID: report.GetEventId(),
	})
	w.WriteHeader(http.StatusNoContent)
}

func validateClientFailure(report *errorsv1.ClientFailureReport) error {
	clientFailureValidatorOnce.Do(func() {
		clientFailureValidator, clientFailureValidatorErr = protovalidate.New()
	})
	if clientFailureValidatorErr != nil {
		return clientFailureValidatorErr
	}
	return clientFailureValidator.Validate(report)
}
