package control

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// AppInventoryView is one device's installed-application inventory with its
// declared storage locations, the current foreground package and the exact
// reason any transport could not supply it. Focused (foreground) applications
// sort first and platform apps last, so "what is open now" is the first row.
type AppInventoryView struct {
	DeviceID          string                `json:"device_id"`
	Transport         string                `json:"transport,omitempty"`
	StrategyID        string                `json:"strategy_id,omitempty"`
	ForegroundPackage string                `json:"foreground_package,omitempty"`
	ObservedAt        time.Time             `json:"observed_at"`
	Apps              []strategy.AppStorage `json:"apps"`
	Truncated         bool                  `json:"truncated"`
	Unavailable       map[string]string     `json:"unavailable,omitempty"`
}

// AppInventory reads one device's installed-application inventory from the first
// transport that can inspect it, marks the current foreground package and sorts
// focused-before-platform. It is a read-only projection: it never reads private
// application data and never takes a lease.
func (s *Service) AppInventory(ctx context.Context, id string) (AppInventoryView, error) {
	device, err := s.DescribeDevice(ctx, id)
	if err != nil {
		return AppInventoryView{}, err
	}
	transports := device.Transports
	if len(transports) == 0 {
		transports = []strategy.DeviceTransport{{StrategyID: device.StrategyID, Name: device.Transport, Health: device.Health}}
	}
	var lastErr error
	for _, transport := range transports {
		name := firstNonEmpty(transport.Name, transport.StrategyID)
		adapter, ok := s.strategyForFlow(id, name)
		if !ok {
			lastErr = fmt.Errorf("transport %q is not available", name)
			continue
		}
		inspector, ok := adapter.(strategy.AppInventoryInspector)
		if !ok {
			lastErr = fmt.Errorf("transport %q cannot read an application inventory", name)
			continue
		}
		inventory, err := inspector.InspectAppInventory(ctx)
		if err != nil {
			lastErr = err
			continue
		}
		view := AppInventoryView{
			DeviceID: id, Transport: transport.Name, StrategyID: transport.StrategyID,
			ObservedAt: inventory.ObservedAt, Apps: inventory.Apps,
			Truncated: inventory.Truncated, Unavailable: inventory.Unavailable,
		}
		if state, stateErr := s.ReadDeviceStateOnTransport(ctx, id, name); stateErr == nil {
			view.ForegroundPackage = state.ForegroundPackage
		}
		sortAppsByFocus(view.Apps, view.ForegroundPackage)
		return view, nil
	}
	if lastErr != nil {
		return AppInventoryView{}, lastErr
	}
	return AppInventoryView{}, fmt.Errorf("no transport provides an application inventory for %q", id)
}

// sortAppsByFocus orders the foreground application first, then other
// third-party applications, then platform applications, alphabetical within
// each group, so a focus-grouped read matches the natural question order.
func sortAppsByFocus(apps []strategy.AppStorage, foreground string) {
	rank := func(app strategy.AppStorage) int {
		switch {
		case app.Package == foreground:
			return 0
		case app.System:
			return 2
		default:
			return 1
		}
	}
	slices.SortStableFunc(apps, func(a, b strategy.AppStorage) int {
		if left, right := rank(a), rank(b); left != right {
			return left - right
		}
		return strings.Compare(a.Package, b.Package)
	})
}

// AppData lists bounded metadata below one installed application's declared
// data directory through the first transport that can inspect it. It is a
// read-only projection; the adapter owns the platform authority (for example
// adb run-as on Android) and reports an honest error when access is refused.
func (s *Service) AppData(ctx context.Context, id, packageName, relativePath string, limit int) (strategy.AppDataListing, error) {
	inspectors, err := s.appDataInspectors(ctx, id)
	if err != nil {
		return strategy.AppDataListing{}, err
	}
	var lastErr error
	for _, inspector := range inspectors {
		listing, err := inspector.InspectAppData(ctx, packageName, relativePath, limit)
		if err == nil {
			return listing, nil
		}
		if appDataAuthoritativeError(err) {
			return strategy.AppDataListing{}, err
		}
		lastErr = err
	}
	if lastErr != nil {
		return strategy.AppDataListing{}, lastErr
	}
	return strategy.AppDataListing{}, fmt.Errorf("transport cannot inspect application data")
}

// ReadAppDataFile reads at most maxBytes of one regular file below one
// installed application's declared data directory through the first transport
// that can inspect it. Path, symlink and bound rules live in the adapter.
func (s *Service) ReadAppDataFile(ctx context.Context, id, packageName, relativePath string, maxBytes int) (strategy.AppDataFile, error) {
	inspectors, err := s.appDataInspectors(ctx, id)
	if err != nil {
		return strategy.AppDataFile{}, err
	}
	var lastErr error
	for _, inspector := range inspectors {
		file, err := inspector.ReadAppDataFile(ctx, packageName, relativePath, maxBytes)
		if err == nil {
			return file, nil
		}
		if appDataAuthoritativeError(err) {
			return strategy.AppDataFile{}, err
		}
		lastErr = err
	}
	if lastErr != nil {
		return strategy.AppDataFile{}, lastErr
	}
	return strategy.AppDataFile{}, fmt.Errorf("transport cannot inspect application data")
}

