package desktoplink

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	presence "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence/presence_v1connect"
	"vrooli-bridge/internal/machines"
	"vrooli-bridge/internal/nodeauth"
	"vrooli-bridge/internal/registry"
)

func TestDesktopLinkBindsApprovedLogin(t *testing.T) {
	e := registry.Enrollment{MachineID: "mac", NodeID: "node", Generation: 6}
	m := machines.Machine{ID: e.MachineID, Lifecycle: machines.LifecycleActive, EnrollmentGeneration: 6, Lineage: []machines.NodeLineage{{NodeID: e.NodeID, Current: true, EnrollmentGeneration: 6}}, Locators: []machines.Locator{{Kind: "hostname", Value: "mac.local"}}}
	n := registry.Node{ID: e.NodeID, OS: "darwin", EnrollmentGeneration: 6}
	trust := machines.TrustRecord{MachineID: e.MachineID, SSHUser: "owner", ClientKeyRef: "ssh-key://mac", ClientKeyFingerprint: "client", HostKeyFingerprint: "host", HostKeyState: machines.HostKeyVerified, ConnectionState: machines.ConnectionTrusted}
	correct, err := peer(e, m, n, trust, viaDesktop)
	if err != nil || correct.User != "owner" {
		t.Fatalf("verified machine refused: %v", err)
	}
	changed := trust
	changed.SSHUser = "someone-else"
	other, err := peer(e, m, n, changed, viaDesktop)
	if err != nil || identity(other) == identity(correct) {
		t.Fatal("a new user inherited the prior link")
	}
	changed.SSHUser = "root"
	if _, err := peer(e, m, n, changed, viaDesktop); err == nil {
		t.Fatal("system login accepted")
	}
	m.Lineage[0].EnrollmentGeneration++
	if _, err := peer(e, m, n, trust, viaDesktop); err == nil {
		t.Fatal("new pairing inherited existing authorization")
	}
	m.Lineage[0].EnrollmentGeneration--
	n.RevokedAt = time.Now()
	if _, err := peer(e, m, n, trust, viaDesktop); err == nil {
		t.Fatal("revoked node accepted")
	}
}
func TestDesktopLinkServesOnlyPairedNodeEndpoints(t *testing.T) {
	const path = presence.PresenceServiceReportHeartbeatProcedure
	for _, test := range []struct {
		path, node string
		ok         bool
	}{
		{presence.PresenceServiceReportScenarioResponseProcedure, "paired", true},
		{presence.PresenceServiceReportScenarioResponseProcedure, "other", false},
		{presence.PresenceServiceReportCompanionResponseProcedure, "paired", true},
		{presence.PresenceServiceReportInteractiveSignalResponseProcedure, "paired", true},
		{presence.PresenceServiceReportSessionFrameProcedure, "paired", true},
		{path, "paired", true}, {path, "other", false}, {"/health", "paired", false}, {"/api/v1/channel/events", "paired", false}, {path + "?admin=true", "paired", false},
	} {
		req := httptest.NewRequest("POST", test.path, nil)
		req.Header.Set(nodeauth.HeaderNode, test.node)
		if admitted(req, "paired") != test.ok {
			t.Fatalf("wrong admission for %s %s", test.path, test.node)
		}
	}
	// Real HTTP/2, including teardown of the held server when the link ends.
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	done := make(chan error, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			done <- err
			return
		}
		done <- serve(ctx, c, "paired", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ProtoMajor != 2 {
				t.Error("expected HTTP/2")
			}
			w.WriteHeader(204)
		}))
	}()
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	client := &http.Client{Transport: &http.Transport{Protocols: &p}, Timeout: 2 * time.Second}
	req, _ := http.NewRequestWithContext(ctx, "POST", "http://"+l.Addr().String()+path, nil)
	req.Header.Set(nodeauth.HeaderNode, "paired")
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 204 {
		t.Fatal(response.Status)
	}
	client.CloseIdleConnections()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("link server retained a closed session")
	}
}
