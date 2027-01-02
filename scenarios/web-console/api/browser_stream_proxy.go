package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"web-console/internal/errorcontract"

	"github.com/gorilla/websocket"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/surfaceactivity"
)

const browserStreamAttachLimit = 4096

var errBrowserStreamMessageNotAllowed = errors.New("browser stream message outside session allowlist")

type browserURLResolver func(context.Context) (string, error)

type browserStreamProxy struct {
	resolve  browserURLResolver
	receipts browserPaneReceiptResolver
	client   *http.Client
	dialer   *websocket.Dialer
	upgrader websocket.Upgrader
}

type browserStreamAttach struct {
	ReleaseControl bool   `json:"release_control,omitempty"`
	Type           string `json:"type"`
	Role           string `json:"role"`
	PaneHandle     string `json:"pane_handle"`
}

func newBrowserStreamProxy(resolve browserURLResolver, receipts ...browserPaneReceiptResolver) *browserStreamProxy {
	var receiptResolver browserPaneReceiptResolver
	if len(receipts) > 0 {
		receiptResolver = receipts[0]
	}
	return &browserStreamProxy{
		resolve: resolve, receipts: receiptResolver,
		client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		dialer: &websocket.Dialer{HandshakeTimeout: 10 * time.Second},
		upgrader: websocket.Upgrader{ReadBufferSize: 16 * 1024, WriteBufferSize: 16 * 1024, CheckOrigin: func(r *http.Request) bool {
			return r.Header.Get("Origin") != "" && webSocketSameOrigin(r)
		}},
	}
}

func webSocketSameOrigin(r *http.Request) bool {
	origin, err := url.Parse(strings.TrimSpace(r.Header.Get("Origin")))
	if err != nil || origin.User != nil || origin.Host == "" || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" {
		return false
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	authority := strings.TrimSpace(r.Host)
	peer := strings.TrimSpace(r.RemoteAddr)
	if host, _, splitErr := net.SplitHostPort(peer); splitErr == nil {
		peer = host
	} else {
		peer = strings.Trim(peer, "[]")
	}
	if ip := net.ParseIP(peer); ip != nil && ip.IsLoopback() {
		if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); forwarded != "" && !strings.ContainsAny(forwarded, ",/\\") {
			authority = forwarded
		}
		if strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
	}
	return (origin.Scheme == "http" || origin.Scheme == "https") && strings.EqualFold(origin.Scheme, scheme) && strings.EqualFold(origin.Host, authority)
}

