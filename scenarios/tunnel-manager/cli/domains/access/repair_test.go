package access

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestRepairReportTellsPlansFromDeeds(t *testing.T) {
	step := &accessv1.RepairStep{Hostname: "a.example.com", Action: accessv1.RepairAction_REPAIR_ACTION_REMOVE_APPLICATION,
		Outcome: accessv1.RepairOutcome_REPAIR_OUTCOME_DONE, Detail: "Why.", SavedId: "s1"}
	audit := &accessv1.AuditAccessResponse{AsksCount: 1}

	done := repairReport(false, &accessv1.RepairAccessResponse{Steps: []*accessv1.RepairStep{step}, Audit: audit})
	require.Equal(t, []string{"a.example.com — remove its Access application: done. Why. [saved as s1]"}, done.Changes)
	require.NotContains(t, strings.Join(done.Result, " "), "nothing was changed")

	require.Contains(t, repairReport(true, &accessv1.RepairAccessResponse{Steps: []*accessv1.RepairStep{step}, Audit: audit}).Result, "Only a plan; nothing was changed.")
	require.Contains(t, repairReport(false, &accessv1.RepairAccessResponse{Audit: audit}).Result, "Nothing to repair.")
}

func TestHistoryShowsWhatCanBePutBack(t *testing.T) {
	at := timestamppb.New(time.Unix(1, 0))
	report := historyReport(&accessv1.GetAccessHistoryResponse{
		Saved:  []*accessv1.SavedApplication{{Id: "s1", Application: &accessv1.AccessApplication{Name: "demo", Address: "a.example.com"}, SavedAt: at}},
		Closed: []*accessv1.Closure{{Hostname: "b.example.com", Reason: "It was open.", ComesBack: "Once it asks.", ClosedAt: at}},
	})
	text := strings.Join(append(report.Summary, report.Results...), "\n")
	require.Contains(t, text, "No look since")
	require.Contains(t, text, "[s1]")
	require.Contains(t, text, "b.example.com. It was open. Once it asks.")
}
