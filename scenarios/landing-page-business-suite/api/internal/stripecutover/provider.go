package stripecutover

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"landing-page-business-suite-api/internal/commerce"
)

// HTTPRequester is the authenticated Stripe REST edge the cutover talks to. It
// carries the secret only as an Authorization header and never includes it in
// an error, so it satisfies commerce.StripeRequester without exposing the value
// to the provider logic above it.
type HTTPRequester struct {
	secret string
	base   string
	client *http.Client
}

// NewHTTPRequester builds an authenticated Stripe REST requester. An empty base
// defaults to the public Stripe API.
func NewHTTPRequester(secret, base string) *HTTPRequester {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "https://api.stripe.com"
	}
	return &HTTPRequester{
		secret: secret,
		base:   strings.TrimRight(base, "/"),
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

// Request performs one authenticated Stripe API call. A non-2xx response is
// returned as an error carrying only a bounded, secret-free snippet.
func (h *HTTPRequester) Request(ctx context.Context, method, path string, body io.Reader, contentType string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, h.base+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+h.secret)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("stripe %s %s: HTTP %d: %s", method, path, resp.StatusCode, responseSnippet(data))
	}
	return data, nil
}

// responseSnippet bounds an error body so a provider error never floods logs or
// carries more than a short, non-secret prefix.
func responseSnippet(data []byte) string {
	snippet := strings.TrimSpace(string(data))
	if snippet == "" {
		return "no response body"
	}
	if len(snippet) > 512 {
		return snippet[:512] + "…"
	}
	return snippet
}

// LiveProduct is a provider product as the cutover sees it.
type LiveProduct struct {
	ID     string
	Name   string
	Active bool
}

// LivePrice is a provider price as the cutover sees it.
type LivePrice struct {
	ID         string
	ProductID  string
	LookupKey  string
	Currency   string
	UnitAmount int64
	Interval   string
	Active     bool
}

// CreatePriceRequest is one request to create a provider price.
type CreatePriceRequest struct {
	ProductID  string
	Currency   string
	UnitAmount int64
	Interval   string
	LookupKey  string
}

// Provider is the live provider edge the cutover talks to. It is an interface
// so tests exercise the whole cutover against a fake provider and never make a
// network call.
//
// seam: Provider permits deterministic live-cutover tests without a live
// Stripe account.
type Provider interface {
	ListProducts(ctx context.Context) ([]LiveProduct, error)
	ListPrices(ctx context.Context, productID string) ([]LivePrice, error)
	CreateProduct(ctx context.Context, name string) (LiveProduct, error)
	CreatePrice(ctx context.Context, req CreatePriceRequest) (LivePrice, error)
	Reachable(ctx context.Context) error
}

// StripeProvider is the Stripe implementation of Provider. It speaks Stripe's
// REST API through an authenticated requester (the same commerce seam the API
// uses), so no credential value is held here beyond what the requester already
// carries.
type StripeProvider struct {
	requester commerce.StripeRequester
}

// NewStripeProvider wraps an authenticated requester as a live provider.
func NewStripeProvider(requester commerce.StripeRequester) *StripeProvider {
	return &StripeProvider{requester: requester}
}

type stripeProductJSON struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

type stripeRecurring struct {
	Interval string `json:"interval"`
}

type stripePriceJSON struct {
	ID         string           `json:"id"`
	Product    string           `json:"product"`
	LookupKey  string           `json:"lookup_key"`
	Currency   string           `json:"currency"`
	UnitAmount int64            `json:"unit_amount"`
	Active     bool             `json:"active"`
	Recurring  *stripeRecurring `json:"recurring"`
}

func (r *stripeRecurring) intervalOrEmpty() string {
	if r == nil {
		return ""
	}
	return r.Interval
}

func (p *StripeProvider) request(ctx context.Context, method, path string, body io.Reader, contentType string) ([]byte, error) {
	if p == nil || p.requester == nil {
		return nil, fmt.Errorf("stripe requester unavailable")
	}
	return p.requester.Request(ctx, method, path, body, contentType)
}

