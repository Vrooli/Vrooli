package phone

import (
	phoneconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/phone/phone_v1connect"
	"vrooli-mail/internal/module"
)

// Endpoints is the machine-readable description of the phone channel's public
// surface: the Connect-RPC PhoneService plus the inbound webhook, the published
// guided-setup status, and the reader-status report, each a deliberate REST
// exception.
var Endpoints = []module.EndpointDescriptor{
	{
		ID:          "phone_list_accounts",
		Path:        phoneconnect.PhoneServiceListPhoneAccountsProcedure,
		Method:      "POST",
		Summary:     "List phone channel accounts",
		Description: "Lists locally registered phone accounts covered by the caller's phone read authority. Account metadata only; no credential is returned.",
		Category:    "phone",
	},
	{
		ID:          "phone_register_account",
		Path:        phoneconnect.PhoneServiceRegisterPhoneAccountProcedure,
		Method:      "POST",
		Summary:     "Register a phone channel account",
		Description: "Registers a phone account with an opaque binding pointer. Requires an independently verified owner; never accepts a credential value.",
		Category:    "phone",
	},
	{
		ID:          "phone_list_messages",
		Path:        phoneconnect.PhoneServiceListPhoneMessagesProcedure,
		Method:      "POST",
		Summary:     "List captured phone messages",
		Description: "Lists recent captured inbound phone messages for one account. Bodies are untrusted captured text.",
		Category:    "phone",
	},
	{
		ID:          "phone_wait_verification_code",
		Path:        phoneconnect.PhoneServiceWaitForPhoneCodeProcedure,
		Method:      "POST",
		Summary:     "Wait for a phone verification code",
		Description: "Scans recent captured phone messages for a sign-in or confirmation code under the separate phone-code permission; returns only bounded code metadata and never persists the code.",
		Category:    "phone",
	},
	{
		ID:          "phone_sync_reader",
		Path:        phoneconnect.PhoneServiceSyncPhoneReaderProcedure,
		Method:      "POST",
		Summary:     "Sync the phone channel from the macOS reader",
		Description: "Runs the macOS Messages reader on the phone's bridge node and ingests its report: the host diagnosis updates the stored readiness, and each message is captured (deduplicated by message id). Bodies are captured text; codes are extracted on demand and never stored.",
		Category:    "phone",
	},
	{
		ID:          "phone_setup_status",
		Path:        phoneconnect.PhoneServiceGetSetupStatusProcedure,
		Method:      "POST",
		Summary:     "Read phone channel setup status",
		Description: "Returns per-step guided-setup state for the phone channel (typed CLI/agent form of the setup-status contract).",
		Category:    "phone",
	},
	{
		ID:          "phone_ingest",
		Path:        "/api/v1/channels/phone/inbound",
		Method:      "POST",
		Summary:     "Receive an inbound phone message",
		Description: "Inbound webhook for iOS Shortcuts and Android SMS forwarders. Authenticated by a bearer token; normalizes a posted message to a captured record. Also served at /api/v1/channels/phone/ingest.",
		Category:    "phone",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonWebhookReceiver,
			Note:   "Called by iOS Shortcuts and third-party Android forwarders, whose request shape we do not control and cannot wrap in a Connect client.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Error:    module.RESTPayload{Transport: "json", Conformance: "external_shape"},
			},
		},
	},
	{
		ID:          "phone_reader_status",
		Path:        "/api/v1/channels/phone/reader-status",
		Method:      "POST",
		Summary:     "Report macOS reader readiness",
		Description: "The macOS reader reports host readiness (Messages sign-in, Full Disk Access, Text Message Forwarding) so the setup-status endpoint can describe the Mac. Carries no message content. Authenticated by a bearer token.",
		Category:    "phone",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonWebhookReceiver,
			Note:   "Posted by the bridge-dispatched reader on the macOS node, which is not a Connect client.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Error:    module.RESTPayload{Transport: "json", Conformance: "external_shape"},
			},
		},
	},
	{
		ID:          "channels_setup_status",
		Path:        "/api/v1/channels/setup/status",
		Method:      "GET",
		Summary:     "Read guided-setup status for a channel",
		Description: "Published guided-setup contract consumed by the setup UX. Returns per-step state plus messages_signed_in, forwarding_enabled, fda_granted, last_message_at, and ready. Field names are stable.",
		Category:    "phone",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonOpsProbe,
			Note:   "Plain GET with a stable JSON shape so the guided-setup UX and curl probes share one contract; documented at /api/v1/channels/setup/status.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "query", Conformance: "external_shape"},
				Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Error:    module.RESTPayload{Transport: "json", Conformance: "external_shape"},
			},
		},
	},
}
