package bluetooth

import (
	"context"
	"sync"
)

// MemoryBackend is deterministic in-memory Bluetooth state for tests and
// offline scenarios. It never touches the host adapter.
type MemoryBackend struct {
	mu          sync.Mutex
	adapter     AdapterInfo
	devices     []Device
	discovering bool
	paired      []string
	forgotten   []string
	failPair    error
}

// NewMemoryBackend returns a powered adapter with the given devices.
func NewMemoryBackend(devices ...Device) *MemoryBackend {
	return &MemoryBackend{
		adapter: AdapterInfo{Path: "/org/bluez/hci0", Address: "AA:BB:CC:DD:EE:FF", Name: "test", Alias: "test", Powered: true},
		devices: append([]Device(nil), devices...),
	}
}

func (m *MemoryBackend) Adapter(ctx context.Context) (AdapterInfo, error) {
	if err := ctx.Err(); err != nil {
		return AdapterInfo{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	info := m.adapter
	info.Discovering = m.discovering
	return info, nil
}

func (m *MemoryBackend) StartDiscovery(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.adapter.Powered {
		return ErrPoweredOff
	}
	m.discovering = true
	return nil
}

func (m *MemoryBackend) StopDiscovery(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.discovering = false
	return nil
}

func (m *MemoryBackend) Devices(ctx context.Context) ([]Device, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Device(nil), m.devices...), nil
}

func (m *MemoryBackend) Pair(ctx context.Context, raw string) (Device, error) {
	if err := ctx.Err(); err != nil {
		return Device{}, err
	}
	address, err := NormalizeAddress(raw)
	if err != nil {
		return Device{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failPair != nil {
		return Device{}, m.failPair
	}
	if !m.adapter.Powered {
		return Device{}, ErrPoweredOff
	}
	for index, device := range m.devices {
		if device.Address != address {
			continue
		}
		m.devices[index].Paired = true
		m.devices[index].Trusted = true
		m.devices[index].Connected = true
		m.paired = append(m.paired, address)
		return m.devices[index], nil
	}
	return Device{}, ErrDeviceNotFound
}

func (m *MemoryBackend) Forget(ctx context.Context, raw string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	address, err := NormalizeAddress(raw)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for index, device := range m.devices {
		if device.Address == address {
			m.devices = append(m.devices[:index], m.devices[index+1:]...)
			m.forgotten = append(m.forgotten, address)
			return nil
		}
	}
	return ErrDeviceNotFound
}

// SetPowered toggles the fake adapter's power state for tests.
func (m *MemoryBackend) SetPowered(powered bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.adapter.Powered = powered
}

// PairCalls returns the addresses this fake paired.
func (m *MemoryBackend) PairCalls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.paired...)
}
