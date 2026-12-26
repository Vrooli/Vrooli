package control

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/vrooli/api-core/bridgemedia"
	sessionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/session"
	"github.com/vrooli/vrooli/scenarios/device-control/mediabundle"
	"google.golang.org/protobuf/proto"
)

func TestBridgeMediaStreamOpensBoundSessionAndSendsTypedOpen(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	tokenPath := filepath.Join(t.TempDir(), "owner.token")
	if err := os.WriteFile(tokenPath, []byte("test-owner-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var bundle bytes.Buffer
	if err := mediabundle.WriteRecord(&bundle, mediabundle.Bundle{
		SessionID: "wire-1", Mode: mediabundle.ModeFrames, Status: mediabundle.StatusFrames, NextSeq: 1,
		Frames: []mediabundle.Frame{{Seq: 1, Width: 2, Height: 2, MediaType: "image/png", CapturedAt: time.Now().UTC(), Bytes: []byte("png")}},
	}); err != nil {
		t.Fatal(err)
	}
	configCh := make(chan bridgemedia.Open, 1)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("node") != "node-1" || query.Get("surface_owner") != "device-control" ||
			query.Get("surface_id") != "device-1" || query.Get("transport") != "device-media" ||
			query.Get("lease_id") != "lease-1" || query.Get("lease_epoch") != "1" ||
			query.Get("policy_revision") != "device-media-v1" {
			t.Errorf("session query = %v", query)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-owner-token" || r.Header.Get("X-Bridge-Owner-Reauth") != "test-owner-token" {
			t.Errorf("authorization headers = %v", r.Header)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		open, _ := proto.Marshal(&sessionv1.Frame{Payload: &sessionv1.Frame_Open{Open: &sessionv1.Open{SessionId: "wire-session"}}})
		_ = conn.WriteMessage(websocket.BinaryMessage, open)
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var frame sessionv1.Frame
		if err := proto.Unmarshal(raw, &frame); err != nil {
			return
		}
		data := frame.GetData()
		if data == nil || data.GetCommandId() == "" {
			t.Errorf("open data frame = %+v", frame)
			return
		}
		var config bridgemedia.Open
		if err := json.Unmarshal(data.GetData(), &config); err != nil {
			t.Errorf("open config decode: %v", err)
			return
		}
		configCh <- config
		encoded, _ := proto.Marshal(&sessionv1.Frame{Payload: &sessionv1.Frame_Data{Data: &sessionv1.Data{Sequence: 0, Data: bundle.Bytes()}}})
		_ = conn.WriteMessage(websocket.BinaryMessage, encoded)
		for {
			if _, _, readErr := conn.ReadMessage(); readErr != nil {
				return
			}
		}
	}))
	defer server.Close()

	stream := NewBridgeMediaStream(http.DefaultClient, func(context.Context, string) (string, error) { return server.URL, nil }, BridgeCredentialConfig{OwnerTokenFile: tokenPath})
	conn, err := stream.Open(context.Background(), RemoteMediaStreamRequest{
		NodeID: "node-1", DeviceID: "device-1", DeviceIdentity: "SERIAL1234", Actor: "viewer@node",
		LeaseID: "lease-1", LeaseToken: "lease-token", Mode: mediabundle.ModeFrames,
	})
	if err != nil {
		t.Fatalf("open bridge media stream: %v", err)
	}
	defer conn.Close()
	select {
	case config := <-configCh:
		if config.DeviceID != "SERIAL1234" || config.Actor != "viewer@node" || config.LeaseToken != "lease-token" || config.Mode != "frames" {
			t.Fatalf("media open config = %+v", config)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not receive typed media open")
	}
	got, err := mediabundle.ReadRecord(conn)
	if err != nil || got.SessionID != "wire-1" || len(got.Frames) != 1 || string(got.Frames[0].Bytes) != "png" {
		t.Fatalf("streamed bundle = %+v, %v", got, err)
	}
	// The successful typed open plus record round-trip above is the wire proof.
}
