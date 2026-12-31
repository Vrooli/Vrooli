package bluetooth

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/godbus/dbus/v5"
)

const (
	bluezService       = "org.bluez"
	adapterInterface   = "org.bluez.Adapter1"
	deviceInterface    = "org.bluez.Device1"
	objectManagerIface = "org.freedesktop.DBus.ObjectManager"
	propertiesIface    = "org.freedesktop.DBus.Properties"
	agentIface         = "org.bluez.Agent1"
	agentPath          = dbus.ObjectPath("/org/vrooli/devicecontrol/agent")
)

// BlueZ speaks to bluetoothd over the system bus. It never shells out.
type BlueZ struct {
	pairMu sync.Mutex
}

// NewBlueZ returns the real host backend.
func NewBlueZ() *BlueZ { return &BlueZ{} }

type managedObject map[string]map[string]dbus.Variant

func systemBus() (*dbus.Conn, error) {
	conn, err := dbus.SystemBus()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return conn, nil
}

func bluezError(err error) bool {
	if err == nil {
		return false
	}
	var dbusErr dbus.Error
	if errors.As(err, &dbusErr) {
		switch dbusErr.Name {
		case "org.freedesktop.DBus.Error.ServiceUnknown",
			"org.freedesktop.DBus.Error.NameHasNoOwner",
			"org.freedesktop.DBus.Error.NoReply":
			return true
		}
	}
	return false
}

func bluezErrorIs(err error, name string) bool {
	var dbusErr dbus.Error
	return errors.As(err, &dbusErr) && dbusErr.Name == name
}

func (b *BlueZ) objects(ctx context.Context) (map[dbus.ObjectPath]managedObject, error) {
	conn, err := systemBus()
	if err != nil {
		return nil, err
	}
	obj := conn.Object(bluezService, "/")
	call := obj.CallWithContext(ctx, objectManagerIface+".GetManagedObjects", 0)
	if call.Err != nil {
		if bluezError(call.Err) {
			return nil, fmt.Errorf("%w: %v", ErrUnavailable, call.Err)
		}
		return nil, call.Err
	}
	var raw map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	if err := call.Store(&raw); err != nil {
		return nil, err
	}
	objects := make(map[dbus.ObjectPath]managedObject, len(raw))
	for path, interfaces := range raw {
		objects[path] = managedObject(interfaces)
	}
	return objects, nil
}

