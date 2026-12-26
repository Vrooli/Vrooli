package journal

import (
	"source-ledger/internal/module"

	journalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal/journal_v1connect"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "journal_set_source_trust", Path: journalconnect.JournalServiceSetSourceTrustProcedure, Method: "POST", Summary: "Record a corpus source trust decision", Category: "journal", Request: &module.Schema{Type: "SetSourceTrustRequest"}, Response: &module.Schema{Type: "SetSourceTrustResponse"}},
	{ID: "journal_list_source_trust", Path: journalconnect.JournalServiceListSourceTrustProcedure, Method: "POST", Summary: "List the corpus source trust decision history", Category: "journal", Request: &module.Schema{Type: "ListSourceTrustRequest"}, Response: &module.Schema{Type: "ListSourceTrustResponse"}},
	{ID: "journal_classification_notices", Path: journalconnect.JournalServiceListClassificationNoticesProcedure, Method: "POST", Summary: "List classification notices after a consumer checkpoint", Category: "journal", Request: &module.Schema{Type: "ListClassificationNoticesRequest"}, Response: &module.Schema{Type: "ListClassificationNoticesResponse"}},
	{ID: "journal_append", Path: journalconnect.JournalServiceAppendEntryProcedure, Method: "POST", Summary: "Append an immutable memory entry", Category: "journal", Request: &module.Schema{Type: "AppendEntryRequest"}, Response: &module.Schema{Type: "AppendEntryResponse"}, Errors: []module.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Missing body"}, {Status: 500, Code: "internal", Description: "Persistence failure"}}},
	{ID: "journal_get", Path: journalconnect.JournalServiceGetEntryProcedure, Method: "POST", Summary: "Get an immutable memory entry", Category: "journal", Request: &module.Schema{Type: "GetEntryRequest"}, Response: &module.Schema{Type: "GetEntryResponse"}, Errors: []module.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Missing id"}, {Status: 404, Code: "not_found", Description: "Entry does not exist"}}},
	{ID: "journal_list", Path: journalconnect.JournalServiceListEntriesProcedure, Method: "POST", Summary: "List immutable memory entries", Category: "journal", Request: &module.Schema{Type: "ListEntriesRequest"}, Response: &module.Schema{Type: "ListEntriesResponse"}, Errors: []module.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Invalid limit"}, {Status: 500, Code: "internal", Description: "Persistence failure"}}},
	{ID: "journal_retry_classifications", Path: journalconnect.JournalServiceProcessClassificationRetriesProcedure, Method: "POST", Summary: "Replay queued classification failures", Category: "journal", Request: &module.Schema{Type: "ProcessClassificationRetriesRequest"}, Response: &module.Schema{Type: "ProcessClassificationRetriesResponse"}, Errors: []module.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Invalid limit"}, {Status: 500, Code: "internal", Description: "Retry persistence failure"}}},
	{ID: "journal_retry_embeddings", Path: journalconnect.JournalServiceProcessEmbeddingRetriesProcedure, Method: "POST", Summary: "Replay queued embedding failures", Category: "journal", Request: &module.Schema{Type: "ProcessEmbeddingRetriesRequest"}, Response: &module.Schema{Type: "ProcessEmbeddingRetriesResponse"}, Errors: []module.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Invalid limit"}, {Status: 500, Code: "internal", Description: "Retry persistence failure"}}},
	{ID: "journal_count_entries", Path: journalconnect.JournalServiceCountEntriesProcedure, Method: "POST", Summary: "Count journal entries in a time window", Category: "measures", Request: &module.Schema{Type: "CountEntriesRequest"}, Response: &module.Schema{Type: "CountEntriesResponse"}},
}
