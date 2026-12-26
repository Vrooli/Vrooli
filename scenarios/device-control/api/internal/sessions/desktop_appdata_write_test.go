package sessions

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
)

type appDataWriteNative struct {
	applicationNative
	writeCalls   int
	writeApp     string
	writeRev     string
	writePath    string
	writeSpec    appdata.WriteSpec
	writeLeaseID string
	writeResult  DesktopAppDataWriteResult
	writeErr     error
	afterWrite   func()
}

func (n *appDataWriteNative) AppDataWrite(_ context.Context, id, revision, relativePath string, spec appdata.WriteSpec, leaseID string) (DesktopAppDataWriteResult, error) {
	n.writeCalls++
	n.writeApp, n.writeRev, n.writePath, n.writeSpec, n.writeLeaseID = id, revision, relativePath, spec, leaseID
	if n.afterWrite != nil {
		n.afterWrite()
	}
	return n.writeResult, n.writeErr
}

func newAppDataWriteNative() *appDataWriteNative {
	return &appDataWriteNative{
		applicationNative: applicationNative{
			catalog: DesktopApplications{Revision: "catalog", ExpiresAt: time.Now().Add(20 * time.Second), Applications: []DesktopApplication{{ID: "opaque", Name: "Editor", ProcessID: 42}}},
		},
		writeResult: DesktopAppDataWriteResult{
			Path: "/home/owner/.config/app/databases/app.db", BackupPath: "/home/owner/.config/app/databases/app.db.dc-backup-test",
			RowsAffected: 1, BytesWritten: 4096, SnapshotBytes: 4096, BackupBytes: 4096,
			SnapshotSHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", BackupSHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", WrittenSHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
			SnapshotChunks: 1, SnapshotLimitBytes: 33554432, WriteAuthority: appdata.WriteAuthorityOnDevice, Verified: true,
		},
	}
}

func TestAppDataWriteRequiresControlLeaseConfirmationAndValidRequest(t *testing.T) {
	c, _, _, auth, lease := desktopFixture(t)
	native := newAppDataWriteNative()
	c.native = native
	command := DesktopAppDataWriteCommand{
		ApplicationID: "opaque", Revision: "catalog", RelativePath: "databases/app.db",
		Statement: "UPDATE items SET name = 'written' WHERE id = 1", ExpectedChanges: new(int64),
		Confirmed: true,
	}
	*command.ExpectedChanges = 1

	unconfirmed := command
	unconfirmed.Confirmed = false
	_, _, err := c.AppDataWrite(context.Background(), lease, unconfirmed)
	require.ErrorIs(t, err, ErrDesktopConfirmationRequired)
	require.Zero(t, native.writeCalls)

	for name, mutate := range map[string]func(*DesktopAppDataWriteCommand){
		"missing app":         func(c *DesktopAppDataWriteCommand) { c.ApplicationID = "" },
		"missing revision":    func(c *DesktopAppDataWriteCommand) { c.Revision = "" },
		"empty path":          func(c *DesktopAppDataWriteCommand) { c.RelativePath = "" },
		"escaping path":       func(c *DesktopAppDataWriteCommand) { c.RelativePath = "../escape.db" },
		"select statement":    func(c *DesktopAppDataWriteCommand) { c.Statement = "SELECT * FROM items" },
		"negative snapshot":   func(c *DesktopAppDataWriteCommand) { c.MaxSnapshotBytes = -1 },
		"oversize snapshot":   func(c *DesktopAppDataWriteCommand) { c.MaxSnapshotBytes = appdata.MaxSQLiteSnapshotBytes + 1 },
		"multiple statements": func(c *DesktopAppDataWriteCommand) { c.Statements = []string{"DELETE FROM items", "DROP TABLE items"} },
		"migration expected": func(c *DesktopAppDataWriteCommand) {
			c.Statement = ""
			c.Statements = []string{"DELETE FROM items"}
			c.ExpectedChanges = new(int64)
		},
	} {
		t.Run(name, func(t *testing.T) {
			bad := command
			mutate(&bad)
			_, _, err := c.AppDataWrite(context.Background(), lease, bad)
			require.ErrorIs(t, err, ErrDesktopInvalidRequest)
		})
	}
	require.Zero(t, native.writeCalls)

	observation := lease
	observation.Control = false
	observation.Ref.SessionID = "observation-only"
	observation, err = c.Open(context.Background(), observation, lease.Epoch, false)
	require.NoError(t, err)
	_, _, err = c.AppDataWrite(context.Background(), observation, command)
	require.ErrorIs(t, err, ErrDesktopAdmission)
	require.Zero(t, native.writeCalls)

	auth.denied = true
	_, _, err = c.AppDataWrite(context.Background(), lease, command)
	require.ErrorIs(t, err, ErrDesktopAdmission)
	require.Zero(t, native.writeCalls)
}

