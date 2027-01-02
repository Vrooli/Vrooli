package control

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// The console and network modalities are not transport-direct reads: they need
// a CDP-bearing surface (an attached Android WebView, or a browser started with
// remote debugging). This observer is the read path those modalities share, so
// "see the page's console and its requests live" is one implementation instead
// of a per-transport branch.
const (
	cdpConsole   = "console"
	cdpException = "exception"
	cdpLog       = "log"
	cdpRequest   = "request"
	cdpResponse  = "response"
	cdpFailure   = "failure"

	maxCDPTargetListBytes = 1 << 20
	cdpHandshakeTimeout   = 10 * time.Second
)

// CDPObservation is one bounded console or network event. Modality is the
// catalog modality (console or network); Kind is the specific DevTools event;
// Data is a compact, stable projection a caller can render without knowing the
// raw CDP shape.
type CDPObservation struct {
	Modality string          `json:"modality"`
	Kind     string          `json:"kind"`
	Data     json.RawMessage `json:"data,omitempty"`
}

// cdpEndpointForObservation resolves the CDP endpoint a console or network
// follow reads: an explicit operator endpoint (loopback only) wins, otherwise
// the device's current WebView attachment, otherwise a loopback browser session
// discovered on the local desktop. It fails closed on a non-loopback endpoint
// so a follow can never be turned into a request forwarder.
func (s *Service) cdpEndpointForObservation(deviceID, requested string) (string, bool, error) {
	if strings.TrimSpace(requested) != "" {
		endpoint, err := loopbackCDPEndpoint(requested)
		if err != nil {
			return "", false, err
		}
		return endpoint, true, nil
	}
	if endpoint, ok := s.activeWebViewCDPEndpoint(deviceID); ok {
		return endpoint, true, nil
	}
	if endpoint, ok := s.localDesktopCDPEndpoint(deviceID); ok {
		return endpoint, true, nil
	}
	return "", false, nil
}

// localDesktopCDPEndpoint discovers a loopback browser CDP session only for a
// declared desktop transport. Remote devices never inherit a browser running
// on this host. It is a read-only discovery and never opens a connection.
func (s *Service) localDesktopCDPEndpoint(deviceID string) (string, bool) {
	if s == nil || s.devices == nil {
		return "", false
	}
	record, found := s.devices.Get(deviceID)
	if !found || recordTransportKind(record) != strategy.TransportKindDesktop {
		return "", false
	}
	discovery := s.localCDPDiscovery
	if discovery == nil {
		discovery = discoverLocalCDPEndpoint
	}
	return discovery()
}

// activeWebViewCDPEndpoint returns the CDP endpoint of the device's current,
// attached WebView, if any. It is read-only: the stream never opens or closes
// an attachment, it only reads one that a lease-owning attach already created.
func (s *Service) activeWebViewCDPEndpoint(deviceID string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, attachment := range s.webViewAttachments {
		if attachment.deviceID != deviceID || attachment.consumed {
			continue
		}
		if endpoint := strings.TrimSpace(attachment.endpoint.CDPEndpoint); endpoint != "" {
			return endpoint, true
		}
	}
	return "", false
}

// loopbackCDPEndpoint validates a CDP endpoint and restricts it to the local
// host. A follow is a read of a debug surface on this machine; it must never be
// pointed at a remote origin.
func loopbackCDPEndpoint(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	u, err := url.Parse(trimmed)
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("invalid CDP endpoint")
	}
	switch u.Scheme {
	case "ws", "wss", "http", "https":
	default:
		return "", fmt.Errorf("CDP endpoint must use ws, wss, http or https")
	}
	if u.User != nil {
		return "", fmt.Errorf("CDP endpoint must not carry credentials")
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	if !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
		return "", fmt.Errorf("CDP endpoint must be loopback (got %q)", host)
	}
	return trimmed, nil
}