func (p *browserStreamProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeBrowserStreamHTTPFailure(w, r, "method_not_allowed", "Browser streams require a GET request", false, nil)
		return
	}
	if p == nil || p.resolve == nil {
		writeBrowserStreamHTTPFailure(w, r, "dependency_unavailable", "Browser stream is unavailable", true, errors.New("browser session owner resolver is unavailable"))
		return
	}
	if !webSocketSameOrigin(r) {
		writeBrowserStreamHTTPFailure(w, r, "permission_denied", "A same-origin browser stream request is required", false, errors.New("browser stream origin validation failed"))
		return
	}
	// Keep the opaque selector out of the WebSocket URL. URLs commonly reach
	// access logs and browser diagnostics; the first same-origin frame is not
	// persisted in browser history and remains owner-checked below.
	sessionID := ""
	base, err := p.resolve(r.Context())
	if err != nil {
		writeBrowserStreamHTTPFailure(w, r, "dependency_unavailable", "Browser session owner is unavailable", true, err)
		return
	}
	baseURL, err := discovery.ParseHTTPOrigin(base)
	if err != nil {
		writeBrowserStreamHTTPFailure(w, r, "dependency_unavailable", "Browser session owner is unavailable", true, errors.New("browser session owner returned an invalid base URL"))
		return
	}
	upgrader := p.upgrader
	upgrader.Error = func(w http.ResponseWriter, r *http.Request, status int, cause error) {
		code := "invalid_argument"
		message := "The browser stream handshake is invalid"
		if status == http.StatusForbidden {
			code = "permission_denied"
			message = "A same-origin browser stream request is required"
		} else if status >= http.StatusInternalServerError {
			code = "internal_error"
			message = "Browser stream could not be started"
		}
		writeBrowserStreamHTTPFailure(w, r, code, message, false, cause)
	}
	downstream, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer downstream.Close()
	downstream.SetReadLimit(browserStreamAttachLimit)
	messageType, payload, err := downstream.ReadMessage()
	if err != nil {
		if isBrowserStreamDisconnect(err) {
			return
		}
		writeBrowserProxyError(r, downstream, "attach_required", "dependency_unavailable")
		logBrowserStreamFailure(r, "dependency_unavailable", err)
		return
	}
	if messageType != websocket.TextMessage {
		err := errors.New("browser stream attach message must be text")
		writeBrowserProxyError(r, downstream, "attach_required", "invalid_argument")
		logBrowserStreamFailure(r, "invalid_argument", err)
		return
	}
	var attach browserStreamAttach
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&attach); err != nil || attach.Type != "attach" || (attach.Role != "observe" && attach.Role != "control") || !validBrowserPaneHandle(attach.PaneHandle) || (attach.ReleaseControl && attach.Role != "observe") {
		writeBrowserProxyError(r, downstream, "attach_invalid", "invalid_argument")
		if err == nil {
			err = errors.New("browser stream attach message is invalid")
		}
		logBrowserStreamFailure(r, "invalid_argument", err)
		return
	}
	if decoder.Decode(new(any)) != io.EOF {
		writeBrowserProxyError(r, downstream, "attach_invalid", "invalid_argument")
		logBrowserStreamFailure(r, "invalid_argument", errors.New("browser stream attach message contains trailing data"))
		return
	}
	if p.receipts == nil {
		writeBrowserProxyError(r, downstream, "owner_denied", "permission_denied")
		logBrowserStreamFailure(r, "permission_denied", errors.New("browser pane receipt resolver is unavailable"))
		return
	}
	sessionID = attach.PaneHandle
	grant, err := p.receipts.IssueHandle(r.Context(), sessionID, attach.Role, attach.ReleaseControl)
	if err != nil {
		// No yield receipt was delivered. The viewer must not attempt to
		// return control it never acquired. Later failures still need cleanup.
		reason := "owner_denied"
		if attach.Role == "control" {
			reason = "control_not_issued"
		}
		writeBrowserProxyError(r, downstream, reason, "permission_denied")
		logBrowserStreamFailure(r, "permission_denied", err)
		return
	}
	ownerSessionID := grant.SessionID
	ownerCookie, err := p.issueOwnerCookie(r.Context(), baseURL, ownerSessionID, grant.Receipt, attach.Role)
	if err != nil {
		writeBrowserProxyError(r, downstream, "owner_denied", "permission_denied")
		logBrowserStreamFailure(r, "permission_denied", err)
		return
	}
	streamURL := *baseURL
	if streamURL.Scheme == "https" {
		streamURL.Scheme = "wss"
	} else {
		streamURL.Scheme = "ws"
	}
	streamURL.Path = strings.TrimRight(streamURL.Path, "/") + "/ws/sessions/" + url.PathEscape(ownerSessionID)
	streamURL.RawQuery = ""
	upstream, response, err := p.dialer.DialContext(r.Context(), streamURL.String(), http.Header{"Cookie": []string{ownerCookie}})
	if err != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		writeBrowserProxyError(r, downstream, "owner_stream_unavailable", "dependency_unavailable")
		logBrowserStreamFailure(r, "dependency_unavailable", err)
		return
	}
	defer upstream.Close()
	downstream.SetReadLimit(1 << 20)
	upstream.SetReadLimit(9 << 20)
	proxyBrowserWebSockets(r, downstream, upstream, ownerSessionID, sessionID)
}

func writeBrowserStreamHTTPFailure(w http.ResponseWriter, r *http.Request, code, message string, retry bool, cause error) {
	errorcontract.WriteRequestFailure(w, r, "browser.stream", code, message, retry, nil, cause)
}

func logBrowserStreamFailure(r *http.Request, code string, cause error) {
	logCatalogFailure(getRequestID(r), "browser.stream", code, apihttp.FailureTransportWebSocket, http.StatusSwitchingProtocols, code == "dependency_unavailable", cause)
}

