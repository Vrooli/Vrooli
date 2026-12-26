package commerce

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"github.com/vrooli/vrooli/scenarios/offer-desk/servicequote"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	serviceOrderSandboxMode      = "sandbox"
	serviceOrderProductionMode   = "production"
	ServiceOrderDoorBrowser      = "browser"
	ServiceOrderDoorBrowserAgent = "browsing_agent"
	ServiceOrderDoorMCP          = "mcp"
	ServiceOrderDoorAgentRun     = "agent_manager_x402"
	ServiceOrderDoorX402         = "x402"
	ServiceOrderCreated          = "created"
	ServiceOrderAuthorized       = "authorized"
	ServiceOrderVerifyFailed     = "verification_failed"
	ServiceOrderVerified         = "verified"
	ServiceOrderCapturePending   = "capture_pending"
	ServiceOrderCaptured         = "captured"
	ServiceOrderVoided           = "voided"
	ServiceOrderDeclined         = "declined"
	ServiceOrderLedgerPending    = "ledger_pending"
	ServiceOrderReconciled       = "reconciled"
	ServiceOrderRefundPending    = "refund_pending"
	ServiceOrderRefunded         = "refunded"
)

var ErrServiceOrderIdempotencyConflict = errors.New("service order idempotency key was reused with changed offer terms")

type ServiceOrderOfferRequest struct {
	OfferID            string
	OfferVersion       int
	Door               string
	AgentManagerRunID  string
	IdempotencyKey     string
	JobInput           json.RawMessage
	PaymentSignature   string
	AcquisitionSite    string
	AcquisitionVisit   string
	PrivateResultToken string
}

type BeginServiceOrderRequest struct {
	Quote              servicequote.Quote
	Door               string
	AgentManagerRunID  string
	IdempotencyKey     string
	JobInput           json.RawMessage
	PaymentSignature   string
	AcquisitionSite    string
	AcquisitionVisit   string
	PrivateResultToken string
}

type ServiceOrder struct {
	ResultExpiresAt        time.Time `json:"-"`
	workerScope            verificationScope
	x402Payer, x402Network string
	ID                     string          `json:"order_id"`
	JobID                  string          `json:"job_id"`
	OfferID                string          `json:"offer_id"`
	OfferVersion           int             `json:"offer_version"`
	JobInput               json.RawMessage `json:"job_input"`
	AmountMinor            int64           `json:"amount_minor"`
	Currency               string          `json:"currency"`
	Door                   string          `json:"door"`
	AgentManagerRunID      string          `json:"agent_manager_run_id,omitempty"`
	Mode                   string          `json:"mode"`
	State                  string          `json:"state"`
	AuthorizationID        string          `json:"authorization_id,omitempty"`
	VerificationID         string          `json:"verification_id,omitempty"`
	CaptureID              string          `json:"capture_id,omitempty"`
	LedgerPostingID        string          `json:"ledger_posting_id,omitempty"`
	LedgerReceiptID        string          `json:"ledger_receipt_id,omitempty"`
	RefundID               string          `json:"refund_id,omitempty"`
	RefundPostingID        string          `json:"refund_ledger_posting_id,omitempty"`
	RefundReceiptID        string          `json:"refund_ledger_receipt_id,omitempty"`
	TreasuryExternalID     string          `json:"treasury_external_id,omitempty"`
	CreatedAt              time.Time       `json:"created_at"`
	UpdatedAt              time.Time       `json:"updated_at"`
}

type ServiceOrderAuthorizationRequest struct {
	OrderID, JobID, IdempotencyKey                       string
	Door, OfferID, ResourceID, PriceID, PaymentSignature string
	OfferVersion                                         int
	AmountMinor                                          int64
	Currency                                             string
}
type ServiceOrderAuthorizationReceipt struct {
	EventID, AuthorizationID, Payer, Network string
	Sandbox, Approved                        bool
}
type ServiceOrderCaptureRequest struct {
	OrderID, JobID, AuthorizationID, IdempotencyKey string
	Door, ResourceID, PriceID, Payer, Network       string
	AmountMinor                                     int64
	Currency                                        string
}
type ServiceOrderCaptureReceipt struct {
	EventID, CaptureID, TreasuryExternalID string
	Sandbox, Captured                      bool
}
type (
	ServiceOrderVoidRequest struct{ OrderID, JobID, ResourceID, PriceID, Payer, Network, AuthorizationID, IdempotencyKey, Door string }
	ServiceOrderVoidReceipt struct {
		EventID, VoidID string
		Sandbox, Voided bool
	}
)

type ServiceOrderVerification struct {
	ReceiptID string
	Passed    bool
	// ResultSHA256 is required for a passing private result.
	ResultSHA256 string
	// ResultRequiresBuyerProof prevents capture for an artifact the order cannot deliver.
	ResultRequiresBuyerProof bool
	// Report, when present, is committed atomically with successful verification.
	Report *VerificationReport
}

type VerificationReport struct {
	ID                 string
	DurationMS         int64
	ProviderCostMicros int64
	ZIP                []byte `json:"-"`
}

// ServiceOrderProvider is a payment edge for the service-order runtime.
// Its receipts must match the configured settlement mode. Implementations must honor
// the supplied idempotency key; this package has no live provider adapter.
type ServiceOrderProvider interface {
	Authorize(context.Context, ServiceOrderAuthorizationRequest) (ServiceOrderAuthorizationReceipt, error)
	Capture(context.Context, ServiceOrderCaptureRequest) (ServiceOrderCaptureReceipt, error)
	Void(context.Context, ServiceOrderVoidRequest) (ServiceOrderVoidReceipt, error)
}

type ServiceOrderVerifier interface {
	Verify(context.Context, ServiceOrder) (ServiceOrderVerification, error)
}

type ServiceOrderLedgerReceipt struct {
	PostingID, ReceiptID, ExternalID string
	Duplicate                        bool
}
type ServiceOrderLedgerWriter interface {
	IngestSandboxCapture(context.Context, *sharedpb.MoneyEvent) (ServiceOrderLedgerReceipt, error)
}

// ServiceOrderDB is the narrow routed SQL surface used by durable orders.
// database.RoutedDB implements it so requests stay pinned to the same leased
// test database across create, verify, settle and receipt reconciliation.
type ServiceOrderDB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

type ServiceOrderChallenges interface {
	PaymentRequired(context.Context, servicequote.Quote) (string, error)
}

