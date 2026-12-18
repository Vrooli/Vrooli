package apihttp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestFixedWebSocketProxyRelaysBinaryFramesThroughConsumerOrigin(t *testing.T) {
	upgrader := websocket.Upgrader{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/internal/voice" || r.Header.Get("Cookie") != "" ||
			r.Header.Get("Authorization") != "" || r.Header.Get("Origin") != "" {
			t.Errorf("unexpected request metadata at upstream: %s", r.URL.RequestURI())
			http.Error(w, "unexpected relay metadata", http.StatusBadRequest)
			return
		}
		conn, err := upgrader.Upgrade(w, r, http.Header{"Set-Cookie": {"upstream=private"}})
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		kind, data, err := conn.ReadMessage()
		if err != nil {
			t.Error(err)
			return
		}
		if err := conn.WriteMessage(kind, data); err != nil {
			t.Error(err)
		}
	}))
	defer upstream.Close()

	consumer := httptest.NewServer(NewFixedWebSocketProxy(
		func() (string, error) { return upstream.URL, nil }, "/internal/voice", MatchesWebSocketOrigin,
	))
	defer consumer.Close()

	url := "ws" + strings.TrimPrefix(consumer.URL, "http") + "/voice?ignored=1"
	foreign := http.Header{"Origin": {"https://other.invalid"}}
	_, response, err := websocket.DefaultDialer.Dial(url, foreign)
	if err == nil || response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("expected cross-origin rejection, response=%v error=%v", response, err)
	}
	response.Body.Close()

	own := http.Header{
		"Origin": {consumer.URL}, "Authorization": {"fixture identity"}, "Cookie": {"consumer=fixture"},
	}
	conn, response, err := websocket.DefaultDialer.Dial(url, own)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if response.Header.Get("Set-Cookie") != "" {
		t.Fatal("upstream cookie left the relay")
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte{0x00, 0x42}); err != nil {
		t.Fatal(err)
	}
	kind, data, err := conn.ReadMessage()
	if err != nil || kind != websocket.BinaryMessage || string(data) != "\x00\x42" {
		t.Fatalf("relay changed frame: kind=%d frame=%x error=%v", kind, data, err)
	}
}
