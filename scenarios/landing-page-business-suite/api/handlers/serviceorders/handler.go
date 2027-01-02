// Package serviceorders serves buyer-bound LPBS service orders.
package serviceorders

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/offer-desk/servicequote"
	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
	"landing-page-business-suite-api/internal/commerce"
)

const maxRequestBytes = 64 << 10

// Runtime is deliberately limited to the service-order operations needed by
// buyer checkout and verified receipt recovery.
type Runtime interface {
	RecoverVerificationOrder(context.Context, string, string) (*commerce.ServiceOrder, error)
	VerificationSitePreflight(context.Context, string, verification.Input) (verification.Preflight, error)
	SupportsOffer(string, int) bool
	VerificationCapacity(context.Context) verification.Capacity
	BeginFromOffer(context.Context, servicequote.Source, commerce.ServiceOrderOfferRequest) (*commerce.ServiceOrder, error)
	AuthorizeOrder(context.Context, string, string) (bool, error)
	GetOrder(context.Context, string) (*commerce.ServiceOrder, error)
	VerifyAndCapture(context.Context, string) (*commerce.ServiceOrder, error)
	Reconcile(context.Context, string) (*commerce.ServiceOrder, error)
	CancelVerification(context.Context, string, string) (*commerce.ServiceOrder, error)
	RequestX402RefundReview(context.Context, string, string) (*commerce.X402RefundReview, error)
	Refund(context.Context, string) (*commerce.ServiceOrder, error)
	EraseVerification(context.Context, string, string) (*commerce.EvidenceRemoval, error)
	VerificationZIP(context.Context, string, string) (*commerce.VerificationDelivery, error)
	RecordResultIssued(context.Context, string, string) error
	AcceptResult(context.Context, string, string, string) (*commerce.ServiceOrderResultAcceptance, error)
}

type DeliveryResult struct {
	Format string
	Body   []byte
}

type ResultReader interface {
	ReadResult(context.Context, commerce.ServiceOrder) (DeliveryResult, error)
}

type Dependencies struct {
	Runtime  Runtime
	Offers   servicequote.Source
	Results  ResultReader
	TestMode bool
}

type Handler struct {
	origin       string
	trustedProxy func(string) bool
	deps         Dependencies
	router       *mux.Router
}

func NewHandler(deps Dependencies) (*Handler, error) {
	if service, ok := deps.Runtime.(*commerce.ServiceOrders); !deps.TestMode || ok && service != nil && service.Mode() != "sandbox" {
		return nil, errors.New("service-order HTTP transport is available only in test mode")
	}
	return newHandler(deps, "", nil)
}
func newHandler(deps Dependencies, origin string, trustedProxy func(string) bool) (*Handler, error) {
	if deps.Runtime == nil || deps.Offers == nil {
		return nil, errors.New("service-order runtime and canonical offer source are required")
	}
	h := &Handler{deps: deps, origin: origin, trustedProxy: trustedProxy, router: mux.NewRouter().StrictSlash(false)}
	h.RegisterRoutes(h.router)
	return h, nil
}

