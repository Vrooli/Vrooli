package commerce

import (
	"context"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"

	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func storePlan() *PlanOption {
	return &PlanOption{PlanTier: "studio", StripePriceId: "price_year", Metadata: map[string]*commonv1.JsonValue{
		"apple_product_id":         newStringJsonValue("pro"),
		"google_play_product_id":   newStringJsonValue("studio"),
		"google_play_base_plan_id": newStringJsonValue("annual"),
		"google_play_offer_id":     newStringJsonValue("intro"),
	}}
}

func fixtureOffer(key StoreProduct) (StoreOffer, error) {
	return matchStoreOffer(&PricingOverview{Bundle: &BundleProduct{BundleKey: "suite", Environment: "production"}, Yearly: []*PlanOption{storePlan()}}, "suite", key)
}

func TestStoreOfferSeparatesSandbox(t *testing.T) {
	catalog := &PricingOverview{Bundle: &BundleProduct{BundleKey: "suite", Environment: "test"}, Monthly: []*PlanOption{storePlan()}}
	key := StoreProduct{Store: "apple", ProductID: "pro", Sandbox: true}
	if _, err := matchStoreOffer(catalog, "suite", key); err != nil {
		t.Fatal(err)
	}
	key.Sandbox = false
	if _, err := matchStoreOffer(catalog, "suite", key); !errors.Is(err, ErrReceiptInvalid) {
		t.Fatal("accepted production purchase in test")
	}
}

func TestStoreOfferRejectsAmbiguousMapping(t *testing.T) {
	catalog := &PricingOverview{Bundle: &BundleProduct{BundleKey: "suite", Environment: "production"}, Monthly: []*PlanOption{storePlan()}, Yearly: []*PlanOption{storePlan()}}
	if _, err := matchStoreOffer(catalog, "suite", StoreProduct{Store: "apple", ProductID: "pro"}); !errors.Is(err, ErrReceiptInvalid) {
		t.Fatal("accepted duplicate product")
	}
}

func TestGooglePlayDeveloperValidatorUsesServerVerificationAndBindsAccount(t *testing.T) {
	const active = `{"subscriptionState":"SUBSCRIPTION_STATE_ACTIVE","acknowledgementState":"ACKNOWLEDGEMENT_STATE_ACKNOWLEDGED","externalAccountIdentifiers":{"obfuscatedExternalAccountId":"account-token"},"lineItems":[{"productId":"studio","offerDetails":{"basePlanId":"annual","offerId":"intro"},"latestSuccessfulOrderId":"GPA.order","expiryTime":"2030-01-01T00:00:00Z"}]}`
	body := active
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.String() != "https://androidpublisher.googleapis.com/androidpublisher/v3/applications/com.vrooli.app/purchases/subscriptionsv2/tokens/purchase-token" || r.Header.Get("Authorization") != "Bearer server-token" {
			t.Fatal("wrong Play lookup")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	v := GooglePlayDeveloperValidator{PackageName: "com.vrooli.app", Offer: fixtureOffer, Client: client, Now: func() time.Time { return time.Unix(1700000000, 0) }, OAuthToken: func(context.Context) (string, error) { return "server-token", nil }, ResolveIdentity: func(_ context.Context, id string) (string, error) {
		if id != "account-token" {
			return "", ErrReceiptBound
		}
		return "buyer@example.invalid", nil
	}}
	receipt := Receipt{Source: "google", Token: "purchase-token", UserIdentity: "buyer@example.invalid"}
	got, err := v.Validate(t.Context(), receipt)
	if err != nil || got.PriceID != "price_year" || got.PlanTier != "studio" || got.BundleKey != "suite" || got.ExpiresAt.Year() != 2030 || got.SubscriptionID != "GPA.order" || !strings.HasPrefix(got.ExternalSubscription, "play:") {
		t.Fatalf("unexpected normalization: %v %v", got, err)
	}
	for _, change := range [][2]string{{"STATE_ACTIVE", "STATE_PENDING"}, {"STATE_ACKNOWLEDGED", "STATE_PENDING"}, {"annual", "monthly"}, {"intro", "other"}, {"studio", "other"}, {"2030", "2020"}, {"expiryTime", "missing"}, {`"lineItems":`, `"testPurchase":{},"lineItems":`}, {`"lineItems":`, `"linkedPurchaseToken":"old","lineItems":`}, {`"lineItems":[`, `"lineItems":[{},`}} {
		body = strings.Replace(active, change[0], change[1], 1)
		if _, err := v.Validate(t.Context(), receipt); !errors.Is(err, ErrReceiptInvalid) {
			t.Errorf("accepted %v: %v", change, err)
		}
	}
	body = active
	receipt.UserIdentity = "stranger@example.invalid"
	if _, err := v.Validate(t.Context(), receipt); !errors.Is(err, ErrReceiptBound) {
		t.Fatal("wrong owner accepted")
	}
}

type appleFixture struct {
	validator AppleSignedTransactionValidator
	token     string
}

func newAppleFixture(t *testing.T, identity string) appleFixture {
	t.Helper()
	now := time.Unix(1_700_000_000, 0).UTC()
	certificateNow := time.Now().UTC()
	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rootTemplate := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Recorded Apple Root"}, NotBefore: certificateNow.Add(-time.Hour), NotAfter: certificateNow.Add(24 * time.Hour), IsCA: true, BasicConstraintsValid: true}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTemplate, rootTemplate, &rootKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(rootDER)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTemplate := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "Recorded Apple Signing"}, NotBefore: certificateNow.Add(-time.Hour), NotAfter: certificateNow.Add(24 * time.Hour)}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, root, &leafKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"ES256","x5c":["` + base64.StdEncoding.EncodeToString(leafDER) + `"]}`))
	payload, err := json.Marshal(map[string]any{
		"transactionId": "txn-recorded-1", "originalTransactionId": "orig-recorded-1",
		"environment": "Production", "bundleId": "com.vrooli.app", "productId": "pro", "appAccountToken": "account-token",
		"expiresDate": now.Add(time.Hour).UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}
	payloadPart := base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(header + "." + payloadPart))
	r, s, err := ecdsa.Sign(rand.Reader, leafKey, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	token := header + "." + payloadPart + "." + base64.RawURLEncoding.EncodeToString(signature)
	return appleFixture{validator: AppleSignedTransactionValidator{
		RootCertificate: root, ExpectedBundleID: "com.vrooli.app", Offer: fixtureOffer,
		ResolveIdentity: func(context.Context, string) (string, error) { return identity, nil }, Now: func() time.Time { return now },
	}, token: token}
}

func TestAppleSignedTransactionValidatorAcceptsRecordedPayload(t *testing.T) {
	fixture := newAppleFixture(t, "buyer@example.com")
	got, err := fixture.validator.Validate(context.Background(), Receipt{Source: "apple", Token: fixture.token, UserIdentity: "buyer@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if got.SubscriptionID != "orig-recorded-1" || got.PlanTier != "studio" || got.PriceID != "price_year" || got.ExpiresAt.IsZero() || got.Status != "active" {
		t.Fatalf("normalized Apple transaction = %+v", got)
	}
}

func TestAppleSignedTransactionValidatorRejectsTamperedPayload(t *testing.T) {
	fixture := newAppleFixture(t, "buyer@example.com")
	parts := strings.Split(fixture.token, ".")
	parts[1] = base64.RawURLEncoding.EncodeToString([]byte(`{"transactionId":"tampered"}`))
	if _, err := fixture.validator.Validate(context.Background(), Receipt{Source: "apple", Token: strings.Join(parts, "."), UserIdentity: "buyer@example.com"}); !errors.Is(err, ErrReceiptInvalid) {
		t.Fatalf("tampered Apple payload error = %v, want ErrReceiptInvalid", err)
	}
}

func TestAppleSignedTransactionValidatorRejectsBoundReceipt(t *testing.T) {
	fixture := newAppleFixture(t, "different@example.com")
	if _, err := fixture.validator.Validate(context.Background(), Receipt{Source: "apple", Token: fixture.token, UserIdentity: "buyer@example.com"}); !errors.Is(err, ErrReceiptBound) {
		t.Fatalf("bound Apple receipt error = %v, want ErrReceiptBound", err)
	}
}
