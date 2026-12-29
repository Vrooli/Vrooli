// Package servicequote reads the same versioned Offer Desk terms for checkout and Treasury.
package servicequote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var slug = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// VerificationRetrievalWindow belongs to website-verification v1. Changing
// it requires a new offer version so historical delivery promises cannot move.
const VerificationRetrievalWindow = 24 * time.Hour

const offerDeskServiceOfferPath = "/api/v1/proposal-preview/service-offer"

type Quote struct {
	OfferID      string
	OfferVersion int
	AmountMinor  int64
	Currency     string
	X402PriceID  string
	approved     bool
}

// Approved reports an exact commercial review. A staged quote cannot imply it.
func (q Quote) Approved() bool { return q.approved }

func (q Quote) ResourceID() string { return fmt.Sprintf("%s:v%d", q.OfferID, q.OfferVersion) }

type Source interface {
	ResolveServiceOrderQuote(context.Context, string, int) (Quote, error)
}

type Client struct {
	production bool
	endpoint   string
	client     *http.Client
}

type offerDeskServiceOfferResponse struct {
	Offer struct {
		ID       string `json:"id"`
		Delivery struct {
			RetrievalHours int `json:"retrieval_hours"`
		} `json:"delivery"`
		CheckoutMode string `json:"checkout_mode"`
		Approval     string `json:"operator_approval"`
		Legal        struct {
			Status string `json:"status"`
		} `json:"legal"`
		Version       int    `json:"version"`
		X402PriceID   string `json:"x402_price_id"`
		ProposedPrice struct {
			AmountMinor int64  `json:"amount_minor"`
			Currency    string `json:"currency"`
		} `json:"proposed_price"`
	} `json:"offer"`
}

func (c *Client) Approved() bool { return c != nil && c.production }

// NewApprovedClient reads only the explicitly released verification offer.
// Like the preview, this internal owner connection stays on loopback.
func NewApprovedClient(baseURL string, client *http.Client) (*Client, error) {
	c, err := NewClient(baseURL, client)
	if err != nil {
		return nil, err
	}
	c.production = true
	return c, nil
}

// NewClient creates a read-only quote source for an
// isolated Offer Desk preview. Test-mode commerce only accepts this loopback
// source; caller-supplied amounts are never treated as authoritative.
func NewClient(baseURL string, client *http.Client) (*Client, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return nil, errors.New("Offer Desk URL must be an origin without credentials, path, query, or fragment")
	}
	if parsed.Scheme != "http" || !isLoopbackOfferDeskHost(parsed.Hostname()) {
		return nil, errors.New("service-order Offer Desk source must use private loopback HTTP")
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	clone := *client
	clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client = &clone
	return &Client{endpoint: strings.TrimRight(parsed.String(), "/") + offerDeskServiceOfferPath, client: client}, nil
}

func (s *Client) ResolveServiceOrderQuote(ctx context.Context, offerID string, version int) (Quote, error) {
	if s == nil || s.client == nil || s.endpoint == "" || !slug.MatchString(offerID) || version < 1 {
		return Quote{}, errors.New("Offer Desk source, offer ID, and positive version are required")
	}
	query := url.Values{"offer_id": {strings.TrimSpace(offerID)}, "offer_version": {strconv.Itoa(version)}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.endpoint+"?"+query.Encode(), nil)
	if err != nil {
		return Quote{}, fmt.Errorf("create Offer Desk quote request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	if s.production {
		request.Header.Set("X-Vrooli-Service-Quote", "production")
	}
	response, err := s.client.Do(request)
	if err != nil {
		return Quote{}, fmt.Errorf("read canonical Offer Desk service offer: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Quote{}, fmt.Errorf("Offer Desk service offer returned HTTP %d", response.StatusCode)
	}
	var payload offerDeskServiceOfferResponse
	body, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 || json.Unmarshal(body, &payload) != nil {
		return Quote{}, errors.New("invalid or oversized Offer Desk service offer")
	}
	offer := payload.Offer
	if offer.ID != strings.TrimSpace(offerID) || offer.Version != version {
		return Quote{}, errors.New("Offer Desk returned a different offer identity or version")
	}
	if s.production {
		if offer.ID != "website-verification" || offer.Version != 1 || offer.CheckoutMode != "production" || offer.Approval != "approved" || offer.Legal.Status != "pass" {
			return Quote{}, errors.New("the exact verification offer requires release approval")
		}
	} else if offer.CheckoutMode != "test" || (offer.Approval != "pending" && offer.Approval != "approved") || (offer.Legal.Status != "open" && offer.Legal.Status != "pass") || (offer.Approval == "approved" && offer.Legal.Status != "pass") {
		return Quote{}, errors.New("Offer Desk did not confirm a staged test offer with valid review gates")
	}
	if offer.ID == "website-verification" && version == 1 && offer.Delivery.RetrievalHours != int(VerificationRetrievalWindow/time.Hour) {
		return Quote{}, errors.New("unexpected website verification retrieval window")
	}
	currency := offer.ProposedPrice.Currency
	if offer.ProposedPrice.AmountMinor <= 0 || currency != "USD" || !slug.MatchString(offer.X402PriceID) {
		return Quote{}, errors.New("Offer Desk offer must declare a positive USD price and x402 price ID")
	}
	return Quote{
		approved: s.production, OfferID: offer.ID, OfferVersion: offer.Version, AmountMinor: offer.ProposedPrice.AmountMinor,
		Currency: currency, X402PriceID: strings.TrimSpace(offer.X402PriceID),
	}, nil
}

func isLoopbackOfferDeskHost(host string) bool {
	return host == "127.0.0.1" || host == "::1" || strings.EqualFold(host, "localhost")
}
