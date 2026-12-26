package ops

import (
	"image-tools/internal/module"

	opsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops/ops_v1connect"
)

// Endpoints describes the ops module's surface. ListOperations is a generated
// Connect procedure (discovery); the run + blob edges are deliberate REST
// exceptions — image bytes can't ride a proto field, but params and result
// metadata stay proto-typed (see the proto_payloads declarations).
const videoAssemblePath = "/api/v1/video/assemble"

var Endpoints = []module.EndpointDescriptor{
	{
		ID: "ops_video_generate", Path: videoGeneratePath, Method: "POST", Category: "ops",
		Summary:     "Queue local text-to-video generation",
		Description: "Uses an operator-enabled Wan model and reviews the complete generated clip before publishing an H.264 MP4.",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonThirdPartyShape,
			Note:   "The request uses the locally configured native generation profile.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "json", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},

	{
		ID: "ops_video_appearance", Path: appearanceClipPath, Method: "POST", Category: "ops",
		Summary:     "Queue a consented hair or clothing appearance transfer",
		Description: "Accepts params, file and reference multipart fields. Transfers hair or upper-clothing texture within one subject's existing silhouettes.",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "Video and reference are multipart file parts, preceded by a bounded JSON parameters part.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},

	{
		ID: "ops_video_assemble", Path: videoAssemblePath, Method: "POST", Category: "ops",
		Summary:     "Encode a parallax sequence as MP4",
		Description: "Accepts an empty params object followed by the parallax ZIP in the file part. Validates the frame manifest and hashes, then encodes a durable local video job.",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "The file part streams a frame archive.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},

	{
		ID: "ops_video_face_swap", Path: faceClipPath, Method: "POST", Category: "ops",
		Summary:     "Queue a consented local video face swap",
		Description: "Accepts params, file and reference multipart fields. Uses a deployment-qualified local model to swap one tracked subject, and reviews the clip and reference before publishing the output.",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "Video and reference are streamed as multipart parts, with a bounded JSON parameters part.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},

	{
		ID: "ops_video_edit", Path: videoEditPath, Method: "POST", Category: "ops",
		Summary:     "Queue a local video edit",
		Description: "Accepts a params JSON part followed by a file part. Send an overlay image part when a frame operation uses use_overlay_image. Send an Idempotency-Key header. Edits support trim, resize, frame-rate conversion, retiming, stabilization, restoration, freeze-frame extension, compression, muting, and ordered image transforms with timed overlays. The result is a managed H.264 MP4.",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "The file part streams binary video. The bounded params part is a JSON object.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},

	{
		ID: "ops_video_animate", Path: videoAnimatePath, Method: "POST", Category: "ops",
		Summary:     "Animate a still image",
		Description: "Accepts a params JSON part followed by a file part and returns a durable job ID. Send an Idempotency-Key header. Uses an admitted Wan VACE model to animate the uploaded still.",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "The file part streams a PNG, JPEG or WebP image. The bounded params part is a JSON object.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},

	{
		ID: "ops_video_continue", Path: videoContinuePath, Method: "POST", Category: "ops",
		Summary:     "Generate motion after a source clip",
		Description: "Accepts a params JSON part followed by a file part and returns a durable job ID. Send an Idempotency-Key header. Uses an admitted Wan VACE model to generate motion conditioned on the clip tail.",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "The file part streams binary video. The bounded params part is a JSON object.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},

	{
		ID: "ops_video_export_animation", Path: videoExportAnimationPath, Method: "POST", Category: "ops",
		Summary:     "Export an animated image from a video",
		Description: "Accepts a params JSON part followed by a file part and returns a durable job ID. Send an Idempotency-Key header. Exports the selected segment as a looping GIF or animated PNG.",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "The file part streams binary video. The bounded params part is a JSON object.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},

	{
		ID: "ops_video_deblur", Path: videoDeblurPath, Method: "POST", Category: "ops",
		Summary:     "Restore video frames with a configured local model",
		Description: "Accepts params with fps and a video file, and returns a durable job ID. Requires an operator-configured deblur model profile and an Idempotency-Key. Frame-based results may flicker.",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "The file part streams binary video. The bounded params part is a JSON object.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},

	{
		ID: "ops_video_segment", Path: videoSegmentPath, Method: "POST", Category: "ops",
		Summary:     "Track an object through a clip",
		Description: "Accepts a params JSON part followed by a file part and returns a durable job ID. Send an Idempotency-Key header. Tracks the first-frame selection and renders a matte, cutout, or localized recolor. With use_background_image, send a still in the background part after file to replace the scene behind the object.",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "The file part streams binary video. The bounded params part is a JSON object.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},

	{
		ID: "ops_video_analyze", Path: videoAnalyzePath, Method: "POST", Category: "ops",
		Summary:     "Analyze a local video",
		Description: "Accepts a params JSON part followed by a file part and returns a durable job ID. Send an Idempotency-Key header. Reports clip metadata and frame quality at requested timestamps or in an aggregate. Set all_frames and compare_reference and attach a matched clip as next to compare decoded frames in display order.",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "The file part streams binary video. The bounded params part is a JSON object.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},

	{
		ID: "ops_video_ocr", Path: videoOCRPath, Method: "POST", Category: "ops",
		Summary:     "Read text at selected video timestamps",
		Description: "Accepts a params JSON part followed by a file part and returns a durable job ID. Send an Idempotency-Key header. Runs the installed image OCR backend on each selected video frame and publishes a JSON report.",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "The file part streams binary video. The bounded params part is a JSON object.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},

	{
		ID: "ops_video_join", Path: videoJoinPath, Method: "POST", Category: "ops",
		Summary:     "Join two local videos in order",
		Description: "Accepts ordered params, file and next multipart parts and returns a durable job ID. Send an Idempotency-Key header. Fits both clips on the specified canvas and joins them at the requested frame rate.",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "The file and next parts stream binary video. The bounded params part is a JSON object.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},

	{
		ID: "ops_video_stills", Path: videoStillsPath, Method: "POST", Category: "ops",
		Summary:     "Extract stills from a local video",
		Description: "Accepts a params JSON part followed by a file part and returns a durable job ID. Send an Idempotency-Key header. Extracts the requested timestamps as one PNG still or a contact sheet.",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "The file part streams binary video. The bounded params part is a JSON object.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},

	{
		ID:          "ops_import_link",
		Path:        "/api/v1/import/link",
		Method:      "POST",
		Summary:     "Import an image from a public link",
		Description: "Fetches a public HTTP(S) image URL through an SSRF-safe bounded downloader, validates raster dimensions and stores the bytes as an Image Tools input blob.",
		Category:    "ops",
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_request", Description: "URL is invalid or resolves to a non-public address"},
			{Status: 413, Code: "invalid_request", Description: "Remote image exceeds the encoded byte limit"},
			{Status: 422, Code: "invalid_request", Description: "Remote response is not a supported image or violates raster limits"},
		},
		Examples: []module.Example{
			{Name: "Import a public image URL", Curl: "curl -X POST 'http://localhost:${API_PORT}/api/v1/import/link' -H 'Content-Type: application/json' -d '{\"url\":\"https://example.org/image.png\"}'"},
		},
		RESTException: &module.RESTException{
			Reason: module.RESTReasonThirdPartyShape,
			Note:   "This small REST action accepts a URL and returns an opaque input reference; the referenced image bytes are fetched server-side and never exposed as a proxy response.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "json", Conformance: "transport_only"},
				Response: module.RESTPayload{Transport: "json", Conformance: "transport_only"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},
	{
		ID:          "ops_list_operations",
		Path:        opsconnect.OpsServiceListOperationsProcedure,
		Method:      "POST",
		Summary:     "List deterministic operations",
		Description: "Returns the deterministic operation catalog plus the formats the codec layer can decode and encode.",
		Category:    "ops",
		Response: &module.Schema{
			Type: "object",
			Properties: map[string]string{
				"operations":        "array<OperationInfo>",
				"decodable_formats": "array<string>",
				"encodable_formats": "array<string>",
			},
		},
		Examples: []module.Example{
			{Name: "List operations", Curl: "curl http://localhost:${API_PORT}/vrooli.image_tools.v1.ops.OpsService/ListOperations -H 'Content-Type: application/json' -d '{}'"},
		},
	},
	{
		ID:          "ops_run",
		Path:        "/api/v1/ops/{operation}",
		Method:      "POST",
		Summary:     "Run a deterministic operation on an uploaded image",
		Description: "Executes one deterministic operation on a multipart-uploaded image. The `file` part carries the image bytes; the `params` part carries OpParams as protojson; an optional `overlay` part carries a watermark image. `output=bytes` (default) streams the result; `output=blob` returns RunOpResponse JSON; a `path` query writes the result to a caller-owned host path.",
		Category:    "ops",
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_request", Description: "Malformed multipart form, missing image part, or invalid params"},
			{Status: 404, Code: "not_found", Description: "Unknown operation"},
			{Status: 413, Code: "invalid_request", Description: "Image exceeds the ingest byte limit"},
			{Status: 422, Code: "invalid_request", Description: "Undecodable image or invalid operation parameters"},
		},
		Examples: []module.Example{
			{Name: "Resize an image", Curl: "curl -X POST 'http://localhost:${API_PORT}/api/v1/ops/resize?output=bytes' -F file=@in.png -F 'params={\"resize\":{\"width\":256}}' -o out.png"},
		},

		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "Image bytes cannot ride a proto field; the request is multipart (file + protojson params). Parameters stay proto-typed (OpParams) and the result metadata is proto-typed (RunOpResponse).",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request: module.RESTPayload{
					ProtoFullName: "vrooli.image_tools.v1.ops.OpParams",
					Transport:     "multipart/form-data",
					Conformance:   "transport_only",
				},
				Response: module.RESTPayload{
					ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse",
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
	{
		ID: "ops_print_prep_submit_stored", Path: "/api/v1/ops/print_prep/jobs", Method: "POST", Category: "ops",
		Summary:     "Queue stored print preparation",
		Description: "Queues typed print_prep work for a managed Image Tools image reference. Supply a stable operation UUID; retries with the same UUID and exact content/params return the retained job. The result is a managed PNG with resolved DPI, dimensions, and ink coverage metadata.",
		Request: &module.Schema{Type: "object", Properties: map[string]string{
			"operation_id": "stable UUID idempotency key", "input_ref": "managed Image Tools image reference", "params": "vrooli.image_tools.v1.ops.OpParams protojson with print_prep",
		}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"jobId": "durable job identity"}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_request", Description: "Invalid operation UUID, typed parameters, or input reference"},
			{Status: 404, Code: "not_found", Description: "The input reference is not a retained Image Tools artifact"},
			{Status: 409, Code: "invalid_request", Description: "The operation UUID already names different input or parameters"},
			{Status: 413, Code: "invalid_request", Description: "The typed request exceeds the request size limit"},
			{Status: 422, Code: "invalid_request", Description: "The input image or print dimensions are unsupported"},
			{Status: 503, Code: "unavailable", Description: "The durable job manager is unavailable"},
		},
		Examples: []module.Example{{Name: "Queue print preparation", Curl: "curl -X POST http://localhost:${API_PORT}/api/v1/ops/print_prep/jobs -H 'Content-Type: application/json' -d '{\"operation_id\":\"<stable-uuid>\",\"input_ref\":\"<managed-image-ref>\",\"params\":{\"print_prep\":{\"width_in\":8.5,\"height_in\":11,\"dpi\":300,\"ink_mode\":\"1bit\"}}}'"}},
		RESTException: &module.RESTException{
			Reason: module.RESTReasonBrowserSurface,
			Note:   "The request carries an opaque managed blob reference and protojson parameters. It never accepts host paths; the completed native job owns the result reference and resolved metadata.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "json", Conformance: "transport_only"},
				Response: module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.RunOpResponse", Transport: "json", Conformance: "protojson"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
	},
	{
		ID:          "ops_blob_get",
		Path:        "/api/v1/blobs/{key}",
		Method:      "GET",
		Summary:     "Fetch a result blob",
		Description: "Serves the bytes of a managed result blob by key. Browser-facing binary fetch with no generated client; used by the UI to display op inputs/outputs.",
		Category:    "ops",
		Errors: []module.ErrorDesc{
			{Status: 404, Code: "not_found", Description: "No blob with that key"},
		},
		Examples: []module.Example{
			{Name: "Fetch a blob", Curl: "curl http://localhost:${API_PORT}/api/v1/blobs/out/<id>.png -o out.png"},
		},
		RESTException: &module.RESTException{
			Reason: module.RESTReasonOpsProbe,
			Note:   "Plain GET serving opaque image bytes to a browser <img>/download; no generated client applies and the body is binary, not proto.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "none", Conformance: "none"},
				Response: module.RESTPayload{Transport: "none", Conformance: "none"},
				Error: module.RESTPayload{
					ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope",
					Transport:     "json",
					Conformance:   "protojson",
				},
			},
		},
	},
}
