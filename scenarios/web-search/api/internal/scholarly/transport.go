package scholarly

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"web-search/internal/httpc"
)

const (
	providerTimeout = 12 * time.Second
	maxResponseSize = 4 << 20
)

type providerFailure struct {
	status string
	detail string
}

func (e providerFailure) Error() string { return e.detail }

func newPublicClient() *http.Client {
	return &http.Client{
		Timeout: providerTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				return httpc.DialValidated(ctx, network, address, false)
			},
			ForceAttemptHTTP2:      true,
			TLSHandshakeTimeout:    5 * time.Second,
			IdleConnTimeout:        30 * time.Second,
			MaxIdleConns:           8,
			MaxConnsPerHost:        4,
			MaxResponseHeaderBytes: 64 << 10,
		},
	}
}

// request accepts only a fixed, adapter-owned base URL. Caller input is
// passed as escaped query parameters, an escaped DOI path, or a JSON body.
func (s *Service) request(ctx context.Context, base string, params url.Values, body any, exact bool) ([]byte, error) {
	address := base
	if len(params) != 0 {
		address += "?" + params.Encode()
	}
	method := http.MethodGet
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, providerFailure{statusUnavailable, "could not encode provider request"}
		}
		payload = bytes.NewReader(raw)
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, address, payload)
	if err != nil {
		return nil, providerFailure{statusUnavailable, "could not construct provider request"}
	}
	req.Header.Set("User-Agent", "vrooli-web-search/1.0 (+https://github.com/Vrooli/Vrooli)")
	req.Header.Set("Accept", "application/json, application/atom+xml")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.doer.Do(req)
	if err != nil {
		return nil, transportFailure(err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		if exact {
			return nil, nil
		}
		return nil, providerFailure{statusUnavailable, "provider endpoint returned HTTP 404"}
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return nil, providerFailure{statusTimeout, fmt.Sprintf("provider returned HTTP %d", resp.StatusCode)}
	case http.StatusTooManyRequests, http.StatusPaymentRequired:
		return nil, providerFailure{statusQuota, fmt.Sprintf("provider returned HTTP %d", resp.StatusCode)}
	default:
		return nil, providerFailure{statusUnavailable, fmt.Sprintf("provider returned HTTP %d", resp.StatusCode)}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return nil, transportFailure(err)
	}
	if len(raw) > maxResponseSize {
		return nil, providerFailure{statusUnavailable, "provider response exceeded the size limit"}
	}
	return raw, nil
}

func transportFailure(err error) error {
	var networkErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &networkErr) && networkErr.Timeout()) {
		return providerFailure{statusTimeout, "provider request timed out"}
	}
	if errors.Is(err, context.Canceled) {
		return providerFailure{statusUnavailable, "provider request was canceled"}
	}
	// Network errors can contain the complete outbound URL and query.
	return providerFailure{statusUnavailable, "provider request failed"}
}

func decodeJSON(raw []byte, target any) error {
	if err := json.Unmarshal(raw, target); err != nil {
		return providerFailure{statusUnavailable, "provider returned malformed JSON"}
	}
	return nil
}