func directRehearsal(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !isLoopbackRequest(r) {
			writeError(w, http.StatusForbidden, "test service-order transport requires a direct loopback client")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) RegisterRoutes(router *mux.Router) {
	// Guard the same routes on the embedded and host-owned routers without
	// imposing a loopback restriction on unrelated LPBS operations.
	bind := func(path string, action http.HandlerFunc) *mux.Route {
		return router.Handle(path, h.boundary(action))
	}
	// The rehearsal OpenAPI client checks the advertised methods before
	// creating an order. Discovery must use the same loopback guard.
	bindOffer := func(path, method string, action http.HandlerFunc) {
		bind(path, action).Methods(method)
		if h.deps.TestMode {
			bind(path, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Allow", method+", OPTIONS")
				w.WriteHeader(http.StatusNoContent)
			}).Methods(http.MethodOptions)
		}
	}
	bindOffer("/api/v1/service-orders/offer", http.MethodGet, h.offer)
	bind("/api/v1/service-orders/availability", h.availability).Methods(http.MethodGet)
	bind("/api/v1/service-orders/recover", h.recoverVerification).Methods(http.MethodPost)
	bind("/api/v1/service-orders/site-challenge", h.siteAction(true)).Methods(http.MethodPost)
	bind("/api/v1/service-orders/preflight", h.siteAction(false)).Methods(http.MethodPost)
	bindOffer("/api/v1/service-orders", http.MethodPost, h.begin)
	bind("/api/v1/service-orders/{order_id}", h.get).Methods(http.MethodGet)
	bind("/api/v1/service-orders/{order_id}/result", h.result).Methods(http.MethodGet)
	bind("/api/v1/service-orders/{order_id}/result", h.eraseVerification).Methods(http.MethodDelete)
	bind("/api/v1/service-orders/{order_id}/accept", h.accept).Methods(http.MethodPost)
	bind("/api/v1/service-orders/{order_id}/verify-capture", h.verifyCapture).Methods(http.MethodPost)
	bind("/api/v1/service-orders/{order_id}/reconcile", h.reconcile).Methods(http.MethodPost)
	bind("/api/v1/service-orders/{order_id}/cancel", h.cancelVerification).Methods(http.MethodPost)
	bind("/api/v1/service-orders/{order_id}/refund-review", h.requestRefundReview).Methods(http.MethodPost)
	if h.deps.TestMode {
		bind("/api/v1/service-orders/{order_id}/refund", h.refund).Methods(http.MethodPost)
	}
}

type offerResponse struct {
	OfferID      string `json:"offer_id"`
	OfferVersion int    `json:"offer_version"`
	AmountMinor  int64  `json:"amount_minor"`
	Currency     string `json:"currency"`
}

func (h *Handler) offer(w http.ResponseWriter, r *http.Request) {
	if quote, ok := h.quote(w, r, false); ok {
		writeJSON(w, http.StatusOK, quote)
	}
}

// availability is a snapshot. It cannot place a hold, begin an order or
// disclose the origins for which the verifier has been enabled.
func (h *Handler) availability(w http.ResponseWriter, r *http.Request) {
	quote, ok := h.quote(w, r, true)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, struct {
		offerResponse
		Mode     string                `json:"mode"`
		Capacity verification.Capacity `json:"capacity"`
	}{quote, h.mode(), h.deps.Runtime.VerificationCapacity(r.Context())})
}

func (h *Handler) quote(w http.ResponseWriter, r *http.Request, websiteOnly bool) (offerResponse, bool) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	offerIDs, versionValues := query["offer_id"], query["offer_version"]
	if err != nil || len(query) != 2 || len(offerIDs) != 1 || len(versionValues) != 1 || offerIDs[0] == "" || strings.TrimSpace(offerIDs[0]) != offerIDs[0] {
		writeError(w, http.StatusBadRequest, "exactly one offer_id and offer_version are required")
		return offerResponse{}, false
	}
	version, err := strconv.Atoi(versionValues[0])
	if err != nil || version < 1 || strconv.Itoa(version) != versionValues[0] {
		writeError(w, http.StatusBadRequest, "offer_version must be a positive integer")
		return offerResponse{}, false
	}
	if websiteOnly && (offerIDs[0] != commerce.WebsiteVerificationOffer || version != 1) || !h.deps.Runtime.SupportsOffer(offerIDs[0], version) {
		writeError(w, http.StatusNotFound, "service offer is unavailable for checkout")
		return offerResponse{}, false
	}
	return h.resolveQuote(w, r, offerIDs[0], version)
}
func (h *Handler) resolveQuote(w http.ResponseWriter, r *http.Request, id string, version int) (offerResponse, bool) {
	quote, err := h.deps.Offers.ResolveServiceOrderQuote(r.Context(), id, version)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "canonical service offer is unavailable")
		return offerResponse{}, false
	}
	if quote.Approved() != (h.origin != "") || quote.OfferID != id || quote.OfferVersion != version || quote.AmountMinor <= 0 || quote.Currency != "USD" {
		writeError(w, http.StatusBadGateway, "canonical service offer returned invalid quote terms")
		return offerResponse{}, false
	}
	if id == commerce.WebsiteVerificationOffer && version == 1 {
		w.Header().Set("X-Verification-Retention-Hours", strconv.Itoa(int(servicequote.VerificationRetrievalWindow/time.Hour)))
	}
	return offerResponse{OfferID: quote.OfferID, OfferVersion: quote.OfferVersion, AmountMinor: quote.AmountMinor, Currency: quote.Currency}, true
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.router.ServeHTTP(w, r)
}

