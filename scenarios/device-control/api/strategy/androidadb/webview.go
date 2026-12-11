package androidadb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"device-control/strategy"
)

const (
	maxWebViewTargetListBytes = 1 << 20
	maxWebViewTargetCount     = 128
)

// AttachWebView discovers the debugging socket owned by packageName and asks
// adb to allocate a local TCP forward. This is intentionally implemented at
// the Android strategy boundary: callers above device-control never execute
// adb and never need to know the device's abstract socket naming convention.
func (a *Adapter) AttachWebView(ctx context.Context, packageName string) (strategy.WebViewEndpoint, error) {
	prepared, err := a.PrepareWebViewAttach(ctx, packageName)
	if err != nil {
		return strategy.WebViewEndpoint{}, err
	}
	return a.ActivateWebViewAttach(ctx, prepared)
}

// PrepareWebViewAttach discovers the exact package-owned socket and reserves a
// candidate localhost port without creating an ADB forward. The returned
// identity can be written to a recovery journal before Activate is called.
func (a *Adapter) PrepareWebViewAttach(ctx context.Context, packageName string) (strategy.WebViewEndpoint, error) {
	packageName = strings.TrimSpace(packageName)
	if packageName == "" {
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageRequestValidation, Err: fmt.Errorf("webview attach requires an application package")}
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.]*$`).MatchString(packageName) {
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageRequestValidation, Err: fmt.Errorf("webview attach rejected invalid package %q", packageName)}
	}
	socket, err := a.webViewSocket(ctx, packageName)
	if err != nil {
		return strategy.WebViewEndpoint{}, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStagePortForward, Err: fmt.Errorf("reserve localhost port for WebView socket %q: %w", socket, err)}
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStagePortForward, Err: fmt.Errorf("release reserved localhost port: %w", err)}
	}
	// Reject a port already owned by an ADB forward before the caller writes
	// any recovery record. Activation repeats this read because another ADB
	// client may race the preflight.
	listing, err := a.runner.Run(ctx, "adb", a.args("forward", "--list")...)
	if err != nil {
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageForwardPreflight, Err: fmt.Errorf("inspect candidate port before WebView journal: %w", err)}
	}
	if webViewForwardState(listing, port, socket) != webViewForwardAbsent {
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageForwardPreflight, Err: fmt.Errorf("candidate WebView port %d is already owned by an existing mapping", port)}
	}
	cdpEndpoint := fmt.Sprintf("http://127.0.0.1:%d", port)
	return strategy.WebViewEndpoint{Package: packageName, Socket: socket, CDPEndpoint: cdpEndpoint, Transport: "adb-forward"}, nil
}

// ActivateWebViewAttach creates only the journaled port/socket mapping and
// verifies it before reading renderer identity. If the command response is
// lost while an exact mapping appears, ownership is uncertain and the caller
// must retain the activation journal instead of deleting that mapping.
func (a *Adapter) ActivateWebViewAttach(ctx context.Context, endpoint strategy.WebViewEndpoint) (strategy.WebViewEndpoint, error) {
	port, err := webViewForwardPort(endpoint)
	if err != nil {
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageForwardPreflight, Err: err}
	}
	cdpEndpoint := endpoint.CDPEndpoint
	packageName := endpoint.Package
	before, err := a.runner.Run(ctx, "adb", a.args("forward", "--list")...)
	if err != nil {
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageForwardPreflight, Err: fmt.Errorf("inspect candidate port before WebView activation: %w", err)}
	}
	if webViewForwardState(before, port, endpoint.Socket) != webViewForwardAbsent {
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageForwardPreflight, Err: fmt.Errorf("journaled WebView port %d is already owned by an existing mapping", port)}
	}
	forward := "localabstract:" + endpoint.Socket
	// --no-rebind is essential: even a race after the preflight must never
	// replace a local forward owned by another actor or process.
	_, forwardErr := a.runner.Run(ctx, "adb", a.args("forward", "--no-rebind", fmt.Sprintf("tcp:%d", port), forward)...)
	listing, listErr := a.runner.Run(ctx, "adb", a.args("forward", "--list")...)
	if listErr != nil {
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageForwardReadback, Err: errors.Join(forwardErr, fmt.Errorf("read back WebView forward: %w", listErr))}
	}
	switch webViewForwardState(listing, port, endpoint.Socket) {
	case webViewForwardAbsent:
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageForwardReadback, Err: errors.Join(forwardErr, fmt.Errorf("journaled WebView forward is absent after activation"))}
	case webViewForwardReused:
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageForwardReadback, Err: fmt.Errorf("journaled WebView port %d is owned by another mapping", port)}
	case webViewForwardMatches:
	}
	if forwardErr != nil {
		// An exact mapping after a failed command is ambiguous: the command may
		// have created it and lost its response, or another ADB client may have
		// won the race. Keep the durable activation intent for owner recovery;
		// never claim or remove the mapping based only on endpoint equality.
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageForwardReadback, Err: fmt.Errorf("WebView forward command failed although the exact mapping is present; ownership is uncertain: %w", forwardErr)}
	}
	var rendererID, rendererURL string
	if a.rendererID != nil {
		rendererID, err = a.rendererID(ctx, cdpEndpoint)
	} else {
		readRenderer := a.rendererTarget
		if readRenderer == nil {
			readRenderer = discoverWebViewRenderer
		}
		rendererID, rendererURL, err = readRenderer(ctx, cdpEndpoint)
	}
	rendererURL = sanitizeWebViewRendererURL(rendererURL)
	if err != nil {
		attachErr := fmt.Errorf("discover WebView renderer for %q: %w", packageName, err)
		return strategy.WebViewEndpoint{}, a.cleanupFailedWebViewAttach(endpoint, strategy.WebViewStageRendererDiscovery, attachErr)
	}
	if strings.TrimSpace(rendererID) == "" || (a.rendererID == nil && strings.TrimSpace(rendererURL) == "") {
		attachErr := fmt.Errorf("discover WebView renderer for %q returned incomplete identity", packageName)
		return strategy.WebViewEndpoint{}, a.cleanupFailedWebViewAttach(endpoint, strategy.WebViewStageRendererIdentity, attachErr)
	}
	endpoint.RendererID, endpoint.RendererURL = rendererID, rendererURL
	return endpoint, nil
}

func (a *Adapter) cleanupFailedWebViewAttach(endpoint strategy.WebViewEndpoint, stage string, attachErr error) error {
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cleanupErr := a.DetachWebView(cleanupCtx, endpoint)
	if cleanupErr != nil {
		attachErr = errors.Join(attachErr, fmt.Errorf("remove failed WebView forward: %w", cleanupErr))
	}
	return &strategy.WebViewAttachFailure{Stage: stage, Err: attachErr}
}

func (a *Adapter) webViewSocket(ctx context.Context, packageName string) (string, error) {
	var lastErr error
	lastStage := strategy.WebViewStageProcessLookup
	for attempt := 0; attempt < 20; attempt++ {
		pids, err := a.runner.Run(ctx, "adb", a.args("shell", "pidof", packageName)...)
		if err != nil {
			lastStage = strategy.WebViewStageProcessLookup
			lastErr = fmt.Errorf("find WebView process for %q: %w", packageName, err)
		} else {
			pid := strings.Fields(string(pids))
			validPIDs := make([]string, 0, len(pid))
			for _, candidate := range pid {
				if regexp.MustCompile(`^\d+$`).MatchString(candidate) {
					validPIDs = append(validPIDs, candidate)
				}
			}
			if len(validPIDs) > 0 {
				sockets, socketErr := a.runner.Run(ctx, "adb", a.args("shell", "cat", "/proc/net/unix")...)
				if socketErr != nil {
					lastStage = strategy.WebViewStageSocketTableRead
					lastErr = fmt.Errorf("list Android WebView sockets: %w", socketErr)
				} else if socket, socketErr := webViewSocketForPIDs(sockets, validPIDs); socketErr == nil {
					return socket, nil
				} else {
					lastStage = strategy.WebViewStageSocketDiscovery
					lastErr = fmt.Errorf("find WebView socket for %q: %w", packageName, socketErr)
				}
			} else {
				lastStage = strategy.WebViewStageProcessLookup
				lastErr = fmt.Errorf("application %q has no running process", packageName)
			}
		}
		if attempt == 19 {
			break
		}
		select {
		case <-ctx.Done():
			return "", &strategy.WebViewAttachFailure{Stage: lastStage, Err: ctx.Err()}
		case <-time.After(250 * time.Millisecond):
		}
	}
	return "", &strategy.WebViewAttachFailure{Stage: lastStage, Err: lastErr}
}

func discoverWebViewRenderer(ctx context.Context, endpoint string) (string, string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(endpoint, "/")+"/json/list", nil)
	if err != nil {
		return "", "", err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return "", "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", "", fmt.Errorf("CDP target listing returned %s", response.Status)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxWebViewTargetListBytes+1))
	if err != nil {
		return "", "", fmt.Errorf("read CDP target listing: %w", err)
	}
	if len(body) > maxWebViewTargetListBytes {
		return "", "", fmt.Errorf("CDP target listing exceeds %d bytes", maxWebViewTargetListBytes)
	}
	var targets []struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		URL  string `json:"url"`
	}
	if err := json.Unmarshal(body, &targets); err != nil {
		return "", "", fmt.Errorf("decode CDP target listing: %w", err)
	}
	if len(targets) > maxWebViewTargetCount {
		return "", "", fmt.Errorf("CDP target listing exceeds %d targets", maxWebViewTargetCount)
	}
	for _, target := range targets {
		if strings.EqualFold(target.Type, "page") && strings.TrimSpace(target.ID) != "" {
			if strings.TrimSpace(target.URL) == "" {
				return "", "", fmt.Errorf("CDP page renderer %q omitted its URL", target.ID)
			}
			return strings.TrimSpace(target.ID), sanitizeWebViewRendererURL(target.URL), nil
		}
	}
	return "", "", fmt.Errorf("CDP target listing contained no page renderer")
}

func webViewSocketForPID(data []byte, pid string) (string, error) {
	return webViewSocketForPIDs(data, []string{pid})
}

func webViewSocketForPIDs(data []byte, pids []string) (string, error) {
	ownedSockets := make(map[string]struct{}, len(pids))
	validPIDs := make([]string, 0, len(pids))
	for _, pid := range pids {
		if !regexp.MustCompile(`^\d+$`).MatchString(pid) {
			continue
		}
		validPIDs = append(validPIDs, pid)
		ownedSockets["webview_devtools_remote_"+pid] = struct{}{}
	}
	if len(ownedSockets) == 0 {
		return "", fmt.Errorf("no valid package process IDs were returned")
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		name := strings.TrimPrefix(fields[len(fields)-1], "@")
		if _, matched := ownedSockets[name]; matched {
			return name, nil
		}
	}
	if len(validPIDs) == 1 {
		return "", fmt.Errorf("no webview_devtools_remote socket matched process %s", validPIDs[0])
	}
	return "", fmt.Errorf("no webview_devtools_remote socket matched package processes %s", strings.Join(validPIDs, ","))
}

func forwardedPort(output []byte, socket string) (int, error) {
	remote := "localabstract:" + socket
	portPattern := regexp.MustCompile(`(?:^|\s)(?:tcp:)?([1-9][0-9]{1,4})(?:\s|$)`)
	for _, line := range strings.Split(string(output), "\n") {
		if strings.Contains(line, remote) {
			fields := strings.Fields(line)
			for _, field := range fields {
				if match := portPattern.FindStringSubmatch(" " + field + " "); len(match) == 2 {
					port, _ := strconv.Atoi(match[1])
					if port > 0 && port <= 65535 {
						return port, nil
					}
				}
			}
		}
	}
	if match := portPattern.FindStringSubmatch(" " + strings.TrimSpace(string(output)) + " "); len(match) == 2 {
		port, _ := strconv.Atoi(match[1])
		if port > 0 && port <= 65535 {
			return port, nil
		}
	}
	// Some adb versions do not print the allocated port for tcp:0. The list
	// command is the authoritative fallback and keeps the allocation owned by
	// this adapter.
	return 0, fmt.Errorf("adb did not report a local port for WebView socket %q", socket)
}
