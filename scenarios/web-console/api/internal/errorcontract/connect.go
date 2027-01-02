package errorcontract

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/apihttp"
)

// ConnectFailure contains the transport details needed to serialize and log a
// catalog-backed failure. Domain handlers choose the code and Connect status;
// this package owns the shared metadata and logging contract.
type ConnectFailure struct {
	Logger         *log.Logger
	Operation      string
	OperationID    string
	RequestID      string
	Code           string
	ConnectCode    connect.Code
	ResponseStatus int
	Retry          bool
	Message        string
	Cause          error
	Metadata       map[string]string
}

type connectFailureInterceptor struct{ logger *log.Logger }

// ConnectFailureInterceptor adds a conservative fallback for Connect failures
// that have not yet been migrated to a domain classifier. Typed failures that
// already carry catalog metadata pass through unchanged.
func ConnectFailureInterceptor(logger *log.Logger) connect.Interceptor {
	return connectFailureInterceptor{logger: logger}
}

func (i connectFailureInterceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
		response, err := next(ctx, request)
		if err == nil || hasCatalogMetadata(err) {
			return response, err
		}
		code, connectCode := classifyConnectFailure(err)
		return nil, NewConnectError(ConnectFailure{
			Logger: i.logger, Operation: connectOperation(request.Spec().Procedure),
			RequestID: request.Header().Get("X-Request-ID"),
			Code:      code, ConnectCode: connectCode,
			ResponseStatus: connectResponseStatus(connectCode, request.Header().Get("Content-Type")), Cause: err,
		})
	}
}

func (i connectFailureInterceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		err := next(ctx, conn)
		if err == nil || hasCatalogMetadata(err) {
			return err
		}
		code, connectCode := classifyConnectFailure(err)
		return NewConnectError(ConnectFailure{
			Logger: i.logger, Operation: connectOperation(conn.Spec().Procedure),
			RequestID: conn.RequestHeader().Get("X-Request-ID"),
			Code:      code, ConnectCode: connectCode,
			ResponseStatus: http.StatusOK, Cause: err,
		})
	}
}

func (connectFailureInterceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}

func hasCatalogMetadata(err error) bool {
	var connectErr *connect.Error
	return errors.As(err, &connectErr) && connectErr.Meta().Get("X-Web-Console-Error-Code") != ""
}

// ConnectCodeFromCause extracts only the stable Connect status code from an
// underlying dependency error. The error message stays out of failure logs.
func ConnectCodeFromCause(cause error) string {
	var connectErr *connect.Error
	if !errors.As(cause, &connectErr) {
		return ""
	}
	return connectErr.Code().String()
}

func classifyConnectFailure(err error) (string, connect.Code) {
	code := connect.CodeOf(err)
	switch code {
	case connect.CodeInvalidArgument, connect.CodeOutOfRange:
		return "invalid_argument", code
	case connect.CodeNotFound:
		return "resource_not_found", code
	case connect.CodeUnauthenticated:
		return "unauthorized", code
	case connect.CodePermissionDenied:
		return "permission_denied", code
	case connect.CodeResourceExhausted:
		return "resource_limit_reached", code
	case connect.CodeFailedPrecondition:
		return "precondition_failed", code
	case connect.CodeAlreadyExists, connect.CodeAborted:
		return "conflict", code
	case connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeCanceled:
		return "dependency_unavailable", code
	case connect.CodeUnimplemented:
		return "operation_not_supported", code
	case connect.CodeUnknown:
		return "internal_error", connect.CodeInternal
	default:
		return "internal_error", code
	}
}

func connectOperation(procedure string) string {
	return "connect." + strings.ReplaceAll(strings.Trim(procedure, "/"), "/", ".")
}

