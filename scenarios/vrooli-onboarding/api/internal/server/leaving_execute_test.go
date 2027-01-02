package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
)

func TestLeavingManagedExecutionNeedsSeparateApprovalThenRemovesSandboxAndKeepsWork(t *testing.T) {
	server, _ := setupFixture(t)
	t.Setenv("VROOLI_ROOT", testutil.Checkout())
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_HOME", filepath.Join(home, ".vrooli"))
	t.Setenv("XDG_STATE_HOME", "")
	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		t.Fatal(err)
	}
	owned := filepath.Join(home, "owned", "file.txt")
	testutil.Write(t, owned, "owned by vrooli")
	work := filepath.Join(home, ".vrooli", "apps", "made.txt")
	testutil.Write(t, work, "customer work")
	record, err := json.Marshal(map[string]any{"version": 2, "prefix": filepath.Join(home, ".vrooli"), "entries": []any{
		map[string]any{"scope": "runtime", "kind": "file", "path": owned, "prefix": filepath.Dir(owned)},
		map[string]any{"scope": "runtime", "kind": "directory", "path": filepath.Dir(work), "prefix": filepath.Join(home, ".vrooli")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(home, ".vrooli", "state", "install-record.json"), string(record))
	// Default retain data: keep_data unset still keeps customer work.
	code, plan := ask(t, server, setupService+"PlanLeaving", &setupv1.PlanLeavingRequest{Target: "local", Scope: "runtime"}, &setupv1.PlanLeavingResponse{})
	if code != http.StatusOK || plan.GetPlanId() == "" || !plan.GetKeepData() || len(plan.GetStays()) == 0 {
		t.Fatalf("PlanLeaving = %d, %v", code, plan)
	}
	code, confirm := ask(t, server, setupService+"ConfirmLeaving", &setupv1.ConfirmLeavingRequest{Target: "local", PlanId: plan.GetPlanId(), ReviewVersion: plan.GetReviewVersion(), ConfirmName: hostname}, &setupv1.ConfirmLeavingResponse{})
	if code != http.StatusOK || confirm.GetApplyCommand() == "" {
		t.Fatalf("ConfirmLeaving = %d, %v", code, confirm)
	}
	if _, err := os.Stat(owned); err != nil {
		t.Fatalf("confirm removed the frozen file: %v", err)
	}
	// Confirmation alone never authorizes deletion.
	if code, _ := ask(t, server, setupService+"ExecuteLeaving", &setupv1.ExecuteLeavingRequest{Target: "local", PlanId: plan.GetPlanId(), ReviewVersion: plan.GetReviewVersion(), ConfirmName: hostname, Scope: "runtime"}, &setupv1.ExecuteLeavingResponse{}); code != http.StatusBadRequest {
		t.Fatalf("ExecuteLeaving without approval = %d, want 400", code)
	}
	if _, err := os.Stat(owned); err != nil {
		t.Fatalf("unapproved execute removed the file: %v", err)
	}
	// Remote targets are refused and remove nothing.
	if code, _ := ask(t, server, setupService+"ExecuteLeaving", &setupv1.ExecuteLeavingRequest{Target: "node-1", PlanId: plan.GetPlanId(), ReviewVersion: plan.GetReviewVersion(), ConfirmName: hostname, Scope: "runtime", ApproveIrreversible: true}, &setupv1.ExecuteLeavingResponse{}); code != http.StatusBadRequest {
		t.Fatalf("remote ExecuteLeaving = %d, want 400", code)
	}
	// Separate explicit irreversible approval performs the real removal on the
	// disposable fixture and independently observes what remains.
	code, result := ask(t, server, setupService+"ExecuteLeaving", &setupv1.ExecuteLeavingRequest{
		Target: "local", PlanId: plan.GetPlanId(), ReviewVersion: plan.GetReviewVersion(), ConfirmName: hostname,
		Scope: "runtime", ApproveIrreversible: true,
	}, &setupv1.ExecuteLeavingResponse{})
	if code != http.StatusOK || !result.GetComplete() || result.GetOutcome() != setupv1.LeavingExecutionOutcome_LEAVING_EXECUTION_OUTCOME_REMOVED {
		t.Fatalf("ExecuteLeaving = %d, %v", code, result)
	}
	if _, err := os.Stat(owned); !os.IsNotExist(err) {
		t.Fatalf("owned file still exists: %v", err)
	}
	if data, err := os.ReadFile(work); err != nil || string(data) != "customer work" {
		t.Fatalf("customer work = %q, %v", data, err)
	}
	if len(result.GetRetained()) == 0 || len(result.GetReinstall()) == 0 || len(result.GetRemoved()) == 0 {
		t.Fatalf("execution result missing removal/retained/reinstall evidence: %v", result)
	}
	// Independent read-only verification confirms the effect without removal.
	code, checked := ask(t, server, setupService+"VerifyLeaving", &setupv1.VerifyLeavingRequest{
		Target: "local", PlanId: plan.GetPlanId(), ReviewVersion: plan.GetReviewVersion(), Scope: "runtime",
	}, &setupv1.VerifyLeavingResponse{})
	if code != http.StatusOK || !checked.GetComplete() || len(checked.GetRemaining()) != 0 || len(checked.GetRemoved()) != 1 {
		t.Fatalf("VerifyLeaving = %d, %v", code, checked)
	}
	// A stale approval (same bytes, changed contents) is refused.
	code, fresh := ask(t, server, setupService+"PlanLeaving", &setupv1.PlanLeavingRequest{Target: "local", Scope: "runtime"}, &setupv1.PlanLeavingResponse{})
	if code != http.StatusOK {
		t.Fatalf("fresh PlanLeaving = %d", code)
	}
	other := filepath.Join(home, "owned", "other.txt")
	testutil.Write(t, other, "owned by vrooli")
	record2, _ := json.Marshal(map[string]any{"version": 2, "prefix": filepath.Join(home, ".vrooli"), "entries": []any{
		map[string]any{"scope": "runtime", "kind": "file", "path": other, "prefix": filepath.Dir(other)},
	}})
	testutil.Write(t, filepath.Join(home, ".vrooli", "state", "install-record.json"), string(record2))
	code, stalePlan := ask(t, server, setupService+"PlanLeaving", &setupv1.PlanLeavingRequest{Target: "local", Scope: "runtime"}, &setupv1.PlanLeavingResponse{})
	if code != http.StatusOK {
		t.Fatalf("stale fixture PlanLeaving = %d", code)
	}
	testutil.Write(t, other, "owned by OTHER!")
	code, _ = ask(t, server, setupService+"ExecuteLeaving", &setupv1.ExecuteLeavingRequest{
		Target: "local", PlanId: stalePlan.GetPlanId(), ReviewVersion: stalePlan.GetReviewVersion(), ConfirmName: hostname,
		Scope: "runtime", ApproveIrreversible: true,
	}, &setupv1.ExecuteLeavingResponse{})
	if code != http.StatusBadRequest {
		t.Fatalf("stale ExecuteLeaving = %d, want 400", code)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("stale approval removed file: %v", err)
	}
	_ = fresh
}
