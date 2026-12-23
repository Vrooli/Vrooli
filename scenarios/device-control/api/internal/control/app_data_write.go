package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// AppDataWriteOperation is the authenticated request for one governed SQLite
// write below an installed application's declared data directory. It always
// requires an active control lease and explicit confirmation; observation-only
// leases are refused.
type AppDataWriteOperation struct {
	Actor            string   `json:"actor"`
	LeaseToken       string   `json:"lease_token"`
	Confirmed        bool     `json:"confirmed"`
	Path             string   `json:"path"`
	Statement        string   `json:"statement,omitempty"`
	Statements       []string `json:"statements,omitempty"`
	ExpectedChanges  *int64   `json:"expected_changes,omitempty"`
	MaxSnapshotBytes int64    `json:"max_snapshot_bytes,omitempty"`
}

// AppDataWriteResponse carries the write result and its audit receipt.
type AppDataWriteResponse struct {
	CommandID string                      `json:"command_id"`
	Result    strategy.AppDataWriteResult `json:"result"`
	Audit     Audit                       `json:"audit"`
}

// ExecuteAppDataWrite applies one confirmed, lease-owned write statement to an
// application's SQLite database through a transport that implements
// strategy.AppDataSQLiteWriter. It validates the statement before touching the
// device, requires a control (not observation-only) lease, resolves an
// available route, and records an audit receipt whether the write succeeds or
// fails. The adapter owns the stop-app, on-device transaction, backup and
// verification semantics.
func (s *Service) ExecuteAppDataWrite(ctx context.Context, deviceID, packageName string, request AppDataWriteOperation) (AppDataWriteResponse, error) {
	if !request.Confirmed {
		return AppDataWriteResponse{}, fmt.Errorf("app-data write requires explicit confirmation")
	}
	if strings.TrimSpace(packageName) == "" {
		return AppDataWriteResponse{}, fmt.Errorf("app-data write requires a package identity")
	}
	spec := appdata.WriteSpec{
		Statement: request.Statement, Statements: append([]string(nil), request.Statements...),
		ExpectedChanges: request.ExpectedChanges, MaxSnapshotBytes: request.MaxSnapshotBytes,
	}
	if err := spec.Validate(); err != nil {
		return AppDataWriteResponse{}, err
	}
	session, err := s.sessionForAccess(ctx, deviceID, request.LeaseToken, false)
	if err != nil {
		return AppDataWriteResponse{}, err
	}
	writer, transport, err := s.appDataSQLiteWriter(ctx, deviceID)
	if err != nil {
		return AppDataWriteResponse{}, err
	}
	commandID := uuid.NewString()
	appdata.ReportWriteProgress(ctx, appdata.WriteProgress{Stage: "starting", Detail: transport})
	result, writeErr := writer.WriteAppDataSQLite(ctx, packageName, request.Path, strategy.AppDataSQLiteWriteSpec{
		Statement: request.Statement, Statements: append([]string(nil), request.Statements...),
		ExpectedChanges: request.ExpectedChanges, MaxSnapshotBytes: request.MaxSnapshotBytes,
	})
	outcome := "success"
	if writeErr != nil {
		outcome = "failed"
	}
	audit := Audit{
		ID: uuid.NewString(), Actor: request.Actor, DeviceID: deviceID, Transport: transport,
		OperationID: commandID, LeaseID: session.ID, Verb: "app-data-write", Outcome: outcome,
		CreatedAt: time.Now().UTC(), RedactionVerified: true, Interactive: true,
	}
	s.journal.Append(ctx, audit)
	response := AppDataWriteResponse{CommandID: commandID, Result: result, Audit: audit}
	return response, writeErr
}

func (s *Service) appDataSQLiteWriter(ctx context.Context, deviceID string) (strategy.AppDataSQLiteWriter, string, error) {
	routes := []string{""}
	if record, found := s.devices.Get(deviceID); found {
		for _, profile := range record.Transports {
			if profile.Name != "" {
				routes = append(routes, profile.Name)
			}
		}
	}
	var firstErr error
	for _, route := range routes {
		transport, err := s.requireCurrentEffectRoute(deviceID, route)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		adapter, ok := s.strategyForFlow(deviceID, transport)
		if !ok {
			if firstErr == nil {
				firstErr = fmt.Errorf("transport %q is not available", transport)
			}
			continue
		}
		writer, ok := adapter.(strategy.AppDataSQLiteWriter)
		if !ok {
			if firstErr == nil {
				firstErr = fmt.Errorf("transport %q cannot write application data", transport)
			}
			continue
		}
		return writer, transport, nil
	}
	if firstErr != nil {
		return nil, "", firstErr
	}
	return nil, "", fmt.Errorf("no transport provides application data writes for %q", deviceID)
}
