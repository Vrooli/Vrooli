// Package heldcopy describes the owner-only calls relayed to Data Backup Manager.
// The descriptor list is also the relay allowlist. A new upstream procedure
// requires a deliberate decision here before a browser can reach it.
package heldcopy

import (
	"net/http"

	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/heldcopy/heldcopy_v1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
)

func endpoint(id, path, summary, description string) module.EndpointDescriptor {
	return module.EndpointDescriptor{
		ID: id, Path: path, Method: http.MethodPost, Summary: summary,
		Description: description, Category: "recovery",
	}
}

var Endpoints = []module.EndpointDescriptor{
	endpoint("heldcopy_describe", rpc.HeldCopyServiceDescribeCopyProcedure, "Inspect a mounted backup", "Ask Data Backup Manager which backup is in a folder on this computer."),
	endpoint("heldcopy_list", rpc.HeldCopyServiceListCopyProcedure, "List backup contents", "List items available for recovery from the mounted backup."),
	endpoint("heldcopy_start", rpc.HeldCopyServiceStartRecoveryProcedure, "Recover selected items", "Recover the selected items into new folders and verify the recovered copies."),
	endpoint("heldcopy_get", rpc.HeldCopyServiceGetRecoveryProcedure, "Check a recovery", "Read the results and the verification status of each selected item."),
}