// AppDataSQLiteQuery runs one bounded read-only SQL query against a SQLite
// file below one installed application's declared data directory through the
// first available transport that can inspect it. The adapter owns platform
// access and never modifies the application's live database.
func (s *Service) AppDataSQLiteQuery(ctx context.Context, id, packageName, relativePath, query string, maxRows, maxBytes int, maxSnapshotBytes int64) (strategy.AppDataQueryResult, error) {
	inspectors, err := s.appDataInspectors(ctx, id)
	if err != nil {
		return strategy.AppDataQueryResult{}, err
	}
	var lastErr error
	for _, inspector := range inspectors {
		result, err := inspector.QueryAppDataSQLite(ctx, packageName, relativePath, query, maxRows, maxBytes, maxSnapshotBytes)
		if err == nil {
			return result, nil
		}
		if appDataAuthoritativeError(err) {
			return strategy.AppDataQueryResult{}, err
		}
		lastErr = err
	}
	if lastErr != nil {
		return strategy.AppDataQueryResult{}, lastErr
	}
	return strategy.AppDataQueryResult{}, fmt.Errorf("transport cannot query application data")
}

// ExportAppDataChunk reads one resumable bounded chunk of a regular file below
// an installed application's declared data directory. Offsets above the inline
// read/snapshot limits are supported; the response reports offset, next offset,
// size, EOF and a per-chunk SHA-256 digest.
func (s *Service) ExportAppDataChunk(ctx context.Context, id, packageName, relativePath string, offset uint64, maxBytes int) (strategy.AppDataExportChunk, error) {
	inspectors, err := s.appDataInspectors(ctx, id)
	if err != nil {
		return strategy.AppDataExportChunk{}, err
	}
	var lastErr error
	for _, inspector := range inspectors {
		exporter, ok := inspector.(strategy.AppDataExporter)
		if !ok {
			lastErr = fmt.Errorf("transport cannot export application data")
			continue
		}
		chunk, err := exporter.ExportAppDataChunk(ctx, packageName, relativePath, offset, maxBytes)
		if err == nil {
			return chunk, nil
		}
		if appDataAuthoritativeError(err) {
			return strategy.AppDataExportChunk{}, err
		}
		lastErr = err
	}
	if lastErr != nil {
		return strategy.AppDataExportChunk{}, lastErr
	}
	return strategy.AppDataExportChunk{}, fmt.Errorf("transport cannot export application data")
}

// appDataAuthoritativeError reports a domain decision made by a reachable
// adapter (invalid request, size limit, changed file) rather than a transport
// access failure. Failover must not hide such a decision behind a stale
// transport's access error.
func appDataAuthoritativeError(err error) bool {
	return errors.Is(err, appdata.ErrInvalidPath) || errors.Is(err, appdata.ErrInvalidQuery) ||
		errors.Is(err, appdata.ErrNotSQLite) || errors.Is(err, appdata.ErrNotRegular) ||
		errors.Is(err, appdata.ErrQueryTooLarge) || errors.Is(err, appdata.ErrSnapshotTooLarge) ||
		errors.Is(err, appdata.ErrInvalidSnapshotLimit) || errors.Is(err, appdata.ErrInvalidOffset) ||
		errors.Is(err, appdata.ErrExportChanged) || errors.Is(err, appdata.ErrInvalidWriteStatement) ||
		errors.Is(err, appdata.ErrUnexpectedChanges)
}

// appDataInspectors returns every transport adapter for the device that can
// inspect application data, available transports first so a live wireless
// endpoint is tried before a stale restored one.
func (s *Service) appDataInspectors(ctx context.Context, id string) ([]strategy.AppDataInspector, error) {
	device, err := s.DescribeDevice(ctx, id)
	if err != nil {
		return nil, err
	}
	transports := append([]strategy.DeviceTransport(nil), device.Transports...)
	if len(transports) == 0 {
		transports = []strategy.DeviceTransport{{StrategyID: device.StrategyID, Name: device.Transport, Health: device.Health}}
	}
	slices.SortStableFunc(transports, func(a, b strategy.DeviceTransport) int {
		left := a.Health == strategy.StatusAvailable
		right := b.Health == strategy.StatusAvailable
		switch {
		case left == right:
			return 0
		case left:
			return -1
		default:
			return 1
		}
	})
	var out []strategy.AppDataInspector
	var lastErr error
	for _, transport := range transports {
		name := firstNonEmpty(transport.Name, transport.StrategyID)
		adapter, ok := s.strategyForFlow(id, name)
		if !ok {
			lastErr = fmt.Errorf("transport %q is not available", name)
			continue
		}
		inspector, ok := adapter.(strategy.AppDataInspector)
		if !ok {
			lastErr = fmt.Errorf("transport %q cannot inspect application data", name)
			continue
		}
		out = append(out, inspector)
	}
	if len(out) > 0 {
		return out, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("no transport provides application data inspection for %q", id)
}
