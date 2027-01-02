package mdns

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"
	"time"
)

func TestDiagnoseIsActionableForBlockedMulticast(t *testing.T) {
	if got := Diagnose(nil); got.Code != "" || got.NextAction != "" {
		t.Fatalf("nil diagnostic = %+v", got)
	}
	iface := &net.Interface{Name: "fixture0", Flags: net.FlagUp | net.FlagRunning | net.FlagMulticast}
	browser := &Browser{Window: 5 * time.Millisecond, Interfaces: []*net.Interface{iface}, Listen: func(*net.Interface) (packetConn, error) {
		return nil, &os.PathError{Op: "listen", Path: "udp4", Err: os.ErrPermission}
	}}
	_, err := browser.Browse(context.Background(), "_googlecast._tcp")
	if err == nil {
		t.Fatal("expected a blocked browse error")
	}
	got := Diagnose(err)
	if got.Code == "" || got.Reason == "" || got.NextAction == "" {
		t.Fatalf("permission diagnostic incomplete: %+v", got)
	}
	generic := Diagnose(errors.New("network route unavailable"))
	if generic.Code != "multicast_unavailable" || generic.NextAction == "" {
		t.Fatalf("generic diagnostic = %+v", generic)
	}
	noInterface := Diagnose(errNoUsableInterfaceSentinel)
	if noInterface.Code != "no_multicast_interface" || noInterface.NextAction == "" {
		t.Fatalf("no-interface diagnostic = %+v", noInterface)
	}
}