// NewConnectError creates a Connect error with canonical Web Console metadata
// and one correlated log record. Cause types remain in logs; underlying cause
// messages are neither logged nor sent to clients.
func NewConnectError(failure ConnectFailure) *connect.Error {
	definition, ok := Lookup(failure.Code)
	if !ok {
		failure.Code = "internal_error"
		definition, _ = Lookup(failure.Code)
		failure.ConnectCode = connect.CodeInternal
		failure.Retry = false
	}
	if failure.Logger == nil {
		failure.Logger = log.Default()
	}
	if failure.Message == "" {
		failure.Message = definition.Message
	}
	responseStatus := failure.ResponseStatus
	if responseStatus == 0 {
		responseStatus = connectHTTPStatus(failure.ConnectCode)
	}
	LogFailure(nil, failure.Logger, apihttp.APIFailure{
		Operation: failure.Operation, OperationID: failure.OperationID,
		RequestID: failure.RequestID, Code: failure.Code, ResponseStatus: responseStatus,
		Retry: failure.Retry, Transport: apihttp.FailureTransportConnect,
		ConnectCode: failure.ConnectCode.String(), Cause: failure.Cause,
	})

	response := connect.NewError(failure.ConnectCode, errors.New(failure.Message))
	metadata := response.Meta()
	for key, value := range failure.Metadata {
		if key != "" && value != "" {
			metadata.Set(key, value)
		}
	}
	metadata.Set("X-Web-Console-Error-Code", failure.Code)
	metadata.Set("X-Web-Console-Error-Category", definition.Category)
	metadata.Set("X-Web-Console-Recovery", definition.Recovery)
	metadata.Set("X-Web-Console-Retry", strconv.FormatBool(failure.Retry))
	metadata.Set(FailureLoggedHeader, "true")
	if failure.OperationID != "" {
		metadata.Set("X-Web-Console-Operation-ID", failure.OperationID)
	}
	if failure.RequestID != "" {
		metadata.Set("X-Request-ID", failure.RequestID)
	}
	return response
}

// connectHTTPStatus mirrors Connect's documented error-to-HTTP mapping so the
// failure record distinguishes the catalog's REST status from the wire status.
func connectHTTPStatus(code connect.Code) int {
	switch code {
	case connect.CodeCanceled:
		return 499
	case connect.CodeInvalidArgument, connect.CodeFailedPrecondition, connect.CodeOutOfRange:
		return http.StatusBadRequest
	case connect.CodeDeadlineExceeded:
		return http.StatusGatewayTimeout
	case connect.CodeNotFound:
		return http.StatusNotFound
	case connect.CodeAlreadyExists, connect.CodeAborted:
		return http.StatusConflict
	case connect.CodePermissionDenied:
		return http.StatusForbidden
	case connect.CodeResourceExhausted:
		return http.StatusTooManyRequests
	case connect.CodeUnimplemented:
		return http.StatusNotImplemented
	case connect.CodeUnavailable:
		return http.StatusServiceUnavailable
	case connect.CodeUnauthenticated:
		return http.StatusUnauthorized
	default:
		return http.StatusInternalServerError
	}
}

func connectResponseStatus(code connect.Code, contentType string) int {
	contentType = strings.ToLower(contentType)
	if strings.HasPrefix(contentType, "application/grpc") || strings.HasPrefix(contentType, "application/connect+") {
		return http.StatusOK
	}
	return connectHTTPStatus(code)
}

// WriteConnectFailure writes a catalog-backed Connect error for HTTP proxy
// handlers. It uses the request's server-assigned ID for both logs and response.
func WriteConnectFailure(w http.ResponseWriter, r *http.Request, failure ConnectFailure) {
	if failure.RequestID == "" {
		failure.RequestID = r.Header.Get("X-Request-ID")
	}
	if failure.ResponseStatus == 0 {
		failure.ResponseStatus = connectResponseStatus(failure.ConnectCode, r.Header.Get("Content-Type"))
	}
	response := NewConnectError(failure)
	if err := connect.NewErrorWriter().Write(w, r, response); err != nil {
		logger := failure.Logger
		if logger == nil {
			logger = log.Default()
		}
		apihttp.ReportAPIResponseWriteFailure(logger, w, apihttp.APIResponseWriteFailure{
			Operation: failure.Operation, RequestID: failure.RequestID, Status: failure.ResponseStatus, Cause: err,
		})
	}
}
