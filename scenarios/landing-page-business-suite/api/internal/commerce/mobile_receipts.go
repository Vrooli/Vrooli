package commerce

import (
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"

	"strings"
	"time"
)

// AppleSignedTransactionValidator verifies StoreKit's ES256 JWS transaction
// with the configured Apple root certificate before it enters commerce. The
// account-token resolver binds the signed transaction to the Vrooli identity;
// a caller-supplied email is never treated as proof of ownership.
type AppleSignedTransactionValidator struct {
	RootCertificate  *x509.Certificate
	ExpectedBundleID string
	Offer            ResolveStoreOffer
	ResolveIdentity  func(context.Context, string) (string, error)
	Now              func() time.Time
}

type appleJWSHeader struct {
	Algorithm        string   `json:"alg"`
	CertificateChain []string `json:"x5c"`
}

type appleSignedTransaction struct {
	Environment           string `json:"environment"`
	TransactionID         string `json:"transactionId"`
	OriginalTransactionID string `json:"originalTransactionId"`
	BundleID              string `json:"bundleId"`
	ProductID             string `json:"productId"`
	AppAccountToken       string `json:"appAccountToken"`
	ExpiresDate           int64  `json:"expiresDate"`
	RevocationDate        int64  `json:"revocationDate"`
}

// Validate verifies the signed transaction, product mapping, expiry, and
// account binding. Apple certificate material is intentionally configuration,
// not a client-provided value.
func (v AppleSignedTransactionValidator) Validate(ctx context.Context, receipt Receipt) (NormalizedSubscription, error) {
	if strings.ToLower(strings.TrimSpace(receipt.Source)) != "apple" || strings.TrimSpace(receipt.Token) == "" || v.RootCertificate == nil || v.ResolveIdentity == nil {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	header, payload, err := verifyAppleJWS(receipt.Token, v.RootCertificate)
	if err != nil || header.Algorithm != "ES256" {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	var transaction appleSignedTransaction
	if json.Unmarshal(payload, &transaction) != nil || transaction.TransactionID == "" || transaction.OriginalTransactionID == "" || transaction.ProductID == "" || transaction.AppAccountToken == "" {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	if v.ExpectedBundleID == "" || transaction.BundleID != v.ExpectedBundleID || (transaction.Environment != "Production" && transaction.Environment != "Sandbox") || v.Offer == nil {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	plan, err := v.Offer(StoreProduct{Sandbox: transaction.Environment == "Sandbox", Store: "apple", ProductID: transaction.ProductID})
	if err != nil {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	identity, err := v.ResolveIdentity(ctx, transaction.AppAccountToken)
	if err != nil || strings.TrimSpace(identity) == "" || !strings.EqualFold(strings.TrimSpace(identity), strings.TrimSpace(receipt.UserIdentity)) {
		return NormalizedSubscription{}, ErrReceiptBound
	}
	now := time.Now().UTC()
	if v.Now != nil {
		now = v.Now().UTC()
	}
	if transaction.ExpiresDate <= now.UnixMilli() || transaction.RevocationDate > 0 {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	return NormalizedSubscription{
		SubscriptionID:       transaction.OriginalTransactionID,
		ExternalSubscription: transaction.TransactionID,
		UserIdentity:         receipt.UserIdentity,
		Status:               "active",
		PlanTier:             plan.Tier,
		PriceID:              plan.PriceID,
		BundleKey:            plan.BundleKey,
		ExpiresAt:            time.UnixMilli(transaction.ExpiresDate).UTC(),
	}, nil
}

func verifyAppleJWS(raw string, root *x509.Certificate) (appleJWSHeader, []byte, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return appleJWSHeader{}, nil, ErrReceiptInvalid
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return appleJWSHeader{}, nil, err
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return appleJWSHeader{}, nil, err
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(signature) != 64 {
		return appleJWSHeader{}, nil, ErrReceiptInvalid
	}
	var header appleJWSHeader
	if json.Unmarshal(headerBytes, &header) != nil || len(header.CertificateChain) == 0 {
		return appleJWSHeader{}, nil, ErrReceiptInvalid
	}
	certs := make([]*x509.Certificate, 0, len(header.CertificateChain))
	for _, encoded := range header.CertificateChain {
		der, decodeErr := base64.StdEncoding.DecodeString(encoded)
		if decodeErr != nil {
			return appleJWSHeader{}, nil, ErrReceiptInvalid
		}
		cert, parseErr := x509.ParseCertificate(der)
		if parseErr != nil {
			return appleJWSHeader{}, nil, ErrReceiptInvalid
		}
		certs = append(certs, cert)
	}
	intermediates := x509.NewCertPool()
	for _, cert := range certs[1:] {
		intermediates.AddCert(cert)
	}
	if _, err := certs[0].Verify(x509.VerifyOptions{Roots: certPool(root), Intermediates: intermediates, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err != nil {
		return appleJWSHeader{}, nil, ErrReceiptInvalid
	}
	publicKey, ok := certs[0].PublicKey.(*ecdsa.PublicKey)
	if !ok {
		return appleJWSHeader{}, nil, ErrReceiptInvalid
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.VerifyASN1(publicKey, digest[:], joseECDSASignatureToASN1(signature)) {
		return appleJWSHeader{}, nil, ErrReceiptInvalid
	}
	return header, payload, nil
}

func certPool(root *x509.Certificate) *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(root)
	return pool
}

// joseECDSASignatureToASN1 converts the fixed-width JWS R||S form to the
// ASN.1 form accepted by crypto/ecdsa. The implementation uses crypto.Signer
// verification helpers only; no private key or platform secret is involved.
func joseECDSASignatureToASN1(raw []byte) []byte {
	// Apple JWS uses P-256 and the standard library's ASN.1 parser is kept
	// private, so use a minimal DER encoder for two positive INTEGERs.
	encodeInt := func(value []byte) []byte {
		for len(value) > 1 && value[0] == 0 {
			value = value[1:]
		}
		if value[0]&0x80 != 0 {
			value = append([]byte{0}, value...)
		}
		return append([]byte{0x02, byte(len(value))}, value...)
	}
	r, s := encodeInt(raw[:32]), encodeInt(raw[32:])
	return append(append([]byte{0x30, byte(len(r) + len(s))}, r...), s...)
}

// GooglePlayDeveloperValidator validates a Play purchase token with Google's
// Android Publisher API. OAuth token acquisition is injected so service
// account credentials remain server-only and never enter a scenario client.
type GooglePlayDeveloperValidator struct {
	PackageName     string
	Offer           ResolveStoreOffer
	OAuthToken      func(context.Context) (string, error)
	ResolveIdentity func(context.Context, string) (string, error)
	Client          *http.Client
	Now             func() time.Time
}

type playSubscription struct {
	State               string    `json:"subscriptionState"`
	Acknowledgement     string    `json:"acknowledgementState"`
	TestPurchase        *struct{} `json:"testPurchase"`
	LinkedPurchaseToken string    `json:"linkedPurchaseToken"`
	Account             struct {
		ID string `json:"obfuscatedExternalAccountId"`
	} `json:"externalAccountIdentifiers"`
	Items []struct {
		ProductID string    `json:"productId"`
		OrderID   string    `json:"latestSuccessfulOrderId"`
		Expiry    time.Time `json:"expiryTime"`
		Offer     struct {
			BasePlanID string `json:"basePlanId"`
			OfferID    string `json:"offerId"`
		} `json:"offerDetails"`
	} `json:"lineItems"`
}

// Validate performs the server-to-server purchase lookup and normalizes the
// verified result. A pending, refunded, expired, or unbound purchase fails.
func (v GooglePlayDeveloperValidator) Validate(ctx context.Context, receipt Receipt) (NormalizedSubscription, error) {
	if strings.ToLower(strings.TrimSpace(receipt.Source)) != "google" || strings.TrimSpace(receipt.Token) == "" || v.PackageName == "" || v.Offer == nil || v.OAuthToken == nil || v.ResolveIdentity == nil {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	token, err := v.OAuthToken(ctx)
	if err != nil || strings.TrimSpace(token) == "" {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	endpoint := "https://androidpublisher.googleapis.com/androidpublisher/v3/applications/" + url.PathEscape(v.PackageName) + "/purchases/subscriptionsv2/tokens/" + url.PathEscape(receipt.Token)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	request.Header.Set("Authorization", "Bearer "+token)
	client := v.Client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	var purchase playSubscription
	// Only accept settled single-plan subscriptions. Replacements require
	// reconciliation with the previous token before granting new access.
	if json.Unmarshal(body, &purchase) != nil || purchase.State != "SUBSCRIPTION_STATE_ACTIVE" || purchase.Acknowledgement != "ACKNOWLEDGEMENT_STATE_ACKNOWLEDGED" || purchase.LinkedPurchaseToken != "" || len(purchase.Items) != 1 || purchase.Account.ID == "" {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	item := purchase.Items[0]
	if item.OrderID == "" || item.ProductID == "" || item.Offer.BasePlanID == "" || !item.Expiry.After(v.now()) {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	plan, err := v.Offer(StoreProduct{Sandbox: purchase.TestPurchase != nil, Store: "google", ProductID: item.ProductID, BasePlanID: item.Offer.BasePlanID, OfferID: item.Offer.OfferID})
	if err != nil {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	identity, err := v.ResolveIdentity(ctx, purchase.Account.ID)
	if err != nil || strings.TrimSpace(identity) == "" || !strings.EqualFold(strings.TrimSpace(identity), strings.TrimSpace(receipt.UserIdentity)) {
		return NormalizedSubscription{}, ErrReceiptBound
	}
	digest := sha256.Sum256([]byte(receipt.Token))
	return NormalizedSubscription{SubscriptionID: item.OrderID, ExternalSubscription: "play:" + base64.RawURLEncoding.EncodeToString(digest[:]), UserIdentity: receipt.UserIdentity, Status: "active", PlanTier: plan.Tier, PriceID: plan.PriceID, BundleKey: plan.BundleKey, ExpiresAt: item.Expiry.UTC()}, nil
}

func (v GooglePlayDeveloperValidator) now() time.Time {
	if v.Now != nil {
		return v.Now().UTC()
	}
	return time.Now().UTC()
}
