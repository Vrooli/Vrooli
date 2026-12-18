package handlers

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	instance "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	setup "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/setup"
	setupconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/setup/setup_v1connect"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/apierrors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/httputil"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/logx"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ComputeHandler exposes Compute Manager's verified human operations to the
// Vega UI through one server-side boundary. The browser never chooses the
// Compute Manager origin, the owner or the provider account; the caller's
// proof is forwarded and checked independently by Compute Manager.
type ComputeHandler struct {
	log     logx.Logger
	auth    authn.Config
	resolve func(context.Context, string) (string, error)
	client  *http.Client
}

func NewComputeHandler(log logx.Logger) *ComputeHandler {
	if log == nil {
		log = logx.Default()
	}
	cfg, err := authn.WithDesktopSessionFromEnvironment(os.Getenv)
	if err != nil {
		log.Warn("compute relay authentication configuration invalid", "error", err)
		cfg = authn.Config{}
	}
	return &ComputeHandler{
		log: log, auth: cfg,
		resolve: discovery.ResolveScenarioURLDefaultNoCLI,
		client:  &http.Client{Timeout: 20 * time.Second},
	}
}

type computeOffer struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	CPU       string   `json:"cpu,omitempty"`
	Memory    string   `json:"memory,omitempty"`
	VCPUCount uint32   `json:"vcpu_count,omitempty"`
	MemoryGB  uint32   `json:"memory_gb,omitempty"`
	Regions   []string `json:"regions"`
}

type computeProvider struct {
	ID              string                    `json:"id"`
	Name            string                    `json:"name"`
	ConsoleURL      string                    `json:"console_url,omitempty"`
	CredentialLabel string                    `json:"credential_label,omitempty"`
	Offers          []computeOffer            `json:"offers"`
	BillingFacts    map[string]string         `json:"billing_facts,omitempty"`
	Readiness       *computeProviderReadiness `json:"readiness,omitempty"`
}

type computePriceFact struct {
	Provider      string `json:"provider"`
	OfferID       string `json:"offer_id"`
	Region        string `json:"region"`
	Size          string `json:"size"`
	Currency      string `json:"currency"`
	ServerMinor   int64  `json:"server_minor_per_month"`
	IPv4Minor     int64  `json:"ipv4_minor_per_month"`
	TaxBasis      string `json:"tax_basis"`
	SourceURL     string `json:"source_url,omitempty"`
	SourceVersion string `json:"source_version,omitempty"`
	ObservedAt    string `json:"observed_at,omitempty"`
	ExpiresAt     string `json:"expires_at,omitempty"`
}

type computeProviderReadiness struct {
	Current          string             `json:"current"`
	CredentialStatus string             `json:"credential_status,omitempty"`
	PurchaseEnabled  bool               `json:"purchase_enabled"`
	Prices           []computePriceFact `json:"prices"`
}

type computeCatalogueResponse struct {
	Providers       []computeProvider `json:"providers"`
	ProviderActions bool              `json:"provider_actions"`
	Reason          string            `json:"reason,omitempty"`
}

