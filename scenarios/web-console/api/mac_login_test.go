package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/platform-go/desktopowner"
)

func TestMacLoginOperator(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		data, _ := io.ReadAll(r.Body)
		if r.URL.Path != desktopowner.MacLoginPath || r.Header.Get("Authorization") != "Bearer test" || r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" || (string(data) != `{"nodeId":"mini","confirmed":true}` && string(data) != `{"nodeId":"mini","inspectFailure":true}`) {
			t.Error("unexpected request to Bridge")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "untrusted")
		io.WriteString(w, `{"state":"ready","ticket":"fixture"}`)
	}))
	defer upstream.Close()
	p := newBridgeControlProxy(func(context.Context) (*nodereach.Client, error) {
		return nodereach.New(nodereach.Config{BridgeURL: upstream.URL, Token: "test"}), nil
	})
	for _, mode := range []string{"agent", "read", "origin", "insecure", "query", "service", "injection", "mixed", "ok", "review"} {
		body := `{"nodeId":"mini","confirmed":true}`
		if mode == "mixed" {
			body = `{"nodeId":"mini","inspectFailure":true,"confirmed":true}`
		}
		if mode == "review" {
			body = `{"nodeId":"mini","inspectFailure":true}`
		}
		if mode == "injection" {
			body = `{"nodeId":"mini","ticket":"unexpected"}`
		}
		r := desktopHumanRequest(httptest.NewRequest("POST", "http://localhost:21233"+macLoginPath, strings.NewReader(body)))
		r.Header.Set("Cookie", "untrusted")
		r.Header.Set("Origin", "http://localhost:21233")
		switch mode {
		case "agent", "service", "read":
			actor, _ := identity.PrincipalFromContext(r.Context())
			switch mode {
			case "agent":
				actor.Kind = identity.ActorAgent
			case "service":
				actor.Kind = identity.ActorService
			case "read":
				actor.Scopes = []string{"web-console:read"}
			}
			r = r.WithContext(identity.WithPrincipal(r.Context(), actor))
		case "origin":
			r.Header.Set("Origin", "http://127.0.0.1:21233")
		case "insecure":
			r.Host = "example.com"
			r.Header.Set("Origin", "http://example.com")
		case "query":
			r.URL.RawQuery = "nodeId=override"
		}
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		if mode == "review" {
			if w.Code != 200 || calls.Load() != 2 {
				t.Fatal("review unavailable")
			}
		} else if mode == "ok" {
			if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Set-Cookie") != "" || calls.Load() != 1 {
				t.Fatalf("%s: %d", mode, w.Code)
			}
		} else if w.Code < 400 || calls.Load() != 0 {
			t.Fatalf("%s admitted", mode)
		}
	}
}

func TestMacLoginStream(t *testing.T) {
	ticket := rand.Text()
	stopped := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(stopped)
		b, _ := io.ReadAll(r.Body)
		if r.URL.RequestURI() != desktopowner.MacLoginPath || r.Header.Get("Upgrade") != desktopowner.MacLoginProtocol || r.Header.Get("Authorization") != "Bearer test" || string(b) != `{"ticket":"`+ticket+`"}` {
			t.Error("invalid attach")
			return
		}
		c, p, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(4 * time.Second))
		fmt.Fprintf(p, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: %s\r\nConnection: Upgrade\r\n\r\nRFB 003.889\n", desktopowner.MacLoginProtocol)
		p.Flush()
		b = make([]byte, 12)
		if _, err := io.ReadFull(p, b); err != nil || string(b) != "RFB 003.008\n" {
			t.Error("viewer did not answer")
			return
		}
		c.Write([]byte{1, 30})
		if _, err = p.ReadByte(); err != io.EOF {
			t.Errorf("socket did not close on quiesce: %v", err)
		}
	}))
	defer upstream.Close()
	p := newBridgeControlProxy(func(context.Context) (*nodereach.Client, error) {
		return nodereach.New(nodereach.Config{BridgeURL: upstream.URL, Token: "test"}), nil
	})
	p.sockets = newWebSocketQuiescer()
	router := mux.NewRouter()
	router.Use(localWorkspaceAccess("21233", "proof", "owner"))
	router.PathPrefix("/api/v1/desktop-bridge/").Handler(p)
	server := httptest.NewServer(router)
	defer server.Close()
	dial := websocket.Dialer{Subprotocols: []string{"binary", "vrooli." + ticket}, HandshakeTimeout: 4 * time.Second}
	headers := http.Header{"Origin": []string{"http://localhost:21233"}, "X-Forwarded-Host": []string{"localhost:21233"}}
	headers.Set(workspaceProof, "proof")
	c, res, err := dial.Dial("ws"+strings.TrimPrefix(server.URL, "http")+macLoginPath+"/stream", headers)
	if err != nil {
		if res != nil {
			t.Log(res.Status)
		}
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(4 * time.Second))
	kind, first, err := c.ReadMessage()
	if err != nil || kind != websocket.BinaryMessage || c.Subprotocol() != "binary" || string(first) != "RFB 003.889\n" {
		t.Fatalf("missing handshake: %v", err)
	}
	c.WriteMessage(websocket.BinaryMessage, []byte("RFB 003.008\n"))
	_, reply, err := c.ReadMessage()
	if err != nil || string(reply) != "\x01\x1e" {
		t.Fatal("unexpected method")
	}
	p.sockets.CloseAll()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("upstream still connected")
	}
}
