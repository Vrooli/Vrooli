package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/keycatalog"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestAgentConnectChecksBeforeHandoff(t *testing.T) {
	prevAgent, prevRead := agentConnect, readSetupConnections
	t.Cleanup(func() { agentConnect, readSetupConnections = prevAgent, prevRead })
	agentConnect = func() bool { return true }
	calls := 0
	readSetupConnections = func(_ context.Context, id, assertion string) ([]*pb.Connection, error) {
		calls++
		if id != "firecrawl" || assertion != "" {
			t.Fatal("unexpected assertion or filter")
		}
		return []*pb.Connection{{Id: "private-id", ConnectorId: id, Freshness: "fresh", Status: pb.ConnectionStatus_CONNECTION_STATUS_CONNECTED, ProviderCheckedAt: time.Now().UTC().Format(time.RFC3339), ReasonCode: "provider_accepted"}}, nil
	}
	t.Setenv("PATH", t.TempDir())
	for _, args := range [][]string{{"firecrawl"}, {"firecrawl", "--wait", "1s"}} {
		var out bytes.Buffer
		if err := connectProvider(t.Context(), args, "owner", nil, &out); err != nil || !strings.Contains(out.String(), "provider accepted") || strings.Contains(out.String(), "private-id") {
			t.Fatal(err, out.String())
		}
	}
	for _, args := range [][]string{{"firecrawl", "--wait", "0s"}, {"firecrawl", "--wait", "1h"}, {"firecrawl", "--wait", "10s", "--credential-stdin"}} {
		if connectProvider(t.Context(), args, "", nil, &bytes.Buffer{}) == nil {
			t.Fatal(args)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestSetupWaitTracksStorageAndProviderSeparately(t *testing.T) {
	c, _ := keycatalog.Lookup("firecrawl")
	calls := 0
	var out bytes.Buffer
	read := func(context.Context, string, string) ([]*pb.Connection, error) {
		calls++
		row := &pb.Connection{Id: "id", ConnectorId: c.ID, Freshness: "fresh", Status: pb.ConnectionStatus_CONNECTION_STATUS_CONNECTED, ReasonCode: "provider_accepted", ProviderCheckedAt: time.Now().UTC().Format(time.RFC3339)}
		switch calls {
		case 1:
			return nil, nil
		case 2:
			row.Freshness = "stale"
		case 3:
			row.ReasonCode = "provider_rejected"
		case 4:
			row.ProviderCheckedAt = "not-a-time"
		case 5:
			row.ProviderCheckedAt = time.Now().Add(-25 * time.Hour).Format(time.RFC3339)
		}
		return []*pb.Connection{row}, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := waitForSetup(ctx, c, "", &out, time.Millisecond, read); err != nil || calls != 6 {
		t.Fatal(calls, err)
	}
	denied := func(context.Context, string, string) ([]*pb.Connection, error) {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("private"))
	}
	if err := waitForSetup(ctx, c, "", &out, time.Second, denied); err == nil || strings.Contains(err.Error(), "private") || !strings.Contains(err.Error(), "integration-connections-reading") {
		t.Fatal(err)
	}
	cancel()
	if err := waitForSetup(ctx, c, "", &out, time.Second, read); !errors.Is(err, context.Canceled) || calls != 6 {
		t.Fatal(err)
	}
}