func (h *ComputeHandler) HandleCatalogue(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	base, err := h.resolve(ctx, "compute-manager")
	if err != nil || strings.TrimSpace(base) == "" {
		httputil.HandleError(w, h.log, r, apierrors.Unavailable("Compute Manager"))
		return
	}
	setupClient := setupconnect.NewSetupServiceClient(h.client, strings.TrimRight(base, "/"))
	listed, err := setupClient.ListProviders(ctx, connect.NewRequest(&setup.ListProvidersRequest{}))
	if err != nil || listed == nil || listed.Msg == nil {
		h.writeConnectError(w, r, err)
		return
	}
	response := computeCatalogueResponse{Providers: make([]computeProvider, 0, len(listed.Msg.GetProviders()))}
	for _, provider := range listed.Msg.GetProviders() {
		if provider == nil {
			continue
		}
		row := computeProvider{
			ID: provider.GetId(), Name: provider.GetName(), ConsoleURL: provider.GetConsoleUrl(),
			CredentialLabel: provider.GetCredentialLabel(), BillingFacts: provider.GetBillingFacts(),
			Offers: make([]computeOffer, 0, len(provider.GetOffers())),
		}
		for _, offer := range provider.GetOffers() {
			if offer == nil {
				continue
			}
			row.Offers = append(row.Offers, computeOffer{
				ID: offer.GetId(), Label: offer.GetLabel(), CPU: offer.GetCpu(), Memory: offer.GetMemory(),
				VCPUCount: offer.GetVcpuCount(), MemoryGB: offer.GetMemoryGb(),
				Regions: append([]string(nil), offer.GetRegions()...),
			})
		}
		response.Providers = append(response.Providers, row)
	}
	// Provider readiness is operator-scoped. It is optional so a normal human
	// session still sees the public catalogue and can decide to link a machine.
	local, localErr := h.auth.LocalClientFor(r, "compute-manager", setupconnect.SetupServiceGetReadinessProcedure, "compute-manager:read", h.resolve)
	if localErr == nil {
		readinessClient := setupconnect.NewSetupServiceClient(local, local.BaseURL())
		for index := range response.Providers {
			readiness, readErr := readinessClient.GetReadiness(ctx, connect.NewRequest(&setup.GetReadinessRequest{ProviderId: response.Providers[index].ID}))
			if readErr != nil || readiness == nil || readiness.Msg == nil || readiness.Msg.GetReadiness() == nil {
				continue
			}
			source := readiness.Msg.GetReadiness()
			view := &computeProviderReadiness{
				Current: source.GetCurrent(), CredentialStatus: source.GetCredentialStatus(),
				PurchaseEnabled: source.GetPurchaseEnabled(), Prices: make([]computePriceFact, 0, len(source.GetPrices())),
			}
			for _, price := range source.GetPrices() {
				if price == nil {
					continue
				}
				view.Prices = append(view.Prices, computePriceFact{
					Provider: price.GetProvider(), OfferID: price.GetOfferId(), Region: price.GetRegion(),
					Size: price.GetSize(), Currency: price.GetCurrency(), ServerMinor: price.GetServerMinorPerMonth(),
					IPv4Minor: price.GetIpv4MinorPerMonth(), TaxBasis: price.GetTaxBasis(),
					SourceURL: price.GetSourceUrl(), SourceVersion: price.GetSourceVersion(),
					ObservedAt: timestampText(price.GetObservedAt()), ExpiresAt: timestampText(price.GetExpiresAt()),
				})
			}
			response.Providers[index].Readiness = view
			response.ProviderActions = true
		}
	} else if !errors.Is(localErr, authn.ErrHumanRequired) && !errors.Is(localErr, authn.ErrCapability) {
		h.log.Warn("provider readiness unavailable", "error", localErr)
	}
	if !response.ProviderActions {
		response.Reason = "Provider account actions need a verified local operator session."
	}
	w.Header().Set("Cache-Control", "private, no-store")
	_ = httputil.JSON(w, response)
}

type computeSelectionRequest struct {
	Provider        string `json:"provider"`
	Region          string `json:"region"`
	Size            string `json:"size"`
	Image           string `json:"image"`
	LifetimeSeconds int64  `json:"lifetime_seconds"`
	IdempotencyKey  string `json:"idempotency_key"`
	ReviewDigest    string `json:"review_digest,omitempty"`
}

type computeQuoteResponse struct {
	ReviewDigest      string `json:"review_digest"`
	Provider          string `json:"provider"`
	Region            string `json:"region"`
	Size              string `json:"size"`
	Image             string `json:"image"`
	LifetimeSeconds   int64  `json:"lifetime_seconds"`
	Currency          string `json:"currency"`
	TaxBasis          string `json:"tax_basis"`
	ServerMinor       int64  `json:"server_minor_per_month"`
	IPv4Minor         int64  `json:"ipv4_minor_per_month"`
	TotalMinor        int64  `json:"total_minor_per_month"`
	CapMonthlyMinor   int64  `json:"cap_monthly_minor"`
	SourceURL         string `json:"source_url,omitempty"`
	SourceVersion     string `json:"source_version,omitempty"`
	ObservedAt        string `json:"observed_at,omitempty"`
	ExpiresAt         string `json:"expires_at,omitempty"`
	WithinCap         bool   `json:"within_cap"`
	OfferID           string `json:"offer_id,omitempty"`
	PurchaseReady     bool   `json:"purchase_ready"`
	UnavailableReason string `json:"unavailable_reason,omitempty"`
	PayerReference    string `json:"payer_reference,omitempty"`
}

