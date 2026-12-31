package agentpolicy

import (
	"errors"
	"net/http"
	"path"
	"strings"

	"brand-manager/internal/httpx"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

// The policy wraps both REST and Connect. Connect clients decode the code
// using the protocol enum, while REST callers can use the specific reason.
func reject(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	if strings.HasPrefix(path.Clean(r.URL.Path), "/vrooli.") {
		switch status {
		case http.StatusBadRequest:
			code = "invalid_argument"
		case http.StatusRequestEntityTooLarge, http.StatusTooManyRequests:
			code = "resource_exhausted"
		case http.StatusPreconditionRequired:
			code = "failed_precondition"
		case http.StatusServiceUnavailable:
			code = "unavailable"
		case http.StatusForbidden:
			code = "permission_denied"
		}
	}
	httpx.WriteError(w, status, code, message)
}

func denied(w http.ResponseWriter, message string) {
	httpx.WriteError(w, http.StatusForbidden, "permission_denied", message)
}

func bodyFailure(w http.ResponseWriter, r *http.Request, err error, limit string) {
	var overflow *http.MaxBytesError
	if errors.As(err, &overflow) {
		reject(w, r, 413, "payload_too_large", "Keep the request within "+limit+".")
		return
	}
	reject(w, r, 400, "request_interrupted", "The request was interrupted. Send the complete request again.")
}

func grantFailure(w http.ResponseWriter, r *http.Request, err error) {
	if failure, ok := identity.FailureFromError(err); errors.Is(err, authn.ErrCannotDecide) || (ok && failure.Class == identity.FailureUnavailable) {
		reject(w, r, 503, "authorization_unavailable", "Cannot verify the delegated operation right now. Try again later.")
		return
	}
	if refusal, ok := errors.AsType[*authn.OperationRefusal](err); ok {
		// The shared refusal provides the exact authorization request when
		// a reviewed policy exists. Do not expose enclosing service errors.
		denied(w, refusal.Error())
	} else {
		denied(w, "The delegated operation does not cover this action.")
	}
}