func findAdapter(objects map[dbus.ObjectPath]managedObject) (dbus.ObjectPath, map[string]dbus.Variant, bool) {
	var paths []dbus.ObjectPath
	for path, interfaces := range objects {
		if _, ok := interfaces[adapterInterface]; ok {
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		return "", nil, false
	}
	sort.Slice(paths, func(i, j int) bool { return paths[i] < paths[j] })
	path := paths[0]
	return path, objects[path][adapterInterface], true
}

func findDevice(objects map[dbus.ObjectPath]managedObject, adapterPath dbus.ObjectPath, address string) (dbus.ObjectPath, map[string]dbus.Variant, bool) {
	for path, interfaces := range objects {
		properties, ok := interfaces[deviceInterface]
		if !ok {
			continue
		}
		if !strings.HasPrefix(string(path), string(adapterPath)+"/") {
			continue
		}
		if addressFromProperties(properties, path) == address {
			return path, properties, true
		}
	}
	return "", nil, false
}

func addressFromProperties(properties map[string]dbus.Variant, path dbus.ObjectPath) string {
	if address := variantString(properties, "Address"); address != "" {
		return strings.ToUpper(address)
	}
	// BlueZ device paths encode the address as dev_AA_BB_CC_DD_EE_FF.
	pathText := string(path)
	name := pathText[strings.LastIndex(pathText, "/")+1:]
	if strings.HasPrefix(name, "dev_") {
		parts := strings.Split(strings.TrimPrefix(name, "dev_"), "_")
		if len(parts) == 6 {
			return strings.ToUpper(strings.Join(parts, ":"))
		}
	}
	return ""
}

func adapterName(path dbus.ObjectPath) string {
	text := string(path)
	return text[strings.LastIndex(text, "/")+1:]
}

func variantString(properties map[string]dbus.Variant, key string) string {
	value, ok := properties[key]
	if !ok {
		return ""
	}
	text, _ := value.Value().(string)
	return text
}

func variantBool(properties map[string]dbus.Variant, key string) bool {
	value, ok := properties[key]
	if !ok {
		return false
	}
	flag, _ := value.Value().(bool)
	return flag
}

func variantUint32(properties map[string]dbus.Variant, key string) uint32 {
	value, ok := properties[key]
	if !ok {
		return 0
	}
	number, _ := value.Value().(uint32)
	return number
}

func variantUint16(properties map[string]dbus.Variant, key string) uint16 {
	value, ok := properties[key]
	if !ok {
		return 0
	}
	switch number := value.Value().(type) {
	case uint16:
		return number
	case int16:
		if number > 0 {
			return uint16(number)
		}
	}
	return 0
}

func manufacturerIDs(properties map[string]dbus.Variant) []uint16 {
	value, ok := properties["ManufacturerData"]
	if !ok {
		return nil
	}
	switch data := value.Value().(type) {
	case map[uint16]dbus.Variant:
		out := make([]uint16, 0, len(data))
		for id := range data {
			out = append(out, id)
		}
		sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
		return out
	case map[uint32]dbus.Variant:
		out := make([]uint16, 0, len(data))
		for id := range data {
			out = append(out, uint16(id))
		}
		sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
		return out
	default:
		return nil
	}
}

func variantInt16(properties map[string]dbus.Variant, key string) *int16 {
	value, ok := properties[key]
	if !ok {
		return nil
	}
	number, ok := value.Value().(int16)
	if !ok {
		return nil
	}
	return &number
}

func decodeDevice(path dbus.ObjectPath, properties map[string]dbus.Variant, adapterPath dbus.ObjectPath) Device {
	address := addressFromProperties(properties, path)
	icon := variantString(properties, "Icon")
	class := variantUint32(properties, "Class")
	appearance := variantUint16(properties, "Appearance")
	modalias := variantString(properties, "Modalias")
	manufacturers := manufacturerIDs(properties)
	return Device{
		Address: address, Name: variantString(properties, "Name"), Alias: variantString(properties, "Alias"),
		Icon: icon, Paired: variantBool(properties, "Paired"), Trusted: variantBool(properties, "Trusted"),
		Connected: variantBool(properties, "Connected"), Class: class, RSSI: variantInt16(properties, "RSSI"),
		Adapter: adapterName(adapterPath), Appearance: appearance, Modalias: modalias,
		ManufacturerIDs: manufacturers,
		Controller:      IsControllerIdentity(icon, class, appearance, modalias, manufacturers),
	}
}

// Adapter reads the host adapter's current state from BlueZ.
func (b *BlueZ) Adapter(ctx context.Context) (AdapterInfo, error) {
	objects, err := b.objects(ctx)
	if err != nil {
		return AdapterInfo{}, err
	}
	path, properties, ok := findAdapter(objects)
	if !ok {
		return AdapterInfo{}, ErrNoAdapter
	}
	return AdapterInfo{
		Path: string(path), Address: variantString(properties, "Address"),
		Name: variantString(properties, "Name"), Alias: variantString(properties, "Alias"),
		Powered: variantBool(properties, "Powered"), Discoverable: variantBool(properties, "Discoverable"),
		Pairable: variantBool(properties, "Pairable"), Discovering: variantBool(properties, "Discovering"),
	}, nil
}

// Devices lists every BlueZ peer known to the adapter, including paired and
// currently observed devices.
func (b *BlueZ) Devices(ctx context.Context) ([]Device, error) {
	objects, err := b.objects(ctx)
	if err != nil {
		return nil, err
	}
	adapterPath, _, ok := findAdapter(objects)
	if !ok {
		return nil, ErrNoAdapter
	}
	devices := make([]Device, 0)
	for path, interfaces := range objects {
		properties, ok := interfaces[deviceInterface]
		if !ok || !strings.HasPrefix(string(path), string(adapterPath)+"/") {
			continue
		}
		device := decodeDevice(path, properties, adapterPath)
		if device.Address == "" {
			continue
		}
		devices = append(devices, device)
	}
	sort.Slice(devices, func(i, j int) bool {
		if devices[i].Controller != devices[j].Controller {
			return devices[i].Controller
		}
		if devices[i].Paired != devices[j].Paired {
			return devices[i].Paired
		}
		if devices[i].Connected != devices[j].Connected {
			return devices[i].Connected
		}
		return devices[i].Address < devices[j].Address
	})
	return devices, nil
}

// StartDiscovery begins a bounded scan on the host adapter. Callers own the
// deadline and must stop discovery when the view closes.
func (b *BlueZ) StartDiscovery(ctx context.Context) error {
	objects, err := b.objects(ctx)
	if err != nil {
		return err
	}
	adapterPath, properties, ok := findAdapter(objects)
	if !ok {
		return ErrNoAdapter
	}
	if !variantBool(properties, "Powered") {
		return ErrPoweredOff
	}
	if variantBool(properties, "Discovering") {
		return nil
	}
	conn, err := systemBus()
	if err != nil {
		return err
	}
	adapterObj := conn.Object(bluezService, adapterPath)
	// Match bluetoothctl's explicit dual-transport filter so a stale filter from
	// another client cannot hide a BLE controller during this scan.
	filter := map[string]dbus.Variant{
		"Transport":     dbus.MakeVariant("auto"),
		"DuplicateData": dbus.MakeVariant(false),
	}
	if call := adapterObj.CallWithContext(ctx, adapterInterface+".SetDiscoveryFilter", 0, filter); call.Err != nil && !bluezErrorIs(call.Err, "org.bluez.Error.InProgress") {
		return call.Err
	}
	call := adapterObj.CallWithContext(ctx, adapterInterface+".StartDiscovery", 0)
	if call.Err != nil && !bluezErrorIs(call.Err, "org.bluez.Error.InProgress") {
		return call.Err
	}
	return nil
}

// StopDiscovery ends a scan. A scan that is already stopped is not an error.
func (b *BlueZ) StopDiscovery(ctx context.Context) error {
	objects, err := b.objects(ctx)
	if err != nil {
		return err
	}
	adapterPath, _, ok := findAdapter(objects)
	if !ok {
		return ErrNoAdapter
	}
	conn, err := systemBus()
	if err != nil {
		return err
	}
	call := conn.Object(bluezService, adapterPath).CallWithContext(ctx, adapterInterface+".StopDiscovery", 0)
	if call.Err != nil {
		if bluezErrorIs(call.Err, "org.bluez.Error.Failed") && strings.Contains(call.Err.Error(), "No discovery started") {
			return nil
		}
		if bluezErrorIs(call.Err, "org.bluez.Error.NotReady") {
			return nil
		}
		return call.Err
	}
	return nil
}

type pairingAgent struct {
	target dbus.ObjectPath
}

func rejected() *dbus.Error {
	return dbus.NewError("org.bluez.Error.Rejected", []interface{}{})
}

func (a *pairingAgent) matches(device dbus.ObjectPath) bool {
	return device == a.target
}

func (a *pairingAgent) Release() *dbus.Error { return nil }

func (a *pairingAgent) RequestConfirmation(device dbus.ObjectPath, _ uint32) *dbus.Error {
	if !a.matches(device) {
		return rejected()
	}
	return nil
}

func (a *pairingAgent) RequestAuthorization(device dbus.ObjectPath) *dbus.Error {
	if !a.matches(device) {
		return rejected()
	}
	return nil
}

func (a *pairingAgent) RequestPinCode(device dbus.ObjectPath) (string, *dbus.Error) {
	return "", rejected()
}

func (a *pairingAgent) DisplayPinCode(dbus.ObjectPath, string) *dbus.Error { return nil }

func (a *pairingAgent) RequestPasskey(device dbus.ObjectPath) (uint32, *dbus.Error) {
	return 0, rejected()
}

func (a *pairingAgent) DisplayPasskey(dbus.ObjectPath, uint32, uint16) *dbus.Error { return nil }

func (a *pairingAgent) AuthorizeService(device dbus.ObjectPath, _ string) *dbus.Error {
	if !a.matches(device) {
		return rejected()
	}
	return nil
}

func (a *pairingAgent) Cancel() *dbus.Error { return nil }

// Pair registers a one-request pairing agent, pairs the exact device the
// operator named, marks it trusted and connects it. Confirmation is accepted
// only for that device's object path; PIN/passkey requests are refused because
// v1 does not guess or display secrets.
func (b *BlueZ) Pair(ctx context.Context, rawAddress string) (Device, error) {
	address, err := NormalizeAddress(rawAddress)
	if err != nil {
		return Device{}, err
	}
	b.pairMu.Lock()
	defer b.pairMu.Unlock()

	objects, err := b.objects(ctx)
	if err != nil {
		return Device{}, err
	}
	adapterPath, adapterProperties, ok := findAdapter(objects)
	if !ok {
		return Device{}, ErrNoAdapter
	}
	if !variantBool(adapterProperties, "Powered") {
		return Device{}, ErrPoweredOff
	}
	devicePath, _, found := findDevice(objects, adapterPath, address)
	if !found {
		return Device{}, ErrDeviceNotFound
	}
	conn, err := systemBus()
	if err != nil {
		return Device{}, err
	}
	// BLE HID controllers (including Xbox Series pads) may initiate their own
	// security request during bonding. BlueZ only accepts it while the adapter
	// is pairable; enable it for this exact pairing attempt and restore it after.
	adapterObj := conn.Object(bluezService, adapterPath)
	wasPairable := variantBool(adapterProperties, "Pairable")
	if !wasPairable {
		if call := adapterObj.CallWithContext(ctx, propertiesIface+".Set", 0, adapterInterface, "Pairable", dbus.MakeVariant(true)); call.Err != nil {
			return Device{}, fmt.Errorf("enable pairing mode: %w", call.Err)
		}
		defer func() {
			cleanupCtx := context.WithoutCancel(ctx)
			_ = adapterObj.CallWithContext(cleanupCtx, propertiesIface+".Set", 0, adapterInterface, "Pairable", dbus.MakeVariant(false)).Err
		}()
	}
	agent := &pairingAgent{target: devicePath}
	if err := conn.Export(agent, agentPath, agentIface); err != nil {
		return Device{}, err
	}
	manager := conn.Object(bluezService, "/org/bluez")
	if call := manager.CallWithContext(ctx, "org.bluez.AgentManager1.RegisterAgent", 0, agentPath, "KeyboardDisplay"); call.Err != nil {
		return Device{}, fmt.Errorf("register pairing agent: %w", call.Err)
	}
	defer func() {
		cleanupCtx := context.WithoutCancel(ctx)
		_ = manager.CallWithContext(cleanupCtx, "org.bluez.AgentManager1.UnregisterAgent", 0, agentPath).Err
	}()

	deviceObj := conn.Object(bluezService, devicePath)
	if call := deviceObj.CallWithContext(ctx, deviceInterface+".Pair", 0); call.Err != nil {
		if !bluezErrorIs(call.Err, "org.bluez.Error.AlreadyExists") {
			return Device{}, fmt.Errorf("pair %s: %w", address, call.Err)
		}
	}
	if call := deviceObj.CallWithContext(ctx, propertiesIface+".Set", 0, deviceInterface, "Trusted", dbus.MakeVariant(true)); call.Err != nil {
		return Device{}, fmt.Errorf("trust %s: %w", address, call.Err)
	}
	if call := deviceObj.CallWithContext(ctx, deviceInterface+".Connect", 0); call.Err != nil && !bluezErrorIs(call.Err, "org.bluez.Error.AlreadyConnected") {
		return Device{}, fmt.Errorf("connect %s: %w", address, call.Err)
	}
	refreshed, err := b.Devices(ctx)
	if err != nil {
		return Device{}, err
	}
	for _, device := range refreshed {
		if device.Address == address {
			return device, nil
		}
	}
	return Device{Address: address, Paired: true, Trusted: true, Connected: true, Adapter: adapterName(adapterPath), Controller: IsController("", 0)}, nil
}

// Forget removes the device from BlueZ. It never touches other peers.
func (b *BlueZ) Forget(ctx context.Context, rawAddress string) error {
	address, err := NormalizeAddress(rawAddress)
	if err != nil {
		return err
	}
	b.pairMu.Lock()
	defer b.pairMu.Unlock()
	objects, err := b.objects(ctx)
	if err != nil {
		return err
	}
	adapterPath, _, ok := findAdapter(objects)
	if !ok {
		return ErrNoAdapter
	}
	devicePath, _, found := findDevice(objects, adapterPath, address)
	if !found {
		return ErrDeviceNotFound
	}
	conn, err := systemBus()
	if err != nil {
		return err
	}
	call := conn.Object(bluezService, adapterPath).CallWithContext(ctx, adapterInterface+".RemoveDevice", 0, devicePath)
	if call.Err != nil && !bluezErrorIs(call.Err, "org.bluez.Error.DoesNotExist") {
		return call.Err
	}
	return nil
}