func validBrowserPaneHandle(value string) bool {
	if len(value) != 48 {
		return false
	}
	for _, r := range value {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func validBrowserSessionSelector(value string) bool {
	if value == "" || len(value) > 160 || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func (p *browserStreamProxy) issueOwnerCookie(ctx context.Context, base *url.URL, sessionID, receipt, role string) (string, error) {
	if !validBrowserSessionSelector(sessionID) || receipt == "" {
		return "", errors.New("invalid browser session grant")
	}
	requestURL := *base
	requestURL.Path = strings.TrimRight(requestURL.Path, "/") + "/api/v1/browser/sessions/" + url.PathEscape(sessionID) + "/stream-cookie"
	body, err := json.Marshal(map[string]string{"receipt": receipt, "role": role})
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL.String(), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	// This is a server exchange authenticated by the scoped receipt. A
	// synthetic Origin would incorrectly subject it to the Device Control UI allowlist.
	response, err := p.client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("owner refused stream cookie: %s", response.Status)
	}
	if _, err := io.Copy(io.Discard, io.LimitReader(response.Body, 16*1024)); err != nil {
		return "", err
	}
	wantName, wantPath := "bas_ws_"+sessionID, "/ws/sessions/"+sessionID
	for _, cookie := range response.Cookies() {
		secureRequired := base.Scheme == "https"
		if cookie.Name == wantName && cookie.Value != "" && cookie.Path == wantPath && cookie.HttpOnly && cookie.SameSite == http.SameSiteStrictMode && (!secureRequired || cookie.Secure) {
			return cookie.Name + "=" + cookie.Value, nil
		}
	}
	return "", errors.New("owner did not issue the expected path-scoped stream cookie")
}

func writeBrowserProxyError(r *http.Request, conn *websocket.Conn, reason, code string) {
	definition, ok := errorcontract.Lookup(code)
	if !ok {
		code = "internal_error"
		definition, _ = errorcontract.Lookup(code)
	}
	// Error-frame delivery is best effort. The caller logs the primary failure
	// once, avoiding a second, misleading internal_error record.
	_ = conn.WriteJSON(map[string]any{
		"type": "browser_stream_error", "reason": reason, "code": code,
		"category": definition.Category, "recovery": definition.Recovery,
		"retry": code == "dependency_unavailable", "request_id": getRequestID(r),
	})
	closeCode := websocket.ClosePolicyViolation
	if code == "dependency_unavailable" || code == "internal_error" {
		closeCode = websocket.CloseInternalServerErr
	}
	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(closeCode, reason), time.Now().Add(time.Second))
}

func isBrowserStreamDisconnect(err error) bool {
	return errors.Is(err, io.EOF) || websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway, websocket.CloseNoStatusReceived)
}

func proxyBrowserWebSockets(r *http.Request, downstream, upstream *websocket.Conn, sessionID, paneHandle string) {
	results := make(chan error, 2)
	copyMessages := func(destination, source *websocket.Conn, inbound bool) {
		for {
			messageType, payload, err := source.ReadMessage()
			if err != nil {
				results <- err
				return
			}
			if inbound {
				mapped, mapErr := rewriteBrowserHubSessionID(messageType, payload, paneHandle, sessionID)
				if mapErr != nil || messageType != websocket.TextMessage || !allowedBrowserHubInput(mapped, sessionID) {
					writeBrowserProxyError(r, downstream, "message_not_allowed", "permission_denied")
					results <- errBrowserStreamMessageNotAllowed
					return
				}
				payload = mapped
			} else {
				if messageType == websocket.BinaryMessage {
					payload, err = sanitizeBrowserBinaryFrame(payload, sessionID, paneHandle)
					if err != nil {
						continue
					}
				} else {
					if !allowedBrowserHubOutput(messageType, payload, sessionID) {
						continue
					}
					payload, err = rewriteBrowserHubSessionID(messageType, payload, sessionID, paneHandle)
					if err != nil {
						continue
					}
				}
			}
			_ = destination.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := destination.WriteMessage(messageType, payload); err != nil {
				results <- err
				return
			}
		}
	}
	go copyMessages(upstream, downstream, true)
	go copyMessages(downstream, upstream, false)
	if err := <-results; err != nil {
		switch {
		case errors.Is(err, errBrowserStreamMessageNotAllowed):
			logBrowserStreamFailure(r, "permission_denied", err)
		case !isBrowserStreamDisconnect(err):
			logBrowserStreamFailure(r, "dependency_unavailable", err)
		}
	}
	_ = downstream.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	_ = upstream.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
}

