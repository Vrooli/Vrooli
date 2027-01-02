package serviceorders

import (
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/url"

	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/bundle"
	"landing-page-business-suite-api/internal/commerce"
)

// RegisterVerificationOperations is deliberately separate from RegisterRoutes.
// The host must provide both existing administrator guards. Buyer
// bearers and service principals are not administrator sessions.
func (h *Handler) RegisterVerificationOperations(router *mux.Router, admin, stepUp func(http.HandlerFunc) http.HandlerFunc) error {
	service, ok := h.deps.Runtime.(*commerce.ServiceOrders)
	if !ok || service == nil || service.Mode() != h.mode() || !service.SupportsOffer(commerce.WebsiteVerificationOffer, 1) || router == nil || admin == nil || stepUp == nil {
		return errors.New("verification operations require the matching checkout and both administrator guards")
	}
	const root = "/api/v1/admin/verification-orders"
	bind := func(method, path string, fn http.HandlerFunc) {
		action := fn
		if method != http.MethodGet {
			action = stepUp(action)
		}
		authenticated := admin(action)
		router.Handle(root+path, directRehearsal(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if len(r.Header.Values("Payment-Signature")) != 0 || len(r.Header.Values("Authorization")) != 0 ||
				(r.URL.RawQuery != "" && (path != "" || method != http.MethodGet)) {
				writeError(w, http.StatusBadRequest, "use the administrator session without payment data or extra parameters")
				return
			}
			authenticated(w, r)
		}))).Methods(method)
	}
	inspect := func(w http.ResponseWriter, r *http.Request) {
		id := mux.Vars(r)["order_id"]
		query, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(query) > 1 || len(query) == 1 && (len(query["after"]) != 1 || !verification.ValidID(query.Get("after"))) {
			writeError(w, 400, "supply one order ID cursor")
			return
		}
		cases, err := service.VerificationCases(r.Context(), query.Get("after"), id)
		if err != nil {
			operationError(w, err)
			return
		}
		if id != "" {
			writeJSON(w, 200, cases.Cases[0])
			return
		}
		writeJSON(w, 200, cases)
	}
	bind(http.MethodGet, "", inspect)
	bind(http.MethodGet, "/{order_id}", inspect)
	bind(http.MethodPost, "/cleanup", func(w http.ResponseWriter, r *http.Request) {
		if requireEmptyBody(w, r) != nil {
			writeError(w, 400, "cleanup requires an empty request")
			return
		}
		result, err := service.SweepVerificationEvidence(r.Context())
		if err != nil {
			operationError(w, err)
			return
		}
		writeJSON(w, 200, result)
	})
	bind(http.MethodDelete, "/{order_id}/result", func(w http.ResponseWriter, r *http.Request) {
		if requireEmptyBody(w, r) != nil {
			writeError(w, 400, "removal requires an empty request")
			return
		}
		result, err := service.RemoveVerification(r.Context(), mux.Vars(r)["order_id"])
		if err != nil {
			operationError(w, err)
			return
		}
		writeRemoval(w, result)
	})
	bind(http.MethodPut, "/{order_id}/result", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/zip" || len(r.Header.Values("Content-Encoding")) != 0 {
			writeError(w, 415, "supply the original ZIP unchanged")
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, bundle.MaxBytes))
		if err != nil {
			writeError(w, 413, "a complete original report of at most 3 MiB is required")
			return
		}
		if err = service.RestoreVerification(r.Context(), mux.Vars(r)["order_id"], data); err != nil {
			operationError(w, err)
			return
		}
		inspect(w, r)
	})
	bind(http.MethodPost, "/{order_id}/recover", func(w http.ResponseWriter, r *http.Request) {
		var action string
		if decodeOrderFields(w, r, map[string]any{"action": &action}) != nil || action == "" {
			writeError(w, 400, "supply a single recovery action")
			return
		}
		if err := service.RecoverVerification(r.Context(), mux.Vars(r)["order_id"], action); err != nil {
			operationError(w, err)
			return
		}
		inspect(w, r)
	})
	return nil
}

func operationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "verification unavailable")
	case errors.Is(err, commerce.ErrVerificationGone):
		writeError(w, http.StatusGone, commerce.ErrVerificationGone.Error())
	case errors.Is(err, commerce.ErrServiceOrderResultDigest):
		writeError(w, http.StatusUnprocessableEntity, commerce.ErrServiceOrderResultDigest.Error())
	case errors.Is(err, commerce.ErrVerificationAction), errors.Is(err, commerce.ErrVerificationProtected),
		errors.Is(err, commerce.ErrServiceOrderCancelConflict), errors.Is(err, commerce.ErrServiceOrderRefundConflict):
		writeError(w, http.StatusConflict, commerce.ErrVerificationAction.Error())
	default:
		// Raw upstream failures can contain provider references or signed
		// material. A lost response never means a second order is appropriate.
		writeError(w, http.StatusServiceUnavailable, "inspect the original order before retrying the same action")
	}
}
