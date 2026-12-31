package stripecutover

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type requesterFunc func(context.Context, string, string, io.Reader, string) ([]byte, error)

func (f requesterFunc) Request(ctx context.Context, method, path string, body io.Reader, contentType string) ([]byte, error) {
	return f(ctx, method, path, body, contentType)
}

func TestStripeProviderListProductsAndPrices(t *testing.T) {
	responses := map[string]string{
		"/v1/products?active=true&limit=100": `{"data":[{"id":"prod_1","name":"Vrooli Business Suite","active":true}]}`,
		"/v1/prices?active=true&limit=100&product=prod_1": `{"data":[
			{"id":"price_m","product":"prod_1","lookup_key":"solo_month","currency":"usd","unit_amount":2900,"active":true,"recurring":{"interval":"month"}},
			{"id":"price_o","product":"prod_1","currency":"usd","unit_amount":1000,"active":true}
		]}`,
	}
	provider := NewStripeProvider(requesterFunc(func(_ context.Context, method, path string, _ io.Reader, _ string) ([]byte, error) {
		if method != "GET" {
			t.Fatalf("method = %q, want GET", method)
		}
		body, ok := responses[path]
		if !ok {
			t.Fatalf("unexpected path %q", path)
		}
		return []byte(body), nil
	}))

	products, err := provider.ListProducts(context.Background())
	if err != nil {
		t.Fatalf("ListProducts() error = %v", err)
	}
	if len(products) != 1 || products[0].ID != "prod_1" {
		t.Fatalf("products = %#v", products)
	}

	prices, err := provider.ListPrices(context.Background(), "prod_1")
	if err != nil {
		t.Fatalf("ListPrices() error = %v", err)
	}
	if len(prices) != 2 {
		t.Fatalf("prices = %#v", prices)
	}
	if prices[0].Interval != "month" || prices[1].Interval != oneTimeInterval {
		t.Fatalf("intervals = %q/%q", prices[0].Interval, prices[1].Interval)
	}
}

func TestStripeProviderCreatePriceEncodesRecurring(t *testing.T) {
	var captured url.Values
	provider := NewStripeProvider(requesterFunc(func(_ context.Context, method, path string, body io.Reader, contentType string) ([]byte, error) {
		if method != "POST" || path != "/v1/prices" {
			t.Fatalf("unexpected request %s %s", method, path)
		}
		if contentType != "application/x-www-form-urlencoded" {
			t.Fatalf("content type = %q", contentType)
		}
		raw, _ := io.ReadAll(body)
		captured, _ = url.ParseQuery(string(raw))
		return []byte(`{"id":"price_new","product":"prod_1","lookup_key":"solo_month","currency":"usd","unit_amount":2900,"active":true,"recurring":{"interval":"month"}}`), nil
	}))

	price, err := provider.CreatePrice(context.Background(), CreatePriceRequest{
		ProductID:  "prod_1",
		Currency:   "usd",
		UnitAmount: 2900,
		Interval:   "month",
		LookupKey:  "solo_month",
	})
	if err != nil {
		t.Fatalf("CreatePrice() error = %v", err)
	}
	if price.ID != "price_new" || price.Interval != "month" {
		t.Fatalf("price = %#v", price)
	}
	if captured.Get("recurring[interval]") != "month" {
		t.Fatalf("recurring interval not encoded: %#v", captured)
	}
	if captured.Get("unit_amount") != "2900" || captured.Get("lookup_key") != "solo_month" {
		t.Fatalf("encoded values = %#v", captured)
	}
}

