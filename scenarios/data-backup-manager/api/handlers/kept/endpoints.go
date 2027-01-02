package kept

import (
	keptconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/kept/kept_v1connect"

	"data-backup-manager/internal/modulecontract"
)

// Endpoints describes the kept copies' calls for the generated reference.
var Endpoints = []modulecontract.EndpointDescriptor{
	{
		ID:          "kept_check_room",
		Path:        keptconnect.KeptServiceCheckKeptRoomProcedure,
		Method:      "POST",
		Summary:     "Say whether a folder would fit",
		Description: "Looks for a reachable backup destination with room for this many bytes, and room to read the copy back. Starts nothing.",
		Category:    "kept",
		Request:     &modulecontract.Schema{Type: "object", Properties: map[string]string{"bytes": "int64 (required)"}},
		Response:    &modulecontract.Schema{Type: "object", Properties: map[string]string{"usable": "bool", "reason": "string", "destination_id": "string", "needs_bytes": "int64", "has_bytes": "int64"}},
		Errors: []modulecontract.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "A field is missing or not valid"},
			{Status: 500, Code: "internal", Description: "The engine or the database failed"},
		},
		Examples: []modulecontract.Example{
			{Name: "Say whether a folder would fit", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.kept.KeptService/CheckKeptRoom -H 'Content-Type: application/json' -d '{\"bytes\":\"2147483648\"}'"},
		},
	},
	{
		ID:          "kept_keep_folder",
		Path:        keptconnect.KeptServiceKeepFolderProcedure,
		Method:      "POST",
		Summary:     "Keep a folder for some days",
		Description: "Copies a folder on this computer to a backup destination and reads it back. Answers at once. The same key returns the same copy, and tries again after a failure.",
		Category:    "kept",
		Request:     &modulecontract.Schema{Type: "object", Properties: map[string]string{"idempotency_key": "string (required)", "folder": "string (required)", "name": "string", "days": "int32 (30 when zero)"}},
		Response:    &modulecontract.Schema{Type: "object", Properties: map[string]string{"copy": "KeptCopy"}},
		Errors: []modulecontract.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "A field is missing or not valid"},
			{Status: 500, Code: "internal", Description: "The engine or the database failed"},
		},
		Examples: []modulecontract.Example{
			{Name: "Keep a folder for some days", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.kept.KeptService/KeepFolder -H 'Content-Type: application/json' -d '{\"idempotencyKey\":\"k-1\",\"folder\":\"/srv/work\"}'"},
		},
	},
	{
		ID:          "kept_get_copy",
		Path:        keptconnect.KeptServiceGetKeptCopyProcedure,
		Method:      "POST",
		Summary:     "Read one kept copy",
		Description: "Returns the copy with its state, its day and what it holds.",
		Category:    "kept",
		Request:     &modulecontract.Schema{Type: "object", Properties: map[string]string{"id": "string (required)"}},
		Response:    &modulecontract.Schema{Type: "object", Properties: map[string]string{"copy": "KeptCopy"}},
		Errors: []modulecontract.ErrorDesc{
			{Status: 404, Code: "not_found", Description: "No such copy or restore"},
			{Status: 500, Code: "internal", Description: "The engine or the database failed"},
		},
		Examples: []modulecontract.Example{
			{Name: "Read one kept copy", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.kept.KeptService/GetKeptCopy -H 'Content-Type: application/json' -d '{\"id\":\"<id>\"}'"},
		},
	},
	{
		ID:          "kept_list_copies",
		Path:        keptconnect.KeptServiceListKeptCopiesProcedure,
		Method:      "POST",
		Summary:     "List kept copies",
		Description: "Newest first. Failed copies and those that are gone only appear when asked for.",
		Category:    "kept",
		Request:     &modulecontract.Schema{Type: "object", Properties: map[string]string{"all": "bool"}},
		Response:    &modulecontract.Schema{Type: "object", Properties: map[string]string{"copies": "[]KeptCopy"}},
		Errors: []modulecontract.ErrorDesc{
			{Status: 500, Code: "internal", Description: "The engine or the database failed"},
		},
		Examples: []modulecontract.Example{
			{Name: "List kept copies", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.kept.KeptService/ListKeptCopies -H 'Content-Type: application/json' -d '{}'"},
		},
	},
	{
		ID:          "kept_restore_copy",
		Path:        keptconnect.KeptServiceRestoreKeptCopyProcedure,
		Method:      "POST",
		Summary:     "Put a kept copy into a folder",
		Description: "Restores beside the folder, compares every file and then places it. The folder must be empty or not exist. Answers at once.",
		Category:    "kept",
		Request:     &modulecontract.Schema{Type: "object", Properties: map[string]string{"idempotency_key": "string (required)", "id": "string (required)", "to": "string (required)"}},
		Response:    &modulecontract.Schema{Type: "object", Properties: map[string]string{"restore": "KeptRestore"}},
		Errors: []modulecontract.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "A field is missing or not valid"},
			{Status: 404, Code: "not_found", Description: "No such copy or restore"},
			{Status: 412, Code: "failed_precondition", Description: "The copy is not kept, or is being restored"},
			{Status: 500, Code: "internal", Description: "The engine or the database failed"},
		},
		Examples: []modulecontract.Example{
			{Name: "Put a kept copy into a folder", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.kept.KeptService/RestoreKeptCopy -H 'Content-Type: application/json' -d '{\"idempotencyKey\":\"r-1\",\"id\":\"<id>\",\"to\":\"/srv/back\"}'"},
		},
	},
	{
		ID:          "kept_get_restore",
		Path:        keptconnect.KeptServiceGetKeptRestoreProcedure,
		Method:      "POST",
		Summary:     "Read one restore",
		Description: "Returns the restore with its state.",
		Category:    "kept",
		Request:     &modulecontract.Schema{Type: "object", Properties: map[string]string{"id": "string (required)"}},
		Response:    &modulecontract.Schema{Type: "object", Properties: map[string]string{"restore": "KeptRestore"}},
		Errors: []modulecontract.ErrorDesc{
			{Status: 404, Code: "not_found", Description: "No such copy or restore"},
			{Status: 500, Code: "internal", Description: "The engine or the database failed"},
		},
		Examples: []modulecontract.Example{
			{Name: "Read one restore", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.kept.KeptService/GetKeptRestore -H 'Content-Type: application/json' -d '{\"id\":\"<id>\"}'"},
		},
	},
	{
		ID:          "kept_let_go",
		Path:        keptconnect.KeptServiceLetGoKeptCopyProcedure,
		Method:      "POST",
		Summary:     "Delete a kept copy before its day",
		Description: "Deletes only what carries this copy's own mark. A copy that is being restored is refused.",
		Category:    "kept",
		Request:     &modulecontract.Schema{Type: "object", Properties: map[string]string{"id": "string (required)"}},
		Response:    &modulecontract.Schema{Type: "object", Properties: map[string]string{"copy": "KeptCopy"}},
		Errors: []modulecontract.ErrorDesc{
			{Status: 404, Code: "not_found", Description: "No such copy or restore"},
			{Status: 412, Code: "failed_precondition", Description: "The copy is not kept, or is being restored"},
			{Status: 500, Code: "internal", Description: "The engine or the database failed"},
		},
		Examples: []modulecontract.Example{
			{Name: "Delete a kept copy before its day", Curl: "curl http://localhost:${API_PORT}/vrooli.data_backup_manager.v1.kept.KeptService/LetGoKeptCopy -H 'Content-Type: application/json' -d '{\"id\":\"<id>\"}'"},
		},
	},
}