type TreasuryX402ReceiptLookup interface {
	ReadAccepted(context.Context, string) (TreasuryX402Receipt, error)
}

// ServiceOrderLedgerTarget explicitly names an isolated test Money Ledger
// fixture or loopback test service. No other target can receive test captures.
type ServiceOrderLedgerTarget struct {
	FixtureID, AdapterID, BookID, RevenueAccountID string
}

type ServiceOrderSandboxOptions struct {
	DB               ServiceOrderDB
	Provider         ServiceOrderProvider
	Ledger           ServiceOrderLedgerWriter
	TreasuryReceipts TreasuryX402ReceiptLookup
	Challenges       ServiceOrderChallenges
	LedgerTarget     ServiceOrderLedgerTarget
	Now              func() time.Time
	Bindings         []ServiceOrderBinding
}

// ServiceOrderBinding explicitly enables one versioned test offer. Offer
// Desk remains the owner of price, currency and the rail-specific price ID.
type ServiceOrderBinding struct {
	OfferID  string
	Version  int
	Validate func(json.RawMessage) error
	// PrivateResult requires an order-bound buyer bearer and verified output hash.
	PrivateResult bool
	// Verifier runs the offer's job only after provider authorization.
	Verifier ServiceOrderVerifier
}

type serviceOrderOfferVersion struct {
	id      string
	version int
}

var serviceOrderOfferIDPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,98}[a-z0-9])?$`)

type ServiceOrders struct {
	production       bool
	db               ServiceOrderDB
	provider         ServiceOrderProvider
	ledger           ServiceOrderLedgerWriter
	treasuryReceipts TreasuryX402ReceiptLookup
	challenges       ServiceOrderChallenges
	target           ServiceOrderLedgerTarget
	now              func() time.Time
	inputs           map[serviceOrderOfferVersion]ServiceOrderBinding
}

func NewServiceOrderSandbox(options ServiceOrderSandboxOptions) (*ServiceOrders, error) {
	return newServiceOrders(options, false)
}

func newServiceOrders(options ServiceOrderSandboxOptions, production bool) (*ServiceOrders, error) {
	if options.DB == nil || options.Provider == nil || len(options.Bindings) == 0 {
		return nil, errors.New("service order requires database, provider, and at least one versioned offer binding")
	}
	target := options.LedgerTarget
	testTarget := strings.HasPrefix(target.FixtureID, "money-ledger-test-sqlite:") || strings.HasPrefix(target.FixtureID, "money-ledger-test-service:")
	ledgerConfigured := options.Ledger != nil && testTarget && target.AdapterID != "" && target.BookID != "" && target.RevenueAccountID != ""
	if !ledgerConfigured && options.TreasuryReceipts == nil {
		return nil, errors.New("service order requires either an isolated Money Ledger fixture writer or Treasury accepted-receipt lookup")
	}
	if options.Ledger != nil && !ledgerConfigured {
		return nil, errors.New("service order Money Ledger writer requires an isolated test target and complete routing")
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	inputs := make(map[serviceOrderOfferVersion]ServiceOrderBinding, len(options.Bindings))
	for _, binding := range options.Bindings {
		if binding.OfferID == WebsiteVerificationOffer && (!binding.PrivateResult || binding.Version != 1) {
			return nil, errors.New("website verification requires the private version 1 binding")
		}
		version := serviceOrderOfferVersion{id: binding.OfferID, version: binding.Version}
		if !serviceOrderOfferIDPattern.MatchString(binding.OfferID) || binding.Version < 1 || binding.Validate == nil || binding.Verifier == nil || inputs[version].Validate != nil {
			return nil, fmt.Errorf("invalid or duplicate service order input binding for %q version %d", binding.OfferID, binding.Version)
		}
		inputs[version] = binding
	}
	return &ServiceOrders{production: production, db: options.DB, provider: options.Provider, ledger: options.Ledger, treasuryReceipts: options.TreasuryReceipts, challenges: options.Challenges, target: target, now: options.Now, inputs: inputs}, nil
}

func CompanyMarketScanBinding(verifier ServiceOrderVerifier, private bool) ServiceOrderBinding {
	return ServiceOrderBinding{
		OfferID: "company-market-scan", Version: 1, Validate: validateCompanyMarketScanInput,
		Verifier: verifier, PrivateResult: private,
	}
}

func (s *ServiceOrders) SupportsOffer(offerID string, version int) bool {
	return s.inputs[serviceOrderOfferVersion{id: offerID, version: version}].Validate != nil
}

func (s *ServiceOrders) Begin(ctx context.Context, request BeginServiceOrderRequest) (*ServiceOrder, error) {
	if request.Quote.Approved() != s.production || s.production && (request.Door != ServiceOrderDoorX402 || request.Quote.OfferID != WebsiteVerificationOffer || request.Quote.OfferVersion != 1 || request.AcquisitionSite != "" || request.AcquisitionVisit != "") {
		return nil, errors.New("order does not match the selected checkout authority")
	}
	if err := validateServiceOrderRequest(request); err != nil {
		return nil, err
	}
	binding := s.inputs[serviceOrderOfferVersion{id: request.Quote.OfferID, version: request.Quote.OfferVersion}]
	if binding.Validate == nil {
		return nil, errors.New("service order requires a supported, versioned service offer")
	}
	var buyerDigest string
	if binding.PrivateResult {
		buyerDigest = serviceOrderBuyerDigest(request.PrivateResultToken)
		if buyerDigest == "" {
			return nil, ErrServiceOrderBuyerProof
		}
	}
	if err := binding.Validate(normalizedJobInput(request.JobInput)); err != nil {
		return nil, err
	}
	if x402Door(request.Door) && s.treasuryReceipts == nil {
		return nil, errors.New("x402 orders require Treasury accepted-receipt readback")
	}
	if !x402Door(request.Door) && s.ledger == nil {
		return nil, errors.New("non-x402 orders require an isolated Money Ledger writer")
	}
	digest := serviceOrderTermsDigest(request, buyerDigest)
	if request.Quote.OfferID == WebsiteVerificationOffer {
		storageKey, err := s.verificationStorageKey(ctx, request.IdempotencyKey, buyerDigest)
		if err != nil {
			return nil, err
		}
		request.IdempotencyKey = storageKey
		previous, err := s.preflightCheckout(ctx, request, digest)
		if previous != nil || err != nil {
			return previous, err
		}
	}
	if x402Door(request.Door) && strings.TrimSpace(request.PaymentSignature) == "" {
		if s.challenges == nil {
			return nil, errors.New("x402 challenge source unavailable")
		}
		challenge, err := s.challenges.PaymentRequired(ctx, request.Quote)
		if err != nil {
			return nil, err
		}
		return nil, &ServiceOrderPaymentRequired{Header: challenge}
	}
	jobInput := normalizedJobInput(request.JobInput)
	// A scoped label permits independent buyers, never repeated use of a
	// signed payment. Treasury also binds the payer nonce across envelopes.
	var workerPin string
	if request.Quote.OfferID == WebsiteVerificationOffer {
		workerPin = s.verificationWorkerPin()
		if workerPin == "" {
			return nil, ErrVerificationPending
		}
	}
	var paymentClaim string
	if request.Quote.OfferID == WebsiteVerificationOffer && x402Door(request.Door) {
		paymentClaim = fmt.Sprintf("x402-payment:%x", sha256.Sum256([]byte(request.PaymentSignature)))
	}
	id, jobID := uuid.NewString(), uuid.NewString()
	_, err := s.db.ExecContext(ctx, `WITH inserted_order AS (
		INSERT INTO service_orders(id,job_id,idempotency_key,terms_sha256,offer_id,offer_version,job_payload,amount_minor,currency,door,agent_manager_run_id,x402_price_id,mode,state,created_at,updated_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$19,'created',$13,$13)
		ON CONFLICT(idempotency_key) DO NOTHING RETURNING id
	), inserted_private_result AS (
		INSERT INTO service_order_private_results(order_id,buyer_token_sha256)
		SELECT id,$16::text FROM inserted_order WHERE NULLIF($16::text,'') IS NOT NULL
    ), worker_binding AS (
        INSERT INTO service_order_events(order_id,event_id,event_kind,payload_sha256,created_at)
        SELECT id,'verification-worker:'||id::text,'verification_worker_bound',$18::text,$13 FROM inserted_order WHERE NULLIF($18::text,'') IS NOT NULL
	), claimed_signature AS (
		INSERT INTO service_order_events(order_id,event_id,event_kind,payload_sha256,created_at)
		SELECT id,$17::text,'payment_presented',$4,$13 FROM inserted_order WHERE NULLIF($17::text,'') IS NOT NULL
	)
	INSERT INTO service_order_acquisition(order_id,site_key,visit_id)
	SELECT id,$14,NULLIF($15,'')::uuid FROM inserted_order WHERE NULLIF($14,'') IS NOT NULL`, id, jobID, request.IdempotencyKey, digest, request.Quote.OfferID, request.Quote.OfferVersion, string(jobInput), request.Quote.AmountMinor, request.Quote.Currency, request.Door, request.AgentManagerRunID, request.Quote.X402PriceID, s.now().UTC(), request.AcquisitionSite, request.AcquisitionVisit, buyerDigest, paymentClaim, workerPin, s.Mode())
	if err != nil {
		if database.IsPostgresConstraintViolation(err, "23505", "service_order_events_event_id_key") {
			return nil, ErrServiceOrderIdempotencyConflict
		}
		if database.IsPostgresConstraintViolation(err, "23505", "service_order_private_results_buyer_token_sha256_key") {
			return nil, ErrServiceOrderBuyerBindingConflict
		}
		return nil, fmt.Errorf("persist service order before authorization: %w", err)
	}
	order, err := s.Get(ctx, byOrderID("", request.IdempotencyKey))
	if err != nil {
		return nil, err
	}
	if order.TermsSHA256 != digest {
		return nil, ErrServiceOrderIdempotencyConflict
	}
	if order.State != ServiceOrderCreated {
		return publicOrder(order), nil
	}

	if workerPin != "" && order.workerPin != workerPin {
		return nil, ErrVerificationPending
	}
	key := serviceOrderProviderKey(order.ID, "authorize")
	receipt, err := s.provider.Authorize(ctx, ServiceOrderAuthorizationRequest{OrderID: order.ID, JobID: order.JobID, IdempotencyKey: key, Door: request.Door, OfferID: request.Quote.OfferID, OfferVersion: request.Quote.OfferVersion, ResourceID: request.Quote.ResourceID(), PriceID: request.Quote.X402PriceID, PaymentSignature: request.PaymentSignature, AmountMinor: order.AmountMinor, Currency: order.Currency})
	if err != nil {
		return nil, fmt.Errorf("authorization outcome is pending; retry with the same order identity: %w", err)
	}
	if receipt.Sandbox == s.production || strings.TrimSpace(receipt.EventID) == "" || strings.TrimSpace(receipt.AuthorizationID) == "" {
		return nil, errors.New("provider returned no matching authorization receipt")
	}
	state, authorizationID := ServiceOrderDeclined, ""
	if receipt.Approved {
		state, authorizationID = ServiceOrderAuthorized, receipt.AuthorizationID
	}
	if err := s.transition(ctx, order.ID, OrderTransition{EventID: receipt.EventID, Kind: "authorization", ReceiptID: receipt.AuthorizationID, State: state, AuthorizationID: authorizationID, Payer: receipt.Payer, Network: receipt.Network, Expected: ServiceOrderCreated}); err != nil {
		return nil, err
	}
	return s.getOrder(ctx, order.ID)
}

func (s *ServiceOrders) BeginFromOffer(ctx context.Context, source servicequote.Source, request ServiceOrderOfferRequest) (*ServiceOrder, error) {
	if !s.SupportsOffer(request.OfferID, request.OfferVersion) {
		return nil, errors.New("service order requires a supported, versioned service offer")
	}
	if source == nil {
		return nil, errors.New("service offer source is required")
	}
	quote, err := source.ResolveServiceOrderQuote(ctx, request.OfferID, request.OfferVersion)
	if err != nil {
		return nil, fmt.Errorf("resolve canonical service offer: %w", err)
	}
	if quote.OfferID != request.OfferID || quote.OfferVersion != request.OfferVersion {
		return nil, errors.New("service offer source returned a different offer identity or version")
	}
	return s.Begin(ctx, BeginServiceOrderRequest{
		Quote: quote, Door: request.Door, AgentManagerRunID: request.AgentManagerRunID, IdempotencyKey: request.IdempotencyKey,
		JobInput: request.JobInput, PaymentSignature: request.PaymentSignature,
		AcquisitionSite: request.AcquisitionSite, AcquisitionVisit: request.AcquisitionVisit,
		PrivateResultToken: request.PrivateResultToken,
	})
}

func (s *ServiceOrders) VerifyAndCapture(ctx context.Context, orderID string) (*ServiceOrder, error) {
	order, err := s.Get(ctx, byOrderID(orderID, ""))
	if err != nil {
		return nil, err
	}
	if order.State == ServiceOrderAuthorized {
		if order.OfferID == WebsiteVerificationOffer && (order.workerPin == "" || order.workerPin != s.verificationWorkerPin()) {
			return nil, ErrVerificationPending
		}
		binding, enabled := s.inputs[serviceOrderOfferVersion{id: order.OfferID, version: order.OfferVersion}]
		if !enabled {
			return nil, errors.New("service order fulfillment is unavailable for this version")
		}
		delivery := order.public()
		if binding.PrivateResult {
			if digest, private, err := s.privateResultBuyerDigest(ctx, order.ID); err != nil {
				return nil, err
			} else if !private {
				return nil, ErrServiceOrderBuyerProof
			} else if err = delivery.bindSite(digest); err != nil {
				return nil, err
			}
		}
		verification, verifyErr := binding.Verifier.Verify(ctx, delivery)
		if verifyErr != nil {
			return nil, fmt.Errorf("delivery verification remains pending: %w", verifyErr)
		}
		if strings.TrimSpace(verification.ReceiptID) == "" {
			return nil, errors.New("delivery verifier must provide a durable receipt id")
		}
		var verifiedDigest string
		if verification.Passed {
			if order.OfferID == WebsiteVerificationOffer && (verification.Report == nil || !verification.ResultRequiresBuyerProof || verification.ReceiptID != "website-report:"+verification.Report.ID) {
				return nil, ErrServiceOrderResultDigest
			}
			if _, private, err := s.privateResultBuyerDigest(ctx, order.ID); err != nil {
				return nil, err
			} else if verification.ResultRequiresBuyerProof && !private {
				verification.Passed = false
			} else if private {
				if !validServiceOrderSHA256(verification.ResultSHA256) {
					return nil, errors.New("private service order verification requires the result SHA-256")
				}
				verifiedDigest = verification.ResultSHA256
			}
		}
		if err := s.transition(ctx, order.ID, verificationTransition(verification, verifiedDigest)); err != nil {
			return nil, err
		}
		order, err = s.Get(ctx, byOrderID(order.ID, ""))
		if err != nil {
			return nil, err
		}
	}
	if order.State == ServiceOrderVoided || order.State == ServiceOrderDeclined {
		return publicOrder(order), nil
	}
	if order.State == ServiceOrderVerifyFailed {
		return s.voidUncaptured(ctx, order)
	}
	if order.State == ServiceOrderVerified {
		if err := s.transition(ctx, order.ID, OrderTransition{EventID: "capture-request:" + order.ID, Kind: "capture_requested", State: ServiceOrderCapturePending, Expected: ServiceOrderVerified}); err != nil {
			return nil, err
		}
		order, err = s.Get(ctx, byOrderID(order.ID, ""))
		if err != nil {
			return nil, err
		}
	}
	if order.State == ServiceOrderCaptured || order.State == ServiceOrderLedgerPending || order.State == ServiceOrderReconciled || order.State == ServiceOrderRefundPending || order.State == ServiceOrderRefunded {
		return publicOrder(order), nil
	}
	if order.State != ServiceOrderCapturePending {
		return publicOrder(order), fmt.Errorf("capture refused while service order is %s", order.State)
	}

	if x402Door(order.Door) && s.treasuryReceipts == nil {
		return nil, errors.New("Treasury receipt reader is required before capturing an x402 service order")
	}
	if order.OfferID == WebsiteVerificationOffer {
		// Recheck the persisted bytes after every restart or uncertain reply.
		// A damaged report must never authorize a new settlement attempt.
		if _, err := s.storedVerificationZIP(ctx, order.ID, ServiceOrderCapturePending); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				current, readErr := s.GetOrder(ctx, order.ID)
				if readErr == nil && current.CaptureID != "" {
					return current, nil
				}
				return nil, ErrServiceOrderResultDigest
			}
			return nil, err
		}
		// The durable archive is now authoritative. Request release before
		// capture. An unknown reply remains due for the bounded cleanup pass.
		if _, _, err := s.cleanVerification(ctx, order.ID, "", ""); err != nil {
			return nil, ErrServiceOrderRecoveryPending
		}
	}
	receipt, err := s.provider.Capture(ctx, order.captureRequest())
	return s.finishCapture(ctx, order, receipt, err)
}

func (order *serviceOrderRecord) captureRequest() ServiceOrderCaptureRequest {
	return ServiceOrderCaptureRequest{
		OrderID: order.ID, JobID: order.JobID, AuthorizationID: order.AuthorizationID,
		IdempotencyKey: serviceOrderProviderKey(order.ID, "capture"), Door: order.Door,
		ResourceID: order.resourceID(), PriceID: order.X402PriceID, Payer: order.X402Payer,
		Network: order.X402Network, AmountMinor: order.AmountMinor, Currency: order.Currency,
	}
}

// Whether the original call returned or Treasury later observed its receipt,
// one transition owns the definitive result and the matching ledger link.
func (s *ServiceOrders) finishCapture(ctx context.Context, order *serviceOrderRecord, receipt ServiceOrderCaptureReceipt, err error) (*ServiceOrder, error) {
	if errors.Is(err, errTreasuryCaptureDeclined) && x402Door(order.Door) {
		if err := s.transition(ctx, order.ID, OrderTransition{EventID: "treasury-x402-capture-refused:" + order.AuthorizationID,
			Kind: "capture_failed", ReceiptID: order.AuthorizationID, State: ServiceOrderDeclined, Expected: ServiceOrderCapturePending}); err != nil {
			return nil, err
		}
		return s.getOrder(ctx, order.ID)
	}
	if err != nil {
		return nil, fmt.Errorf("capture outcome is pending; retry with the same order identity: %w", err)
	}
	if receipt.Sandbox == s.production || !receipt.Captured || strings.TrimSpace(receipt.EventID) == "" || strings.TrimSpace(receipt.CaptureID) == "" {
		return nil, errors.New("provider returned no matching capture receipt")
	}
	if err := s.captureAndQueue(ctx, order, receipt); err != nil {
		return nil, err
	}
	return s.getOrder(ctx, order.ID)
}

func (s *ServiceOrders) Reconcile(ctx context.Context, orderID string) (*ServiceOrder, error) {
	order, err := s.Get(ctx, byOrderID(orderID, ""))
	if err != nil {
		return nil, err
	}
	if order.State == ServiceOrderReconciled || order.State == ServiceOrderRefundPending || order.State == ServiceOrderRefunded {
		return publicOrder(order), nil
	}
	if x402Door(order.Door) {
		return s.reconcileTreasuryReceipt(ctx, order)
	}
	if s.ledger == nil {
		return nil, errors.New("non-x402 order reconciliation requires a Money Ledger writer")
	}
	if order.State != ServiceOrderLedgerPending {
		return nil, fmt.Errorf("ledger reconciliation refused while service order is %s", order.State)
	}
	var externalID, fixtureID, adapterID, bookID, accountID, currency, captureID string
	var amount int64
	var occurred time.Time
	if err := s.db.QueryRowContext(ctx, `SELECT external_id,fixture_id,adapter_id,book_id,account_id,amount_minor,currency,capture_id,occurred_at FROM service_order_ledger_outbox WHERE order_id=$1 AND delivered_at IS NULL`, order.ID).Scan(&externalID, &fixtureID, &adapterID, &bookID, &accountID, &amount, &currency, &captureID, &occurred); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// A concurrent request may have already consumed the outbox row.
			current, readErr := s.getOrder(ctx, order.ID)
			if readErr == nil && current.State != ServiceOrderLedgerPending && current.LedgerReceiptID != "" {
				return current, nil
			}
		}
		return nil, err
	}
	if fixtureID != s.target.FixtureID || adapterID != s.target.AdapterID || bookID != s.target.BookID ||
		accountID != s.target.RevenueAccountID || captureID != order.CaptureID || amount != order.AmountMinor ||
		currency != order.Currency || externalID != serviceOrderLedgerExternalID(order.ID, order.CaptureID) {
		return nil, errors.New("service order outbox does not match the capture and isolated ledger target")
	}
	event := &sharedpb.MoneyEvent{ExternalId: externalID, AdapterId: adapterID, BookId: bookID, AccountId: accountID, AmountMinor: amount, Currency: currency, OccurredAt: timestamppb.New(occurred.UTC()), FetchedAt: timestamppb.New(occurred.UTC()), Basis: sharedpb.Basis_BASIS_DERIVED, Description: "TEST ONLY sandbox capture simulation; no real funds moved", Category: "test.service_order.sandbox"}
	receipt, err := s.ledger.IngestSandboxCapture(ctx, event)
	if err != nil {
		return nil, fmt.Errorf("Money Ledger sandbox fixture reconciliation pending: %w", err)
	}
	if strings.TrimSpace(receipt.PostingID) == "" || strings.TrimSpace(receipt.ReceiptID) == "" || receipt.ExternalID != externalID {
		return nil, errors.New("Money Ledger returned a mismatched or incomplete sandbox posting receipt")
	}
	if err := s.completeLedgerReconciliation(ctx, order.ID, externalID, receipt); err != nil {
		return nil, err
	}
	return s.getOrder(ctx, order.ID)
}

func (s *ServiceOrders) reconcileTreasuryReceipt(ctx context.Context, order *serviceOrderRecord) (*ServiceOrder, error) {
	if order.State != ServiceOrderLedgerPending {
		return nil, fmt.Errorf("Treasury receipt reconciliation refused while service order is %s", order.State)
	}
	if s.treasuryReceipts == nil || strings.TrimSpace(order.TreasuryExternalID) == "" {
		return nil, errors.New("Treasury receipt lookup is unavailable for this x402 service order")
	}
	receipt, err := s.treasuryReceipts.ReadAccepted(ctx, order.TreasuryExternalID)
	if err != nil {
		return nil, fmt.Errorf("Treasury seller receipt remains pending: %w", err)
	}
	if receipt.ExternalID != order.TreasuryExternalID || receipt.ExternalID != "treasury-x402-inflow:"+order.CaptureID ||
		receipt.AmountMinor != order.AmountMinor || receipt.Currency != order.Currency || receipt.Basis != x402order.PostingBasis(s.production) ||
		strings.TrimSpace(receipt.PostingID) == "" || strings.TrimSpace(receipt.ReceiptID) == "" || receipt.AcceptedAt.IsZero() {
		return nil, errors.New("Treasury accepted receipt does not match the service order identity and quote")
	}
	if err := s.completeTreasuryReceiptLink(ctx, order, receipt); err != nil {
		return nil, err
	}
	return s.getOrder(ctx, order.ID)
}

func (s *ServiceOrders) Get(ctx context.Context, identity serviceOrderIdentity) (*serviceOrderRecord, error) {
	order, err := s.loadRecord(ctx, identity)
	if err != nil {
		return nil, err
	}
	if order.OfferID == WebsiteVerificationOffer && order.OfferVersion == 1 {
		if err := order.access.check(order.State, s.now().UTC()); err != nil {
			return nil, err
		}
	}
	return order, nil
}

// Use the same effective state for buyers and the seller's recovery view.
const serviceOrderStateSQL = `CASE WHEN r.reconciled_at IS NOT NULL THEN 'refunded'
    WHEN r.order_id IS NOT NULL THEN 'refund_pending' ELSE orders.state END`

// Only the seller may resume an outstanding refund after delivery access
// closes. Callers serving a customer must go through Get.
func (s *ServiceOrders) loadRecord(ctx context.Context, identity serviceOrderIdentity) (*serviceOrderRecord, error) {
	query, arg := `SELECT id::text,job_id::text,idempotency_key,terms_sha256,offer_id,offer_version,job_payload,amount_minor,currency,door,COALESCE(agent_manager_run_id,''),COALESCE(x402_price_id,''),COALESCE(x402_payer,''),COALESCE(x402_network,''),mode,
        `+serviceOrderStateSQL+`,
		COALESCE(authorization_id,''),COALESCE(verification_id,''),COALESCE(capture_id,''),COALESCE(ledger_posting_id,''),COALESCE(ledger_receipt_id,''),COALESCE(treasury_external_id,''),created_at,
		GREATEST(updated_at,r.requested_at,r.refunded_at,r.reconciled_at),COALESCE(r.refund_id,''),COALESCE(r.refund_ledger_posting_id,''),COALESCE(r.refund_ledger_receipt_id,''),
         `+verificationReleasedSQL+`,`+verificationClosureSQL+`,`+verificationWorkerSQL+`
        FROM service_orders orders LEFT JOIN service_order_refunds r ON orders.id=r.order_id WHERE id=$1`, any(identity.orderID)
	if identity.orderID == "" {
		query, arg = strings.Replace(query, "WHERE id=$1", "WHERE idempotency_key=$1", 1), identity.idempotencyKey
	}
	var order serviceOrderRecord
	err := s.db.QueryRowContext(ctx, query, arg).Scan(&order.ID, &order.JobID, &order.IdempotencyKey, &order.TermsSHA256, &order.OfferID, &order.OfferVersion, &order.JobInput, &order.AmountMinor, &order.Currency, &order.Door, &order.AgentManagerRunID, &order.X402PriceID, &order.X402Payer, &order.X402Network, &order.Mode, &order.State, &order.AuthorizationID, &order.VerificationID, &order.CaptureID, &order.LedgerPostingID, &order.LedgerReceiptID, &order.TreasuryExternalID, &order.CreatedAt, &order.UpdatedAt, &order.RefundID, &order.RefundPostingID, &order.RefundReceiptID, &order.access.released, &order.access.reason, &order.workerPin)
	if err != nil {
		return nil, err
	}
	if order.Mode != s.Mode() {
		return nil, errors.New("checkout refused an order from another mode")
	}
	return &order, nil
}

// GetOrder exposes the durable order record for status pages and
// acceptance tests. It does not reveal provider credentials or permit state
// changes.
func (s *ServiceOrders) GetOrder(ctx context.Context, orderID string) (*ServiceOrder, error) {
	return s.getOrder(ctx, orderID)
}

func (s *ServiceOrders) getOrder(ctx context.Context, orderID string) (*ServiceOrder, error) {
	order, err := s.Get(ctx, byOrderID(orderID, ""))
	if err != nil {
		return nil, err
	}
	return publicOrder(order), nil
}

type serviceOrderRecord struct {
	workerPin                                                                                                                                        string
	access                                                                                                                                           verificationAccess
	ID, JobID, IdempotencyKey, TermsSHA256, OfferID                                                                                                  string
	JobInput                                                                                                                                         json.RawMessage
	OfferVersion                                                                                                                                     int
	AmountMinor                                                                                                                                      int64
	Currency, Door, AgentManagerRunID, X402PriceID, X402Payer, X402Network, Mode, State, AuthorizationID, VerificationID, CaptureID, LedgerPostingID string
	LedgerReceiptID, TreasuryExternalID                                                                                                              string
	RefundID, RefundPostingID, RefundReceiptID                                                                                                       string
	CreatedAt, UpdatedAt                                                                                                                             time.Time
}

func (r serviceOrderRecord) public() ServiceOrder {
	return ServiceOrder{ResultExpiresAt: r.access.deadline(), x402Payer: r.X402Payer, x402Network: r.X402Network, ID: r.ID, JobID: r.JobID, OfferID: r.OfferID, OfferVersion: r.OfferVersion, JobInput: append(json.RawMessage(nil), r.JobInput...), AmountMinor: r.AmountMinor, Currency: r.Currency, Door: r.Door, AgentManagerRunID: r.AgentManagerRunID, Mode: r.Mode, State: r.State, AuthorizationID: r.AuthorizationID, VerificationID: r.VerificationID, CaptureID: r.CaptureID, LedgerPostingID: r.LedgerPostingID, LedgerReceiptID: r.LedgerReceiptID, TreasuryExternalID: r.TreasuryExternalID, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, RefundID: r.RefundID, RefundPostingID: r.RefundPostingID, RefundReceiptID: r.RefundReceiptID}
}

func publicOrder(r *serviceOrderRecord) *ServiceOrder {
	if r == nil {
		return nil
	}
	public := r.public()
	return &public
}

type serviceOrderIdentity struct{ orderID, idempotencyKey string }

func byOrderID(orderID, key string) serviceOrderIdentity {
	return serviceOrderIdentity{orderID: orderID, idempotencyKey: key}
}

type OrderTransition struct {
	EventID, Kind, ReceiptID, State, AuthorizationID, VerificationID, LedgerPostingID, Payer, Network string
	Expected                                                                                          string
	ResultSHA256                                                                                      string              `json:",omitempty"`
	Report                                                                                            *VerificationReport `json:",omitempty"`
}

func verificationTransition(v ServiceOrderVerification, digest string) OrderTransition {
	state, kind := ServiceOrderVerifyFailed, "verification_failed"
	if v.Passed {
		state, kind = ServiceOrderVerified, "verification_passed"
	}
	return OrderTransition{
		EventID: "verification:" + v.ReceiptID, Kind: kind, ReceiptID: v.ReceiptID,
		State: state, VerificationID: v.ReceiptID, Expected: ServiceOrderAuthorized,
		ResultSHA256: digest, Report: v.Report,
	}
}

func (transition OrderTransition) digest() string {
	payload, _ := json.Marshal(transition)
	return fmt.Sprintf("%x", sha256.Sum256(payload))
}

func (s *ServiceOrders) transition(ctx context.Context, orderID string, transition OrderTransition) error {
	if report := transition.Report; report != nil {
		if transition.State != ServiceOrderVerified || fmt.Sprintf("%x", sha256.Sum256(report.ZIP)) != transition.ResultSHA256 {
			return ErrServiceOrderResultDigest
		}
	}
	digest := transition.digest()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if duplicate, err := recordServiceOrderEvent(ctx, tx, orderID, transition.EventID, transition.Kind, transition.ReceiptID, digest, s.now().UTC()); err != nil {
		return err
	} else if duplicate {
		return tx.Commit()
	}
	result, err := tx.ExecContext(ctx, `UPDATE service_orders SET state=$3,authorization_id=CASE WHEN $4='' THEN authorization_id ELSE $4 END,verification_id=CASE WHEN $5='' THEN verification_id ELSE $5 END,ledger_posting_id=CASE WHEN $6='' THEN ledger_posting_id ELSE $6 END,x402_payer=CASE WHEN $7='' THEN x402_payer ELSE $7 END,x402_network=CASE WHEN $8='' THEN x402_network ELSE $8 END,updated_at=$9 WHERE id=$1 AND state=$2`, orderID, transition.Expected, transition.State, transition.AuthorizationID, transition.VerificationID, transition.LedgerPostingID, transition.Payer, transition.Network, s.now().UTC())
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return fmt.Errorf("service order transition %s refused from current state", transition.Kind)
	}
	if transition.ResultSHA256 != "" {
		result, err := tx.ExecContext(ctx, `UPDATE service_order_private_results SET verified_result_sha256=$2 WHERE order_id=$1 AND verified_result_sha256 IS NULL`, orderID, transition.ResultSHA256)
		if err != nil {
			return err
		}
		updated, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if updated != 1 {
			return errors.New("private service order result digest could not be bound to the verification")
		}
		if report := transition.Report; report != nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO service_order_verification_reports
				(order_id,verification_id,duration_ms,provider_cost_micros,report_zip) VALUES ($1,$2,$3,$4,$5)`,
				orderID, report.ID, report.DurationMS, report.ProviderCostMicros, report.ZIP)
			if err != nil {
				return fmt.Errorf("persist verified private report: %w", err)
			}
		}
	}
	return tx.Commit()
}