// ListProducts returns active products, one page of 100.
func (p *StripeProvider) ListProducts(ctx context.Context) ([]LiveProduct, error) {
	values := url.Values{"active": {"true"}, "limit": {"100"}}
	body, err := p.request(ctx, http.MethodGet, "/v1/products?"+values.Encode(), nil, "")
	if err != nil {
		return nil, err
	}
	var response struct {
		Data []stripeProductJSON `json:"data"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("decode stripe products: %w", err)
	}
	products := make([]LiveProduct, 0, len(response.Data))
	for _, product := range response.Data {
		products = append(products, LiveProduct{ID: product.ID, Name: product.Name, Active: product.Active})
	}
	return products, nil
}

// ListPrices returns active prices for a product, one page of 100.
func (p *StripeProvider) ListPrices(ctx context.Context, productID string) ([]LivePrice, error) {
	productID = strings.TrimSpace(productID)
	if productID == "" {
		return nil, fmt.Errorf("product id is required")
	}
	values := url.Values{"product": {productID}, "active": {"true"}, "limit": {"100"}}
	body, err := p.request(ctx, http.MethodGet, "/v1/prices?"+values.Encode(), nil, "")
	if err != nil {
		return nil, err
	}
	var response struct {
		Data []stripePriceJSON `json:"data"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("decode stripe prices: %w", err)
	}
	prices := make([]LivePrice, 0, len(response.Data))
	for _, price := range response.Data {
		prices = append(prices, LivePrice{
			ID:         price.ID,
			ProductID:  price.Product,
			LookupKey:  price.LookupKey,
			Currency:   price.Currency,
			UnitAmount: price.UnitAmount,
			Interval:   normalizeInterval(price.Recurring.intervalOrEmpty()),
			Active:     price.Active,
		})
	}
	return prices, nil
}

// CreateProduct creates a product with the given name.
func (p *StripeProvider) CreateProduct(ctx context.Context, name string) (LiveProduct, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return LiveProduct{}, fmt.Errorf("product name is required")
	}
	values := url.Values{"name": {name}}
	body, err := p.request(ctx, http.MethodPost, "/v1/products", strings.NewReader(values.Encode()), "application/x-www-form-urlencoded")
	if err != nil {
		return LiveProduct{}, err
	}
	var product stripeProductJSON
	if err := json.Unmarshal(body, &product); err != nil {
		return LiveProduct{}, fmt.Errorf("decode created stripe product: %w", err)
	}
	return LiveProduct{ID: product.ID, Name: product.Name, Active: product.Active}, nil
}

// CreatePrice creates a price and returns it.
func (p *StripeProvider) CreatePrice(ctx context.Context, req CreatePriceRequest) (LivePrice, error) {
	if strings.TrimSpace(req.ProductID) == "" {
		return LivePrice{}, fmt.Errorf("product id is required")
	}
	if req.UnitAmount < 0 {
		return LivePrice{}, fmt.Errorf("unit amount must be >= 0")
	}
	values := url.Values{
		"product":     {req.ProductID},
		"currency":    {req.Currency},
		"unit_amount": {fmt.Sprintf("%d", req.UnitAmount)},
	}
	if key := strings.TrimSpace(req.LookupKey); key != "" {
		values.Set("lookup_key", key)
	}
	if interval := normalizeInterval(req.Interval); interval != oneTimeInterval {
		values.Set("recurring[interval]", interval)
	}
	body, err := p.request(ctx, http.MethodPost, "/v1/prices", strings.NewReader(values.Encode()), "application/x-www-form-urlencoded")
	if err != nil {
		return LivePrice{}, err
	}
	var price stripePriceJSON
	if err := json.Unmarshal(body, &price); err != nil {
		return LivePrice{}, fmt.Errorf("decode created stripe price: %w", err)
	}
	return LivePrice{
		ID:         price.ID,
		ProductID:  price.Product,
		LookupKey:  price.LookupKey,
		Currency:   price.Currency,
		UnitAmount: price.UnitAmount,
		Interval:   normalizeInterval(price.Recurring.intervalOrEmpty()),
		Active:     price.Active,
	}, nil
}

// Reachable performs one authenticated read to prove the live credentials work.
func (p *StripeProvider) Reachable(ctx context.Context) error {
	values := url.Values{"limit": {"1"}}
	if _, err := p.request(ctx, http.MethodGet, "/v1/products?"+values.Encode(), nil, ""); err != nil {
		return fmt.Errorf("stripe live reachability probe failed: %w", err)
	}
	return nil
}
