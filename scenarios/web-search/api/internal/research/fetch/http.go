package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"web-search/internal/evidence"
	"web-search/internal/httpc"
	internalresearch "web-search/internal/research"
)

// DefaultHTTPTimeout bounds one HTTP-leg page fetch.
const DefaultHTTPTimeout = 15 * time.Second

// DefaultMaxBodyBytes caps how much of a page body is read.
const DefaultMaxBodyBytes = 2 << 20

const (
	userAgent                  = "vrooli-web-search/1.0 (+https://github.com/Vrooli/Vrooli)"
	readableExtractionRevision = "readable-text-v1"
	maxRedirects               = 10
)

var errBlockedDestination = errors.New("research: fetch destination blocked")

// HTTPFetcher fetches and extracts a bounded HTTP page without a browser.
type HTTPFetcher struct {
	// Doer is the outbound HTTP seam. Leave nil for the validated transport.
	Doer httpc.Doer
	// Timeout bounds a single fetch (default DefaultHTTPTimeout).
	Timeout time.Duration
	// MaxBodyBytes caps the body read (default DefaultMaxBodyBytes).
	MaxBodyBytes int64
	// AllowPrivateAddresses is intended for hermetic tests and explicitly
	// authorized internal research. Production leaves it false.
	AllowPrivateAddresses bool
}

// HTTPValidators are retained validators for a conditional observation.
type HTTPValidators struct {
	ETag         string
	LastModified string
}

func NewHTTPFetcher(timeout time.Duration, maxBodyBytes int64) *HTTPFetcher {
	if timeout <= 0 {
		timeout = DefaultHTTPTimeout
	}
	if maxBodyBytes <= 0 {
		maxBodyBytes = DefaultMaxBodyBytes
	}
	return &HTTPFetcher{Timeout: timeout, MaxBodyBytes: maxBodyBytes}
}

func (f *HTTPFetcher) Fetch(ctx context.Context, rawURL string) (string, error) {
	response, err := f.fetchPage(ctx, rawURL, HTTPValidators{})
	if err != nil {
		return "", err
	}
	if response.statusCode == http.StatusNotModified {
		return "", fmt.Errorf("research: fetch status %d", response.statusCode)
	}
	return extractResponseText(response.body), nil
}

func (f *HTTPFetcher) FetchObservation(ctx context.Context, url string) (evidence.NewObservation, error) {
	return f.FetchObservationWithValidators(ctx, url, HTTPValidators{})
}

// FetchObservationWithValidators represents a 304 as a new, metadata-only
// observation with FailureCode=not_modified.
func (f *HTTPFetcher) FetchObservationWithValidators(ctx context.Context, rawURL string, validators HTTPValidators) (evidence.NewObservation, error) {
	response, err := f.fetchPage(ctx, rawURL, validators)
	if err != nil {
		return evidence.NewObservation{}, err
	}
	observation := response.observation
	if response.statusCode == http.StatusNotModified {
		observation.FailureCode = "not_modified"
		return observation, nil
	}
	observation.Content = []byte(extractResponseText(response.body))
	observation.Retention = "metadata-and-extracted-content"
	return observation, nil
}

type pageResponse struct {
	observation evidence.NewObservation
	access      internalresearch.SourceAccessStatus
	statusCode  int
	mediaType   string
	body        []byte
}

