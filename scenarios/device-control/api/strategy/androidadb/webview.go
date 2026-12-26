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
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	maxWebViewTargetListBytes = 1 << 20
	maxWebViewTargetCount     = 128
)

var _ strategy.WebViewController = (*Adapter)(nil)

var (
	webviewPackage = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.]*$`)
	webviewPID     = regexp.MustCompile(`^\d+$`)
)

// PrepareWebViewAttach discovers the exact package-owned socket and reserves a
// candidate localhost port without creating an ADB forward. The returned
// identity can be written to a recovery journal before Activate is called.
func (a *Adapter) PrepareWebViewAttach(ctx context.Context, packageName string) (strategy.WebViewEndpoint, error) {
	if a.adbSelector() == "" {
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageRequestValidation, Err: errors.New("WebView attachment requires an exact device")}
	}
	packageName = strings.TrimSpace(packageName)
	if packageName == "" {
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageRequestValidation, Err: fmt.Errorf("webview attach requires an application package")}
	}
	if !webviewPackage.MatchString(packageName) {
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
	if a.webViewForwardState(ctx, listing, port, socket) != webViewForwardAbsent {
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
	if a.webViewForwardState(ctx, before, port, endpoint.Socket) != webViewForwardAbsent {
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
	switch a.webViewForwardState(ctx, listing, port, endpoint.Socket) {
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
	readRenderer := a.rendererTarget
	if readRenderer == nil {
		readRenderer = discoverWebViewRenderer
	}
	rendererID, rendererURL, err := readRenderer(ctx, cdpEndpoint)
	// The owner journal drives the one detach on a failed activation. A
	// second detach could remove a new forward that reused the same port.
	if err != nil {
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{
			Stage: strategy.WebViewStageRendererDiscovery, Err: fmt.Errorf("discover WebView renderer for %q: %w", packageName, err),
		}
	}
	rendererURL = sanitizeWebViewRendererURL(rendererURL)
	if strings.TrimSpace(rendererID) == "" || !(strings.HasPrefix(rendererURL, "https://") || strings.HasPrefix(rendererURL, "http://")) {
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{
			Stage: strategy.WebViewStageRendererIdentity, Err: errors.New("WebView needs one identified HTTP or HTTPS page"),
		}
	}
	endpoint.RendererID, endpoint.RendererURL = rendererID, rendererURL
	return endpoint, nil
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
				if webviewPID.MatchString(candidate) {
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
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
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
	var id, origin string
	for _, target := range targets {
		if !strings.EqualFold(target.Type, "page") {
			continue
		}
		if id != "" {
			return "", "", errors.New("WebView must have one page renderer")
		}
		id = strings.TrimSpace(target.ID)
		origin = sanitizeWebViewRendererURL(target.URL)
		if id == "" || origin == "" {
			return "", "", errors.New("WebView page renderer omitted its identity")
		}
	}
	if id == "" {
		return "", "", errors.New("CDP target listing contained no page renderer")
	}
	return id, origin, nil
}

func webViewSocketForPID(data []byte, pid string) (string, error) {
	return webViewSocketForPIDs(data, []string{pid})
}

func webViewSocketForPIDs(data []byte, pids []string) (string, error) {
	ownedSockets := make(map[string]struct{}, len(pids))
	validPIDs := make([]string, 0, len(pids))
	for _, pid := range pids {
		if !webviewPID.MatchString(pid) {
			continue
		}
		validPIDs = append(validPIDs, pid)
		ownedSockets["webview_devtools_remote_"+pid] = struct{}{}
	}
	if len(ownedSockets) == 0 {
		return "", fmt.Errorf("no valid package process IDs were returned")
	}
	var matchedSocket string
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		name := strings.TrimPrefix(fields[len(fields)-1], "@")
		if _, matched := ownedSockets[name]; matched {
			if matchedSocket != "" && matchedSocket != name {
				return "", errors.New("multiple package-owned WebView sockets")
			}
			matchedSocket = name
		}
	}
	if matchedSocket != "" {
		return matchedSocket, nil
	}
	if len(validPIDs) == 1 {
		return "", fmt.Errorf("no webview_devtools_remote socket matched process %s", validPIDs[0])
	}
	return "", fmt.Errorf("no webview_devtools_remote socket matched package processes %s", strings.Join(validPIDs, ","))
}

// ValidateWebView verifies the original transport and process before talking
// to the forward. Never inspect another page to recover a missing renderer.
func (a *Adapter) ValidateWebView(ctx context.Context, endpoint strategy.WebViewEndpoint) error {
	state, err := a.ReadState(ctx)
	if err != nil || state.LockState != "unlocked" || state.ScreenState != "on" || state.ForegroundPackage != endpoint.Package {
		return errors.New("WebView app must be foreground and unlocked")
	}
	pids, err := a.runner.Run(ctx, "adb", a.args("shell", "pidof", endpoint.Package)...)
	if err != nil || !slices.Contains(strings.Fields(string(pids)), strings.TrimPrefix(endpoint.Socket, "webview_devtools_remote_")) {
		return errors.New("WebView app process changed")
	}
	current, err := a.InspectWebViewForward(ctx, endpoint)
	if err != nil || current != strategy.WebViewForwardMatches {
		return errors.New("WebView forwarding identity changed")
	}
	id, origin, err := discoverWebViewRenderer(ctx, endpoint.CDPEndpoint)
	if err != nil || id != endpoint.RendererID || origin != endpoint.RendererURL {
		return errors.New("WebView page changed")
	}
	return nil
}
