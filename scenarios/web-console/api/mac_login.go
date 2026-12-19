package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/platform-go/desktopowner"
)

const macLoginPath = "/api/v1/desktop-bridge/mac-login"

func privateEndpoint(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())
}

// The browser gets a one-use, short-lived selector by an explicit authorized
// POST. It stays out of WebSocket URLs, cookies, storage and activity logs.
func (p *bridgeControlProxy) macLogin(w http.ResponseWriter, r *http.Request) {
	if site := r.Header.Values("Sec-Fetch-Site"); len(site) > 1 || (len(site) == 1 && site[0] != "same-origin") || len(r.Header.Values("Origin")) != 1 || !desktopPrincipal(r, false) || !webSocketSameOrigin(r) || !privateEndpoint(r.Header.Get("Origin")) {
		http.Error(w, "a private operator connection is required", http.StatusForbidden)
		return
	}
	stream := r.URL.Path == macLoginPath+"/stream"
	var body []byte
	limit := 15 * time.Second
	if stream {
		protocols := websocket.Subprotocols(r)
		if r.Method != http.MethodGet || !websocket.IsWebSocketUpgrade(r) || len(protocols) != 2 || protocols[0] != "binary" || !strings.HasPrefix(protocols[1], "vrooli.") || len(protocols[1]) < 27 || len(protocols[1]) > 80 {
			http.Error(w, "invalid sign-in session", http.StatusBadRequest)
			return
		}
		body, _ = json.Marshal(map[string]string{"ticket": strings.TrimPrefix(protocols[1], "vrooli.")})
		limit = desktopowner.MacLoginLimit
	} else {
		var input struct {
			Node           string `json:"nodeId"`
			Confirmed      bool   `json:"confirmed,omitempty"`
			InspectFailure bool   `json:"inspectFailure,omitempty"`
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		d.DisallowUnknownFields()
		if r.Method != http.MethodPost || !desktopOperator(r, false) || d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || (input.InspectFailure && input.Confirmed) || input.Node == "" || len(input.Node) > 256 || strings.ContainsAny(input.Node, "/\\?# \t\n\r") {
			http.Error(w, "select a linked Mac", http.StatusBadRequest)
			return
		}
		body, _ = json.Marshal(input)
	}
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	if actor, _ := authn.RequireIndependentHuman(ctx); !actor.ExpiresAt.IsZero() {
		var expire context.CancelFunc
		ctx, expire = context.WithDeadline(ctx, actor.ExpiresAt)
		defer expire()
	}
	bridge, err := p.resolve(ctx)
	if err != nil || bridge == nil {
		http.Error(w, "Bridge unavailable", http.StatusServiceUnavailable)
		return
	}
	origin, err := bridge.ResolveURL(ctx)
	if err != nil || !privateEndpoint(origin) {
		http.Error(w, "Bridge unavailable", http.StatusServiceUnavailable)
		return
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(origin, "/")+desktopowner.MacLoginPath, bytes.NewReader(body))
	if err != nil {
		http.Error(w, "invalid Bridge endpoint", http.StatusBadGateway)
		return
	}
	request.Header.Set("Content-Type", "application/json")
	if stream {
		request.Header.Set("Connection", "Upgrade")
		request.Header.Set("Upgrade", desktopowner.MacLoginProtocol)
	}
	res, err := bridge.ConnectTransport(ctx, origin).Do(request)
	if err != nil {
		http.Error(w, "Bridge unavailable", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	if !stream && res.StatusCode == http.StatusOK && res.Header.Get("Content-Type") == "application/json" {
		w.Header().Set("Content-Type", "application/json")
		io.Copy(w, io.LimitReader(res.Body, 1024))
		return
	}
	link, ok := res.Body.(io.ReadWriteCloser)
	if !stream || res.StatusCode != http.StatusSwitchingProtocols || res.Header.Get("Upgrade") != desktopowner.MacLoginProtocol || !ok {
		http.Error(w, "Mac sign-in unavailable", http.StatusBadGateway)
		return
	}
	upgrader := websocket.Upgrader{CheckOrigin: webSocketSameOrigin, Subprotocols: []string{"binary"}, WriteBufferSize: 32 << 10}
	viewer, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer viewer.Close()
	unregister, ok := p.sockets.Register(viewer, cancel)
	if !ok {
		return
	}
	defer unregister()
	relayMacLogin(ctx, viewer, link)
}

// No desktop recorder, clipboard history or input telemetry participates.
func relayMacLogin(ctx context.Context, viewer *websocket.Conn, link io.ReadWriter) {
	done := make(chan struct{}, 2)
	viewer.SetReadLimit(64 << 10)
	go func() {
		defer func() { done <- struct{}{} }()
		for {
			kind, payload, err := viewer.NextReader()
			if err != nil || kind != websocket.BinaryMessage {
				return
			}
			if _, err = io.Copy(link, payload); err != nil {
				return
			}
		}
	}()
	go func() {
		defer func() { done <- struct{}{} }()
		frame := make([]byte, 32<<10)
		for {
			n, err := link.Read(frame)
			if n > 0 {
				viewer.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if viewer.WriteMessage(websocket.BinaryMessage, frame[:n]) != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-ctx.Done():
	case <-done:
	}
}