func TestAppDataWriteAppliesPersistsAppliedReceiptAndRecordsUncertainFailure(t *testing.T) {
	c, repo, _, auth, lease := desktopFixture(t)
	native := newAppDataWriteNative()
	c.native = native
	command := DesktopAppDataWriteCommand{
		ApplicationID: "opaque", Revision: "catalog", RelativePath: "databases/app.db",
		Statement: "UPDATE items SET name = 'written' WHERE id = 1", ExpectedChanges: new(int64), Confirmed: true,
	}
	*command.ExpectedChanges = 1
	result, receipt, err := c.AppDataWrite(context.Background(), lease, command)
	require.NoError(t, err)
	require.True(t, result.Verified)
	require.Equal(t, int64(1), result.RowsAffected)
	require.Equal(t, 1, native.writeCalls)
	require.Equal(t, "opaque", native.writeApp)
	require.Equal(t, "catalog", native.writeRev)
	require.Equal(t, "databases/app.db", native.writePath)
	require.Equal(t, "UPDATE items SET name = 'written' WHERE id = 1", native.writeSpec.Statement)
	require.Equal(t, lease.Ref.SessionID, native.writeLeaseID)
	require.Equal(t, "applied", receipt.Outcome)
	require.NotEmpty(t, receipt.CommandID)
	require.NotEmpty(t, receipt.Digest)
	require.NoError(t, repo.Update(context.Background(), func(s *DesktopState) error {
		stored, ok := s.Receipts[receipt.CommandID]
		require.True(t, ok)
		require.Equal(t, receipt, stored)
		return nil
	}))

	// A bounded migration is forwarded as one spec.
	migration := DesktopAppDataWriteCommand{
		ApplicationID: "opaque", Revision: "catalog", RelativePath: "databases/app.db",
		Statements: []string{"CREATE TABLE audit (id INTEGER PRIMARY KEY)", "INSERT INTO audit (id) VALUES (1)"},
		Confirmed:  true,
	}
	native.writeResult.RowsAffected = 1
	_, receipt, err = c.AppDataWrite(context.Background(), lease, migration)
	require.NoError(t, err)
	require.Equal(t, "applied", receipt.Outcome)
	require.Equal(t, migration.Statements, native.writeSpec.Statements)

	// A known expectation mismatch is a definite failure, not an uncertain effect.
	native.writeErr = appdata.ErrUnexpectedChanges
	native.writeResult = DesktopAppDataWriteResult{}
	_, receipt, err = c.AppDataWrite(context.Background(), lease, command)
	require.ErrorIs(t, err, appdata.ErrUnexpectedChanges)
	require.Equal(t, "failed", receipt.Outcome)
	var public *DesktopPublicError
	require.ErrorAs(t, err, &public)
	require.Contains(t, public.Message, "unexpected number of rows")

	// A pre-commit integrity failure is also a definite rollback, not an
	// uncertain effect.
	native.writeErr = appdata.ErrIntegrityCheckFailed
	native.writeResult = DesktopAppDataWriteResult{}
	_, receipt, err = c.AppDataWrite(context.Background(), lease, command)
	require.ErrorIs(t, err, appdata.ErrIntegrityCheckFailed)
	require.Equal(t, "failed", receipt.Outcome)
	require.ErrorAs(t, err, &public)
	require.Contains(t, public.Message, "integrity check failed")

	// Any other native failure leaves an uncertain receipt that is never
	// silently replayed as applied.
	native.writeErr = errors.New("native write connection lost")
	_, receipt, err = c.AppDataWrite(context.Background(), lease, command)
	require.Error(t, err)
	require.Equal(t, "outcome_unknown", receipt.Outcome)

	// A mid-effect revocation is refused after the fact and recorded uncertain.
	native.writeErr = nil
	native.writeResult = DesktopAppDataWriteResult{
		Path: "/home/owner/.config/app/databases/app.db", BackupPath: "/home/owner/.config/app/databases/app.db.dc-backup-test",
		RowsAffected: 1, BytesWritten: 4096, SnapshotBytes: 4096, BackupBytes: 4096,
		SnapshotSHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", BackupSHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", WrittenSHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
		SnapshotChunks: 1, SnapshotLimitBytes: 33554432, WriteAuthority: appdata.WriteAuthorityOnDevice, Verified: true,
	}
	native.afterWrite = func() { auth.denied = true }
	_, receipt, err = c.AppDataWrite(context.Background(), lease, command)
	require.ErrorIs(t, err, ErrDesktopAdmission)
	require.Equal(t, "outcome_unknown", receipt.Outcome)
}

func TestAppDataWriteRejectsMissingOrForeignAuthorityResult(t *testing.T) {
	c, _, _, _, lease := desktopFixture(t)
	native := newAppDataWriteNative()
	native.writeResult.WriteAuthority = ""
	c.native = native
	command := DesktopAppDataWriteCommand{
		ApplicationID: "opaque", Revision: "catalog", RelativePath: "databases/app.db",
		Statement: "DELETE FROM items WHERE id = 1", Confirmed: true,
	}
	_, receipt, err := c.AppDataWrite(context.Background(), lease, command)
	require.ErrorIs(t, err, ErrDesktopAppDataWriteFailed)
	require.Equal(t, "outcome_unknown", receipt.Outcome, "a result without on-device authority is not trustworthy")
}