func (f *HTTPFetcher) fetchPage(ctx context.Context, rawURL string, validators HTTPValidators) (pageResponse, error) {
	rawURL = strings.TrimSpace(rawURL)
	result := pageResponse{observation: evidence.NewObservation{URL: rawURL, ExtractionRevision: readableExtractionRevision, Retention: "metadata-only"}, access: internalresearch.SourceUnreachable}
	timeout := f.Timeout
	if timeout <= 0 {
		timeout = DefaultHTTPTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := validateDestination(ctx, rawURL, f.AllowPrivateAddresses); err != nil {
		if errors.Is(err, errBlockedDestination) {
			result.access = internalresearch.SourceDestinationBlocked
		}
		return result, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return result, fmt.Errorf("research: build fetch request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,text/plain;q=0.8,*/*;q=0.1")
	if validators.ETag != "" {
		req.Header.Set("If-None-Match", validators.ETag)
	}
	if validators.LastModified != "" {
		req.Header.Set("If-Modified-Since", validators.LastModified)
	}
	doer := f.Doer
	if doer == nil {
		transport := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return httpc.DialValidated(ctx, network, address, f.AllowPrivateAddresses)
		}}
		defer transport.CloseIdleConnections()
		doer = &http.Client{Transport: transport}
	}
	if client, ok := doer.(*http.Client); ok {
		copy := *client
		copy.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fmt.Errorf("research: fetch exceeds %d redirects", maxRedirects)
			}
			if err := validateDestination(req.Context(), req.URL.String(), f.AllowPrivateAddresses); err != nil {
				return err
			}
			if client.CheckRedirect != nil {
				if err := client.CheckRedirect(req, via); err != nil {
					return err
				}
			}
			result.observation.RedirectURLs = append(result.observation.RedirectURLs, fetchURL(req.URL))
			return nil
		}
		doer = &copy
	}
	resp, err := doer.Do(req)
	if resp != nil {
		result.statusCode = resp.StatusCode
		finalURL := req.URL
		if resp.Request != nil && resp.Request.URL != nil {
			finalURL = resp.Request.URL
		}
		result.observation.FinalURL = fetchURL(finalURL)
		result.observation.RetrievedAt = time.Now().UTC()
		result.observation.ETag = resp.Header.Get("ETag")
		result.observation.LastModified = resp.Header.Get("Last-Modified")
	}
	if err != nil {
		if errors.Is(err, errBlockedDestination) {
			result.access = internalresearch.SourceDestinationBlocked
		}
		return result, fmt.Errorf("research: fetch request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotModified {
		return result, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || resp.StatusCode == http.StatusPartialContent {
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusUnavailableForLegalReasons:
			result.access = internalresearch.SourceAccessRestricted
		}
		return result, fmt.Errorf("research: fetch status %d", resp.StatusCode)
	}
	contentType := resp.Header.Get("Content-Type")
	result.mediaType, _, err = mime.ParseMediaType(contentType)
	if err != nil && contentType != "" {
		result.access = internalresearch.SourceUnsupportedContent
		return result, fmt.Errorf("research: fetch content-type %q not readable", contentType)
	}
	if result.mediaType == "application/pdf" {
		result.access = internalresearch.SourcePDFOnly
		return result, fmt.Errorf("research: fetch content-type %q not readable", contentType)
	}
	switch result.mediaType {
	case "text/html", "application/xhtml+xml", "text/plain", "":
	default:
		result.access = internalresearch.SourceUnsupportedContent
		return result, fmt.Errorf("research: fetch content-type %q not readable", contentType)
	}
	maxBytes := f.MaxBodyBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBodyBytes
	}
	// An exact-cap body is readable. An over-cap body is incomplete evidence.
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return result, fmt.Errorf("research: read fetch body: %w", err)
	}
	if int64(len(raw)) > maxBytes {
		result.access = internalresearch.SourceContentTooLarge
		return result, fmt.Errorf("research: fetch body exceeds %d-byte limit", maxBytes)
	}
	if bytes.HasPrefix(raw, []byte("%PDF-")) {
		result.access = internalresearch.SourcePDFOnly
		return result, fmt.Errorf("research: fetch PDF body not readable")
	}
	result.body = raw
	result.access = internalresearch.SourceReadable
	return result, nil
}

func fetchURL(u *url.URL) string {
	copy := *u
	copy.Fragment, copy.RawFragment = "", ""
	return copy.String()
}

func extractResponseText(raw []byte) string {
	return internalresearch.ExtractReadableText(strings.ToValidUTF8(string(raw), "\uFFFD"))
}

func validateDestination(ctx context.Context, rawURL string, allowPrivate bool) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" || u.User != nil || len(rawURL) > evidence.MaxURLBytes || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("%w: destination is not a bounded public http(s) URL without userinfo", errBlockedDestination)
	}
	if allowPrivate {
		return nil
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		if httpc.PrivateAddress(ip) {
			return fmt.Errorf("%w: destination resolves to a private address", errBlockedDestination)
		}
		return nil
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return fmt.Errorf("research: resolve fetch destination: %w", err)
	}
	for _, ip := range ips {
		if httpc.PrivateAddress(ip) {
			return fmt.Errorf("%w: destination resolves to a private address", errBlockedDestination)
		}
	}
	return nil
}

var _ Fetcher = (*HTTPFetcher)(nil)
var _ internalresearch.ObservationFetcher = (*HTTPFetcher)(nil)
