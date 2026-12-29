package heldcopy

import (
	"data-backup-manager/internal/modulecontract"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/heldcopy/heldcopy_v1connect"
)

func endpoint(id, procedure, summary, description string, request, response map[string]string) modulecontract.EndpointDescriptor {
	return modulecontract.ConnectEndpoint("heldcopy_"+id, procedure, summary, description, "heldcopy",
		&modulecontract.Schema{Type: "object", Properties: request},
		&modulecontract.Schema{Type: "object", Properties: response},
		[]modulecontract.ErrorDesc{
			{Status: 401, Code: "unauthenticated", Description: "Sign in as the owner"},
			{Status: 403, Code: "permission_denied", Description: "Only an independently verified owner may inspect or recover a backup"},
			{Status: 503, Code: "unavailable", Description: "The drive or recovery record could not be read"},
		}, nil)
}

var Endpoints = []modulecontract.EndpointDescriptor{
	endpoint("describe", rpc.HeldCopyServiceDescribeCopyProcedure, "Identify a backup folder", "Check the bundle and repository identity without opening the backup.",
		map[string]string{"folder": "string (required)"}, map[string]string{"backup": "Backup"}),
	endpoint("list", rpc.HeldCopyServiceListCopyProcedure, "See what a backup holds", "Read the newest complete saved item per app and name. The preview identifies whether this backup will need attaching.",
		map[string]string{"folder": "string (required)"}, map[string]string{"backup": "Backup", "items": "[]SavedItem", "unread": "int64", "plan_digest": "string", "needs_attachment": "bool", "output_root": "string"}),
	endpoint("recover", rpc.HeldCopyServiceStartRecoveryProcedure, "Recover selected files", "Confirm a preview. Attach the backup if necessary and restore each selection to a new private directory. Existing app files stay in place.",
		map[string]string{"folder": "string (required)", "plan_digest": "string (required)", "snapshot_ids": "[]string (required)", "idempotency_key": "string (required)"}, map[string]string{"recovery": "Recovery"}),
	endpoint("status", rpc.HeldCopyServiceGetRecoveryProcedure, "Follow a recovery", "Read one recovery or the latest one. Each item reports its verified location or its own failure.",
		map[string]string{"id": "string"}, map[string]string{"recovery": "Recovery"}),
}
