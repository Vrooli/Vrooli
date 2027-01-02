package analysis

import (
	"image-tools/internal/module"

	analysisconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/analysis/analysis_v1connect"
)

// Endpoints describes the analysis module's surface. ListAnalysisOperations is a
// generated Connect procedure (discovery); the analyze edge is a deliberate REST
// exception — image bytes can't ride a proto field, but the result stays
// proto-typed (AnalyzeResponse, see the proto_payloads declaration).
var Endpoints = []module.EndpointDescriptor{
	{
		ID:          "analysis_list_operations",
		Path:        analysisconnect.AnalysisServiceListAnalysisOperationsProcedure,
		Method:      "POST",
		Summary:     "List image→data analysis operations",
		Description: "Returns the analysis operation catalog (including anonymous face_detection) with each op's model-backing and default model.",
		Category:    "analysis",
		Response: &module.Schema{
			Type:       "object",
			Properties: map[string]string{"operations": "array<AnalysisOperationInfo>"},
		},
		Examples: []module.Example{
			{Name: "List analysis operations", Curl: "curl http://localhost:${API_PORT}/vrooli.image_tools.v1.analysis.AnalysisService/ListAnalysisOperations -H 'Content-Type: application/json' -d '{}'"},
		},
	},
	{
		ID:          "analysis_run",
		Path:        "/api/v1/analysis/{operation}",
		Method:      "POST",
		Summary:     "Run an analysis operation on an uploaded image",
		Description: "Submit `file` or `input_ref` for an AnalyzeResponse. Send Prefer: respond-async for a 202 job ID, then use WatchJob or WaitJob and fetch the JSON report from resultRef. Use Idempotency-Key for retries. Face detection returns anonymous geometry only.",
		Category:    "analysis",
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_request", Description: "Malformed multipart form or missing image part"},
			{Status: 403, Code: "forbidden", Description: "The picture cannot be used for this operation"},
			{Status: 404, Code: "not_found", Description: "Unknown operation or missing input reference"},
			{Status: 409, Code: "conflict", Description: "This idempotency key belongs to a different request"},
			{Status: 413, Code: "invalid_request", Description: "Image exceeds the ingest byte limit"},
			{Status: 422, Code: "invalid_request", Description: "Undecodable image"},
			{Status: 503, Code: "unavailable", Description: "Analysis scheduling, model or report unavailable"},
		},
		Examples: []module.Example{
			{Name: "Probe an image", Curl: "curl -X POST 'http://localhost:${API_PORT}/api/v1/analysis/probe' -F file=@in.png"},
			{Name: "OCR an image", Curl: "curl -X POST 'http://localhost:${API_PORT}/api/v1/analysis/ocr' -F file=@scan.png"},
		},

		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "Image bytes cannot ride a proto field; the request is multipart. The result metadata is proto-typed (AnalyzeResponse).",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request: module.RESTPayload{
					Transport:   "multipart/form-data",
					Conformance: "transport_only",
				},
				Response: module.RESTPayload{
					ProtoFullName: "vrooli.image_tools.v1.shared.AnalyzeResponse",
					Transport:     "json",
					Conformance:   "protojson",
				},
				Error: module.RESTPayload{
					ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope",
					Transport:     "json",
					Conformance:   "protojson",
				},
			},
		},
	},
}
