package artifacts

import (
	"vrooli-bridge/internal/module"

	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts/artifacts_v1connect"
)

var folderErrors = []module.ErrorDesc{
	{Status: 400, Code: "invalid_argument", Description: "A path, time or id cannot be used. The message names the field"},
	{Status: 401, Code: "unauthenticated", Description: "A person, or an app with vrooli-bridge:dispatch, is required"},
	{Status: 403, Code: "permission_denied", Description: "The computer has not allowed files at that path"},
	{Status: 404, Code: "not_found", Description: "Unknown computer or transfer"},
	{Status: 409, Code: "already_exists", Description: "The key was used for another folder"},
	{Status: 412, Code: "failed_precondition", Description: "The computer was removed"},
}

func folderEndpoint(id, path, summary, description string, request map[string]string) module.EndpointDescriptor {
	return module.EndpointDescriptor{
		ID: id, Path: path, Method: "POST", Summary: summary, Description: description, Category: "artifacts",
		Request:  &module.Schema{Type: "object", Properties: request},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"transfer": "FolderTransfer: id, state (sending, sent, returning, home, waiting, failed), reason, place, bytes, done_bytes"}},
		Errors:   folderErrors,
	}
}

func folderContentEndpoint(id, method, path, summary, description string, request, response module.RESTPayload) module.EndpointDescriptor {
	return module.EndpointDescriptor{
		ID: id, Path: FolderRoute + path, Method: method, Summary: summary, Description: description, Category: "artifacts",
		Errors: []module.ErrorDesc{
			{Status: 401, Code: "unauthenticated", Description: "The X-Bridge-* proof of a joined node is required"},
			{Status: 409, Code: "refused", Description: "JSON {reason, detail}; the reasons are listed in api-core/folders"},
		},
		RESTException: &module.RESTException{
			Reason:        module.RESTReasonOpsProbe,
			Note:          "Node-facing. Contents travel as raw 2 MiB blocks with their hash in a header, which a generated client cannot stream or resume.",
			ProtoPayloads: &module.RESTProtoPayloads{Request: request, Response: response, Error: module.RESTPayload{Transport: "json", Conformance: "external_shape"}},
		},
	}
}

var (
	noPayload    = module.RESTPayload{Transport: "none", Conformance: "none"}
	blockPayload = module.RESTPayload{Transport: "binary", Conformance: "transport_only"}
	notePayload  = module.RESTPayload{Transport: "json", Conformance: "external_shape"}
)

// folderEndpoints describes folder transfers: what people and apps call, and
// what nodes call to move the contents.
var folderEndpoints = []module.EndpointDescriptor{
	folderEndpoint("artifacts_send_folder", artifactsconnect.ArtifactsServiceSendFolderProcedure,
		"Send a folder to a computer", "Copies a folder on this computer to a joined one, resuming after a lost connection. Every file is read back there before it appears. Answers at once; read the transfer by id. The same key returns the same transfer.",
		map[string]string{"idempotency_key": "string (required)", "node_id": "string (required)", "here_path": "full path on this computer (required)", "there_path": "name in the node's files folder, or a full path with full control (required)", "if_there": "refuse (default), replace or keep_both"}),
	folderEndpoint("artifacts_return_folder", artifactsconnect.ArtifactsServiceReturnFolderProcedure,
		"Bring a folder back from a computer", "Copies a folder from a joined computer to this one. With leave_at it is only prepared: at that time the node sends it by itself, to standby_node_id when this computer does not answer.",
		map[string]string{"idempotency_key": "string (required)", "node_id": "string (required)", "there_path": "string (required)", "here_path": "full path on this computer (required)", "if_there": "refuse (default), replace or keep_both", "leave_at": "timestamp", "standby_node_id": "string", "expect_bytes": "int64", "leave_out_home": "bool, for . as there_path: leave out folders that were sent, came home and have not changed since"}),
	folderEndpoint("artifacts_start_folder_return", artifactsconnect.ArtifactsServiceStartFolderReturnProcedure,
		"Bring a prepared folder back now", "Starts a return that was prepared with leave_at.", map[string]string{"id": "string (required)"}),
	folderEndpoint("artifacts_change_folder_return", artifactsconnect.ArtifactsServiceChangeFolderReturnProcedure,
		"Change when a prepared folder leaves", "Moves the time, or names another computer to hold the files. Both computers learn it when they next answer.",
		map[string]string{"id": "string (required)", "leave_at": "timestamp (required)", "standby_node_id": "string, empty for none", "expect_bytes": "int64"}),
	folderEndpoint("artifacts_get_folder_transfer", artifactsconnect.ArtifactsServiceGetFolderTransferProcedure,
		"Read a folder transfer", "State, progress, and where the files are.", map[string]string{"id": "string (required)"}),
	folderEndpoint("artifacts_cancel_folder_transfer", artifactsconnect.ArtifactsServiceCancelFolderTransferProcedure,
		"Cancel a folder transfer", "Stops it and removes what was staged on every computer, including files another computer holds. A folder that already arrived stays.", map[string]string{"id": "string (required)"}),
	folderEndpoint("artifacts_remove_sent_folder", artifactsconnect.ArtifactsServiceRemoveSentFolderProcedure,
		"Remove a sent folder from the node", "Removes the folder a finished send made in the node's files folder, with all that is in it now. It stays when it was there before, replaced another one, or no longer carries the transfer's mark; stays_because says so.", map[string]string{"id": "string (required)"}),
	{
		ID: "artifacts_list_folder_transfers", Path: artifactsconnect.ArtifactsServiceListFolderTransfersProcedure, Method: "POST", Category: "artifacts",
		Summary: "List folder transfers", Description: "Newest first.",
		Request:  &module.Schema{Type: "object", Properties: map[string]string{"node_id": "string", "unfinished": "bool", "limit": "int32"}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"transfers": "array<FolderTransfer>"}},
		Errors:   folderErrors,
	},
	{
		ID: "artifacts_check_folder_places", Path: artifactsconnect.ArtifactsServiceCheckFolderPlacesProcedure, Method: "POST", Category: "artifacts",
		Summary: "Check where files could go", Description: "Says whether files of this size fit on this computer and on another one, before anything is rented or ended.",
		Request:  &module.Schema{Type: "object", Properties: map[string]string{"bytes": "int64", "here_path": "string (required)", "standby_node_id": "string"}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"places": "array<FolderPlace>: kind (here, standby), usable, reason, needs_bytes, has_bytes"}},
		Errors:   folderErrors,
	},
	folderContentEndpoint("artifacts_folder_hello", "GET", "hello", "Check that a node is recognised", "Answers 204 to a joined node.", noPayload, noPayload),
	folderContentEndpoint("artifacts_folder_block_get", "GET", "{id}/{part}/{block}", "Collect one block of a folder", "part is manifest, pieces or content.", noPayload, blockPayload),
	folderContentEndpoint("artifacts_folder_block_put", "PUT", "{id}/{part}/{block}", "Bring one block of a folder", "A block that does not match its hash is refused and asked for again.", blockPayload, notePayload),
	folderContentEndpoint("artifacts_folder_ask", "GET", "{id}/{verb}", "Ask what is still wanted", "verb is progress.", noPayload, notePayload),
	folderContentEndpoint("artifacts_folder_tell", "POST", "{id}/{verb}", "Offer, finish or report a folder", "verb is offer, finish or report.", notePayload, notePayload),
}
