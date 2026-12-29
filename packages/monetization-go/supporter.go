package monetization

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	repocontract "github.com/vrooli/repo-contract-go"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	"github.com/vrooli/vrooli/packages/monetization-go/pricing"
	lpbs "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	clients "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
)

// defaultAccountAuthority is the website that keeps the supporter record.
// LPBS_URL points a development computer somewhere else.
const defaultAccountAuthority = "https://vrooli.com"

const supporterTimeout = 10 * time.Second

const (
	// supporterRecheck is how old the record may be before Current asks again,
	// which is when a refund takes effect.
	supporterRecheck = 24 * time.Hour
	// supporterRetry spaces out attempts while the website cannot be reached.
	supporterRetry = 5 * time.Minute
	supporterAsk   = 3 * time.Second
)

const supportBundleKey = "business_suite"

// SupportAmount is one thing a person can pay to support Vrooli.
type SupportAmount struct {
	ID     string
	Label  string
	PayURL string
}

// Supporter is how every Vrooli app asks whether this person supports Vrooli:
// Read from the signed record on this computer, Refresh from the website.
type Supporter struct {
	Record  entitlementclient.SupporterRecord
	Session *credentialclient.ConsumerSessionResolver
	HTTP    *http.Client
	Now     func() time.Time

	mu       sync.Mutex
	failedAt time.Time
}

// NewSupporter keeps the record at path and trusts the given authority.
func NewSupporter(credentials credentialclient.Client, authority, path string) *Supporter {
	authority = strings.TrimRight(strings.TrimSpace(authority), "/")
	client := &http.Client{Timeout: supporterTimeout}
	return &Supporter{
		Record:  entitlementclient.SupporterRecord{Path: path, Authority: authority, Keys: NewCredentialIssuerKeyStore(credentials)},
		Session: &credentialclient.ConsumerSessionResolver{Credentials: credentials, LPBSBaseURL: authority, HTTPClient: client},
		HTTP:    client,
	}
}

// DefaultSupporter is the shared record of this computer's user, checked
// against the account this computer is signed in to.
func DefaultSupporter() (*Supporter, error) {
	authority, err := credentialauthority.Default()
	if err != nil {
		return nil, err
	}
	credentials, err := credentialclient.NewClient(credentialclient.ClientOptions{Authority: authority})
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	data, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyData)
	if err != nil {
		return nil, err
	}
	issuer := strings.TrimSpace(os.Getenv("LPBS_URL"))
	if issuer == "" {
		issuer = defaultAccountAuthority
	}
	return NewSupporter(credentials, issuer, filepath.Join(data, "vrooli", "support", "supporter.json")), nil
}

func (s *Supporter) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Read answers from this computer alone, so it works with the cable out.
func (s *Supporter) Read(ctx context.Context) (entitlementclient.Support, error) {
	return s.Record.Read(ctx, s.now())
}

// Current is what an app shows: the record, checked with the website first when
// it is a day old and this computer is signed in. It never waits long, and a
// website that cannot be reached changes nothing.
func (s *Supporter) Current(ctx context.Context) (entitlementclient.Support, error) {
	kept, readErr := s.Read(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	fresh := !kept.CheckedAt.IsZero() && now.Sub(kept.CheckedAt) < supporterRecheck
	if fresh || now.Sub(s.failedAt) < supporterRetry || !s.SignedIn(ctx) {
		return kept, readErr
	}
	ask, cancel := context.WithTimeout(ctx, supporterAsk)
	defer cancel()
	answer, err := s.Refresh(ask)
	if err != nil {
		s.failedAt = now
		return kept, readErr
	}
	return answer, nil
}

// SignedIn reports whether this computer holds an account session.
func (s *Supporter) SignedIn(ctx context.Context) bool {
	if s.Session == nil || s.Session.Credentials == nil {
		return false
	}
	status, err := s.Session.Credentials.Status(ctx, credentialclient.SubscriptionIdentity, credentialclient.SubscriptionField)
	return err == nil && status.Configured
}

// Refresh asks the website again and rewrites the record with its answer,
// including "no longer". Signed out, or unable to ask, the record stands.
func (s *Supporter) Refresh(ctx context.Context) (entitlementclient.Support, error) {
	access, err := s.Session.Resolve(ctx)
	if errors.Is(err, credentialclient.ErrCredentialAbsent) {
		return s.Read(ctx)
	}
	if err != nil {
		return entitlementclient.Support{}, err
	}
	identity, err := s.Session.ResolveIdentityAt(ctx, s.Record.Authority, access.AccessToken)
	if err != nil {
		return entitlementclient.Support{}, err
	}
	client := entitlementclient.NewClient(s.Record.Authority, nil, s.HTTP)
	client.Now = s.Now
	client.SetIssuerKeyStore(s.Record.Keys)
	client.SetStore(s.Record)
	payload, err := client.GetWithAccess(ctx, identity, access.AccessToken)
	if err != nil {
		return entitlementclient.Support{}, err
	}
	return entitlementclient.SupportFrom(payload), nil
}

// Amounts lists what the website sells as support. It is empty until a real
// product exists: a test catalog is never offered to a person.
func (s *Supporter) Amounts(ctx context.Context) ([]SupportAmount, error) {
	client := clients.NewPricingServiceClient(s.HTTP, s.Record.Authority)
	response, err := client.GetPricing(ctx, connect.NewRequest(&lpbs.GetPricingRequest{BundleKey: supportBundleKey}))
	if err != nil {
		return nil, fmt.Errorf("ask the website for support amounts: %w", err)
	}
	catalog := response.Msg.GetPricing()
	if catalog.GetBundle().GetEnvironment() != "production" {
		return nil, nil
	}
	var amounts []SupportAmount
	for _, offer := range pricing.SupporterOptions("", catalog) {
		if offer.ReviewPath == "" {
			continue
		}
		amounts = append(amounts, SupportAmount{ID: offer.PriceID, Label: priceLabel(offer.Cents, offer.Currency), PayURL: s.Record.Authority + offer.ReviewPath})
	}
	return amounts, nil
}

func priceLabel(cents int64, currency string) string {
	figure := fmt.Sprintf("%d.%02d", cents/100, cents%100)
	figure = strings.TrimSuffix(figure, ".00")
	if currency == "USD" {
		return "$" + figure
	}
	return figure + " " + currency
}