func rewriteBrowserHubSessionID(messageType int, payload []byte, from, to string) ([]byte, error) {
	if messageType != websocket.TextMessage {
		return payload, nil
	}
	var message map[string]json.RawMessage
	if err := json.Unmarshal(payload, &message); err != nil {
		return nil, err
	}
	raw, ok := message["session_id"]
	if !ok {
		return nil, errors.New("session id missing")
	}
	var selected string
	if json.Unmarshal(raw, &selected) != nil || selected != from {
		return nil, errors.New("session id mismatch")
	}
	if raw := message["activity"]; raw != nil {
		event, ok := surfaceactivity.Decode(raw)
		if !ok {
			return nil, errBrowserStreamMessageNotAllowed
		}
		message["activity"], _ = json.Marshal(event)
	}
	value, _ := json.Marshal(to)
	message["session_id"] = value
	return json.Marshal(message)
}

func allowedBrowserHubInput(payload []byte, sessionID string) bool {
	var message map[string]json.RawMessage
	if err := json.Unmarshal(payload, &message); err != nil {
		return false
	}
	var messageType string
	if json.Unmarshal(message["type"], &messageType) != nil {
		return false
	}
	switch messageType {
	case "subscribe_recording":
		var selected string
		if json.Unmarshal(message["session_id"], &selected) != nil || selected != sessionID || len(message) < 2 || len(message) > 3 {
			return false
		}
		if rawFrames, exists := message["frames"]; exists {
			var frames bool
			if json.Unmarshal(rawFrames, &frames) != nil {
				return false
			}
		}
		return len(message) == 2 && message["type"] != nil && message["session_id"] != nil || len(message) == 3 && message["type"] != nil && message["session_id"] != nil && message["frames"] != nil
	case "unsubscribe_recording":
		return len(message) == 1 && message["type"] != nil
	case "recording_input":
		var selected string
		return json.Unmarshal(message["session_id"], &selected) == nil && selected == sessionID && len(message) == 3 && message["input"] != nil
	default:
		return false
	}
}