func (h *Handler) begin(w http.ResponseWriter, r *http.Request) {
	var request commerce.ServiceOrderOfferRequest
	if err := decodeOrderFields(w, r, map[string]any{
		"offer_id": &request.OfferID, "offer_version": &request.OfferVersion, "door": &request.Door,
		"agent_manager_run_id": &request.AgentManagerRunID, "idempotency_key": &request.IdempotencyKey,
		"job_input": &request.JobInput, "payment_signature": &request.PaymentSignature, "acquisition_site": &request.AcquisitionSite,
		"acquisition_visit": &request.AcquisitionVisit,
	}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(request.OfferID) == "" || request.OfferVersion < 1 || strings.TrimSpace(request.IdempotencyKey) == "" {
		writeError(w, http.StatusBadRequest, "offer_id, positive offer_version, and idempotency_key are required")
		return
	}
	direct := request.Door == commerce.ServiceOrderDoorX402
	if h.origin != "" && (!direct || request.OfferID != commerce.WebsiteVerificationOffer || request.OfferVersion != 1 || request.AgentManagerRunID != "" || request.AcquisitionSite != "" || request.AcquisitionVisit != "") {
		writeError(w, http.StatusBadRequest, "only direct website verification v1 is available")
		return
	}
	if direct && (request.PaymentSignature != "" || len(r.Header.Values("X-Payment")) > 0 || r.URL.RawQuery != "" || r.URL.ForceQuery || h.deps.TestMode && r.TLS != nil) {
		writeError(w, http.StatusBadRequest, "direct x402 requires the exact order resource and header-only payment")
		return
	}
	if signatures := r.Header.Values("Payment-Signature"); len(signatures) > 0 {
		if len(signatures) != 1 || request.PaymentSignature != "" || len(signatures[0]) > maxRequestBytes || strings.TrimSpace(signatures[0]) == "" {
			writeError(w, http.StatusBadRequest, "supply exactly one bounded Payment-Signature")
			return
		}
		request.PaymentSignature = signatures[0]
	}
	origin := h.origin
	if origin == "" {
		origin = "http://" + r.Host
	}
	target := origin + r.URL.EscapedPath()
	if direct && request.PaymentSignature != "" && !x402order.MatchesResource(request.PaymentSignature, target) {
		writeError(w, http.StatusBadRequest, "x402 payment resource does not match this request")
		return
	}
	request.PrivateResultToken = buyerBearer(r)
	order, err := h.deps.Runtime.BeginFromOffer(r.Context(), h.deps.Offers, request)
	if err != nil {
		var challenge *commerce.ServiceOrderPaymentRequired
		if direct && errors.As(err, &challenge) && !x402order.MatchesResource(challenge.Header, target) {
			writeError(w, http.StatusServiceUnavailable, "x402 resource does not match this checkout")
			return
		}
		writeServiceError(w, err)
		return
	}
	if direct {
		h.finishX402(w, r, order)
		return
	}
	writeOrder(w, order)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	orderID := mux.Vars(r)["order_id"]
	if _, ok := h.authorizeOrder(w, r, orderID); !ok {
		return
	}
	order, err := h.deps.Runtime.GetOrder(r.Context(), orderID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOrder(w, order)
}

func (h *Handler) eraseVerification(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" || len(r.Header.Values("Payment-Signature")) > 0 || requireEmptyBody(w, r) != nil {
		writeError(w, http.StatusBadRequest, "erase requires an empty request without payment data")
		return
	}
	receipt, err := h.deps.Runtime.EraseVerification(r.Context(), mux.Vars(r)["order_id"], buyerBearer(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeRemoval(w, receipt)
}

func writeRemoval(w http.ResponseWriter, receipt *commerce.EvidenceRemoval) {
	status := http.StatusAccepted
	if receipt.WorkerConfirmed {
		status = http.StatusOK
	}
	writeJSON(w, status, receipt)
}

func (h *Handler) result(w http.ResponseWriter, r *http.Request) {
	orderID := mux.Vars(r)["order_id"]
	private, ok := h.authorizeOrder(w, r, orderID)
	if !ok {
		return
	}
	order, err := h.deps.Runtime.GetOrder(r.Context(), orderID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if order.State != commerce.ServiceOrderReconciled {
		writeError(w, http.StatusConflict, "order result is available only after reconciliation")
		return
	}
	var result DeliveryResult
	var website *commerce.VerificationDelivery
	switch {
	case order.OfferID == commerce.WebsiteVerificationOffer && order.OfferVersion == 1:
		result.Format = "zip"
		website, err = h.deps.Runtime.VerificationZIP(r.Context(), order.ID, buyerBearer(r))
		if err == nil && website != nil {
			result.Body = website.ZIP
		}
	case h.deps.Results != nil:
		result, err = h.deps.Results.ReadResult(r.Context(), *order)
	default:
		writeError(w, http.StatusServiceUnavailable, "test delivery result reader is unavailable")
		return
	}
	if errors.Is(err, commerce.ErrVerificationGone) {
		writeServiceError(w, err)
		return
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "verified delivery result is unavailable")
		return
	}
	var extension, contentType string
	switch {
	case result.Format == "markdown":
		extension, contentType = "md", "text/markdown; charset=utf-8"
	case result.Format == "xlsx" && private:
		extension, contentType = "xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case result.Format == "zip" && private:
		extension, contentType = "zip", "application/zip"
	}
	if extension == "" || len(result.Body) == 0 {
		writeError(w, http.StatusBadGateway, "test delivery result has an unsupported format or empty content")
		return
	}
	digest := sha256.Sum256(result.Body)
	digestHex := hex.EncodeToString(digest[:])
	if err := h.deps.Runtime.RecordResultIssued(r.Context(), order.ID, digestHex); err != nil {
		switch {
		case errors.Is(err, commerce.ErrVerificationGone):
			writeServiceError(w, err)
		case errors.Is(err, commerce.ErrServiceOrderResultDigest):
			writeError(w, http.StatusUnprocessableEntity, "verified delivery result does not match")
		case errors.Is(err, commerce.ErrServiceOrderResultRefunded):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusServiceUnavailable, "verified result receipt could not be recorded")
		}
		return
	}
	filename := fmt.Sprintf("%s-%s.%s", url.PathEscape(order.OfferID), order.JobID, extension)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("X-Content-SHA256", digestHex)
	if website != nil {
		writeVerificationExpiry(w, order)
		w.Header().Set("X-Verification-Checks", fmt.Sprintf("%d/%d", website.Passed, website.Total))
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(result.Body)
}

func (h *Handler) accept(w http.ResponseWriter, r *http.Request) {
	orderID := mux.Vars(r)["order_id"]
	private, ok := h.authorizeOrder(w, r, orderID)
	if !ok {
		return
	}
	if !private {
		writeError(w, http.StatusNotFound, "result acceptance requires a buyer-bound order")
		return
	}
	var digest string
	if err := decodeOrderFields(w, r, map[string]any{"result_sha256": &digest}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	receipt, err := h.deps.Runtime.AcceptResult(r.Context(), orderID, buyerBearer(r), digest)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

func (h *Handler) verifyCapture(w http.ResponseWriter, r *http.Request) {
	orderID := mux.Vars(r)["order_id"]
	if _, ok := h.authorizeOrder(w, r, orderID); !ok {
		return
	}
	if err := requireEmptyBody(w, r); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	order, err := h.deps.Runtime.VerifyAndCapture(r.Context(), orderID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOrder(w, order)
}

func (h *Handler) reconcile(w http.ResponseWriter, r *http.Request) {
	orderID := mux.Vars(r)["order_id"]
	if _, ok := h.authorizeOrder(w, r, orderID); !ok {
		return
	}
	if err := requireEmptyBody(w, r); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	order, err := h.deps.Runtime.Reconcile(r.Context(), orderID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOrder(w, order)
}

func (h *Handler) authorizeOrder(w http.ResponseWriter, r *http.Request, orderID string) (bool, bool) {
	private, err := h.deps.Runtime.AuthorizeOrder(r.Context(), orderID, buyerBearer(r))
	if err != nil {
		if errors.Is(err, commerce.ErrServiceOrderBuyerProof) || errors.Is(err, sql.ErrNoRows) {
			writeServiceError(w, err)
		} else {
			writeError(w, http.StatusServiceUnavailable, "service-order access check is unavailable")
		}
		return false, false
	}
	return private, true
}

func buyerBearer(r *http.Request) string {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return ""
	}
	scheme, proof, valid := strings.Cut(values[0], " ")
	if !valid || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return proof
}

func (h *Handler) cancelVerification(w http.ResponseWriter, r *http.Request) {
	if err := requireEmptyBody(w, r); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	order, err := h.deps.Runtime.CancelVerification(r.Context(), mux.Vars(r)["order_id"], buyerBearer(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOrder(w, order)
}

func (h *Handler) requestRefundReview(w http.ResponseWriter, r *http.Request) {
	if err := requireEmptyBody(w, r); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	review, err := h.deps.Runtime.RequestX402RefundReview(r.Context(), mux.Vars(r)["order_id"], buyerBearer(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if review.DecidedAt != nil {
		writeJSON(w, http.StatusOK, review)
		return
	}
	writeJSON(w, http.StatusAccepted, review)
}

func (h *Handler) refund(w http.ResponseWriter, r *http.Request) {
	if err := requireEmptyBody(w, r); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	orderID := mux.Vars(r)["order_id"]
	if _, ok := h.authorizeOrder(w, r, orderID); !ok {
		return
	}
	order, err := h.deps.Runtime.Refund(r.Context(), orderID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOrder(w, order)
}

// Command fields must appear exactly once with their canonical spelling.
// The offer's own validator receives the raw job_input object unchanged.
func decodeOrderFields(w http.ResponseWriter, r *http.Request, fields map[string]any) error {
	invalid := errors.New("supply one JSON object with distinct supported fields")
	if r.Body == nil {
		return invalid
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return invalid
	}
	for d.More() {
		name, err := d.Token()
		key, ok := name.(string)
		if err != nil || !ok || fields[key] == nil {
			return invalid
		}
		var raw json.RawMessage
		if d.Decode(&raw) != nil || !utf8.Valid(raw) || string(raw) == "null" || json.Unmarshal(raw, fields[key]) != nil {
			return invalid
		}
		delete(fields, key)
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') || d.Decode(new(any)) != io.EOF {
		return invalid
	}
	return nil
}

func requireEmptyBody(w http.ResponseWriter, r *http.Request) error {
	if r.Body == nil {
		return nil
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	var extra any
	if err := decoder.Decode(&extra); err == io.EOF {
		return nil
	} else if err != nil {
		return err
	}
	return errors.New("request body must be empty")
}

func isLoopbackRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		return false
	}
	if !net.ParseIP(host).IsLoopback() {
		return false
	}
	// A local reverse proxy or a page loaded under a remote hostname must
	// never become an unauthenticated path to rehearsal operations.
	hostname := (&url.URL{Host: r.Host}).Hostname()
	if !strings.EqualFold(hostname, "localhost") && !net.ParseIP(hostname).IsLoopback() {
		return false
	}
	for _, name := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-IP"} {
		if len(r.Header.Values(name)) != 0 {
			return false
		}
	}
	if site := r.Header.Values("Sec-Fetch-Site"); len(site) > 1 || len(site) == 1 && site[0] != "same-origin" && site[0] != "none" {
		return false
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	origins := r.Header.Values("Origin")
	return len(origins) == 0 || len(origins) == 1 && strings.EqualFold(origins[0], scheme+"://"+r.Host)
}

func writeVerificationExpiry(w http.ResponseWriter, order *commerce.ServiceOrder) {
	if order != nil && order.OfferID == commerce.WebsiteVerificationOffer && order.State == commerce.ServiceOrderReconciled && !order.ResultExpiresAt.IsZero() {
		w.Header().Set("X-Verification-Expires-At", order.ResultExpiresAt.UTC().Format(time.RFC3339Nano))
	}
}

func writeServiceError(w http.ResponseWriter, err error) {
	if errors.Is(err, commerce.ErrVerificationGone) {
		writeError(w, http.StatusGone, commerce.ErrVerificationGone.Error())
		return
	}
	if errors.Is(err, commerce.ErrVerificationProtected) {
		writeError(w, http.StatusConflict, commerce.ErrVerificationProtected.Error())
		return
	}
	var challenge *commerce.ServiceOrderPaymentRequired
	if errors.As(err, &challenge) {
		w.Header().Set("Payment-Required", challenge.Header)
		writeError(w, http.StatusPaymentRequired, challenge.Error())
		return
	}
	var broadcast *commerce.TreasuryX402BroadcastPending
	if errors.As(err, &broadcast) {
		if header, encodeErr := x402order.RefusalHeader("settlement_pending", broadcast.Transaction); encodeErr == nil {
			w.Header().Set("Payment-Response", header)
		}
	}
	status := http.StatusUnprocessableEntity
	if errors.Is(err, commerce.ErrServiceOrderRecoveryPending) || errors.Is(err, commerce.ErrTreasuryX402Unavailable) || errors.Is(err, commerce.ErrVerificationPending) || errors.Is(err, commerce.ErrTreasuryX402SettlementPending) || errors.Is(err, commerce.ErrTreasuryX402ReceiptNotFound) {
		w.Header().Set("Retry-After", "2")
		writeError(w, http.StatusServiceUnavailable, "retry the same service order")
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		status = http.StatusNotFound
	}
	if errors.Is(err, commerce.ErrServiceOrderCancelConflict) || errors.Is(err, commerce.ErrServiceOrderIdempotencyConflict) || errors.Is(err, commerce.ErrServiceOrderRefundConflict) ||
		errors.Is(err, commerce.ErrServiceOrderResultNotIssued) || errors.Is(err, commerce.ErrServiceOrderResultRefunded) ||
		errors.Is(err, commerce.ErrServiceOrderBuyerBindingConflict) {
		status = http.StatusConflict
	}
	if errors.Is(err, commerce.ErrServiceOrderRefundPending) {
		status = http.StatusServiceUnavailable
	}
	if errors.Is(err, commerce.ErrServiceOrderBuyerProof) || errors.Is(err, commerce.ErrVerificationSiteDenied) {
		status = http.StatusForbidden
	}
	// Providers, payments and SQL errors can carry sensitive diagnostics.
	// Only a known contract reason may reach a customer.
	for _, reason := range []error{commerce.ErrServiceOrderBuyerProof, commerce.ErrVerificationSiteDenied,
		commerce.ErrServiceOrderResultDigest, commerce.ErrServiceOrderResultNotIssued, commerce.ErrServiceOrderResultRefunded,
		commerce.ErrServiceOrderBuyerBindingConflict, commerce.ErrServiceOrderIdempotencyConflict, commerce.ErrServiceOrderCancelConflict,
		commerce.ErrServiceOrderRefundConflict, commerce.ErrServiceOrderRefundPending} {
		if errors.Is(err, reason) {
			writeError(w, status, reason.Error())
			return
		}
	}
	if status == http.StatusNotFound {
		writeError(w, status, "order not found")
		return
	}
	writeError(w, status, "the order could not be completed. Check its original receipt before retrying")
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
