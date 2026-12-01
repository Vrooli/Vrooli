// Package workspaceipc connects same-host workspace API processes using Unix
// peer credentials and the lifecycle's registered API ports.
package workspaceipc

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// BaseURL is the HTTP request authority inside the Unix transport.
const BaseURL = "http://workspace-provider.local"

var errUnavailable = errors.New("private workspace provider transport is unavailable")

// NewClient addresses the provider in the caller's current lifecycle variant.
func NewClient(provider string, timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			if addr != "workspace-provider.local:80" {
				return nil, errUnavailable
			}
			return dialProvider(ctx, provider)
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