func TestStripeProviderCreatePriceOmitsRecurringForOneTime(t *testing.T) {
	var captured url.Values
	provider := NewStripeProvider(requesterFunc(func(_ context.Context, _ string, _ string, body io.Reader, _ string) ([]byte, error) {
		raw, _ := io.ReadAll(body)
		captured, _ = url.ParseQuery(string(raw))
		return []byte(`{"id":"price_one","product":"prod_1","currency":"usd","unit_amount":1000,"active":true}`), nil
	}))

	if _, err := provider.CreatePrice(context.Background(), CreatePriceRequest{
		ProductID: "prod_1", Currency: "usd", UnitAmount: 1000, Interval: "one_time",
	}); err != nil {
		t.Fatalf("CreatePrice() error = %v", err)
	}
	if _, present := captured["recurring[interval]"]; present {
		t.Fatalf("one-time price must not encode recurring: %#v", captured)
	}
}

func TestStripeProviderCreateProduct(t *testing.T) {
	provider := NewStripeProvider(requesterFunc(func(_ context.Context, method, path string, body io.Reader, _ string) ([]byte, error) {
		raw, _ := io.ReadAll(body)
		values, _ := url.ParseQuery(string(raw))
		if method != "POST" || path != "/v1/products" || values.Get("name") != "Vrooli Business Suite" {
			t.Fatalf("unexpected request %s %s %q", method, path, string(raw))
		}
		return []byte(`{"id":"prod_new","name":"Vrooli Business Suite","active":true}`), nil
	}))

	product, err := provider.CreateProduct(context.Background(), "Vrooli Business Suite")
	if err != nil {
		t.Fatalf("CreateProduct() error = %v", err)
	}
	if product.ID != "prod_new" {
		t.Fatalf("product = %#v", product)
	}
}

func TestStripeProviderReachablePropagatesErrors(t *testing.T) {
	provider := NewStripeProvider(requesterFunc(func(_ context.Context, _ string, _ string, _ io.Reader, _ string) ([]byte, error) {
		return nil, io.ErrUnexpectedEOF
	}))
	if err := provider.Reachable(context.Background()); err == nil {
		t.Fatal("Reachable() error = nil, want propagation")
	}
}

func TestStripeProviderRejectsBlankProduct(t *testing.T) {
	provider := NewStripeProvider(nil)
	if _, err := provider.ListPrices(context.Background(), "  "); err == nil || !strings.Contains(err.Error(), "product id") {
		t.Fatalf("ListPrices() error = %v, want blank product rejection", err)
	}
}

func TestHTTPRequesterAuthenticatesAndReturnsBody(t *testing.T) {
	var gotAuth, gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"id":"acct_live"}`))
	}))
	defer server.Close()

	requester := NewHTTPRequester("sk_live_secret", server.URL)
	body, err := requester.Request(context.Background(), http.MethodGet, "/v1/account", nil, "")
	if err != nil {
		t.Fatalf("Request() error = %v", err)
	}
	if string(body) != `{"id":"acct_live"}` {
		t.Fatalf("body = %q", body)
	}
	if gotAuth != "Bearer sk_live_secret" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotPath != "/v1/account" {
		t.Fatalf("path = %q", gotPath)
	}
}

func TestHTTPRequesterBoundsAndHidesErrorBody(t *testing.T) {
	secret := "sk_live_should_never_leak"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(strings.Repeat("x", 2000)))
	}))
	defer server.Close()

	requester := NewHTTPRequester(secret, server.URL)
	_, err := requester.Request(context.Background(), http.MethodGet, "/v1/account", nil, "")
	if err == nil {
		t.Fatal("Request() error = nil, want non-2xx error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked the secret: %v", err)
	}
	if len(err.Error()) > 600 {
		t.Fatalf("error body not bounded: %d chars", len(err.Error()))
	}
	if !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("error = %v, want status code", err)
	}
}

func TestHTTPRequesterDefaultsBaseAndTrimsSlash(t *testing.T) {
	if got := NewHTTPRequester("k", "").base; got != "https://api.stripe.com" {
		t.Fatalf("default base = %q", got)
	}
	if got := NewHTTPRequester("k", "https://example.test/").base; got != "https://example.test" {
		t.Fatalf("trimmed base = %q", got)
	}
}