// resolveCDPWebSocketURL turns an http(s) CDP origin into the page's WebSocket
// debugger URL by reading /json/list, and passes a ws(s) URL through unchanged.
func resolveCDPWebSocketURL(ctx context.Context, endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", fmt.Errorf("invalid CDP endpoint: %w", err)
	}
	if u.Scheme == "ws" || u.Scheme == "wss" {
		return endpoint, nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(endpoint, "/")+"/json/list", nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("read CDP target list: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("CDP target list returned %s", response.Status)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxCDPTargetListBytes+1))
	if err != nil {
		return "", fmt.Errorf("read CDP target list: %w", err)
	}
	if len(body) > maxCDPTargetListBytes {
		return "", fmt.Errorf("CDP target list exceeds %d bytes", maxCDPTargetListBytes)
	}
	var targets []struct {
		Type                 string `json:"type"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(body, &targets); err != nil {
		return "", fmt.Errorf("decode CDP target list: %w", err)
	}
	for _, target := range targets {
		if strings.EqualFold(target.Type, "page") && strings.TrimSpace(target.WebSocketDebuggerURL) != "" {
			return target.WebSocketDebuggerURL, nil
		}
	}
	return "", fmt.Errorf("CDP target list contained no page renderer")
}

// observeCDP connects to a CDP WebSocket, enables the requested domains, and
// reports each event through emit until ctx is cancelled or emit returns an
// error. It is a read: it never evaluates a script, navigates, or mutates the
// page. A close on ctx is a clean stop, not a failure.
func observeCDP(ctx context.Context, wsURL string, domains []string, emit func(CDPObservation) error) error {
	dialer := websocket.Dialer{HandshakeTimeout: cdpHandshakeTimeout}
	conn, response, err := dialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		if response != nil {
			return fmt.Errorf("connect to CDP session: %s", response.Status)
		}
		return fmt.Errorf("connect to CDP session: %w", err)
	}
	defer conn.Close()
	// Cancelling the context must unblock ReadMessage. Closing the socket from a
	// watcher goroutine is how the read returns promptly.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-stop:
		}
	}()
	for i, method := range domains {
		if err := conn.WriteJSON(map[string]any{"id": i + 1, "method": method}); err != nil {
			return fmt.Errorf("enable CDP domain %s: %w", method, err)
		}
	}
	for {
		_, message, err := conn.ReadMessage()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return nil
		}
		for _, event := range cdpEventsFromMessage(message) {
			if err := emit(event); err != nil {
				return err
			}
		}
	}
}

// cdpEventsFromMessage projects one CDP protocol message into zero or more
// observations. An unrecognized method or a command result yields nothing.
func cdpEventsFromMessage(message []byte) []CDPObservation {
	var envelope struct {
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(message, &envelope); err != nil || envelope.Method == "" {
		return nil
	}
	switch envelope.Method {
	case "Runtime.consoleAPICalled":
		var params struct {
			Type string `json:"type"`
			Args []struct {
				Type        string          `json:"type"`
				Value       json.RawMessage `json:"value"`
				Description string          `json:"description"`
			} `json:"args"`
		}
		if err := json.Unmarshal(envelope.Params, &params); err != nil {
			return nil
		}
		values := make([]string, 0, len(params.Args))
		for _, arg := range params.Args {
			switch {
			case len(arg.Value) > 0 && string(arg.Value) != "null" && arg.Value[0] == '"':
				var s string
				if json.Unmarshal(arg.Value, &s) == nil {
					values = append(values, s)
					continue
				}
				values = append(values, string(arg.Value))
			case arg.Description != "":
				values = append(values, arg.Description)
			case len(arg.Value) > 0:
				values = append(values, string(arg.Value))
			}
		}
		return []CDPObservation{cdpObservation("console", cdpConsole, map[string]any{"type": params.Type, "values": values})}
	case "Runtime.exceptionThrown":
		var params struct {
			ExceptionDetails struct {
				Text string `json:"text"`
				URL  string `json:"url"`
			} `json:"exceptionDetails"`
		}
		if err := json.Unmarshal(envelope.Params, &params); err != nil {
			return nil
		}
		return []CDPObservation{cdpObservation("console", cdpException, map[string]any{"text": params.ExceptionDetails.Text, "url": params.ExceptionDetails.URL})}
	case "Log.entryAdded":
		var params struct {
			Entry struct {
				Level string `json:"level"`
				Text  string `json:"text"`
				URL   string `json:"url"`
			} `json:"entry"`
		}
		if err := json.Unmarshal(envelope.Params, &params); err != nil {
			return nil
		}
		return []CDPObservation{cdpObservation("console", cdpLog, map[string]any{"level": params.Entry.Level, "text": params.Entry.Text, "url": params.Entry.URL})}
	case "Network.requestWillBeSent":
		var params struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			Request   struct {
				Method string `json:"method"`
				URL    string `json:"url"`
			} `json:"request"`
		}
		if err := json.Unmarshal(envelope.Params, &params); err != nil {
			return nil
		}
		return []CDPObservation{cdpObservation("network", cdpRequest, map[string]any{"request_id": params.RequestID, "method": params.Request.Method, "url": params.Request.URL, "resource_type": params.Type})}
	case "Network.responseReceived":
		var params struct {
			RequestID string `json:"requestId"`
			Response  struct {
				Status   int    `json:"status"`
				URL      string `json:"url"`
				MimeType string `json:"mimeType"`
			} `json:"response"`
		}
		if err := json.Unmarshal(envelope.Params, &params); err != nil {
			return nil
		}
		return []CDPObservation{cdpObservation("network", cdpResponse, map[string]any{"request_id": params.RequestID, "status": params.Response.Status, "url": params.Response.URL, "mime_type": params.Response.MimeType})}
	case "Network.loadingFailed":
		var params struct {
			RequestID string `json:"requestId"`
			ErrorText string `json:"errorText"`
			Type      string `json:"type"`
		}
		if err := json.Unmarshal(envelope.Params, &params); err != nil {
			return nil
		}
		return []CDPObservation{cdpObservation("network", cdpFailure, map[string]any{"request_id": params.RequestID, "error_text": params.ErrorText, "resource_type": params.Type})}
	}
	return nil
}

func cdpObservation(modality, kind string, data map[string]any) CDPObservation {
	encoded, _ := json.Marshal(data)
	return CDPObservation{Modality: modality, Kind: kind, Data: encoded}
}