func (s *ServiceOrders) completeLedgerReconciliation(ctx context.Context, orderID, externalID string, receipt ServiceOrderLedgerReceipt) error {
	// The duplicate flag describes an attempt. The acceptance receipt and
	// posting must stay stable across every attempt.
	payload, _ := json.Marshal(struct {
		ExternalID string
		PostingID  string
		ReceiptID  string
	}{externalID, receipt.PostingID, receipt.ReceiptID})
	digest := fmt.Sprintf("%x", sha256.Sum256(payload))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	eventID := "ledger-ack:" + externalID
	if duplicate, err := recordServiceOrderEvent(ctx, tx, orderID, eventID, "ledger_reconciled", receipt.PostingID, digest, s.now().UTC()); err != nil {
		return err
	} else if duplicate {
		return tx.Commit()
	}
	result, err := tx.ExecContext(ctx, `UPDATE service_order_ledger_outbox SET delivered_at=$2,posting_id=$3,duplicate=$4 WHERE order_id=$1 AND delivered_at IS NULL`, orderID, s.now().UTC(), receipt.PostingID, receipt.Duplicate)
	if err != nil {
		return err
	}
	if affected, err := result.RowsAffected(); err != nil || affected != 1 {
		if err != nil {
			return err
		}
		return errors.New("ledger outbox was already delivered without a matching order receipt")
	}
	result, err = tx.ExecContext(ctx, `UPDATE service_orders SET state=$3,ledger_posting_id=$4,ledger_receipt_id=$5,updated_at=$6 WHERE id=$1 AND state=$2`, orderID, ServiceOrderLedgerPending, ServiceOrderReconciled, receipt.PostingID, receipt.ReceiptID, s.now().UTC())
	if err != nil {
		return err
	}
	if affected, err := result.RowsAffected(); err != nil || affected != 1 {
		if err != nil {
			return err
		}
		return errors.New("service order changed before the ledger receipt was committed")
	}
	return tx.Commit()
}

