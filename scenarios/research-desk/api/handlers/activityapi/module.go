package activityapi

import (
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"

	"research-desk/internal/module"

	activityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/activity/activity_v1connect"
)

// Module mounts the activity Connect service.
func Module(deps Deps) module.Module {
	path, handler := activityconnect.NewActivityServiceHandler(NewHandler(deps))
	return module.Module{
		Name: "activity",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
		},
		Endpoints: Endpoints,
	}
}

const curlBase = "curl http://localhost:${API_PORT}/vrooli.research_desk.v1.activity.ActivityService/"

var unreadableHome = module.ErrorDesc{Status: 412, Code: "failed_precondition", Description: "The research home cannot be read; the message names the path"}

// Endpoints describes the activity surface. Paths come from the generated
// procedure constants, so a renamed RPC breaks this file at compile time.
var Endpoints = []module.EndpointDescriptor{
	{
		ID:          "activity_overview",
		Path:        activityconnect.ActivityServiceGetOverviewProcedure,
		Method:      "POST",
		Summary:     "What is moving",
		Description: "State counts (live, paused and limited apart), commissions with a supervisor window open, overlapping commissions and the lenses read, derived from the research home, Codex session records and the process table.",
		Category:    "activity",
		Errors:      []module.ErrorDesc{unreadableHome},
		Examples:    []module.Example{{Name: "Overview", Curl: curlBase + "GetOverview -H 'Content-Type: application/json' -d '{}'"}},
	},
	{
		ID:          "activity_commissions",
		Path:        activityconnect.ActivityServiceListCommissionsProcedure,
		Method:      "POST",
		Summary:     "List commissions",
		Description: "Every commission folder with its derived state, topics, times and claim, newest last write first; optionally filtered by state.",
		Category:    "activity",
		Errors:      []module.ErrorDesc{unreadableHome},
		Examples:    []module.Example{{Name: "Running commissions", Curl: curlBase + "ListCommissions -H 'Content-Type: application/json' -d '{\"states\":[\"COMMISSION_STATE_LIVE\"]}'"}},
	},
	{
		ID:          "activity_commission",
		Path:        activityconnect.ActivityServiceGetCommissionProcedure,
		Method:      "POST",
		Summary:     "One commission",
		Description: "One commission with every session match, its files, run folders and the read sets of its scheduler and owners measured against limits.json.",
		Category:    "activity",
		Errors:      []module.ErrorDesc{unreadableHome, {Status: 404, Code: "not_found", Description: "No commission folder with that id"}},
		Examples:    []module.Example{{Name: "Programme three", Curl: curlBase + "GetCommission -H 'Content-Type: application/json' -d '{\"id\":\"programme-three-20261111\"}'"}},
	},
	{
		ID:          "activity_commission_run_tree",
		Path:        activityconnect.ActivityServiceGetCommissionRunTreeProcedure,
		Method:      "POST",
		Summary:     "Commission run hierarchy",
		Description: "Resolves the commission's exact managed run ID or exact Web Console session/thread association, then reads Agent Manager's bounded hierarchy. Missing and ambiguous bindings, unavailable trees, partial ledger facts and tree truncation remain explicit.",
		Category:    "activity",
		Errors:      []module.ErrorDesc{unreadableHome, {Status: 404, Code: "not_found", Description: "No commission folder with that id"}},
		Examples:    []module.Example{{Name: "Commission hierarchy", Curl: curlBase + "GetCommissionRunTree -H 'Content-Type: application/json' -d '{\"id\":\"programme-three-20261111\"}'"}},
	},
	{
		ID:          "activity_commission_supervision_hierarchy",
		Path:        activityconnect.ActivityServiceGetCommissionSupervisionHierarchyProcedure,
		Method:      "POST",
		Summary:     "Commission supervision hierarchy",
		Description: "Reads the exact complete Agent Manager tree first, then joins each exact managed actor home and its retained episodes. Actor, parent, manager role, Research Desk role, mode dwell, and per-episode Agent Manager effort remain separate; incomplete evidence stays unknown.",
		Category:    "activity",
		Errors:      []module.ErrorDesc{unreadableHome, {Status: 404, Code: "not_found", Description: "No commission folder with that id"}},
		Examples:    []module.Example{{Name: "Supervision hierarchy", Curl: curlBase + "GetCommissionSupervisionHierarchy -H 'Content-Type: application/json' -d '{\"id\":\"programme-three-20261111\"}'"}},
	},
	{
		ID:          "activity_managed_child_result",
		Path:        activityconnect.ActivityServiceGetManagedChildResultProcedure,
		Method:      "POST",
		Summary:     "Managed child result evidence",
		Description: "Proves one child is a unique member of the commission's complete exact run tree, checks its exact direct-parent contract binding, and reads that exact run's result. report_valid means only that the Desk-owned report envelope and assignment identity are valid. Report v2 artifact refs are checked by Agent Manager against current stored bytes and the exact child run; verified means byte integrity only. Research Model/Reach reports per-reference receipt validity against canonical bytes and the latest reading; this does not mean the gate passed, the receipt is fresh relative to the child, or progress occurred. A required-result dimension is verified only by its explicitly frozen Research Desk landing role rule; a landing pass does not imply gate pass or research progress.",
		Category:    "activity",
		Errors:      []module.ErrorDesc{unreadableHome, {Status: 404, Code: "not_found", Description: "No commission folder with that id"}, {Status: 400, Code: "invalid_argument", Description: "commission_id, child_run_id and contract_id are required"}},
		Examples:    []module.Example{{Name: "Child result evidence", Curl: curlBase + "GetManagedChildResult -H 'Content-Type: application/json' -d '{\"commission_id\":\"programme-three-20261111\",\"child_run_id\":\"789f4a02-8838-4c09-a6cb-6c67b65208fd\",\"contract_id\":\"research:topic:stream\"}'"}},
	},
	{
		ID:          "activity_commission_run_tree_effort_window",
		Path:        activityconnect.ActivityServiceGetCommissionRunTreeEffortWindowProcedure,
		Method:      "POST",
		Summary:     "Commission hierarchy effort window",
		Description: "Reads Agent Manager effort for an explicit half-open UTC interval after resolving the exact retained commission root. This reports runtime effort and does not attribute work to a particular research episode or supervisor mode.",
		Category:    "activity",
		Errors:      []module.ErrorDesc{unreadableHome, {Status: 404, Code: "not_found", Description: "No commission folder with that id"}, {Status: 400, Code: "invalid_argument", Description: "from and to must form a positive interval no longer than 90 days"}},
		Examples:    []module.Example{{Name: "Commission effort window", Curl: curlBase + "GetCommissionRunTreeEffortWindow -H 'Content-Type: application/json' -d '{\"id\":\"programme-three-20261111\",\"from\":\"2026-12-01T00:00:00Z\",\"to\":\"2026-12-02T00:00:00Z\"}'"}},
	},
	{
		ID:          "activity_supervision_episode_manager_effort_window",
		Path:        activityconnect.ActivityServiceGetSupervisionEpisodeManagerEffortWindowProcedure,
		Method:      "POST",
		Summary:     "Manager effort during a supervision episode",
		Description: "Reads one retained supervision episode by exact commission, actor run and episode IDs. A nested actor is resolved under the configured Research Desk actors home and is joined only after unique membership on a complete commission run tree. Legacy root episodes remain in the commission home.",
		Category:    "activity",
		Errors:      []module.ErrorDesc{unreadableHome, {Status: 404, Code: "not_found", Description: "No commission folder with that id"}},
		Examples:    []module.Example{{Name: "Episode manager effort", Curl: curlBase + "GetSupervisionEpisodeManagerEffortWindow -H 'Content-Type: application/json' -d '{\"id\":\"programme-three-20261111\",\"actor_run_id\":\"789f4a02-8838-4c09-a6cb-6c67b65208fd\",\"episode\":\"owner-a-iteration-1\"}'"}},
	},
	{
		ID:          "activity_topics",
		Path:        activityconnect.ActivityServiceListTopicsProcedure,
		Method:      "POST",
		Summary:     "List topics",
		Description: "Every topic with its last activity, the commissions naming it and mission_check.py's workstream summary.",
		Category:    "activity",
		Errors:      []module.ErrorDesc{unreadableHome},
		Examples:    []module.Example{{Name: "Topics", Curl: curlBase + "ListTopics -H 'Content-Type: application/json' -d '{}'"}},
	},
	{
		ID:          "activity_changes",
		Path:        activityconnect.ActivityServiceGetChangesProcedure,
		Method:      "POST",
		Summary:     "Changes since the last look or a time",
		Description: "New ledger text, changed checkpoints, showcase lines, workstream status changes and files written since the operator's previous look (OperatorService.MarkSeen) at a commission or topic; with since, files and checkpoints written after that time. with neither, the last 24 hours. baseline and baseline_kind say which.",
		Category:    "activity",
		Errors:      []module.ErrorDesc{unreadableHome, {Status: 404, Code: "not_found", Description: "No commission or topic with that id"}},
		Examples:    []module.Example{{Name: "Commission changes", Curl: curlBase + "GetChanges -H 'Content-Type: application/json' -d '{\"subject\":\"CHANGE_SUBJECT_COMMISSION\",\"id\":\"programme-three-20261111\"}'"}},
	},
}
