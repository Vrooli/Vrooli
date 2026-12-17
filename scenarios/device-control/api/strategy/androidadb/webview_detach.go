package androidadb

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// InspectWebViewForward reports only the current exact forward state; it does
// not create, rebind or remove an ADB mapping.
func (a *Adapter) InspectWebViewForward(ctx context.Context, endpoint strategy.WebViewEndpoint) (strategy.WebViewForwardInspection, error) {
	port, err := webViewForwardPort(endpoint)
	if err != nil {
		return "", err
	}
	listing, err := a.runner.Run(ctx, "adb", a.args("forward", "--list")...)
	if err != nil {
		return "", fmt.Errorf("inspect WebView forward: %w", err)
	}
	switch a.webViewForwardState(ctx, listing, port, endpoint.Socket) {
	case webViewForwardAbsent:
		return strategy.WebViewForwardAbsent, nil
	case webViewForwardMatches:
		return strategy.WebViewForwardMatches, nil
	default:
		return strategy.WebViewForwardReused, nil
	}
}

// DetachWebView removes the exact local forward allocated for an attachment.
// It verifies the port still maps to the endpoint's socket before removal, so
// an old attachment cannot delete a different forward that reused the port.
func (a *Adapter) DetachWebView(ctx context.Context, endpoint strategy.WebViewEndpoint) error {
	if ctx == nil {
		ctx = context.Background()
	}
	port, err := webViewForwardPort(endpoint)
	if err != nil {
		return err
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()

	list, err := a.runner.Run(cleanupCtx, "adb", a.args("forward", "--list")...)
	if err != nil {
		return fmt.Errorf("inspect WebView forward before detach: %w", err)
	}
	state := a.webViewForwardState(cleanupCtx, list, port, endpoint.Socket)
	switch state {
	case webViewForwardAbsent:
		return nil
	case webViewForwardReused:
		return fmt.Errorf("WebView forward port %d is now owned by a different mapping", port)
	case webViewForwardMatches:
	default:
		return fmt.Errorf("WebView forward port %d could not be verified", port)
	}

	_, removeErr := a.runner.Run(cleanupCtx, "adb", a.args("forward", "--remove", fmt.Sprintf("tcp:%d", port))...)
	if removeErr == nil {
		return nil
	}
	// A timed-out remove may still have succeeded. Read back the mapping and
	// treat absence as success; never infer success from the failed command.
	list, listErr := a.runner.Run(cleanupCtx, "adb", a.args("forward", "--list")...)
	if listErr == nil && a.webViewForwardState(cleanupCtx, list, port, endpoint.Socket) == webViewForwardAbsent {
		return nil
	}
	return errors.Join(fmt.Errorf("remove WebView forward on port %d: %w", port, removeErr), listErr)
}

func webViewForwardPort(endpoint strategy.WebViewEndpoint) (int, error) {
	if endpoint.Transport != "adb-forward" || strings.TrimSpace(endpoint.Package) == "" || strings.TrimSpace(endpoint.Socket) == "" {
		return 0, fmt.Errorf("WebView attachment identity is incomplete")
	}
	parsed, err := url.Parse(endpoint.CDPEndpoint)
	if err != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" || parsed.User != nil || parsed.Path != "" && parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return 0, fmt.Errorf("WebView endpoint is not a local forwarded CDP endpoint")
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("WebView endpoint has an invalid local port")
	}
	if !strings.HasPrefix(endpoint.Socket, "webview_devtools_remote_") {
		return 0, fmt.Errorf("WebView attachment socket is invalid")
	}
	pid := strings.TrimPrefix(endpoint.Socket, "webview_devtools_remote_")
	if pid == "" || strings.Trim(pid, "0123456789") != "" {
		return 0, fmt.Errorf("WebView attachment socket is invalid")
	}
	return port, nil
}

type webViewForwardMapping int

const (
	webViewForwardAbsent webViewForwardMapping = iota
	webViewForwardMatches
	webViewForwardReused
)

func (a *Adapter) webViewForwardState(ctx context.Context, list []byte, port int, socket string) webViewForwardMapping {
	local := fmt.Sprintf("tcp:%d", port)
	remote := "localabstract:" + socket
	for _, line := range strings.Split(string(list), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[1] != local {
			continue
		}
		// The forwarding table reports the live ADB serial. An AVD scope
		// uses a durable ID and resolves its transport through avdRunner.
		serial := a.adbSelector()
		if guest := a.verifiedGuest(); guest != nil {
			serial = guest.serial
		} else if _, ok := a.runner.(avdRunner); ok {
			value, err := a.runner.Run(ctx, "adb", a.args("get-serialno")...)
			if err != nil {
				return webViewForwardReused
			}
			serial = strings.TrimSpace(string(value))
		}
		if fields[0] == serial && fields[2] == remote {
			return webViewForwardMatches
		}
		return webViewForwardReused
	}
	return webViewForwardAbsent
}