func (h *ComputeHandler) HandlePreview(w http.ResponseWriter, r *http.Request) {
	selection, ok := decodeComputeSelection(w, r, h.log, false)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	client, err := h.instanceClient(r, instanceconnect.InstanceServicePreviewInstanceProcedure, "compute-manager:read")
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	resp, err := client.PreviewInstance(ctx, connect.NewRequest(&instance.PreviewInstanceRequest{Selection: selection.proto()}))
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	q := resp.Msg
	w.Header().Set("Cache-Control", "private, no-store")
	_ = httputil.JSON(w, computeQuoteResponse{
		ReviewDigest: q.GetReviewDigest(), Provider: q.GetProvider(), Region: q.GetRegion(),
		Size: q.GetSize(), Image: q.GetImage(), LifetimeSeconds: q.GetLifetimeSeconds(),
		Currency: q.GetCurrency(), TaxBasis: q.GetTaxBasis(),
		ServerMinor: q.GetServerMinorPerMonth(), IPv4Minor: q.GetIpv4MinorPerMonth(),
		TotalMinor: q.GetTotalMinorPerMonth(), CapMonthlyMinor: q.GetCapMonthlyMinor(),
		SourceURL: q.GetSourceUrl(), SourceVersion: q.GetSourceVersion(),
		ObservedAt: timestampText(q.GetObservedAt()), ExpiresAt: timestampText(q.GetExpiresAt()),
		WithinCap: q.GetWithinCap(), OfferID: q.GetOfferId(), PurchaseReady: q.GetPurchaseReady(),
		UnavailableReason: q.GetUnavailableReason(), PayerReference: q.GetPayerReference(),
	})
}

func (h *ComputeHandler) HandleRequest(w http.ResponseWriter, r *http.Request) {
	selection, ok := decodeComputeSelection(w, r, h.log, true)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	client, err := h.instanceClient(r, instanceconnect.InstanceServiceRequestInstanceProcedure, "compute-manager:write")
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	input := selection.proto()
	input.ReviewDigest = strings.TrimSpace(selection.ReviewDigest)
	resp, err := client.RequestInstance(ctx, connect.NewRequest(input))
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	_ = httputil.JSON(w, map[string]any{"instance": instanceView(resp.Msg.GetInstance())})
}

type computeInstanceView struct {
	ID                       string  `json:"id"`
	Provider                 string  `json:"provider"`
	ProviderInstanceID       string  `json:"provider_instance_id,omitempty"`
	State                    string  `json:"state"`
	Region                   string  `json:"region,omitempty"`
	Size                     string  `json:"size,omitempty"`
	Image                    string  `json:"image,omitempty"`
	Address                  string  `json:"address,omitempty"`
	BridgeMachineID          string  `json:"bridge_machine_id,omitempty"`
	Tenant                   string  `json:"tenant,omitempty"`
	DisplayName              string  `json:"display_name,omitempty"`
	AdoptionState            string  `json:"adoption_state,omitempty"`
	AdoptionEvidenceStatus   string  `json:"adoption_evidence_status,omitempty"`
	AdoptionEvidenceVerified bool    `json:"adoption_evidence_verified,omitempty"`
	CredentialStepRef        string  `json:"credential_step_ref,omitempty"`
	SpendIdempotencyKey      string  `json:"spend_idempotency_key,omitempty"`
	ExpiresAt                string  `json:"expires_at,omitempty"`
	CreatedAt                string  `json:"created_at,omitempty"`
	RunningAt                string  `json:"running_at,omitempty"`
	DestroyedAt              string  `json:"destroyed_at,omitempty"`
	ElapsedCost              float64 `json:"elapsed_cost"`
	RemainingSeconds         int64   `json:"remaining_seconds"`
	SSHPort                  int32   `json:"ssh_port,omitempty"`
	SSHUser                  string  `json:"ssh_user,omitempty"`
}

func instanceView(item *instance.Instance) *computeInstanceView {
	if item == nil {
		return nil
	}
	return &computeInstanceView{
		ID: item.GetId(), Provider: item.GetProvider(), ProviderInstanceID: item.GetProviderInstanceId(),
		State: item.GetState().String(), Region: item.GetRegion(), Size: item.GetSize(), Image: item.GetImage(),
		Address: item.GetAddress(), BridgeMachineID: item.GetBridgeMachineId(), Tenant: item.GetTenant(),
		DisplayName: item.GetDisplayName(), AdoptionState: item.GetAdoptionState(),
		AdoptionEvidenceStatus: item.GetAdoptionEvidenceStatus(), AdoptionEvidenceVerified: item.GetAdoptionEvidenceVerified(),
		CredentialStepRef: item.GetCredentialStepRef(), SpendIdempotencyKey: item.GetSpendIdempotencyKey(),
		ExpiresAt: timestampText(item.GetExpiresAt()), CreatedAt: timestampText(item.GetCreatedAt()),
		RunningAt: timestampText(item.GetRunningAt()), DestroyedAt: timestampText(item.GetDestroyedAt()),
		ElapsedCost: item.GetElapsedCost(), RemainingSeconds: item.GetRemainingSeconds(),
		SSHPort: item.GetSshPort(), SSHUser: item.GetSshUser(),
	}
}