func (s *ServiceOrders) completeTreasuryReceiptLink(ctx context.Context, order *serviceOrderRecord, receipt TreasuryX402Receipt) error {
	payload, _ := json.Marshal(receipt)
	digest := fmt.Sprintf("%x", sha256.Sum256(payload))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if duplicate, err := recordServiceOrderEvent(ctx, tx, order.ID, "treasury-receipt:"+receipt.ReceiptID, "treasury_ledger_receipt", receipt.PostingID, digest, s.now().UTC()); err != nil {
		return err
	} else if duplicate {
		return tx.Commit()
	}
	result, err := tx.ExecContext(ctx, `UPDATE service_orders SET state=$3,ledger_posting_id=$4,ledger_receipt_id=$5,updated_at=$6 WHERE id=$1 AND state=$2 AND treasury_external_id=$7`, order.ID, ServiceOrderLedgerPending, ServiceOrderReconciled, receipt.PostingID, receipt.ReceiptID, s.now().UTC(), receipt.ExternalID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return errors.New("service order changed before the Treasury receipt link was committed")
	}
	return tx.Commit()
}

func (s *ServiceOrders) captureAndQueue(ctx context.Context, order *serviceOrderRecord, receipt ServiceOrderCaptureReceipt) error {
	externalID := serviceOrderLedgerExternalID(order.ID, receipt.CaptureID)
	if x402Door(order.Door) {
		externalID = receipt.TreasuryExternalID
		if externalID != "treasury-x402-inflow:"+receipt.CaptureID {
			return errors.New("x402 capture receipt must identify the Treasury seller-side ledger external id")
		}
	} else if strings.TrimSpace(receipt.TreasuryExternalID) != "" {
		return errors.New("Treasury seller receipt cannot be linked to a non-x402 order")
	}
	payload, _ := json.Marshal(receipt)
	digest := fmt.Sprintf("%x", sha256.Sum256(payload))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if duplicate, err := recordServiceOrderEvent(ctx, tx, order.ID, receipt.EventID, "capture", receipt.CaptureID, digest, s.now().UTC()); err != nil {
		return err
	} else if duplicate {
		return tx.Commit()
	}
	result, err := tx.ExecContext(ctx, `UPDATE service_orders SET state=$3,capture_id=$4,treasury_external_id=NULLIF($5,''),updated_at=$6 WHERE id=$1 AND state=$2`, order.ID, ServiceOrderCapturePending, ServiceOrderLedgerPending, receipt.CaptureID, receipt.TreasuryExternalID, s.now().UTC())
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("capture receipt refused because the order is not capture-pending")
	}
	if !x402Door(order.Door) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO service_order_ledger_outbox(order_id,fixture_id,adapter_id,book_id,account_id,external_id,amount_minor,currency,capture_id,occurred_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, order.ID, s.target.FixtureID, s.target.AdapterID, s.target.BookID, s.target.RevenueAccountID, externalID, order.AmountMinor, order.Currency, receipt.CaptureID, s.now().UTC()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RecordResultIssued binds the SHA-256 of the issued bytes to the order.
// Repeated reads preserve one durable observation and reject different bytes.
func (s *ServiceOrders) RecordResultIssued(ctx context.Context, orderID, digest string) error {
	if !validServiceOrderSHA256(digest) {
		return errors.New("service order result requires a SHA-256 digest")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state string
	if err := tx.QueryRowContext(ctx, "SELECT state FROM service_orders WHERE id=$1 FOR UPDATE", orderID).Scan(&state); err != nil {
		return err
	}
	if state != ServiceOrderReconciled {
		return errors.New("service order result requires reconciliation")
	}
	if err := s.checkResultAccess(ctx, tx, orderID); err != nil {
		return err
	}
	var refundRequested bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM service_order_refunds WHERE order_id=$1)`, orderID).Scan(&refundRequested); err != nil {
		return err
	}
	if refundRequested {
		return ErrServiceOrderResultRefunded
	}
	var verifiedDigest sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT verified_result_sha256 FROM service_order_private_results WHERE order_id=$1`, orderID).Scan(&verifiedDigest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && (!verifiedDigest.Valid || verifiedDigest.String != digest) {
		return ErrServiceOrderResultDigest
	}
	if _, err := recordServiceOrderEvent(ctx, tx, orderID, "result-issued:"+orderID, "result_issued", "", digest, s.now().UTC()); err != nil {
		return err
	}
	return tx.Commit()
}

func recordServiceOrderEvent(ctx context.Context, tx *sql.Tx, orderID, eventID, kind, receiptID, digest string, observedAt time.Time) (bool, error) {
	if strings.TrimSpace(eventID) == "" {
		return false, errors.New("service order event requires a stable id")
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO service_order_events(order_id,event_id,event_kind,payload_sha256,receipt_id,created_at) VALUES($1,$2,$3,$4,NULLIF($5,''),$6) ON CONFLICT(event_id) DO NOTHING`, orderID, eventID, kind, digest, receiptID, observedAt)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 1 {
		return false, nil
	}
	var oldOrder, oldKind, oldDigest string
	if err := tx.QueryRowContext(ctx, `SELECT order_id::text,event_kind,payload_sha256 FROM service_order_events WHERE event_id=$1`, eventID).Scan(&oldOrder, &oldKind, &oldDigest); err != nil {
		return false, err
	}
	if oldOrder != orderID || oldKind != kind || oldDigest != digest {
		return false, fmt.Errorf("service order event %q was replayed with a different payload", eventID)
	}
	return true, nil
}

func validateServiceOrderRequest(request BeginServiceOrderRequest) error {
	q := request.Quote
	if strings.TrimSpace(request.IdempotencyKey) == "" || strings.TrimSpace(q.OfferID) == "" || q.OfferVersion < 1 || q.AmountMinor <= 0 || len(q.Currency) != 3 || q.Currency != strings.ToUpper(q.Currency) || !validServiceOrderDoor(request.Door) {
		return errors.New("service order requires a stable idempotency key, offer snapshot, positive minor-unit price, currency, and door")
	}
	if request.Door == ServiceOrderDoorAgentRun {
		if run, err := uuid.Parse(request.AgentManagerRunID); err != nil || run == uuid.Nil || run.String() != request.AgentManagerRunID || strings.TrimSpace(q.X402PriceID) == "" {
			return errors.New("Agent Manager x402 orders require a valid run id and Offer Desk price id")
		}
	} else if request.Door == ServiceOrderDoorX402 {
		if request.AgentManagerRunID != "" || q.OfferID != WebsiteVerificationOffer || q.OfferVersion != 1 || strings.TrimSpace(q.X402PriceID) == "" {
			return errors.New("direct x402 checkout requires website verification v1 and no Agent Manager attribution")
		}
	} else if request.PaymentSignature != "" || request.AgentManagerRunID != "" {
		return errors.New("payment signatures require x402 checkout and run ids require Agent Manager")
	}
	if request.AcquisitionSite != "" || request.AcquisitionVisit != "" {
		visit, err := uuid.Parse(request.AcquisitionVisit)
		if request.Door != ServiceOrderDoorBrowser || !serviceOrderOfferIDPattern.MatchString(request.AcquisitionSite) || err != nil || visit.String() != request.AcquisitionVisit {
			return errors.New("acquisition attribution requires a site key and a canonical browser visit UUID")
		}
	}
	input := normalizedJobInput(request.JobInput)
	var object map[string]json.RawMessage
	if !json.Valid(input) || json.Unmarshal(input, &object) != nil || object == nil {
		return errors.New("service order job input must be a JSON object")
	}
	return nil
}

func validateCompanyMarketScanInput(input json.RawMessage) error {
	var object map[string]json.RawMessage
	_ = json.Unmarshal(input, &object) // The generic validator checks the JSON shape.
	var sector string
	if len(object) != 1 || json.Unmarshal(object["sector"], &sector) != nil || strings.TrimSpace(sector) == "" || utf8.RuneCountInString(sector) > 500 {
		return errors.New("Company Market Scan requires one market or vendor category of 1 to 500 characters")
	}
	return nil
}

func validServiceOrderDoor(door string) bool {
	switch door {
	case ServiceOrderDoorBrowser, ServiceOrderDoorBrowserAgent, ServiceOrderDoorMCP, ServiceOrderDoorAgentRun, ServiceOrderDoorX402:
		return true
	default:
		return false
	}
}

func serviceOrderTermsDigest(request BeginServiceOrderRequest, buyerDigest string) string {
	data, _ := json.Marshal(struct {
		Quote                servicequote.Quote
		Door                 string
		AgentManagerRunID    string
		JobInput             json.RawMessage
		PaymentSignatureHash string
		AcquisitionSite      string `json:",omitempty"`
		AcquisitionVisit     string `json:",omitempty"`
		BuyerTokenSHA256     string `json:",omitempty"`
	}{
		request.Quote, request.Door, request.AgentManagerRunID, normalizedJobInput(request.JobInput),
		fmt.Sprintf("%x", sha256.Sum256([]byte(request.PaymentSignature))), request.AcquisitionSite, request.AcquisitionVisit, buyerDigest,
	})
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (r serviceOrderRecord) resourceID() string {
	return (servicequote.Quote{OfferID: r.OfferID, OfferVersion: r.OfferVersion}).ResourceID()
}

func normalizedJobInput(input json.RawMessage) json.RawMessage {
	if len(input) == 0 {
		return json.RawMessage(`{}`)
	}
	return input
}

func serviceOrderProviderKey(orderID, operation string) string {
	return "service-order:" + orderID + ":" + operation
}

func serviceOrderLedgerExternalID(orderID, captureID string) string {
	return "service-order:" + orderID + ":capture:" + captureID
}
