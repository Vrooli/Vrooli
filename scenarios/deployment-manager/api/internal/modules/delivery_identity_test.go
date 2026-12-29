package modules

import (
	"deployment-manager/internal/testutil"
	"github.com/stretchr/testify/require"
	"testing"
)

// Simulate an existing ledger entirely in memory. Legacy rows must survive two
// initializations and distinct refreshed observations must remain reviewable.
func TestUpgradePreservesTargetAndApprovalHistory(t *testing.T) {
	db := testutil.OpenSQLite(t)
	db.SetMaxOpenConns(1)
	_, err := db.Exec(`
	CREATE TABLE profile_required_targets(
		profile_id TEXT NOT NULL,ramp TEXT NOT NULL,platform TEXT NOT NULL,os TEXT NOT NULL,
		device_kind INTEGER NOT NULL,PRIMARY KEY(profile_id,ramp,platform,os,device_kind));
	CREATE TABLE deployment_approvals(
		id TEXT PRIMARY KEY,profile_id TEXT NOT NULL,git_commit_hash TEXT NOT NULL,platform TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',approved_by TEXT,approved_at TIMESTAMP,notes TEXT,validation_id TEXT,
		created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(profile_id,git_commit_hash,platform));
	INSERT INTO profile_required_targets VALUES ('p','scenario-to-desktop','desktop','windows',1);
	INSERT INTO deployment_approvals (id,profile_id,git_commit_hash,platform,status,validation_id) VALUES ('old','p','commit','desktop','rejected','old-run');`)
	require.NoError(t, err)
	for range 2 {
		require.NoError(t, Initialize(t.Context(), db))
	}
	var scope, status string
	require.NoError(t, db.QueryRow("SELECT installation_scope FROM profile_required_targets WHERE profile_id='p'").Scan(&scope))
	require.Empty(t, scope, "historical rows cannot attest a scope")
	require.NoError(t, db.QueryRow("SELECT status FROM deployment_approvals WHERE id='old'").Scan(&status))
	require.Equal(t, "rejected", status)
	_, err = db.Exec(`INSERT INTO profile_required_targets VALUES
		('p','scenario-to-desktop','desktop','windows',1,'win-x64','amd64','nsis','current-user'),
		('p','scenario-to-desktop','desktop','windows',1,'win-x64','amd64','nsis','all-users');
		INSERT INTO deployment_approvals (id,profile_id,git_commit_hash,platform,validation_id)
		VALUES ('new','p','commit','desktop','new-run')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO deployment_approvals(id,profile_id,git_commit_hash,platform,validation_id) VALUES('duplicate','p','commit','desktop','new-run')`)
	require.Error(t, err)
	_, err = db.Exec(`INSERT INTO deployment_approvals(id,profile_id,git_commit_hash,platform,validation_id) VALUES('plugin','p','commit','tool','plugin-run')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO deployment_approvals(id,profile_id,git_commit_hash,platform) VALUES('duplicate-plugin','p','commit','tool')`)
	require.Error(t, err)
}