func (h *ComputeHandler) HandleListInstances(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	client, err := h.instanceClient(r, instanceconnect.InstanceServiceListInstancesProcedure, "compute-manager:read")
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	resp, err := client.ListInstances(ctx, connect.NewRequest(&instance.ListInstancesRequest{}))
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	items := make([]*computeInstanceView, 0, len(resp.Msg.GetInstances()))
	for _, item := range resp.Msg.GetInstances() {
		if view := instanceView(item); view != nil {
			items = append(items, view)
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	_ = httputil.JSON(w, map[string]any{"instances": items})
}

func (h *ComputeHandler) HandleGetInstance(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || len(id) > 256 || strings.ContainsAny(id, "/\\") {
		httputil.HandleError(w, h.log, r, apierrors.Validation("id", "provide a rental id"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	client, err := h.instanceClient(r, instanceconnect.InstanceServiceGetInstanceProcedure, "compute-manager:read")
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	resp, err := client.GetInstance(ctx, connect.NewRequest(&instance.GetInstanceRequest{Id: id}))
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	out := map[string]any{
		"instance":       instanceView(resp.Msg.GetInstance()),
		"release_review": resp.Msg.GetReleaseReview(),
	}
	if receipt := resp.Msg.GetReleaseReceipt(); receipt != nil {
		out["release_receipt"] = releaseReceiptView(receipt)
	}
	_ = httputil.JSON(w, out)
}

type computeReleaseRequest struct {
	IdempotencyKey string `json:"idempotency_key"`
	ReleaseReview  string `json:"release_review,omitempty"`
}

func (h *ComputeHandler) HandleRelease(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || len(id) > 256 || strings.ContainsAny(id, "/\\") {
		httputil.HandleError(w, h.log, r, apierrors.Validation("id", "provide a rental id"))
		return
	}
	var input computeReleaseRequest
	if err := decodeJSONBody(r, &input); err != nil {
		httputil.HandleError(w, h.log, r, apierrors.Validation("body", err.Error()))
		return
	}
	input.IdempotencyKey = strings.TrimSpace(input.IdempotencyKey)
	if len(input.IdempotencyKey) < 16 || len(input.IdempotencyKey) > 128 {
		httputil.HandleError(w, h.log, r, apierrors.Validation("idempotency_key", "provide a 16-128 character request key"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	client, err := h.instanceClient(r, instanceconnect.InstanceServiceDestroyInstanceProcedure, "compute-manager:write")
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	resp, err := client.DestroyInstance(ctx, connect.NewRequest(&instance.DestroyInstanceRequest{
		Id: id, IdempotencyKey: input.IdempotencyKey, ReleaseReview: strings.TrimSpace(input.ReleaseReview),
	}))
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	out := map[string]any{"instance": instanceView(resp.Msg.GetInstance())}
	if receipt := resp.Msg.GetReceipt(); receipt != nil {
		out["receipt"] = releaseReceiptView(receipt)
	}
	_ = httputil.JSON(w, out)
}

type computeRenewalRequest struct {
	IdempotencyKey string `json:"idempotency_key"`
	RequestedUntil string `json:"requested_until"`
}

func (h *ComputeHandler) HandleRenewal(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || len(id) > 256 || strings.ContainsAny(id, "/\\") {
		httputil.HandleError(w, h.log, r, apierrors.Validation("id", "provide a rental id"))
		return
	}
	var input computeRenewalRequest
	if err := decodeJSONBody(r, &input); err != nil {
		httputil.HandleError(w, h.log, r, apierrors.Validation("body", err.Error()))
		return
	}
	requestedUntil, err := time.Parse(time.RFC3339, strings.TrimSpace(input.RequestedUntil))
	if err != nil {
		httputil.HandleError(w, h.log, r, apierrors.Validation("requested_until", "provide an RFC3339 extension time"))
		return
	}
	if len(strings.TrimSpace(input.IdempotencyKey)) < 16 || len(strings.TrimSpace(input.IdempotencyKey)) > 128 {
		httputil.HandleError(w, h.log, r, apierrors.Validation("idempotency_key", "provide a 16-128 character request key"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	client, err := h.instanceClient(r, instanceconnect.InstanceServiceRequestRenewalProcedure, "compute-manager:write")
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	resp, err := client.RequestRenewal(ctx, connect.NewRequest(&instance.RequestRenewalRequest{
		IdempotencyKey: strings.TrimSpace(input.IdempotencyKey), InstanceId: id,
		RequestedUntil: timestampProto(requestedUntil),
	}))
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	_ = httputil.JSON(w, map[string]any{"receipt": renewalReceiptView(resp.Msg.GetReceipt())})
}

func (h *ComputeHandler) HandleSpendReceipt(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" || len(key) > 128 {
		httputil.HandleError(w, h.log, r, apierrors.Validation("key", "provide a request reference"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	client, err := h.instanceClient(r, instanceconnect.InstanceServiceGetSpendReceiptProcedure, "compute-manager:read")
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	resp, err := client.GetSpendReceipt(ctx, connect.NewRequest(&instance.GetSpendReceiptRequest{IdempotencyKey: key}))
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	_ = httputil.JSON(w, map[string]any{"receipt": spendReceiptView(resp.Msg.GetReceipt())})
}

func (h *ComputeHandler) HandleDestroyReceipt(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" || len(key) > 128 {
		httputil.HandleError(w, h.log, r, apierrors.Validation("key", "provide a request reference"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	client, err := h.instanceClient(r, instanceconnect.InstanceServiceGetDestroyReceiptProcedure, "compute-manager:read")
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	resp, err := client.GetDestroyReceipt(ctx, connect.NewRequest(&instance.GetDestroyReceiptRequest{IdempotencyKey: key}))
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	out := map[string]any{"instance": instanceView(resp.Msg.GetInstance())}
	if receipt := resp.Msg.GetReceipt(); receipt != nil {
		out["receipt"] = releaseReceiptView(receipt)
	}
	_ = httputil.JSON(w, out)
}

func (h *ComputeHandler) HandleRenewalReceipt(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" || len(key) > 128 {
		httputil.HandleError(w, h.log, r, apierrors.Validation("key", "provide a request reference"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	client, err := h.instanceClient(r, instanceconnect.InstanceServiceGetRenewalReceiptProcedure, "compute-manager:read")
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	resp, err := client.GetRenewalReceipt(ctx, connect.NewRequest(&instance.GetRenewalReceiptRequest{IdempotencyKey: key}))
	if err != nil {
		h.writeConnectError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	_ = httputil.JSON(w, map[string]any{"receipt": renewalReceiptView(resp.Msg.GetReceipt())})
}

type computeSpendReceipt struct {
	IdempotencyKey    string `json:"idempotency_key"`
	Provider          string `json:"provider"`
	OfferID           string `json:"offer_id"`
	Region            string `json:"region"`
	Size              string `json:"size"`
	Currency          string `json:"currency"`
	ServerMinor       int64  `json:"server_minor_per_month"`
	IPv4Minor         int64  `json:"ipv4_minor_per_month"`
	TotalMinor        int64  `json:"total_minor_per_month"`
	TaxBasis          string `json:"tax_basis"`
	SourceURL         string `json:"source_url,omitempty"`
	SourceVersion     string `json:"source_version,omitempty"`
	ObservedAt        string `json:"observed_at,omitempty"`
	ExpiresAt         string `json:"expires_at,omitempty"`
	QuoteState        string `json:"quote_state"`
	QuoteReason       string `json:"quote_reason,omitempty"`
	CapCurrency       string `json:"cap_currency,omitempty"`
	CapMonthly        int64  `json:"cap_monthly_minor"`
	CapTaxBasis       string `json:"cap_tax_basis,omitempty"`
	AdmissionDecision string `json:"admission_decision"`
	AdmissionReason   string `json:"admission_reason,omitempty"`
	CreatedAt         string `json:"created_at,omitempty"`
	RequestState      string `json:"request_state"`
	InstanceID        string `json:"instance_id,omitempty"`
	PayerReference    string `json:"payer_reference,omitempty"`
}

func spendReceiptView(r *instance.SpendReceipt) *computeSpendReceipt {
	if r == nil {
		return nil
	}
	return &computeSpendReceipt{
		IdempotencyKey: r.GetIdempotencyKey(), Provider: r.GetProvider(), OfferID: r.GetOfferId(),
		Region: r.GetRegion(), Size: r.GetSize(), Currency: r.GetCurrency(),
		ServerMinor: r.GetServerMinorPerMonth(), IPv4Minor: r.GetIpv4MinorPerMonth(),
		TotalMinor: r.GetTotalMinorPerMonth(), TaxBasis: r.GetTaxBasis(),
		SourceURL: r.GetSourceUrl(), SourceVersion: r.GetSourceVersion(),
		ObservedAt: timestampText(r.GetObservedAt()), ExpiresAt: timestampText(r.GetExpiresAt()),
		QuoteState: r.GetQuoteState(), QuoteReason: r.GetQuoteReason(),
		CapCurrency: r.GetCapCurrency(), CapMonthly: r.GetCapMonthlyMinor(), CapTaxBasis: r.GetCapTaxBasis(),
		AdmissionDecision: r.GetAdmissionDecision(), AdmissionReason: r.GetAdmissionReason(),
		CreatedAt: timestampText(r.GetCreatedAt()), RequestState: r.GetRequestState(),
		InstanceID: r.GetInstanceId(), PayerReference: r.GetPayerReference(),
	}
}

type computeReleaseReceipt struct {
	IdempotencyKey     string `json:"idempotency_key"`
	Owner              string `json:"owner"`
	InstanceID         string `json:"instance_id"`
	Provider           string `json:"provider"`
	ProviderInstanceID string `json:"provider_instance_id"`
	Action             string `json:"action"`
	State              string `json:"state"`
	Reason             string `json:"reason,omitempty"`
	CreatedAt          string `json:"created_at,omitempty"`
	UpdatedAt          string `json:"updated_at,omitempty"`
}

func releaseReceiptView(r *instance.ReleaseReceipt) *computeReleaseReceipt {
	if r == nil {
		return nil
	}
	return &computeReleaseReceipt{
		IdempotencyKey: r.GetIdempotencyKey(), Owner: r.GetOwner(), InstanceID: r.GetInstanceId(),
		Provider: r.GetProvider(), ProviderInstanceID: r.GetProviderInstanceId(),
		Action: r.GetAction(), State: r.GetState().String(), Reason: r.GetReason(),
		CreatedAt: timestampText(r.GetCreatedAt()), UpdatedAt: timestampText(r.GetUpdatedAt()),
	}
}

type computeRenewalReceipt struct {
	IdempotencyKey      string `json:"idempotency_key"`
	Owner               string `json:"owner"`
	InstanceID          string `json:"instance_id"`
	Provider            string `json:"provider"`
	ProviderInstanceID  string `json:"provider_instance_id"`
	PriorExpiresAt      string `json:"prior_expires_at,omitempty"`
	RequestedUntil      string `json:"requested_until,omitempty"`
	SpendIdempotencyKey string `json:"spend_idempotency_key,omitempty"`
	State               string `json:"state"`
	Reason              string `json:"reason,omitempty"`
	CreatedAt           string `json:"created_at,omitempty"`
	UpdatedAt           string `json:"updated_at,omitempty"`
}

func renewalReceiptView(r *instance.RenewalReceipt) *computeRenewalReceipt {
	if r == nil {
		return nil
	}
	return &computeRenewalReceipt{
		IdempotencyKey: r.GetIdempotencyKey(), Owner: r.GetOwner(), InstanceID: r.GetInstanceId(),
		Provider: r.GetProvider(), ProviderInstanceID: r.GetProviderInstanceId(),
		PriorExpiresAt: timestampText(r.GetPriorExpiresAt()), RequestedUntil: timestampText(r.GetRequestedUntil()),
		SpendIdempotencyKey: r.GetSpendIdempotencyKey(), State: r.GetState().String(), Reason: r.GetReason(),
		CreatedAt: timestampText(r.GetCreatedAt()), UpdatedAt: timestampText(r.GetUpdatedAt()),
	}
}

func (h *ComputeHandler) instanceClient(r *http.Request, procedure, capability string) (instanceconnect.InstanceServiceClient, error) {
	local, err := h.auth.LocalClientFor(r, "compute-manager", procedure, capability, h.resolve)
	if err != nil {
		return nil, err
	}
	return instanceconnect.NewInstanceServiceClient(local, local.BaseURL()), nil
}

func (h *ComputeHandler) writeConnectError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, authn.ErrHumanRequired) {
		httputil.HandleError(w, h.log, r, apierrors.Unauthorized("Sign in with a verified local operator session to manage rentals."))
		return
	}
	if errors.Is(err, authn.ErrCapability) {
		httputil.HandleError(w, h.log, r, apierrors.Forbidden("This session cannot manage compute rentals."))
		return
	}
	switch connect.CodeOf(err) {
	case connect.CodeUnauthenticated:
		httputil.HandleError(w, h.log, r, apierrors.Unauthorized("Sign in again to manage rentals."))
	case connect.CodePermissionDenied:
		httputil.HandleError(w, h.log, r, apierrors.Forbidden("This account cannot perform that rental action."))
	case connect.CodeInvalidArgument:
		httputil.HandleError(w, h.log, r, apierrors.Validation("request", safeConnectMessage(err)))
	case connect.CodeNotFound:
		httputil.HandleError(w, h.log, r, apierrors.NotFound("rental", "requested item"))
	case connect.CodeFailedPrecondition, connect.CodeAlreadyExists, connect.CodeAborted:
		httputil.HandleError(w, h.log, r, apierrors.Conflict(safeConnectMessage(err)))
	case connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeCanceled:
		httputil.HandleError(w, h.log, r, apierrors.Unavailable("Compute Manager"))
	default:
		h.log.Error("compute relay failed", "error", err, "path", r.URL.Path)
		httputil.HandleError(w, h.log, r, apierrors.Unavailable("Compute Manager"))
	}
}

func safeConnectMessage(err error) string {
	if err == nil {
		return "The compute request was refused."
	}
	message := strings.Join(strings.Fields(err.Error()), " ")
	if len(message) > 240 {
		message = message[:240]
	}
	if message == "" {
		return "The compute request was refused."
	}
	return message
}

type computeSelectionInput struct {
	computeSelectionRequest
}

func (s computeSelectionInput) proto() *instance.RequestInstanceRequest {
	return &instance.RequestInstanceRequest{
		IdempotencyKey: s.IdempotencyKey, Provider: s.Provider, Region: s.Region,
		Size: s.Size, Image: s.Image, LifetimeSeconds: s.LifetimeSeconds,
	}
}

func decodeComputeSelection(w http.ResponseWriter, r *http.Request, log logx.Logger, requireReview bool) (computeSelectionInput, bool) {
	var input computeSelectionInput
	if err := decodeJSONBody(r, &input); err != nil {
		httputil.HandleError(w, log, r, apierrors.Validation("body", err.Error()))
		return input, false
	}
	input.Provider = strings.TrimSpace(input.Provider)
	input.Region = strings.TrimSpace(input.Region)
	input.Size = strings.TrimSpace(input.Size)
	input.Image = strings.TrimSpace(input.Image)
	input.IdempotencyKey = strings.TrimSpace(input.IdempotencyKey)
	input.ReviewDigest = strings.TrimSpace(input.ReviewDigest)
	if len(input.IdempotencyKey) < 16 || len(input.IdempotencyKey) > 128 {
		httputil.HandleError(w, log, r, apierrors.Validation("idempotency_key", "provide a 16-128 character request key"))
		return input, false
	}
	if input.Provider == "" || input.Region == "" || input.Size == "" || input.Image == "" {
		httputil.HandleError(w, log, r, apierrors.Validation("selection", "provider, region, size and image are required"))
		return input, false
	}
	if input.LifetimeSeconds <= 0 || input.LifetimeSeconds > 31*24*60*60 {
		httputil.HandleError(w, log, r, apierrors.Validation("lifetime_seconds", "choose a duration between 1 second and 31 days"))
		return input, false
	}
	if requireReview && input.ReviewDigest == "" {
		httputil.HandleError(w, log, r, apierrors.Validation("review_digest", "review a fresh quote before ordering"))
		return input, false
	}
	return input, true
}

func timestampText(value *timestamppb.Timestamp) string {
	if value == nil || !value.IsValid() {
		return ""
	}
	return value.AsTime().UTC().Format(time.RFC3339)
}

func timestampProto(value time.Time) *timestamppb.Timestamp {
	return timestamppb.New(value.UTC())
}
