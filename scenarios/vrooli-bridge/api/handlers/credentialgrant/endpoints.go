package credentialgrant

import (
	grantconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant/credentialgrant_v1connect"
	"vrooli-bridge/internal/module"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "credentialgrant_create", Path: grantconnect.CredentialGrantServiceCreateGrantProcedure, Method: "POST", Summary: "Create a credential grant", Description: "Owner-gated metadata-only grant authoring; credential values are never accepted.", Category: "credential-grants"},
	{ID: "credentialgrant_answer_secret", Path: grantconnect.CredentialGrantServiceAnswerSecretProcedure, Method: "POST", Summary: "Deliver an answered secret", Description: "Owner-gated secret answer delivery; the value is sealed for the node and never returned or persisted by the grant service.", Category: "credential-grants"},
	{ID: "credentialgrant_list", Path: grantconnect.CredentialGrantServiceListGrantsProcedure, Method: "POST", Summary: "List credential grants", Description: "Owner-gated grant inventory with generation receipts.", Category: "credential-grants"},
	{ID: "credentialgrant_get", Path: grantconnect.CredentialGrantServiceGetGrantProcedure, Method: "POST", Summary: "Get a credential grant", Description: "Owner-authenticated, side-effect-free read of the active grant of one address on one node, with the node's receipt; never delivers credential values.", Category: "credential-grants"},
	{ID: "credentialgrant_metadata_list", Path: grantconnect.CredentialGrantServiceListGrantMetadataProcedure, Method: "POST", Summary: "List credential grant metadata", Description: "Owner-authenticated, side-effect-free status projection for a node and expected enrollment generation; never delivers credential values.", Category: "credential-grants"},
	{ID: "credentialgrant_metadata_get", Path: grantconnect.CredentialGrantServiceGetGrantMetadataProcedure, Method: "POST", Summary: "Get credential grant metadata", Description: "Owner-authenticated, side-effect-free status projection for one opaque grant; never delivers credential values.", Category: "credential-grants"},
	{ID: "credentialgrant_create_receipt", Path: grantconnect.CredentialGrantServiceCreateGrantWithReceiptProcedure, Method: "POST", Summary: "Create a credential grant with receipt", Description: "Owner-authorized create with expected absence, stable request ID, enrollment binding, durable replay receipt, and retryable idempotent delivery until a target receipt is persisted.", Category: "credential-grants"},
	{ID: "credentialgrant_revoke_receipt", Path: grantconnect.CredentialGrantServiceRevokeGrantWithReceiptProcedure, Method: "POST", Summary: "Revoke a credential grant with receipt", Description: "Owner-authorized revoke with expected grant revision, stable request ID, enrollment binding, durable replay receipt, and retryable idempotent purge until a target receipt is persisted.", Category: "credential-grants"},
	{ID: "credentialgrant_revoke", Path: grantconnect.CredentialGrantServiceRevokeGrantProcedure, Method: "POST", Summary: "Revoke a credential grant", Description: "Owner-gated grant revocation.", Category: "credential-grants"},
	{ID: "credentialgrant_rotate", Path: grantconnect.CredentialGrantServiceRotateAddressProcedure, Method: "POST", Summary: "Rotate a granted address", Description: "Advances the address generation and fans out sealed values to active grants.", Category: "credential-grants"},
	{ID: "credentialgrant_sync_node", Path: grantconnect.CredentialGrantServiceSyncNodeGrantsProcedure, Method: "POST", Summary: "Reconcile node credential grants", Description: "Node-facing authenticated reconciliation; metadata response plus sealed current-value delivery.", Category: "credential-grants"},
}

func Schema() string { return "" }
