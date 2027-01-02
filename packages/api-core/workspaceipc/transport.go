// Package workspaceipc connects same-host workspace API processes using kernel
// peer credentials or per-installation desktop links.
package workspaceipc

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/vrooli/api-core/workspaceipc/desktop"
)

// BaseURL is the HTTP request authority inside the private transport.
const BaseURL = "http://workspace-provider.local"

var errUnavailable = errors.New("private workspace provider transport is unavailable")

// Serve exposes the caller's workspace operations through the deployment's
// private transport. Linux lifecycle peers prove ownership of their API port.
func Serve(ctx context.Context, provider, caller string, handler http.Handler) (func(), error) {
	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		return serveDesktop(ctx, desktop.Link{Provider: provider, Caller: caller, Channel: desktop.Workspace}, handler)
	}
	return serveProvider(ctx, provider, caller, handler)
}

func serveDesktop(ctx context.Context, link desktop.Link, handler http.Handler) (func(), error) {
	if !PrivateEnabled() || link.Provider != os.Getenv("VROOLI_SCENARIO") || handler == nil {
		return nil, errUnavailable
	}
	return link.Serve(ctx, desktopLinks[link.Key()], handler)
}

// NewClient addresses the workspace provider in the caller's installation.
func NewClient(provider string, timeout time.Duration) *http.Client {
	return transportClient(desktop.Link{Provider: provider, Caller: os.Getenv("VROOLI_SCENARIO"), Channel: desktop.Workspace}, timeout)
}

func transportClient(link desktop.Link, timeout time.Duration) *http.Client {
	isDesktop := os.Getenv("VROOLI_DESKTOP_MODE") == "true"
	validCaller := os.Getenv("VROOLI_SCENARIO") == link.Caller
	enabled := PrivateEnabled()
	return &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{IdleConnTimeout: 30 * time.Second, DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			if addr != "workspace-provider.local:80" || !validCaller {
				return nil, errUnavailable
			}
			if isDesktop {
				if !enabled {
					return nil, errUnavailable
				}
				return link.Dial(ctx, desktopLinks[link.Key()])
			}
			if link.Channel == desktop.Browser {
				return dialPair(ctx, link.Provider, link.Caller)
			}
			return dialProvider(ctx, link.Provider)
		}}}
}
