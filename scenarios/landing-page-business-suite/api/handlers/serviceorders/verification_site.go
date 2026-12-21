package serviceorders

import (
	"database/sql"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/verification"
	"landing-page-business-suite-api/internal/commerce"
)

type siteOffer struct {
	Mode         string `json:"mode"`
	OfferID      string `json:"offer_id"`
	OfferVersion int    `json:"offer_version"`
}

func privateReadRequest(r *http.Request) bool {
	content, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && content == "application/json" && len(r.Header.Values("Content-Type")) == 1 &&
		r.URL.RawQuery == "" && len(r.Header.Values("Payment-Signature")) == 0
}

// Use a POST body so the private request key cannot enter access logs or
// browser history. Lookup does not require a ready worker or pricing service.
func (h *Handler) recoverVerification(w http.ResponseWriter, r *http.Request) {
	var key string
	if !privateReadRequest(r) || decodeOrderFields(w, r, map[string]any{"idempotency_key": &key}) != nil || strings.TrimSpace(key) == "" {
		writeError(w, http.StatusBadRequest, "supply one order key without payment information")
		return
	}
	order, err := h.deps.Runtime.RecoverVerificationOrder(r.Context(), key, buyerBearer(r))
	switch {
	case errors.Is(err, commerce.ErrServiceOrderBuyerProof), errors.Is(err, commerce.ErrVerificationGone):
		writeServiceError(w, err)
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "matching order not found")
	case err != nil || order == nil:
		writeServiceError(w, commerce.ErrVerificationPending)
	default:
		writeOrder(w, order)
	}
}

// Neither action can create an order or accept a payment. The buyer proof is
// consumed only by LPBS. Both response shapes omit the proof and its hash.
func (h *Handler) siteAction(challenge bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !privateReadRequest(r) {
			writeError(w, 400, "site authorization requires one JSON request without payment data")
			return
		}
		var raw json.RawMessage
		selected := siteOffer{Mode: h.mode()}
		if err := decodeOrderFields(w, r, map[string]any{"offer_id": &selected.OfferID, "offer_version": &selected.OfferVersion, "job_input": &raw}); err != nil {
			writeError(w, 400, "invalid site authorization request")
			return
		}
		if selected.OfferID != commerce.WebsiteVerificationOffer || selected.OfferVersion != 1 || !h.deps.Runtime.SupportsOffer(selected.OfferID, selected.OfferVersion) {
			writeError(w, 404, "unknown service offer")
			return
		}
		input, err := verification.ParseInput(raw)
		if err != nil || input.Fixture() {
			writeError(w, 400, "site authorization requires a valid HTTPS verification input")
			return
		}
		proof := buyerBearer(r)
		if proof == "" {
			writeServiceError(w, commerce.ErrServiceOrderBuyerProof)
			return
		}
		if _, ok := h.resolveQuote(w, r, selected.OfferID, selected.OfferVersion); !ok {
			return
		}
		if challenge {
			grant, err := commerce.VerificationSiteChallenge(proof, input)
			if err != nil {
				writeServiceError(w, err)
				return
			}
			writeJSON(w, 200, struct {
				siteOffer
				Path  string                 `json:"path"`
				Grant verification.SiteGrant `json:"grant"`
			}{selected, grant.Path(), grant})
			return
		}
		check, err := h.deps.Runtime.VerificationSitePreflight(r.Context(), proof, input)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, 200, struct {
			siteOffer
			verification.Preflight
		}{selected, check})
	}
}
