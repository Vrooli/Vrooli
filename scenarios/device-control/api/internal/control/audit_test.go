package control

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/audit"
)

func auditRecords(t *testing.T, s *Service) []Audit {
	t.Helper()
	return auditForDevice(t, s, "")
}
func auditForDevice(t *testing.T, s *Service, id string) []Audit {
	t.Helper()
	h, err := s.ListAudit(t.Context(), "", id)
	require.NoError(t, err)
	require.Zero(t, h.LostWrites)
	return h.Records
}

func TestAuditJournalAppliesSessionAndDeviceFiltersAfterCanceledWrite(t *testing.T) {
	for _, store := range []string{"memory", "sqlite"} {
		t.Run(store, func(t *testing.T) {
			s := new(Service)
			if store == "sqlite" {
				s, _ = testService(t)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			event := Audit{ID: "first", Actor: "human", DeviceID: "tv", LeaseID: "a", Verb: "input", Outcome: "ok", Details: map[string]string{"input": "remote"}, CreatedAt: time.Now().UTC(), Interactive: true, RedactionVerified: true}
			s.journal.Append(ctx, event)
			event.Details["input"] = "changed"
			event.ID = "other-session"
			event.LeaseID = "b"
			s.journal.Append(ctx, event)
			event.ID = "other-device"
			event.DeviceID = "phone"
			s.journal.Append(ctx, event)
			all := auditRecords(t, s)
			require.Len(t, all, 3)
			require.Equal(t, event, all[0])
			require.Equal(t, "other-session", all[1].ID)
			all[2].Details["input"] = "rewrite"
			single, err := s.ListAudit(t.Context(), "a", "tv")
			require.NoError(t, err)
			require.Len(t, single.Records, 1)
			require.Equal(t, "remote", single.Records[0].Details["input"])
			require.False(t, single.Records[0].EvidenceBacked)
			none, err := s.ListAudit(t.Context(), "a", "phone")
			require.NoError(t, err)
			require.Empty(t, none.Records)
			require.NotNil(t, none.Records)
		})
	}
}

func TestAuditJournalRejectsBrokenHistoryWithoutFallback(t *testing.T) {
	s, db := testService(t)
	ctx := t.Context()
	v := Audit{ID: "receipt", CreatedAt: time.Now().UTC()}
	s.journal.Append(ctx, v)
	s.journal.Append(coredb.WithTestMode(ctx), v) // duplicate key on the test route
	require.Len(t, auditRecords(t, s), 1)
	testHistory, err := s.ListAudit(coredb.WithTestMode(ctx), "", "")
	require.NoError(t, err)
	require.Equal(t, uint64(1), testHistory.LostWrites)
	s.journal.Append(ctx, v)
	history, err := s.ListAudit(ctx, "", "")
	require.NoError(t, err)
	require.Equal(t, uint64(1), history.LostWrites)
	for _, stmt := range []string{
		"UPDATE device_control_audits SET details_json='private fixture'",
		"UPDATE device_control_audits SET details_json='',created_at='bad-date'",
		"UPDATE device_control_audits SET redaction_verified=5",
		"DROP TABLE device_control_audits",
	} {
		_, err = db.ExecContext(ctx, stmt)
		require.NoError(t, err)
		history, err = s.ListAudit(ctx, "", "")
		require.ErrorIs(t, err, audit.ErrUnavailable)
		require.Empty(t, history.Records)
	}
}
