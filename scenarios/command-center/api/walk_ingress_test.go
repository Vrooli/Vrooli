//go:build linux || darwin

package main

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/localhttp"
	walkv1 "github.com/vrooli/vrooli/packages/proto/gen/go/command-center/v1/walk"
	walkconnect "github.com/vrooli/vrooli/packages/proto/gen/go/command-center/v1/walk/walk_v1connect"
)

func TestWalkUsesInstallationJournalOnlyFromPrivateIngress(t *testing.T) {
	t.Setenv("SOURCE_LEDGER_BASE_URL", "")
	local, _ := walkTestLedger(t)
	sharedLedger := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":"unauthenticated","message":"caller proof required"}`))
	}))
	defer sharedLedger.Close()

	_, handler := walkconnect.NewWalkServiceHandler(walkConnectService{
		installationLedger: local.ledger,
		resolveJournalBase: func() string { return sharedLedger.URL },
	})
	network := httptest.NewServer(handler)
	defer network.Close()
	namespace := "command-center-walk-" + rand.Text()
	listener, err := localhttp.Listen(namespace)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: handler}
	defer server.Close()
	go func() { _ = localhttp.Serve(server, listener) }()
	defer listener.Close()

	privateHTTP := &http.Client{Transport: localhttp.NewTransport(namespace, false), Timeout: time.Second}
	private := walkconnect.NewWalkServiceClient(privateHTTP, localhttp.BaseURL)
	shared := walkconnect.NewWalkServiceClient(network.Client(), network.URL)

	_, err = private.State(context.Background(), connect.NewRequest(&walkv1.StateRequest{}))
	if err != nil {
		t.Fatalf("private Walk could not read its installation journal: %v", err)
	}

	forged := connect.NewRequest(&walkv1.StateRequest{})
	forged.Header().Set("X-Vrooli-Local-HTTP-Role", "owner")
	if _, err := shared.State(context.Background(), forged); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("network Walk obtained installation authority: %v", err)
	}

	t.Setenv("SOURCE_LEDGER_BASE_URL", sharedLedger.URL)
	if _, err := private.State(context.Background(), connect.NewRequest(&walkv1.StateRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("private Walk ignored the explicit network ledger: %v", err)
	}
}