func allowedBrowserHubOutput(messageType int, payload []byte, sessionID string) bool {
	if messageType == websocket.BinaryMessage {
		_, err := sanitizeBrowserBinaryFrame(payload, sessionID, sessionID)
		return err == nil
	}
	if messageType != websocket.TextMessage || len(payload) > 8<<20 {
		return false
	}
	var message struct {
		Type      string `json:"type"`
		SessionID string `json:"session_id"`
		Data      string `json:"data"`
		MediaType string `json:"media_type"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
	}
	if json.Unmarshal(payload, &message) != nil || message.SessionID != sessionID {
		return false
	}
	switch message.Type {
	case "agent_activity":
		var fields map[string]json.RawMessage
		if len(payload) > 1024 || json.Unmarshal(payload, &fields) != nil || len(fields) != 3 ||
			fields["type"] == nil || fields["session_id"] == nil {
			return false
		}
		_, ok := surfaceactivity.Decode(fields["activity"])
		return ok
	case "recording_subscribed", "recording_input_applied":
		return true
	case "recording_input_rejected":
		var fields map[string]json.RawMessage
		var code, inputID string
		if json.Unmarshal(payload, &fields) != nil || json.Unmarshal(fields["code"], &code) != nil || (code != "INPUT_SOURCE_CHANGED" && code != "TAB_INPUT_UNAVAILABLE" && code != "EXTENSION_UNAVAILABLE") {
			return false
		}
		if rawID, ok := fields["input_id"]; ok {
			return len(fields) == 4 && json.Unmarshal(rawID, &inputID) == nil && len(inputID) > 0 && len(inputID) <= 128
		}
		return len(fields) == 3
	case "session_access_revoked", "tab_preview_private":
		var fields map[string]json.RawMessage
		return json.Unmarshal(payload, &fields) == nil && len(fields) == 2 && fields["type"] != nil && fields["session_id"] != nil && message.SessionID == sessionID
	case "session_frame":
		return message.Data != "" && len(message.Data) <= 8<<20 && (message.MediaType == "image/jpeg" || message.MediaType == "image/png" || message.MediaType == "image/webp") && message.Width > 0 && message.Height > 0
	default:
		return false
	}
}

// sanitizeBrowserBinaryFrame verifies Device Control's source-bearing JPEG envelope and
// removes page URL/title/page ID metadata before bytes enter browser state.
func sanitizeBrowserBinaryFrame(payload []byte, sessionID, paneHandle string) ([]byte, error) {
	if len(payload) < 4 || len(payload) > 8<<20 {
		return nil, errors.New("binary frame size is outside the bounded envelope")
	}
	headerLength := int(binary.BigEndian.Uint32(payload[:4]))
	if headerLength <= 0 || headerLength > 16<<10 || 4+headerLength+2 > len(payload) {
		return nil, errors.New("binary frame header is invalid")
	}
	var header struct {
		Version        int     `json:"version"`
		SessionID      string  `json:"session_id"`
		CapturedAt     string  `json:"captured_at"`
		ViewportWidth  *int    `json:"viewport_width,omitempty"`
		ViewportHeight *int    `json:"viewport_height,omitempty"`
		InputSource    *string `json:"input_source,omitempty"`
		PageOrigin     string  `json:"page_origin,omitempty"`
	}
	if err := json.Unmarshal(payload[4:4+headerLength], &header); err != nil || header.Version != 1 || header.SessionID != sessionID {
		return nil, errors.New("binary frame does not belong to the selected session")
	}
	if header.InputSource != nil && (len(*header.InputSource) != 32 || strings.Trim(*header.InputSource, "0123456789abcdef") != "") {
		return nil, errors.New("binary frame input source is invalid")
	}
	// Keep full URLs, paths, credentials and query parameters out of preview metadata.
	if header.PageOrigin != "" {
		origin, err := url.Parse(header.PageOrigin)
		if err != nil || (origin.Scheme != "https" && origin.Scheme != "http") || origin.Hostname() == "" || origin.User != nil || header.PageOrigin != origin.Scheme+"://"+origin.Host {
			return nil, errors.New("invalid browser preview origin")
		}
	}
	const maxViewportSide = 16_384
	if (header.ViewportWidth == nil) != (header.ViewportHeight == nil) ||
		(header.ViewportWidth != nil && (*header.ViewportWidth <= 0 || *header.ViewportWidth > maxViewportSide || *header.ViewportHeight <= 0 || *header.ViewportHeight > maxViewportSide)) {
		return nil, errors.New("binary frame viewport is invalid")
	}
	jpeg := payload[4+headerLength:]
	if jpeg[0] != 0xff || jpeg[1] != 0xd8 {
		return nil, errors.New("binary frame is not a JPEG image")
	}
	header.SessionID = paneHandle
	safeHeader, err := json.Marshal(header)
	if err != nil || len(safeHeader) > 16<<10 {
		return nil, errors.New("binary frame safe header could not be encoded")
	}
	// ReadMessage transfers ownership. Align the safe header against the JPEG
	// and omit the discarded prefix from the outgoing WebSocket message.
	if offset := headerLength - len(safeHeader); offset >= 0 {
		result := payload[offset:]
		binary.BigEndian.PutUint32(result, uint32(len(safeHeader)))
		copy(result[4:], safeHeader)
		return result, nil
	}
	result := make([]byte, 4+len(safeHeader)+len(jpeg))
	binary.BigEndian.PutUint32(result[:4], uint32(len(safeHeader)))
	copy(result[4:], safeHeader)
	copy(result[4+len(safeHeader):], jpeg)
	return result, nil
}
