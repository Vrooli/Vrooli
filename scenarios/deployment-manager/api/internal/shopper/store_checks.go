package shopper

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
)

// Counts describe reports, never successful walks or distinct testers. Keep
// failures visible even if a second tester had a better experience.
type StoreChecks struct {
	Pending  int `json:"pending"`
	Reports  int `json:"reports"`
	Failures int `json:"failures"`
	Installs int `json:"installs"`
	Updates  int `json:"updates"`
}

func (s *Service) StoreChecks(ctx context.Context, scope DeviceScope, version, digest string) (*StoreChecks, error) {
	channel := scope.releaseChannel()
	if !scope.valid() || channel == "" {
		return nil, ErrDeviceInput
	}
	// Read only the relevant reports for this file. TestFlight, closed tracks
	// and even malformed reports for a different build do not enter the tally.
	rows, err := s.db.QueryContext(ctx, `SELECT c.report FROM shopper_device_checks c
 JOIN profiles p ON p.id=c.profile AND p.scenario=c.app
 WHERE c.app=? AND c.profile=? AND c.shop=? AND c.channel=? AND c.version=? AND c.digest=?`,
		scope.App, scope.Profile, scope.Shop, channel, version, digest)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	totals := &StoreChecks{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if raw == nil {
			totals.Pending++
			continue
		}
		var report DeviceReport
		if err := json.Unmarshal(raw, &report); err != nil {
			return nil, err
		}
		if !report.valid(DeviceCheck{DeviceRequest: DeviceRequest{DeviceScope: scope, Version: version}}) || report.ReportedAt.IsZero() {
			return nil, errors.New("inconsistent device report")
		}
		totals.observe(&report)
	}
	return totals, rows.Err()
}

func (t *StoreChecks) observe(r *DeviceReport) {
	t.Reports++
	results := r.results()
	// A previously used computer cannot prove a clean install. It can
	// demonstrate an update, and does not by itself mean the product failed.
	if slices.Contains(results[:], "failed") {
		t.Failures++
		return
	}
	if r.installChecked() {
		t.Installs++
	}
	if r.Update == "passed" && r.Retained == "passed" {
		t.Updates++
	}
}

func (r *DeviceReport) installChecked() bool {
	if r.Install != "passed" || r.Launch != "passed" || r.Access != "passed" {
		return false
	}
	return r.DesktopObservations == nil || r.CleanStart == "passed" && r.Identity == "passed" && r.Integrity == "passed" && r.NoWarning == "passed" && r.Unattended == "passed"
}
