package commitments

import (
	c "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments/commitments_v1connect"
	"personal-planner/internal/module"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "commitments_list", Path: c.CommitmentsServiceListCommitmentsProcedure, Method: "POST", Summary: "List commitments", Description: "Lists explicit promises and their current lifecycle state.", Category: "commitments"},
	{ID: "commitments_list_revisions", Path: c.CommitmentsServiceListCommitmentRevisionsProcedure, Method: "POST", Summary: "List commitment revisions", Description: "Lists the original promise and accepted revisions from oldest to newest.", Category: "commitments"},
	{ID: "commitments_create", Path: c.CommitmentsServiceCreateCommitmentProcedure, Method: "POST", Summary: "Create commitment", Description: "Records a proposed or active promise without inventing acknowledgment.", Category: "commitments"},
	{ID: "commitments_update_state", Path: c.CommitmentsServiceUpdateCommitmentStateProcedure, Method: "POST", Summary: "Update commitment state", Description: "Moves a commitment through its explicit lifecycle.", Category: "commitments"},
	{ID: "commitments_revise", Path: c.CommitmentsServiceReviseCommitmentProcedure, Method: "POST", Summary: "Revise commitment", Description: "Stores a new promise revision while retaining the original boundary.", Category: "commitments"},
	{ID: "commitments_get_work_links", Path: c.CommitmentsServiceGetCommitmentWorkLinksProcedure, Method: "POST", Summary: "Get commitment work links", Description: "Lists linked existing Work identities and their relationship revision.", Category: "commitments"},
	{ID: "commitments_replace_work_links", Path: c.CommitmentsServiceReplaceCommitmentWorkLinksProcedure, Method: "POST", Summary: "Replace commitment work links", Description: "Replaces linked existing Work identities with optimistic revision safety.", Category: "commitments"},
	{ID: "commitments_link", Path: c.CommitmentsServiceLinkCommitmentProcedure, Method: "POST", Summary: "Link commitment", Description: "Sets the goal a promise serves and the Portfolio ref it follows.", Category: "commitments"},
	{ID: "commitments_resolve_upstream", Path: c.CommitmentsServiceResolveUpstreamChangeProcedure, Method: "POST", Summary: "Resolve upstream change", Description: "Accepts Portfolio's new date into the promise or keeps the promised date, and accepts the Portfolio facts locally.", Category: "commitments"},
	{ID: "commitments_list_for_work", Path: c.CommitmentsServiceListCommitmentsForWorkProcedure, Method: "POST", Summary: "List commitments for work", Description: "Lists the promises a work item contributes to.", Category: "commitments"},
}
