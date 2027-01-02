package manageddns

import (
	"context"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	configv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config"
	configconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config/config_v1connect"
)

type dnsOwner struct {
	configconnect.UnimplementedConfigServiceHandler
}

func (dnsOwner) EnsureDNSRecord(_ context.Context, req *connect.Request[configv1.EnsureDNSRecordRequest]) (*connect.Response[configv1.EnsureDNSRecordResponse], error) {
	msg := req.Msg
	ack := &configv1.EnsureDNSRecordResponse{ProviderProfile: msg.ProviderProfile, Hostname: msg.Hostname, Type: msg.Type, Owner: msg.Owner, RecordId: "record", Created: true, DryRun: msg.DryRun}
	switch msg.Owner {
	case "wrong-host":
		ack.Hostname = "other.invalid"
	case "dry-only":
		ack.DryRun = true
	case "missing-record":
		ack.RecordId = ""
	}
	return connect.NewResponse(ack), nil
}

func TestManagedDNSEnsureRequiresExactRecordAcknowledgement(t *testing.T) {
	_, h := configconnect.NewConfigServiceHandler(dnsOwner{})
	server := httptest.NewServer(h)
	defer server.Close()
	discovered := New("")
	count := 0
	discovered.resolve = func(ctx context.Context) (string, error) {
		count++
		return server.URL, nil
	}
	for _, owner := range []string{"deployment", "wrong-host", "dry-only", "missing-record"} {
		id, created, err := discovered.Ensure(context.Background(), "cloudflare-default", "staging.example.invalid", "A", "192.0.2.17", owner, 300, true, false)
		if owner == "deployment" {
			if err != nil || id != "record" || !created {
				t.Fatalf("unexpected record %q %v %v", id, created, err)
			}
		} else if err == nil {
			t.Errorf("accepted invalid ack %q", owner)
		}
	}
	if count != 4 {
		t.Fatalf("owner discovery calls = %d", count)
	}
	if _, _, err := New(server.URL).Ensure(context.Background(), "cloudflare-default", "staging.example.invalid", "A", "192.0.2.17", "deployment", 300, true, false); err != nil {
		t.Fatal(err)
	}
}
