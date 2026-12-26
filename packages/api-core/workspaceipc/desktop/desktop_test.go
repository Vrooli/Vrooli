package desktop

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestDesktopPairIsolation(t *testing.T) {
	const provider, caller = "agent-manager", "web-console"
	link := Link{Provider: provider, Caller: caller, Channel: Browser}
	pair := func() (string, string) {
		s, c, err := link.Pair()
		if err != nil {
			t.Fatal(err)
		}
		return s, c
	}
	_, old := pair()
	server, client := pair()
	var calls atomic.Int32
	stop, err := link.Serve(t.Context(), server, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	request := func(record string) error {
		transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return link.Dial(ctx, record)
		}}
		c := http.Client{Transport: transport, Timeout: 3 * time.Second}
		resp, err := c.Get(BaseURL)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode != http.StatusNoContent {
				t.Errorf("status %d", resp.StatusCode)
			}
		}
		return err
	}
	var current, previous desktopRecord
	if json.Unmarshal([]byte(client), &current) != nil || json.Unmarshal([]byte(old), &previous) != nil {
		t.Fatal("invalid launch records")
	}
	previous.Port = current.Port
	wrongServer := current
	wrongServer.Peer = previous.Peer
	wrongClient := previous
	wrongClient.Peer = current.Peer
	for name, r := range map[string]desktopRecord{"restart": previous, "server": wrongServer, "client": wrongClient} {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if request(string(b)) == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if request(server) == nil {
		t.Error("server record used as caller")
	}
	for _, wrong := range []Link{{provider, "other", Browser}, {caller, provider, Browser}, {provider, caller, Workspace}} {
		if _, err := wrong.Dial(t.Context(), client); err == nil {
			t.Error("wrong authority accepted")
		}
	}
	if err := request(client); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("handler called %d times", calls.Load())
	}
}
