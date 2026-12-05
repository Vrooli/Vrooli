package access

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
)

func TestScheduledTeamCompactionRotatesOnlyThroughCurrentEligibleScopes(t *testing.T) {
	ctx := t.Context()
	db := databasetest.NewSQLite(t)
	_, err := db.ExecContext(ctx, Schema()+`
CREATE TABLE scopes(id TEXT PRIMARY KEY);
INSERT INTO scopes VALUES ('agent-memory'),('team-a'),('team-expired'),('team-no-facet'),('team-z');
CREATE TABLE facet_policies(scope TEXT, compaction_eligible INTEGER);
INSERT INTO facet_policies VALUES ('agent-memory',1),('team-a',1),('team-expired',1),('team-no-facet',0),('team-z',1);
`)
	require.NoError(t, err)
	repo := NewSQLiteRepository(db, db)
	now := time.Now()
	for _, scope := range []string{"team-a", "team-expired", "team-no-facet", "team-z"} {
		until := now.Add(time.Hour)
		if scope == "team-expired" {
			until = now.Add(-time.Hour)
		}
		_, err := repo.Replace(ctx, scope, Policy{
			Mode: Team, Tenant: "tenant", Owner: "operator",
			OwnerProvider: string(identity.SourceScenarioAuthenticator), ValidUntil: until,
		}, 0, "operator", "scheduled compaction fixture", now)
		require.NoError(t, err)
	}
	var cursor string
	for _, want := range []string{"team-a", "team-z", "team-a"} {
		next, err := repo.NextTeamCompactionScope(ctx, cursor)
		require.NoError(t, err)
		require.Equal(t, want, next)
		cursor = next
	}
}
