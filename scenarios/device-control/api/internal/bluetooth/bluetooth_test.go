package bluetooth

import (
	"errors"
	"testing"
)

func TestNormalizeAddressAndControllerClassification(t *testing.T) {
	address, err := NormalizeAddress("aa:bb:cc:dd:ee:ff")
	if err != nil || address != "AA:BB:CC:DD:EE:FF" {
		t.Fatalf("NormalizeAddress = %q, %v", address, err)
	}
	if _, err := NormalizeAddress("not-a-mac"); !errors.Is(err, ErrInvalidAddress) {
		t.Fatalf("bad address should be invalid, got %v", err)
	}
	cases := []struct {
		icon  string
		class uint32
		want  bool
	}{
		{"input-gaming", 0, true},
		{"", 0x000510, true},
		{"", 0x000520, true},
		{"audio-card", 0x240414, false},
		{"input-keyboard", 0x000540, false},
	}
	for _, tc := range cases {
		if got := IsController(tc.icon, tc.class); got != tc.want {
			t.Errorf("IsController(%q, %#x) = %v, want %v", tc.icon, tc.class, got, tc.want)
		}
	}
}

func TestControllerIdentityUsesDeclaredBleEvidence(t *testing.T) {
	if !IsControllerIdentity("", 0, 0x03c4, "", nil) {
		t.Fatal("gamepad appearance must classify as a controller")
	}
	if !IsControllerIdentity("", 0, 0, "usb:v045Ep0B13d0509", nil) {
		t.Fatal("Xbox modalias must classify as a controller")
	}
	if !IsControllerIdentity("", 0, 0, "", []uint16{0x0006}) {
		t.Fatal("Microsoft advertising data must classify as a controller")
	}
	if IsControllerIdentity("", 0, 0x0200, "", []uint16{0x004c}) {
		t.Fatal("unrelated BLE device must not classify as a controller")
	}
}

func TestMemoryBackendPairForgetAndPower(t *testing.T) {
	backend := NewMemoryBackend(Device{Address: "AA:BB:CC:DD:EE:FF", Name: "Controller", Controller: true})
	ctx := t.Context()
	if err := backend.StartDiscovery(ctx); err != nil {
		t.Fatal(err)
	}
	info, err := backend.Adapter(ctx)
	if err != nil || !info.Discovering {
		t.Fatalf("discovery should be visible: %+v %v", info, err)
	}
	device, err := backend.Pair(ctx, "aa:bb:cc:dd:ee:ff")
	if err != nil || !device.Paired || !device.Connected || !device.Trusted {
		t.Fatalf("pair = %+v, %v", device, err)
	}
	if _, err := backend.Pair(ctx, "11:22:33:44:55:66"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("unknown device should not pair, got %v", err)
	}
	if err := backend.Forget(ctx, "AA:BB:CC:DD:EE:FF"); err != nil {
		t.Fatal(err)
	}
	devices, _ := backend.Devices(ctx)
	if len(devices) != 0 {
		t.Fatalf("forget did not remove the device: %+v", devices)
	}
	backend.SetPowered(false)
	if err := backend.StartDiscovery(ctx); !errors.Is(err, ErrPoweredOff) {
		t.Fatalf("powered-off discovery should fail, got %v", err)
	}
}
