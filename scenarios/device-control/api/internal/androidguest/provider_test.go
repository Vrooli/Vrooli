package androidguest

import (
	"context"
	"errors"
	"testing"

	"github.com/vrooli/platform-go/substrate"
)

type fakeSession struct {
	guest      substrate.Guest
	receiptErr error
	exitCode   int
	closed     bool
	exited     chan struct{}
}

func newFakeSession(guest substrate.Guest) *fakeSession {
	return &fakeSession{guest: guest, exited: make(chan struct{})}
}

func (s *fakeSession) Receipt() (substrate.Guest, error) {
	if s.receiptErr != nil {
		return substrate.Guest{}, s.receiptErr
	}
	return s.guest, nil
}
func (s *fakeSession) ExitCode() int           { return s.exitCode }
func (s *fakeSession) Exited() <-chan struct{} { return s.exited }
func (s *fakeSession) Close() error            { s.closed = true; return nil }

type fakeSpawner struct {
	describeOut []byte
	describeErr error
	session     *fakeSession
	startErr    error
}

func (f fakeSpawner) Describe(context.Context, ...string) ([]byte, error) {
	return f.describeOut, f.describeErr
}
func (f fakeSpawner) Start(context.Context, ...string) (Session, error) {
	if f.startErr != nil {
		return nil, f.startErr
	}
	return f.session, nil
}

func TestDescribeMapsAvailability(t *testing.T) {
	provider := &Provider{Spawn: fakeSpawner{describeOut: []byte(`{"available":true,"reason":""}`)}}
	declaration := provider.Describe(context.Background())
	if declaration.Kind != Kind() || declaration.Provider != ProviderName {
		t.Fatalf("declaration identity: %+v", declaration)
	}
	if !declaration.Installed {
		t.Fatalf("an available SDK must report installed: %+v", declaration)
	}
}

func TestLaunchReturnsGuestCoordinates(t *testing.T) {
	if Kind() == "" {
		t.Skip("no Android guest substrate on this host")
	}
	session := newFakeSession(substrate.Guest{
		Profile:  "agent-avd-x",
		Serial:   "emulator-5556",
		Metadata: map[string]string{"server_port": "6000", "home": "/tmp/agent-avd-x"},
		Plan:     &substrate.LaunchPlan{Kind: Kind(), Accel: substrate.AccelOn, GPU: substrate.GPUSoftware, Cores: 2, MemoryMB: 2048, Headless: true},
	})
	provider := &Provider{Spawn: fakeSpawner{session: session}}
	guest, err := provider.Launch(context.Background(), substrate.GuestRequest{Kind: Kind()})
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	if guest.Kind != Kind() || guest.Profile != "agent-avd-x" || guest.Serial != "emulator-5556" {
		t.Fatalf("guest identity: %+v", guest)
	}
	if guest.Metadata["server_port"] != "6000" || guest.Metadata["home"] != "/tmp/agent-avd-x" {
		t.Fatalf("guest metadata: %+v", guest.Metadata)
	}
	if guest.Close == nil || guest.Done == nil {
		t.Fatal("guest must carry a Close and a Done channel")
	}
	if guest.Plan == nil || guest.Plan.Kind != Kind() {
		t.Fatalf("the machine-derived launch plan must travel with the guest: %+v", guest.Plan)
	}
	if err := guest.Close(context.Background()); err != nil {
		t.Fatalf("close: %v", err)
	}
	if !session.closed {
		t.Fatal("Close did not reach the session")
	}
}

func TestLaunchMapsBusyExitCode(t *testing.T) {
	if Kind() == "" {
		t.Skip("no Android guest substrate on this host")
	}
	session := newFakeSession(substrate.Guest{})
	session.receiptErr = errors.New("no receipt")
	session.exitCode = 4
	provider := &Provider{Spawn: fakeSpawner{session: session}}
	_, err := provider.Launch(context.Background(), substrate.GuestRequest{Kind: Kind()})
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("exit code 4 must map to ErrBusy, got %v", err)
	}
}

func TestProviderConforms(t *testing.T) {
	provider := &Provider{Spawn: fakeSpawner{describeOut: []byte(`{"available":false,"reason":"android_image_unavailable"}`)}}
	check := substrate.VerifyProvider(context.Background(), provider)
	if !check.OK {
		t.Fatalf("provider failed conformance: %+v", check.Problems)
	}
}
