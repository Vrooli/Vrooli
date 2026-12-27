// Package library exposes the collection and photo-catalog HTTP surface.
package library

import (
	"context"
	"fmt"
	"math"

	internalanalysis "image-tools/internal/analysis"
	internaljobs "image-tools/internal/jobs"
	internallibrary "image-tools/internal/library"
	"image-tools/internal/module"
	imageStorage "image-tools/internal/storage"

	"github.com/gorilla/mux"
)

func NewHandler(repository *internallibrary.SQLRepository, blobs *imageStorage.Store, jobs *internaljobs.Manager, svc *internalanalysis.Service) *internallibrary.HTTPHandler {
	verifier := NewCategoryJobVerifier(jobs)
	handler := internallibrary.NewHTTPHandler(repository, blobs, verifier, verifier, NewYuNetFaceDetector(svc), nil, jobs)
	handler.Local.Words = func(ctx context.Context, raw []byte) (string, error) {
		if svc == nil {
			return "", internallibrary.ErrInvalid
		}
		result, err := svc.OCR(ctx, raw)
		return result.FullText, err
	}
	if jobs != nil {
		handler.Local.Things = handler.ObserveObjects
		handler.Local.Wait = func(ctx context.Context, id string) error { _, err := jobs.Wait(ctx, id); return err }
		handler.Local.Busy = func(ctx context.Context) bool { return len(jobs.HeavyJobSnapshot(ctx).Jobs) > 0 }
	}
	handler.SetThumbnailRetentionStatusProvider(NewThumbnailRetentionStatusProvider())
	return handler
}

func Module(handler *internallibrary.HTTPHandler) module.Module {
	return module.Module{
		Name:      "library",
		Mount:     func(router *mux.Router) { router.PathPrefix("/api/v1/library/").Handler(handler) },
		Endpoints: Endpoints,
	}
}

type yuNetFaceDetector struct{ service *internalanalysis.Service }

func NewYuNetFaceDetector(service *internalanalysis.Service) internallibrary.FaceDetector {
	if service == nil {
		return nil
	}
	return yuNetFaceDetector{service: service}
}

func (d yuNetFaceDetector) DetectFaces(ctx context.Context, image []byte) (internallibrary.FaceDetectionOutput, error) {
	result, err := d.service.FaceDetection(ctx, image)
	if err != nil {
		return internallibrary.FaceDetectionOutput{}, err
	}
	if result.ImageWidth <= 0 || result.ImageHeight <= 0 {
		return internallibrary.FaceDetectionOutput{}, fmt.Errorf("face detector returned invalid dimensions")
	}
	width, height := float64(result.ImageWidth), float64(result.ImageHeight)
	output := internallibrary.FaceDetectionOutput{
		ImageWidth: result.ImageWidth, ImageHeight: result.ImageHeight,
		DetectorID:  "yunet",
		DetectorRev: "opencv-zoo@f12e12798e8314f7c074a6656816c048dcc95b7a#sha256:8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4",
		Faces:       make([]internallibrary.FaceGeometry, 0, len(result.Faces)),
	}
	for _, face := range result.Faces {
		x := math.Max(0, face.Box.X)
		y := math.Max(0, face.Box.Y)
		right := math.Min(width, face.Box.X+face.Box.Width)
		bottom := math.Min(height, face.Box.Y+face.Box.Height)
		if right <= x || bottom <= y {
			continue
		}
		score := math.Max(0, math.Min(1, face.Score))
		output.Faces = append(output.Faces, internallibrary.FaceGeometry{
			X: x / width, Y: y / height, Width: (right - x) / width, Height: (bottom - y) / height, Confidence: score,
		})
	}
	return output, nil
}

// Folder imports and portable transfers use the same field to fence writes.
const leaseField = "lease_token"

var Endpoints = []module.EndpointDescriptor{
	{
		ID: "photo_summary", Path: "/api/v1/library/libraries/{library_id}/summary", Method: "GET",
		Summary: "Read library totals", Description: "Counts active photos, private items, trash, videos and favorites with the total original bytes.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"active": "integer", "private": "integer", "trash": "integer", "videos": "integer", "favorites": "integer", "bytes": "integer"}},
	},
	{
		ID: "photo_analysis", Path: "/api/v1/library/libraries/{library_id}/analysis", Method: "GET",
		Summary: "Inspect background work", Description: "Counts each version of the local analyzers by state and failure reason.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"paused": "boolean", "pending": "integer", "running": "integer", "done": "integer", "failed": "integer", "off": "integer", "breakdown": "array<AnalysisCount>"}},
	},
	{
		ID: "photo_analysis_control", Path: "/api/v1/library/libraries/{library_id}/analysis", Method: "POST",
		Summary: "Control background work", Description: "Pause new claims, resume them or retry failed observations.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"action": "pause|resume|retry"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"paused": "boolean", "pending": "integer", "running": "integer", "done": "integer", "failed": "integer", "off": "integer", "breakdown": "array<AnalysisCount>"}},
	},
	{
		ID: "photo_tidy", Path: "/api/v1/library/libraries/{library_id}/tidy", Method: "GET",
		Summary: "Review similar or blurry pictures", Description: "Returns owner-visible groups of active pictures for a manual cleanup decision.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"cursor": "string", "limit": "integer"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"groups": "array<PhotoTidyGroup>", "next_cursor": "string"}},
	},
	{
		ID: "photo_empty_trash", Path: "/api/v1/library/libraries/{library_id}/trash", Method: "DELETE",
		Summary: "Empty trash", Description: "Removes catalog records and durably queues erasure of unreferenced originals and derivatives.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"deleted_count": "integer"}},
	},
	{
		ID: "photo_asset_details", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/details", Method: "GET",
		Summary: "Inspect a picture", Description: "Reads the capture date, state and current completed revision when available. Guest responses omit names, notes, paths and references.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "capture_time_utc": "string", "media_kind": "string", "lifecycle_state": "string", "origin": "string", "private": "boolean", "cover": "boolean", "result_ref": "string"}},
	},
	{
		ID: "photo_asset_private", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/private", Method: "PUT",
		Summary: "Change visibility", Description: "Moves a picture into or out of Private subject to any required restriction.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"private": "boolean"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "private": "boolean"}},
	},
	{
		ID: "photo_subject_cover", Path: "/api/v1/library/libraries/{library_id}/subjects/{subject_id}/cover", Method: "PUT",
		Summary: "Choose a portrait", Description: "Use a visible photo assigned to this person or pet. Send an optional crop in normalized coordinates, or an empty asset_id to use the first eligible photo.", Category: "library",
		RESTException: module.BrowserRESTException("Only the library owner can select a portrait."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_id": "string", "region": "optional normalized x, y, width, height"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"subject": "PhotoSubject with cover_asset_id and optional cover_region"}},
	},
	{
		ID: "photo_subject_rename", Path: "/api/v1/library/libraries/{library_id}/subjects/{subject_id}", Method: "PUT",
		Summary: "Rename a person or pet", Description: "Changes a name without replacing the subject or its existing photo assignments.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"label": "string"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "kind": "string", "label": "string"}},
	},
	{
		ID: "photo_sources", Path: "/api/v1/library/libraries/{library_id}/sources", Method: "GET",
		Summary: "List folders available here", Description: "Lists labels and opaque identifiers for explicitly configured read-only roots.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"sources": "array<PhotoSource>"}},
	},
	{
		ID: "photo_source_import", Path: "/api/v1/library/libraries/{library_id}/sources", Method: "POST",
		Summary: "Import a configured folder", Description: "Queues resumable discovery and import. Linked originals are rechecked by digest on every read.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "kind": "folder|immich|takeout", "keep_copy": "boolean"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "status": "string", "imported": "integer", "skipped": "integer", "excluded": "integer, subset of skipped", "failed": "integer", "pending": "integer"}},
	},
	{
		ID: "photo_source_progress", Path: "/api/v1/library/libraries/{library_id}/sources/{job_id}", Method: "GET",
		Summary: "Check a folder import", Description: "Returns durable progress and errors for one folder import.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "status": "string", "imported": "integer", "skipped": "integer", "excluded": "integer, subset of skipped", "failed": "integer", "pending": "integer"}},
	},
	{
		ID: "photo_pair", Path: "/api/v1/library/libraries/{library_id}/pair", Method: "POST",
		Summary: "Pair a phone", Description: "Creates a single-use token for one upload within ten minutes.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"token": "string", "expires_at": "string"}},
	},
	{
		ID: "photo_pair_import", Path: "/api/v1/library/libraries/{library_id}/pair/import", Method: "POST",
		Summary: "Receive phone pictures", Description: "Redeems a token for one multipart batch of files.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Request:       &module.Schema{Type: "multipart/form-data", Properties: map[string]string{"token": "string", "file": "multipart"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"imported": "integer", "skipped": "integer", "failed": "integer", "missed": "array<string>, failed file names"}},
	},
	{
		ID: "photo_backup", Path: "/api/v1/library/libraries/{library_id}/backup", Method: "GET",
		Summary: "Back up a library", Description: "Downloads a ZIP containing originals, authored catalog data and saved edits without permissions or grants.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Response:      &module.Schema{Type: "binary", Properties: map[string]string{}},
	},
	{
		ID: "photo_backup_restore", Path: "/api/v1/library/libraries/{library_id}/restore", Method: "POST",
		Summary: "Restore a library", Description: "Verifies a ZIP and restores its catalog and picture history into an empty library.", Category: "library",
		RESTException: module.BrowserRESTException("Access is scoped to the current library owner and the active guest policy."),
		Request:       &module.Schema{Type: "binary", Properties: map[string]string{"archive": "application/zip"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"library_id": "string", "assets": "integer", "albums": "integer", "subjects": "integer", "steps": "integer"}},
	},
	{ID: "photo_category_review_aggregates", Path: "/api/v1/library/libraries/{library_id}/category-review-aggregates", Method: "GET", Summary: "Read Photo Category Review Counts", Description: "Returns up to 500 deterministic per-library counts grouped by category and exact model artifact identity. Counts describe owner review observations, not accuracy; output omits asset IDs, paths, labels, and image data.", Category: "library", RESTException: module.BrowserRESTException("Reads are limited to the authenticated library owner."), Response: &module.Schema{Type: "object", Properties: map[string]string{"aggregates": "array<PhotoCategoryReviewAggregate>", "truncated": "boolean", "counts_are_review_observations": "boolean"}}},
	{
		ID: "photo_library_audit_list", Path: "/api/v1/library/libraries/{library_id}/audit-events", Method: "GET",
		Summary: "Read Photo Library Audit History", Description: "Returns a stable cursor page of collection-scoped imports, photo reviews, tag/category decisions, trash/restore, and face/pet policy and manual subject curation. The event contract retains opaque IDs and bounded action state only; it does not retain labels, notes, paths, image references, geometry, or embeddings.", Category: "library",
		RESTException: module.BrowserRESTException("Events are visible only to the current owner partition derived by the API; no caller-supplied actor or owner ID is accepted."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer, maximum 200", "cursor": "opaque cursor bound to event time and ID"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"events": "array<PhotoAuditEvent>", "next_cursor": "string"}},
	},
	{
		ID: "photo_asset_review_batch_save", Path: "/api/v1/library/libraries/{library_id}/assets/review/batch", Method: "POST",
		Summary: "Apply Photo Reviews in a Batch", Description: "Applies one rating, favorite flag, keep/reject decision, and note to up to 200 uniquely selected assets in one owned collection, atomically.", Category: "library",
		RESTException: module.BrowserRESTException("The route requires the authenticated collection owner and write capability."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_ids": "array<string>, 1–200 unique IDs", "rating": "integer, 0–5", "favorite": "boolean", "review_state": "unreviewed|keep|reject", "note": "string, max 2,000 Unicode characters"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"updated_count": "integer"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The selected IDs or review values are invalid"}, {Status: 404, Code: "not_found", Description: "One or more photos are absent or not owned by this identity"}},
	},
	{
		ID: "photo_asset_review_batch_patch", Path: "/api/v1/library/libraries/{library_id}/assets/review/batch", Method: "PATCH",
		Summary: "Change selected photo review fields", Description: "Changes only the supplied review fields on up to 200 owned photos in one transaction. Omitted fields retain each photo's values.", Category: "library",
		RESTException: module.BrowserRESTException("The route requires the authenticated collection owner and write capability."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_ids": "array<string>, 1–200 unique IDs", "rating": "optional integer, 0–5", "favorite": "optional boolean", "review_state": "optional unreviewed|keep|reject", "note": "optional string, max 2,000 Unicode characters"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"updated_count": "integer"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "Supply at least one review field and valid photo IDs"}, {Status: 404, Code: "not_found", Description: "One or more photos are absent or not owned by this identity"}},
	},
	{
		ID: "photo_asset_review_get", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/review", Method: "GET",
		Summary: "Read Photo Rating and Review", Description: "Reads the owner-authored rating, favorite flag, keep/reject decision, and note for one photo. A photo with no saved review returns an empty default.", Category: "library",
		RESTException: module.BrowserRESTException("The route uses the authenticated collection owner."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"review": "PhotoAssetReview"}},
	},
	{
		ID: "photo_asset_review_save", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/review", Method: "PUT",
		Summary: "Save Photo Rating and Review", Description: "Saves an owner-authored 0–5 rating, favorite flag, keep/reject decision, and note up to 2,000 characters for one photo.", Category: "library",
		RESTException: module.BrowserRESTException("The route requires the authenticated collection owner and write capability."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"rating": "integer, 0–5", "favorite": "boolean", "review_state": "unreviewed|keep|reject", "note": "string, max 2,000 Unicode characters"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"review": "PhotoAssetReview"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The rating, decision, or note is invalid"}, {Status: 404, Code: "not_found", Description: "The photo is absent or not owned by this identity"}},
	},
	{
		ID: "photo_face_policy_get", Path: "/api/v1/library/libraries/{library_id}/face-policy", Method: "GET",
		Summary: "Read Photo Face Organization Setting", Description: "Reads whether anonymous face regions may be detected and stored for manual naming within one owned collection.", Category: "library",
		RESTException: module.BrowserRESTException("The setting is private to one collection and defaults off."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"face_detection_enabled": "boolean", "revision": "integer"}},
	},
	{
		ID: "photo_pet_policy_get", Path: "/api/v1/library/libraries/{library_id}/pet-policy", Method: "GET",
		Summary: "Read Photo Pet Detection Setting", Description: "Reads whether local animal-region suggestions may be stored for review and manual pet naming within one owned collection.", Category: "library",
		RESTException: module.BrowserRESTException("The setting is private to one collection and defaults off."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"pet_detection_enabled": "boolean", "revision": "integer", "pending_job_count": "integer"}},
	},
	{
		ID: "photo_pet_policy_set", Path: "/api/v1/library/libraries/{library_id}/pet-policy", Method: "PUT",
		Summary: "Set Photo Pet Detection Consent", Description: "Enables or disables locally scheduled animal-region suggestions for one collection. Disabling deletes stored regions and assignments and attempts to cancel tracked jobs; pending_job_count reports jobs still awaiting cancellation. This does not identify pets across photos.", Category: "library",
		RESTException: module.BrowserRESTException("Explicit collection owner choice; turning off clears derived pet-region data."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"pet_detection_enabled": "boolean"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"pet_detection_enabled": "boolean", "revision": "integer", "pending_job_count": "integer", "cancellation_failure_count": "integer, when a cancellation failed"}},
	},
	{
		ID: "photo_asset_pets_list", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/pets", Method: "GET",
		Summary: "List Detected Photo Pet Regions", Description: "Lists locally detected animal boxes, model provenance, and any owner-assigned pet subject for an owned photo.", Category: "library",
		RESTException: module.BrowserRESTException("Region data are available only while the collection pet detection setting is enabled."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"detections": "array<PhotoPetDetection>", "imported_evidence": "array<ImportedRegionEvidence> (unverified source claims, not destination detections)", "imported_evidence_truncated": "boolean"}},
	},
	{
		ID: "photo_asset_pets_detect", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/pets", Method: "POST",
		Summary: "Detect Animal Regions in a Photo", Description: "Verifies a successful local-only object_detection job against the exact stored asset and stores reviewable animal boxes only while the collection policy revision is current.", Category: "library",
		RESTException: module.BrowserRESTException("Requires explicit collection opt-in; labels are suggestions and do not identify a pet."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"revision": "integer", "model_id": "string", "source_job_id": "string"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"detections": "array<PhotoPetDetection>"}},
	},
	{
		ID: "photo_asset_pets_job_start", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/pets/jobs", Method: "POST",
		Summary: "Start Local Animal Region Detection", Description: "Resolves an owned photo on the server, reserves the job under the current animal-region policy before queue submission, and rechecks the reservation atomically at worker admission before model admission. It submits local-only object_detection with BYOK and auto-acquire disabled; the returned policy revision must be supplied when saving results.", Category: "library",
		RESTException: module.BrowserRESTException("The caller supplies an idempotency operation ID but no blob reference or owner ID."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"operation_id": "UUID for safe submission retry"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"job_id": "string", "model_id": "string", "revision": "integer", "tier": "string", "estimated_seconds": "integer"}},
		Errors:        []module.ErrorDesc{{Status: 403, Code: "pet_detection_disabled", Description: "Enable animal-region organization for this collection first"}, {Status: 404, Code: "not_found", Description: "The asset is absent or not owned by this identity"}, {Status: 503, Code: "job_unavailable", Description: "Local object detection submission is unavailable"}},
	},
	{
		ID: "photo_asset_pet_subject_assign", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/pets/{detection_id}/subject", Method: "PUT",
		Summary: "Assign a Detected Photo Animal to a Pet", Description: "Manually links one animal-region suggestion to a named pet in the same collection.", Category: "library",
		RESTException: module.BrowserRESTException("The assignment is owner-authored and collection-scoped."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"subject_id": "string"}},
	},
	{
		ID: "photo_asset_pet_subject_remove", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/pets/{detection_id}/subject", Method: "DELETE",
		Summary: "Remove Photo Animal Pet Assignment", Description: "Clears a manual name from one detected animal region without deleting the photo or the detection.", Category: "library",
		RESTException: module.BrowserRESTException("The assignment is owner-authored and collection-scoped."),
	},
	{
		ID: "photo_face_policy_set", Path: "/api/v1/library/libraries/{library_id}/face-policy", Method: "PUT",
		Summary: "Set Photo Face Organization Consent", Description: "Enables or disables local anonymous face-region indexing for one collection. Disabling deletes stored face regions and assignments; identity embeddings and automatic matching are not produced.", Category: "library",
		RESTException: module.BrowserRESTException("Explicit collection owner choice; turning off clears derived face data."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"face_detection_enabled": "boolean"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"face_detection_enabled": "boolean", "revision": "integer"}},
	},
	{
		ID: "photo_asset_faces_list", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/faces", Method: "GET",
		Summary: "List Detected Photo Faces", Description: "Lists locally detected anonymous face regions and any person name manually assigned by the collection owner.", Category: "library",
		RESTException: module.BrowserRESTException("Face region data are available only while the collection face organization setting is enabled."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"faces": "array<PhotoFaceDetection>", "imported_evidence": "array<ImportedRegionEvidence> (unverified source claims, not destination detections)", "imported_evidence_truncated": "boolean"}},
	},
	{
		ID: "photo_asset_faces_detect", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/faces", Method: "POST",
		Summary: "Detect Faces in a Photo", Description: "Runs the local YuNet detector for an owned photo after explicit collection opt-in and replaces anonymous face boxes; it does not identify people.", Category: "library",
		RESTException: module.BrowserRESTException("This owner-triggered analysis reads only the owned photo blob and requires local model readiness."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"faces": "array<PhotoFaceDetection>"}},
		Errors:        []module.ErrorDesc{{Status: 403, Code: "face_detection_disabled", Description: "Enable face organization for this collection first"}, {Status: 503, Code: "model_unavailable", Description: "The local YuNet model or runtime is unavailable"}},
	},
	{
		ID: "photo_asset_face_subject_assign", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/faces/{face_id}/subject", Method: "PUT",
		Summary: "Name a Detected Face", Description: "Manually links one detected face region to a user-created person group in the same owned collection.", Category: "library",
		RESTException: module.BrowserRESTException("The owner selects each person assignment; no automatic identity matching occurs."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"subject_id": "person subject ID in this collection"}},
	},
	{
		ID: "photo_asset_face_subject_remove", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/faces/{face_id}/subject", Method: "DELETE",
		Summary: "Remove a Face Name", Description: "Removes the owner-authored person assignment from one detected face without removing the photo or detection.", Category: "library",
		RESTException: module.BrowserRESTException("The operation removes one manually reviewed assignment."),
	},
	{
		ID: "photo_libraries_list", Path: "/api/v1/library/libraries", Method: "GET",
		Summary: "List Photo Collections", Description: "Lists photo collections owned by the verified identity or private local session.", Category: "library",
		RESTException: module.BrowserRESTException("Browser-facing collection management retains explicit HTTP status and JSON contracts."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"libraries": "array<PhotoLibrary>"}},
	},
	{
		ID: "photo_libraries_create", Path: "/api/v1/library/libraries", Method: "POST",
		Summary: "Create Photo Collection", Description: "Creates a named photo collection scoped to the verified owner.", Category: "library",
		RESTException: module.BrowserRESTException("Browser-facing collection management retains explicit HTTP status and JSON contracts."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"name": "string", "timezone": "IANA time zone"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "name": "string", "timezone": "string", "default_metadata_policy": "none|basic|descriptive; defaults to none"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The name or time zone is invalid"}},
	},
	{
		ID: "photo_library_update", Path: "/api/v1/library/libraries/{library_id}", Method: "PUT",
		Summary: "Update Photo Collection", Description: "Updates the name, IANA timezone, and default metadata policy of one owned collection. The default seeds new source folders only; existing folders and retained metadata change only through explicit owner actions.", Category: "library",
		RESTException: module.BrowserRESTException("Requires the authenticated collection owner and write capability; owner identity is derived from the authenticated session."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"name": "string, maximum 120 characters", "timezone": "IANA time zone", "default_metadata_policy": "optional none|basic|descriptive; omitted preserves current value"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "name": "string", "timezone": "string", "default_metadata_policy": "none|basic|descriptive", "updated_at": "timestamp"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The name, time zone, or metadata policy is invalid"}, {Status: 404, Code: "not_found", Description: "The collection is absent or not owned by this identity"}, {Status: 409, Code: "already_exists", Description: "The owner already has a collection with that name"}},
	},
	{
		ID: "photo_source_folders_list", Path: "/api/v1/library/libraries/{library_id}/folders", Method: "GET",
		Summary: "List Photo Source Folders", Description: "Lists active or removed browser-selected folder configurations for one owned collection. Removed folders retain path associations and can be restored.", Category: "library",
		RESTException: module.BrowserRESTException("Browser-facing folder settings retain explicit HTTP status and JSON contracts."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"state": "active|removed; defaults to active"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"folders": "array<PhotoSourceFolder>"}},
	},
	{
		ID: "photo_source_folder_create", Path: "/api/v1/library/libraries/{library_id}/folders", Method: "POST",
		Summary: "Create Photo Source Folder Settings", Description: "Creates settings and default user tags for a distinct user-visible folder configuration. Reuse requires selecting its stable ID; the label never identifies a browser path or grants a background watch.", Category: "library",
		RESTException: module.BrowserRESTException("Browser-facing folder settings retain explicit HTTP status and JSON contracts."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"label": "string", "settings": "FolderSettings, including accepted_formats for this folder's signature-verified raster imports"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "label": "string", "settings": "FolderSettings"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The label or settings are invalid"}, {Status: 404, Code: "not_found", Description: "The collection is absent or not owned by this identity"}, {Status: 409, Code: "already_exists", Description: "A folder configuration with this label already exists; restore it from removed folders or choose a different label"}},
	},
	{
		ID: "photo_source_folder_update", Path: "/api/v1/library/libraries/{library_id}/folders/{folder_id}", Method: "PUT",
		Summary: "Rename Photo Source Folder and Update Rules", Description: "Updates a saved folder label, import settings, and default user tags without changing its stable source-folder identity or path history.", Category: "library",
		RESTException: module.BrowserRESTException("The update is scoped to the authenticated collection owner."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"label": "string", "settings": "FolderSettings, including accepted_formats for this folder's signature-verified raster imports"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "label": "string", "settings": "FolderSettings"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The source folder is absent or not owned by this identity"}, {Status: 409, Code: "already_exists", Description: "Another folder configuration already uses this label"}},
	},
	{
		ID: "photo_source_folder_remove", Path: "/api/v1/library/libraries/{library_id}/folders/{folder_id}", Method: "DELETE",
		Summary: "Remove Photo Source Folder Configuration", Description: "Archives saved rules and retains imported relative-path associations; source files and photo assets are not changed. The configuration can be restored.", Category: "library",
		RESTException: module.BrowserRESTException("Restoration of settings does not grant browser or server filesystem access."),
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The source folder is absent or not owned by this identity"}},
	},
	{
		ID: "photo_source_folder_restore", Path: "/api/v1/library/libraries/{library_id}/folders/{folder_id}/restore", Method: "POST",
		Summary: "Restore Photo Source Folder Configuration", Description: "Restores an archived folder configuration and its retained path history. Import still requires the user to reselect the browser folder.", Category: "library",
		RESTException: module.BrowserRESTException("The operation is scoped to the authenticated collection owner."),
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The removed source folder is absent or not owned by this identity"}},
	},
	{
		ID: "photo_saved_searches_list", Path: "/api/v1/library/libraries/{library_id}/saved-searches", Method: "GET",
		Summary: "List Photo Smart Collections", Description: "Lists named, collection-scoped query views. Saved searches reference the asset catalog and never copy photo bytes.", Category: "library",
		RESTException: module.BrowserRESTException("The API derives collection ownership from the authenticated identity."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"saved_searches": "array<PhotoSavedSearch>"}},
	},
	{
		ID: "photo_saved_search_create", Path: "/api/v1/library/libraries/{library_id}/saved-searches", Method: "POST",
		Summary: "Save Photo Search as Smart Collection", Description: "Stores a bounded query, sort, subject, review, and structural filter set under a unique collection label; it does not copy assets or bytes. Legacy saved searches default to empty structural filters.", Category: "library",
		RESTException: module.BrowserRESTException("Only the owner of the collection can create a saved search."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"label": "string, max 64 characters", "query": "string, max 120 characters", "sort": "newest|oldest|largest|smallest|path_asc|path_desc|capture_asc|capture_desc", "subject_id": "optional person or pet group ID in this collection", "review_filters": "optional {favorite:boolean,review_state:unreviewed|keep|reject,min_rating:1–5}", "structural_filters": "optional {min_width,max_width,min_height,max_height:integer 1–30000,format,media_type:string or unknown,orientation_state:known|unknown}"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "label": "string", "query": "string", "sort": "string", "subject_id": "optional collection person or pet group ID", "review_filters": "object", "structural_filters": "object"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The label, query, or sort is invalid"}, {Status: 404, Code: "not_found", Description: "The collection or selected subject is absent or not owned by this identity"}, {Status: 409, Code: "already_exists", Description: "A saved search with this label already exists in the collection"}},
	},
	{
		ID: "photo_saved_search_delete", Path: "/api/v1/library/libraries/{library_id}/saved-searches/{saved_search_id}", Method: "DELETE",
		Summary: "Delete Photo Smart Collection", Description: "Deletes one saved search definition without changing photos, tags, metadata, or bytes.", Category: "library",
		RESTException: module.BrowserRESTException("The operation is scoped to the authenticated collection owner."),
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The saved search is absent or not owned by this identity"}},
	},
	{
		ID: "photo_albums_list", Path: "/api/v1/library/libraries/{library_id}/albums", Method: "GET",
		Summary: "List Static Photo Albums", Description: "Lists owner-scoped virtual albums and membership counts without copying photo bytes.", Category: "library",
		RESTException: module.BrowserRESTException("Only the authenticated collection owner can list albums."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"albums": "array<PhotoAlbum>"}},
	},
	{
		ID: "photo_album_create", Path: "/api/v1/library/libraries/{library_id}/albums", Method: "POST",
		Summary: "Create Static Photo Album", Description: "Creates a named virtual grouping in an owned collection. Album membership references existing assets and does not copy bytes.", Category: "library",
		RESTException: module.BrowserRESTException("Album labels are unique within the owner-scoped collection."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"label": "string, max 64 characters"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "label": "string", "asset_count": "integer"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The album label is invalid"}, {Status: 404, Code: "not_found", Description: "The collection is absent or not owned by this identity"}, {Status: 409, Code: "already_exists", Description: "An album with this label already exists in the collection"}},
	},
	{
		ID: "photo_album_delete", Path: "/api/v1/library/libraries/{library_id}/albums/{album_id}", Method: "DELETE",
		Summary: "Delete Static Photo Album", Description: "Deletes an album and its membership rows while preserving photo assets, source paths, and bytes.", Category: "library",
		RESTException: module.BrowserRESTException("The operation is scoped to the authenticated collection owner."),
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The album is absent or not owned by this identity"}},
	},
	{
		ID: "photo_album_assets_list", Path: "/api/v1/library/libraries/{library_id}/albums/{album_id}/assets", Method: "GET",
		Summary: "Browse Static Photo Album", Description: "Returns a stable cursor page from an owned album, with the standard search and sorting options.", Category: "library",
		RESTException: module.BrowserRESTException("Album membership and assets are private to the collection owner."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer, maximum 200", "cursor": "album-bound opaque cursor bound to all filters", "q": "optional bounded search text", "sort": "supported photo sort order", "state": "active|private|trash", "preview": "true includes indexed miniature JPEGs for visible originals", "subject_id": "optional subject ID", "album_id": "optional album ID", "media_kind": "image|video", "year": "integer", "month": "integer 1–12", "favorite": "optional true|false", "review_state": "optional unreviewed|keep|reject", "min_rating": "optional integer 1–5", "min_width": "optional integer 1–30000 pixels", "max_width": "optional integer 1–30000 pixels", "min_height": "optional integer 1–30000 pixels", "max_height": "optional integer 1–30000 pixels", "format": "optional exact format token or unknown", "media_type": "optional exact MIME type or unknown", "orientation_state": "known|unknown"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"assets": "array<PhotoAsset>", "next_cursor": "string"}},
	},
	{
		ID: "photo_album_assets_add", Path: "/api/v1/library/libraries/{library_id}/albums/{album_id}/assets", Method: "POST",
		Summary: "Add Photos to Static Album", Description: "Adds up to 200 existing photos from the same collection to an album in one transaction; repeated additions are safe.", Category: "library",
		RESTException: module.BrowserRESTException("Every asset and album is checked against the authenticated collection owner."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_ids": "1–200 unique photo asset IDs in this collection"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"added_count": "integer"}},
	},
	{
		ID: "photo_album_assets_remove", Path: "/api/v1/library/libraries/{library_id}/albums/{album_id}/assets", Method: "DELETE",
		Summary: "Remove Photos from Static Album", Description: "Removes up to 200 memberships from an album without deleting photos or source paths.", Category: "library",
		RESTException: module.BrowserRESTException("Every asset and album is checked against the authenticated collection owner."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_ids": "1–200 unique photo asset IDs in this collection"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"removed_count": "integer"}},
	},
	{
		ID: "photo_source_folder_resume_check", Path: "/api/v1/library/libraries/{library_id}/folders/{folder_id}/resume-check", Method: "POST",
		Summary: "Check Photo Import Progress", Description: "Compares selected relative paths, sizes, and modification times with successful imports so the browser can resume after the user reselects the folder.", Category: "library",
		RESTException: module.BrowserRESTException("The request contains browser-selected metadata only; the server does not access source paths or file handles."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"candidates": "array of up to 500 {relative_path,size_bytes,source_modified_at}"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"pending_paths": "array<string>"}},
	},
	{
		ID: "photo_source_folder_locations_list", Path: "/api/v1/library/libraries/{library_id}/folders/{folder_id}/locations", Method: "GET",
		Summary: "List Imported Source Folder Paths", Description: "Returns paged relative paths and retained fingerprints for a browser-selected source folder so the UI can compare a fresh selection and report additions, changes, possible renames, and missing paths. It never reads the source folder or removes library records.", Category: "library",
		RESTException: module.BrowserRESTException("Owner-scoped library metadata only; no server path or folder access is granted."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"locations": "array<PhotoSourceFolderLocation>", "next_cursor": "string"}},
	},
	{
		ID: "photo_source_folder_reconciliations_list", Path: "/api/v1/library/libraries/{library_id}/folders/{folder_id}/reconciliations", Method: "GET",
		Summary: "List Durable Photo Folder Reconciliations", Description: "Returns a cursor page of owner-scoped scan outcomes, including completed scans and path-free unavailable outcomes. Scan items contain browser/CLI-supplied relative paths and fingerprints only; the server does not inspect the folder.", Category: "library",
		RESTException: module.BrowserRESTException("Only the authenticated collection owner can read reconciliation records."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer, default 100", "cursor": "opaque cursor from the previous page"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"reconciliations": "array<FolderReconciliationRun>", "next_cursor": "string"}},
	},
	{
		ID: "photo_source_folder_reconciliation_start", Path: "/api/v1/library/libraries/{library_id}/folders/{folder_id}/reconciliations", Method: "POST",
		Summary: "Start Durable Photo Folder Reconciliation", Description: "Creates a leased reconciliation run for a browser scan of a selected source folder. The browser supplies only an expected item count; the server receives relative paths and file metadata in bounded batches and never accesses the source folder.", Category: "library",
		RESTException: module.BrowserRESTException("Requires the authenticated collection owner and write capability; callers cannot supply an owner ID."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"expected_item_count": "integer, 0–250000"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "status": "string", "expected_item_count": "integer", leaseField: "string", "lease_expires_at": "timestamp"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The expected item count is outside the supported range"}, {Status: 404, Code: "not_found", Description: "The folder is absent or not owned by this identity"}},
	},
	{
		ID: "photo_source_folder_reconciliation_items_append", Path: "/api/v1/library/libraries/{library_id}/folders/{folder_id}/reconciliations/{run_id}/items", Method: "POST",
		Summary: "Append a Photo Folder Scan Batch", Description: "Appends up to 500 browser-observed relative paths and fingerprints to an active leased reconciliation. It does not accept file bytes or grant server access to the selected folder.", Category: "library",
		RESTException: module.BrowserRESTException("Requires the owner-scoped run's current lease token and write capability."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{leaseField: "string returned when the run starts", "items": "1–500 {relative_path,disposition,size_bytes,source_modified_at,sha256?,outcome_code?}"}},
		Response:      &module.Schema{Type: "empty"},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The batch, path, or item metadata is invalid"}, {Status: 404, Code: "not_found", Description: "The run is absent or not owned by this identity"}, {Status: 409, Code: "lease_conflict", Description: "The run lease is expired or no longer current"}},
	},
	{
		ID: "photo_source_folder_reconciliation_items_list", Path: "/api/v1/library/libraries/{library_id}/folders/{folder_id}/reconciliations/{run_id}/items", Method: "GET",
		Summary: "List Photo Folder Reconciliation Results", Description: "Returns cursor-paged owner-scoped observed and missing paths, their import disposition and outcome, and possible one-to-one move candidates. A move row reports whether the destination is already explicitly relinked.", Category: "library",
		RESTException: module.BrowserRESTException("Only the authenticated collection owner can read reconciliation outcomes."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer, default 100", "cursor": "opaque cursor from the previous page"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"items": "array<FolderReconciliationItem>", "next_cursor": "string"}},
	},
	{
		ID: "photo_source_folder_reconciliation_complete", Path: "/api/v1/library/libraries/{library_id}/folders/{folder_id}/reconciliations/{run_id}/complete", Method: "POST",
		Summary: "Complete Photo Folder Reconciliation", Description: "Finalizes a fully received browser scan, records missing paths and possible unique moves, and returns durable counts and outcomes. It changes library provenance metadata only and never deletes photo assets or bytes.", Category: "library",
		RESTException: module.BrowserRESTException("Requires the owner-scoped run's current lease token and write capability."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{leaseField: "string returned when the run starts"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "status": "completed", "added_count": "integer", "changed_count": "integer", "unchanged_count": "integer", "missing_count": "integer", "move_candidate_count": "integer"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The scan is incomplete or the lease token is invalid"}, {Status: 404, Code: "not_found", Description: "The run is absent or not owned by this identity"}, {Status: 409, Code: "lease_conflict", Description: "The run lease is expired or no longer current"}},
	},
	{
		ID: "photo_source_folder_reconciliation_unavailable", Path: "/api/v1/library/libraries/{library_id}/folders/{folder_id}/reconciliations/unavailable", Method: "POST",
		Summary: "Record an Unavailable Photo Source Folder", Description: "Records an owner-reported permission denial or unavailable local source before enumeration. The terminal history entry contains no paths, creates no scan items, and never classifies catalog paths as missing.", Category: "library",
		RESTException: module.BrowserRESTException("Requires the collection owner and write capability. The caller sends a bounded reason code only, never a host path or operating-system error text."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"reason_code": "permission_denied|unavailable"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "status": "unavailable", "failure_code": "permission_denied|unavailable", "expected_item_count": "0"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The reason code is unsupported"}, {Status: 404, Code: "not_found", Description: "The folder is absent or not owned by this identity"}},
	},
	{
		ID: "photo_source_folder_location_relink", Path: "/api/v1/library/libraries/{library_id}/folders/{folder_id}/relink", Method: "POST",
		Summary: "Relink a Confirmed Moved Photo Path", Description: "Updates one owner-confirmed source-relative path only when the old path and selected destination have the same stored SHA-256 and size. It preserves the asset and original bytes and records an audit event without storing either path in the audit record.", Category: "library",
		RESTException: module.BrowserRESTException("The caller supplies only collection-relative paths and a locally computed digest; the server never reads the source folder."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"from_relative_path": "canonical relative path already linked to this folder", "to_relative_path": "new canonical relative path", "sha256": "lowercase SHA-256 of selected destination bytes", "size_bytes": "selected destination byte count", "source_modified_at": "RFC3339 timestamp from the selected destination"}},
		Response:      &module.Schema{Type: "empty"},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The destination digest or metadata does not match the linked asset"}, {Status: 404, Code: "not_found", Description: "The source path or active folder is absent from this owned collection"}, {Status: 409, Code: "source_path_exists", Description: "The destination path is already linked in this folder"}},
	},
	{
		ID: "photo_import_runs_list", Path: "/api/v1/library/libraries/{library_id}/runs", Method: "GET",
		Summary: "List Photo Import Runs", Description: "Lists recent owner-scoped browser import runs with durable per-path counts.", Category: "library",
		RESTException: module.BrowserRESTException("Run records contain relative paths and processing state, never source host paths."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"runs": "array<PhotoImportRun with per-file, duplicate, retryable, and unsupported counts>"}},
	},
	{
		ID: "photo_import_run_get", Path: "/api/v1/library/libraries/{library_id}/runs/{run_id}", Method: "GET",
		Summary: "Read Photo Import Run", Description: "Returns one owner-scoped run summary, including runs outside the recent-history page.", Category: "library",
		RESTException: module.BrowserRESTException("Run details are scoped to the authenticated collection owner."),
		Response:      &module.Schema{Type: "PhotoImportRun"},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The run is absent or not owned by this identity"}},
	},
	{
		ID: "photo_import_repair_queue", Path: "/api/v1/library/libraries/{library_id}/repair-queue", Method: "GET",
		Summary: "List Photo Repair Queue", Description: "Lists cursor-paged failed photo imports and incomplete category tasks across all runs in one owned collection, including retry eligibility and source-folder recovery state.", Category: "library",
		RESTException: module.BrowserRESTException("This is a read model over durable import and category-task state. Import retries require browser folder reselection and manifest verification; category retries use retained owner-checked asset bytes."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer, maximum 200", "cursor": "opaque queue cursor"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"items": "array<PhotoImportRepairItem with kind import|category>", "next_cursor": "string"}},
	},
	{
		ID: "photo_import_run_create", Path: "/api/v1/library/libraries/{library_id}/folders/{folder_id}/runs", Method: "POST",
		Summary: "Start Photo Import Run", Description: "Creates a durable import record with a snapshot of the selected source folder settings.", Category: "library",
		RESTException: module.BrowserRESTException("Requires a selected saved source folder; records no absolute path or browser handle."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "status": "string", "source_folder_id": "string", leaseField: "string", "lease_expires_at": "timestamp"}},
	},
	{
		ID: "photo_import_run_manifest_append", Path: "/api/v1/library/libraries/{library_id}/runs/{run_id}/items", Method: "POST",
		Summary: "Record Photo Import Manifest", Description: "Adds up to 500 selected relative-path candidates to a preparing import record; repeated identical batches are safe.", Category: "library",
		RESTException: module.BrowserRESTException("Manifest candidates are browser-selected file metadata and do not grant server filesystem access."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{leaseField: "current run lease token", "candidates": "array<PhotoImportCandidate>"}},
	},
	{
		ID: "photo_import_run_items_list", Path: "/api/v1/library/libraries/{library_id}/runs/{run_id}/items", Method: "GET",
		Summary: "Inspect Photo Import Paths", Description: "Lists bounded, cursor-paged per-path import state, unsupported-format outcomes, and repair errors for an owned run.", Category: "library",
		RESTException: module.BrowserRESTException("Path details are readable only by the owning collection identity."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer, maximum 200", "cursor": "opaque cursor"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"items": "array<PhotoImportRunItem including outcome_code>", "next_cursor": "string"}},
	},
	{
		ID: "photo_import_category_tasks_update", Path: "/api/v1/library/libraries/{library_id}/runs/{run_id}/category-tasks", Method: "PATCH",
		Summary: "Update Import Category Retry State", Description: "Persists pending, running, completed, or failed state for local category work attached to imported paths.", Category: "library",
		RESTException: module.BrowserRESTException("Category retry state and errors are scoped to the owner and import run."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{leaseField: "current run lease token", "tasks": "array<{relative_path,state,error}>"}},
	},
	{
		ID: "photo_import_run_start", Path: "/api/v1/library/libraries/{library_id}/runs/{run_id}/start", Method: "POST",
		Summary: "Start Photo Import after Manifest", Description: "Moves a prepared import run into processing only after its browser-selected manifest is recorded.", Category: "library",
		RESTException: module.BrowserRESTException("Requires the lease token returned by run creation; transitions the current preparation lease to running."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{leaseField: "current run lease token"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"run_id": "string", leaseField: "string", "lease_expires_at": "timestamp"}},
	},
	{
		ID: "photo_import_run_resume_check", Path: "/api/v1/library/libraries/{library_id}/runs/{run_id}/resume-check", Method: "POST",
		Summary: "Verify Photo Import Run Manifest", Description: "Compares one bounded batch of a reselected folder with the durable run before it can resume.", Category: "library",
		RESTException: module.BrowserRESTException("The browser supplies selected file metadata only; the API never opens source paths."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"total_count": "integer", "candidates": "array of up to 500 PhotoImportCandidate"}},
	},
	{
		ID: "photo_import_run_resume", Path: "/api/v1/library/libraries/{library_id}/runs/{run_id}/resume", Method: "POST",
		Summary: "Resume Photo Import Run", Description: "Atomically reclaims an incomplete owner-scoped run after the selected manifest has been checked and returns a fresh lease token.", Category: "library",
		RESTException: module.BrowserRESTException("A live lease conflicts; expired or terminal incomplete runs can be reclaimed. Full-run resume resets all failures, while a single-path repair resets only that path."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"relative_path": "optional failed path to repair without resetting other failed paths"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"run_id": "string", leaseField: "string", "lease_expires_at": "timestamp"}},
	},
	{
		ID: "photo_import_run_lease_heartbeat", Path: "/api/v1/library/libraries/{library_id}/runs/{run_id}/lease", Method: "PATCH",
		Summary: "Renew Photo Import Run Lease", Description: "Extends the current owner-scoped import or category-retry lease while work is active.", Category: "library",
		RESTException: module.BrowserRESTException("A stale token cannot renew a lease after expiry or takeover."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{leaseField: "current run lease token"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"lease_expires_at": "timestamp"}},
	},
	{
		ID: "photo_import_category_run_claim", Path: "/api/v1/library/libraries/{library_id}/runs/{run_id}/category-lease", Method: "POST",
		Summary: "Claim Photo Category Retry Lease", Description: "Claims an owner-scoped completed run with pending, running, or failed category tasks without reopening its completed import status.", Category: "library",
		RESTException: module.BrowserRESTException("The returned lease token fences category-task updates; a concurrent live claimant receives conflict."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"run_id": "string", leaseField: "string", "lease_expires_at": "timestamp"}},
	},
	{
		ID: "photo_import_run_item_update", Path: "/api/v1/library/libraries/{library_id}/runs/{run_id}/items", Method: "PATCH",
		Summary: "Update Photo Import Item State", Description: "Records one relative path as pending, imported, skipped, or failed within an owned run.", Category: "library",
		RESTException: module.BrowserRESTException("Item state is scoped to the owner and source folder run."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{leaseField: "current run lease token", "items": "array<{relative_path,state,outcome_code,error}>"}},
	},
	{
		ID: "photo_import_run_finish", Path: "/api/v1/library/libraries/{library_id}/runs/{run_id}", Method: "PATCH",
		Summary: "Finish Photo Import Run", Description: "Marks an owned run completed, failed, or cancelled.", Category: "library",
		RESTException: module.BrowserRESTException("The run terminal state is durable and does not delete imported assets."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{leaseField: "current run lease token", "status": "completed|failed|cancelled"}},
	},
	{
		ID: "photo_assets_list", Path: "/api/v1/library/libraries/{library_id}/assets", Method: "GET",
		Summary: "Browse Photo Assets", Description: "Reads a stable cursor page ordered by capture time, including photos and video clips.", Category: "library",
		RESTException: module.BrowserRESTException("The browser gallery uses a bounded cursor-based JSON contract."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer, maximum 200", "cursor": "opaque cursor bound to search, sort, lifecycle state, and all filters", "q": "optional bounded search text", "sort": "newest|oldest|largest|smallest|path_asc|path_desc|capture_asc|capture_desc", "state": "active|private|trash", "preview": "true includes indexed miniature JPEGs for visible originals", "subject_id": "optional subject ID", "album_id": "optional album ID", "media_kind": "image|video", "year": "integer", "month": "integer 1–12", "favorite": "optional true|false", "review_state": "optional unreviewed|keep|reject", "min_rating": "optional integer 1–5", "min_width": "optional integer 1–30000 pixels", "max_width": "optional integer 1–30000 pixels", "min_height": "optional integer 1–30000 pixels", "max_height": "optional integer 1–30000 pixels", "format": "optional exact format token or unknown", "media_type": "optional exact MIME type or unknown", "orientation_state": "known|unknown"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"assets": "array<PhotoAsset>", "next_cursor": "string"}},
	},
	{
		ID: "photo_library_configuration_export", Path: "/api/v1/library/libraries/{library_id}/configuration/export", Method: "GET",
		Summary: "Export Photo Collection Configuration", Description: "Downloads a versioned, path- and credential-free JSON snapshot of collection settings, active and archived folder policies, user tag labels, album labels, and saved views. It excludes photo bytes, asset and album membership, source paths, database IDs, and credentials; maximum output is 8 MiB.", Category: "library",
		RESTException: module.BrowserRESTException("Only the authenticated collection owner can export configuration; response is private and no-store."),
		Response:      &module.Schema{Type: "application/json", Properties: map[string]string{"format": "image-tools-photo-library-configuration", "schema_version": "1", "collection": "name, timezone, default metadata and detection policies", "folders": "label, archived state, folder settings; no source path", "tags": "user tag labels", "albums": "album labels; no photo membership", "subjects": "person/pet kind and label; no photo assignments", "saved_views": "query, sort, filters, optional subject kind and label"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The collection is absent or not owned by this identity"}, {Status: 409, Code: "conflict", Description: "A saved view references a missing subject"}, {Status: 413, Code: "too_large", Description: "Configuration exceeds the bounded item or 8 MiB output limit"}},
	},
	{
		ID: "photo_library_configuration_import", Path: "/api/v1/library/libraries/{library_id}/configuration/import", Method: "POST",
		Summary: "Merge Photo Collection Configuration", Description: "Validates and atomically merges version 1 collection settings, folder policies, user tag labels, album labels, named subject groups, and saved views into an owned collection. Omitted target entries remain. It never changes photo bytes, source paths, asset/tag assignments, or album memberships. Face/pet opt-in settings are left untouched unless apply_detection_policies is explicitly true; disabling a policy clears its regions and assignments.", Category: "library",
		RESTException: module.BrowserRESTException("Only the authenticated collection owner can import configuration. The complete document is validated before a transactional merge."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"configuration": "PortableConfiguration version 1; maximum 8 MiB", "apply_detection_policies": "optional boolean false; true explicitly applies exported face/pet opt-in states and may delete regions/assignments when disabling"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"status": "merged", "folders": "integer", "tags": "integer", "albums": "integer", "subjects": "integer", "saved_views": "integer", "detection_policies_applied": "boolean", "pet_job_cancellation_failures": "integer"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The document is malformed, unsupported, oversized, or has invalid configuration"}, {Status: 404, Code: "not_found", Description: "The destination collection is absent or not owned by this identity"}, {Status: 409, Code: "conflict", Description: "The collection name conflicts with another owned collection"}, {Status: 413, Code: "too_large", Description: "The configuration exceeds the 8 MiB limit"}},
	},
	{
		ID: "photo_assets_export", Path: "/api/v1/library/libraries/{library_id}/assets/export", Method: "POST",
		Summary: "Export Photos and Catalog Manifest", Description: "Downloads up to 200 owner-checked original photos in a ZIP with per-photo JSON sidecars and a machine-readable manifest containing content hashes, metadata, source locations, tags, reviews, and category provenance. Export is capped at 128 MiB of original bytes and 8 MiB of manifest data.", Category: "library",
		RESTException: module.BrowserRESTException("The browser receives a private no-store ZIP download; no host filesystem path is read or written."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_ids": "array<string>, 1–200 unique IDs"}},
		Response:      &module.Schema{Type: "binary", Properties: map[string]string{"content_type": "application/zip", "contents": "original photos, sidecars, manifest.json"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The selected IDs are invalid or exceed 200 photos"}, {Status: 404, Code: "not_found", Description: "One or more photos are absent or not owned by this identity"}, {Status: 413, Code: "too_large", Description: "Original bytes, locations, or manifest exceed the export limits"}},
	},
	{
		ID: "photo_data_import_preview", Path: "/api/v1/library/libraries/{library_id}/data-import-preview", Method: "POST",
		Summary: "Preview Photo Data Import", Description: "Read-only, owner-scoped comparison of up to 200 package SHA-256 identities and up to 200 package-v2 relationships with a destination collection. The client reports whether each local original was verified; the API does not inspect host files. Results are best-effort observations and do not apply assets or relationships.", Category: "library",
		RESTException: module.BrowserRESTException("Requires an authenticated collection owner. Local file verification is performed by the client after explicit file access."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"records": "optional array of package-v2 {record_sequence, asset_key, kind, payload} envelopes. The same decoder checks each relationship during preview and apply", "folder_mappings": "optional array of up to 500 source_folder_label and destination_folder_id pairs", "items": "array of up to 200 {asset_key: sha256:<digest>, sha256: lowercase digest, size_bytes: positive, local_status: verified|missing|unavailable|size_conflict|digest_conflict|duplicate reported by client}", "references": "array of up to 200 {record_sequence, asset_key, record_kind, reference_kind: folder|tag|album|subject|category, label, optional subject_kind, source_archived}; references are client-extracted from validated portable records", "authored_values": "array of up to 200 source review or explicit category-override values; notes are compared in memory and are not stored", "configuration": "optional format-1 portable collection configuration, validated by the same normalizer used by apply"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"relationships": "one outcome per input record in order, with failure codes, reference and conflict choices when applicable", "destination_observation": "best_effort_during_preview", "local_verification": "client_reported", "apply_supported": "false", "items": "asset identity outcomes", "references": "resolved, missing_reference, unsupported_reference, or destination_conflict label outcomes", "authored_values": "additive, equal, preserved, or owner-choice-required review/override outcomes with available choices", "configuration": "create, overwrite, update, name-conflict, saved-view-subject, and policy-choice observations"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The preview is malformed or exceeds 200 assets"}, {Status: 404, Code: "not_found", Description: "The destination collection is absent or not owned by this identity"}},
	},
	{
		ID: "photo_data_import_run_create", Path: "/api/v1/library/libraries/{library_id}/data-import-runs", Method: "POST",
		Summary: "Start Durable Photo Package Apply", Description: "Creates an owner-scoped package-v2 apply run bound to a package fingerprint, active owner-selected destination folder, explicit source-folder mappings, expected counts, and conflict choices. Stores no package path or source payload. Original uploads are digest-verified through the existing guarded import boundary and checkpointed per asset before relationship application.", Category: "library",
		RESTException: module.BrowserRESTException("Requires authenticated collection owner and write capability."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"run_id": "optional caller-generated UUID idempotency key", "format_version": "2", "package_fingerprint": "lowercase SHA-256 of the package files", "destination_folder_id": "active destination source folder selected by the owner for uploaded originals", "folder_mappings": "up to 500 explicit package source-folder labels to active destination folder IDs, pinned to this run", "expected_asset_count": "nonnegative integer", "expected_record_count": "nonnegative integer", "review_conflict_policy": "preserve|replace", "override_conflict_policy": "preserve|replace"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"run": "PhotoDataImportRun including the pinned source-folder mappings; labels may contain personal text", leaseField: "short-lived fencing token", "lease_expires_at": "timestamp"}},
	},
	{
		ID: "photo_data_import_run_list", Path: "/api/v1/library/libraries/{library_id}/data-import-runs", Method: "GET",
		Summary: "List Photo Package Apply Runs", Description: "Returns a cursor-paged owner-scoped history of package import runs with status and processed/expected asset and relationship counts. No package payloads, paths, or lease tokens are returned.", Category: "library",
		RESTException: module.BrowserRESTException("Reads are limited to the authenticated collection owner."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer from 1 to 200", "cursor": "opaque cursor bound to this collection"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"runs": "array<PhotoDataImportRun>", "next_cursor": "opaque cursor or empty string"}},
	},
	{
		ID: "photo_data_import_run_get", Path: "/api/v1/library/libraries/{library_id}/data-import-runs/{run_id}", Method: "GET",
		Summary: "Get Photo Package Apply Status", Description: "Returns an owner-scoped durable package import run summary and its immutable source-folder label mappings. Mapping labels may contain user-authored personal text; source payloads, local paths, and lease tokens are omitted.", Category: "library",
		RESTException: module.BrowserRESTException("Reads are limited to the authenticated collection owner."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"run": "PhotoDataImportRun: expected and processed counts, status, choices, package fingerprint, and pinned folder mappings"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The run is absent or not owned by this identity"}},
	},
	{
		ID: "photo_data_import_run_cancel", Path: "/api/v1/library/libraries/{library_id}/data-import-runs/{run_id}/cancel", Method: "POST",
		Summary: "Cancel Photo Package Apply", Description: "Marks an active owner-scoped package import run cancelled, clears its fencing lease, and retains all committed checkpoints for inspection. Repeated cancellation is idempotent; completed runs remain completed.", Category: "library",
		RESTException: module.BrowserRESTException("Requires authenticated collection owner and write capability."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"run": "PhotoDataImportRun with cancelled or already-terminal status"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The run is absent or not owned by this identity"}},
	},
	{
		ID: "photo_data_import_run_resume", Path: "/api/v1/library/libraries/{library_id}/data-import-runs/{run_id}/resume", Method: "POST",
		Summary: "Resume Photo Package Apply", Description: "Issues a fresh fencing token only after the current run lease expires. Completed or actively leased runs cannot be claimed.", Category: "library",
		RESTException: module.BrowserRESTException("Requires authenticated collection owner and write capability."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"run": "PhotoDataImportRun", leaseField: "new short-lived fencing token", "lease_expires_at": "timestamp"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The run is absent or not owned by this identity"}, {Status: 409, Code: "lease_conflict", Description: "The run is active under an unexpired lease or is terminal"}},
	},
	{
		ID: "photo_data_import_run_records", Path: "/api/v1/library/libraries/{library_id}/data-import-runs/{run_id}/records", Method: "POST",
		Summary: "Apply Photo Package Record Batch", Description: "Applies or checkpoints up to 200 package records in one transaction under the run lease. Replays of an identical sequence and payload return their stored outcome; changed payloads are rejected. Mapped locations, album memberships, named subjects, active accepted user tags, reviews, and explicit category overrides are supported; other relationship kinds receive durable unsupported outcomes.", Category: "library",
		RESTException: module.BrowserRESTException("Requires authenticated collection owner and write capability; source review notes are not stored in the run."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{leaseField: "current run fencing token", "package_fingerprint": "must match the run", "records": "array of up to 200 {record_sequence, asset_key, kind, payload}"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"results": "per-record applied, already_applied, destination_conflict, missing_asset, unsupported_kind, invalid_record, or source_empty outcomes"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The batch is malformed or differs from a previously checkpointed payload"}, {Status: 409, Code: "lease_conflict", Description: "The run lease is stale, expired, or terminal"}},
	},
	{
		ID: "photo_data_import_run_records_list", Path: "/api/v1/library/libraries/{library_id}/data-import-runs/{run_id}/records", Method: "GET",
		Summary: "List Photo Package Record Outcomes", Description: "Returns cursor-paged durable relationship outcomes without source payloads. Sequence cursors are stable for the immutable run record inventory.", Category: "library",
		RESTException: module.BrowserRESTException("Reads are limited to the authenticated collection owner."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer from 1 to 200", "after_sequence": "last observed record sequence"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"items": "array<PhotoDataImportRecordCheckpoint> without package payloads"}},
	},
	{
		ID: "photo_data_import_assets_register", Path: "/api/v1/library/libraries/{library_id}/data-import-runs/{run_id}/assets", Method: "POST",
		Summary: "Register Package Asset Checkpoints", Description: "Registers bounded digest, size, format, and sequence identities for a verified photo package. The owner-scoped run lease fences idempotent batches; package paths and bytes are not stored.", Category: "library",
		RESTException: module.BrowserRESTException("Owner-scoped first-party package operation fenced by the durable run lease."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{leaseField: "current package-import lease", "package_fingerprint": "run-bound SHA-256", "items": "array<asset sequence, sha256:<digest>, digest, size up to 64 MiB, format, optional private flag>, 1–200. Private can only increase the restriction on matching originals"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"items": "array<durable package asset state and destination asset ID>"}},
	},
	{
		ID: "photo_data_import_assets_list", Path: "/api/v1/library/libraries/{library_id}/data-import-runs/{run_id}/assets", Method: "GET",
		Summary: "List Package Asset Checkpoints", Description: "Returns owner-scoped package asset states for resume; no package path or original bytes are returned.", Category: "library",
		RESTException: module.BrowserRESTException("Reads package-run checkpoint metadata for the authenticated collection owner."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer, maximum 200", "after_sequence": "last observed asset sequence"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"items": "array<PhotoDataImportAsset>"}},
	},
	{
		ID: "photo_data_import_asset_link", Path: "/api/v1/library/libraries/{library_id}/data-import-runs/{run_id}/assets/{asset_sequence}/link", Method: "POST",
		Summary: "Link Existing Package Asset", Description: "Links an already-present active same-digest asset into the owner's selected destination folder using a generated digest path, then checkpoints the link transactionally under the package-run lease.", Category: "library",
		RESTException: module.BrowserRESTException("Owner-scoped idempotent package operation fenced by the active run lease."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{leaseField: "current package-import lease", "package_fingerprint": "run-bound SHA-256"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"item": "PhotoDataImportAsset"}},
	},
	{
		ID: "photo_data_import_run_finish", Path: "/api/v1/library/libraries/{library_id}/data-import-runs/{run_id}/finish", Method: "POST",
		Summary: "Finish Photo Package Apply", Description: "Completes a run only after every expected relationship sequence has a durable outcome checkpoint.", Category: "library",
		RESTException: module.BrowserRESTException("Requires authenticated collection owner and write capability."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{leaseField: "current run fencing token"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "One or more expected record checkpoints are missing"}, {Status: 409, Code: "lease_conflict", Description: "The run lease is stale, expired, or terminal"}},
	},
	{
		ID: "photo_data_export_snapshot_start", Path: "/api/v1/library/libraries/{library_id}/data-exports", Method: "POST",
		Summary: "Snapshot Photo Collection for Export", Description: "Creates an owner-scoped durable snapshot of every retained asset, including trash, plus portable configuration and catalog relationship records in one SQLite transaction. Catalog metadata and relationships reflect one SQLite snapshot at run creation; original bytes remain in api-core and are checked against snapshotted SHA-256 and size at transfer time.", Category: "library",
		RESTException: module.BrowserRESTException("Requires the authenticated collection owner and write capability."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"run": "PhotoDataExportRun: opaque ID, catalog snapshot version, relationship count, collection name/timezone, item count, creation time"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The collection is absent or not owned by this identity"}},
	},
	{
		ID: "photo_data_export_snapshot_list", Path: "/api/v1/library/libraries/{library_id}/data-exports", Method: "GET",
		Summary: "List Photo Export Snapshots", Description: "Returns owner-scoped cursor pages of durable export inventory summaries.", Category: "library",
		RESTException: module.BrowserRESTException("Reads are limited to the authenticated collection owner."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer, maximum 200", "cursor": "opaque cursor"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"runs": "array<PhotoDataExportRun>", "next_cursor": "string"}},
	},
	{
		ID: "photo_data_export_snapshot_get", Path: "/api/v1/library/libraries/{library_id}/data-exports/{run_id}", Method: "GET",
		Summary: "Inspect Photo Export Snapshot", Description: "Returns an owner-scoped durable photo-data export summary, including catalog snapshot version and relationship count.", Category: "library",
		RESTException: module.BrowserRESTException("Reads are limited to the authenticated collection owner."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"run": "PhotoDataExportRun"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The snapshot is absent or not owned by this identity"}},
	},
	{
		ID: "photo_data_export_snapshot_configuration", Path: "/api/v1/library/libraries/{library_id}/data-exports/{run_id}/configuration", Method: "GET",
		Summary: "Read Snapshotted Photo Library Configuration", Description: "Returns the portable path-free collection configuration captured atomically with this export run. It does not read current live configuration.", Category: "library",
		RESTException: module.BrowserRESTException("Reads require the authenticated collection owner."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"format": "image-tools-photo-library-configuration", "schema_version": "integer", "collection": "collection settings", "folders": "array<folder policy>", "tags": "array<string>", "albums": "array<string>", "subjects": "array<kind and label>", "saved_views": "array<saved view>"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The snapshot is absent or not owned by this identity"}, {Status: 409, Code: "conflict", Description: "The snapshot predates catalog relationship capture"}},
	},
	{
		ID: "photo_data_export_snapshot_records", Path: "/api/v1/library/libraries/{library_id}/data-exports/{run_id}/records", Method: "GET",
		Summary: "Page Snapshotted Photo Catalog Relationships", Description: "Returns immutable, cursor-paged portable relationship records captured with the run, keyed by SHA-256 asset identity and label-based references. Records include source-folder labels and relative paths as provenance; they never include host paths or database IDs.", Category: "library",
		RESTException: module.BrowserRESTException("Reads require the authenticated collection owner."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer, maximum 200", "cursor": "opaque cursor bound to run"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"records": "array<PhotoDataExportRecord>", "next_cursor": "string"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The snapshot is absent or not owned by this identity"}, {Status: 409, Code: "conflict", Description: "The snapshot predates catalog relationship capture"}},
	},
	{
		ID: "photo_data_export_snapshot_items", Path: "/api/v1/library/libraries/{library_id}/data-exports/{run_id}/items", Method: "GET",
		Summary: "Page Photo Export Snapshot Items", Description: "Returns stable asset-ID cursor pages with snapshotted SHA-256, size, media facts, basic metadata, minimum linked relative path, and active/trash state. Full source locations and relationships are separate cursor-paged records. Blob references are never returned.", Category: "library",
		RESTException: module.BrowserRESTException("Reads are limited to the authenticated collection owner."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer, maximum 200", "cursor": "opaque cursor bound to library and run"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"items": "array<PhotoDataExportItem>", "next_cursor": "string"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The snapshot is absent or not owned by this identity"}},
	},
	{
		ID: "photo_data_export_original", Path: "/api/v1/library/libraries/{library_id}/data-exports/{run_id}/items/{asset_id}/original", Method: "GET",
		Summary: "Download Snapshotted Photo Original", Description: "Streams one original only when its current catalog digest and size still match the owner's durable export snapshot. The server verifies bytes and SHA-256 before returning them; clients can independently verify the response Digest header.", Category: "library",
		RESTException: module.BrowserRESTException("Reads require the authenticated collection owner. The original remains in api-core storage and is not copied to SQLite."),
		Response:      &module.Schema{Type: "binary", Properties: map[string]string{"content_type": "snapshotted photo media type", "content_length": "snapshotted byte size", "etag": "sha256 digest", "digest": "sha-256 response digest"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The snapshot item or original is absent"}, {Status: 409, Code: "conflict", Description: "The current original no longer matches the snapshot digest and size"}, {Status: 413, Code: "too_large", Description: "The original exceeds the bounded per-transfer size"}},
	},
	{
		ID: "photo_data_export_snapshot_delete", Path: "/api/v1/library/libraries/{library_id}/data-exports/{run_id}", Method: "DELETE",
		Summary: "Delete Photo Export Snapshot", Description: "Removes only the saved inventory rows. It never deletes catalog assets or original blobs.", Category: "library",
		RESTException: module.BrowserRESTException("Requires the authenticated collection owner and write capability."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"status": "deleted"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The snapshot is absent or not owned by this identity"}},
	},
	{
		ID: "photo_asset_trash", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/trash", Method: "POST",
		Summary: "Move Photo to Trash", Description: "Soft-deletes one owned photo from normal browsing while retaining its original bytes, source paths, tags, review data, and group assignments for restoration.", Category: "library",
		RESTException: module.BrowserRESTException("Trash and restore are reversible owner-authored lifecycle operations; this route does not reclaim blob storage."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"asset_id": "string", "lifecycle_state": "trashed"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The photo is absent or not owned by this identity"}},
	},
	{
		ID: "photo_asset_restore", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/restore", Method: "POST",
		Summary: "Restore Photo from Trash", Description: "Returns one owned photo to active browsing without changing its bytes, metadata, tags, review data, or assignments.", Category: "library",
		RESTException: module.BrowserRESTException("Only the authenticated collection owner can restore an asset."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"asset_id": "string", "lifecycle_state": "active"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The photo is absent or not owned by this identity"}},
	},
	{
		ID: "photo_assets_trash_batch", Path: "/api/v1/library/libraries/{library_id}/assets/trash/batch", Method: "POST",
		Summary: "Move Photos to Trash in a Batch", Description: "Soft-deletes up to 200 uniquely selected photos from active browsing in one atomic, owner-checked operation while retaining their original bytes and metadata.", Category: "library",
		RESTException: module.BrowserRESTException("Batch trash validates ownership of every asset before changing any lifecycle state."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_ids": "array<string>, 1–200 unique IDs"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"updated_count": "integer", "lifecycle_state": "trashed"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The selected IDs are invalid or exceed 200 photos"}, {Status: 404, Code: "not_found", Description: "One or more photos are absent or not owned by this identity"}},
	},
	{
		ID: "photo_assets_restore_batch", Path: "/api/v1/library/libraries/{library_id}/assets/restore/batch", Method: "POST",
		Summary: "Restore Photos from Trash in a Batch", Description: "Returns up to 200 uniquely selected photos to active browsing in one atomic, owner-checked operation without changing their bytes or metadata.", Category: "library",
		RESTException: module.BrowserRESTException("Batch restore validates ownership of every asset before changing any lifecycle state."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_ids": "array<string>, 1–200 unique IDs"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"updated_count": "integer", "lifecycle_state": "active"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The selected IDs are invalid or exceed 200 photos"}, {Status: 404, Code: "not_found", Description: "One or more photos are absent or not owned by this identity"}},
	},
	{
		ID: "photo_assets_import", Path: "/api/v1/library/libraries/{library_id}/import", Method: "POST",
		Summary: "Import a Photo", Description: "Accepts one decoder-verified JPEG, PNG, GIF, WebP, AVIF, HEIC, TIFF, or BMP image or a locally probed video clip, enforces byte and pixel limits, validates the active folder-import or package-import lease and registered digest, deduplicates bytes, and associates it with a normalized folder-relative path.", Category: "library",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonMultipartUpload,
			Note:   "A browser-selected file is uploaded as multipart bytes with a relative path; it is not a server filesystem path.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			},
		},
		Request:  &module.Schema{Type: "multipart/form-data", Properties: map[string]string{"file": "media bytes, max 64 MiB", "source_modified_at": "RFC3339 date", "capture_time_utc": "optional RFC3339 capture date", "album": "optional album title", "source_folder_id": "string for folder import; package run uses its stored destination folder", "relative_path": "normalized source-folder path; package run derives photos/<digest>.<extension>", "import_run_id": "optional folder-import run UUID", "data_import_run_id": "optional package-import run UUID", "asset_sequence": "registered package manifest sequence", "asset_key": "sha256:<digest>", "package_fingerprint": "package-import run fingerprint", leaseField: "required with either run ID"}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"asset": "PhotoAsset", "duplicate": "boolean"}},
		Errors:   []module.ErrorDesc{{Status: 413, Code: "too_large", Description: "The encoded image or decoded dimensions exceed the library limit"}, {Status: 415, Code: "unsupported_format", Description: "The server cannot recognize this photo format"}, {Status: 422, Code: "invalid_image", Description: "The image cannot be read or has invalid dimensions"}},
	},
	{
		ID: "photo_assets_content", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}", Method: "GET",
		Summary: "Read Photo Asset Bytes", Description: "Streams a verified original with range support. Guests receive a rendered JPEG without identifying metadata.", Category: "library",
		RESTException: module.BrowserRESTException("The browser gallery streams owner-checked image bytes with their image MIME type."),
		Response:      &module.Schema{Type: "binary", Properties: map[string]string{"content-type": "image MIME type"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The asset is absent or not owned by this identity"}},
	},
	{
		ID: "photo_asset_locations_list", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/locations", Method: "GET",
		Summary: "List Photo Source Paths", Description: "Lists the retained source-folder associations for one content-addressed photo, including archived folder configurations.", Category: "library",
		RESTException: module.BrowserRESTException("Owner-scoped metadata only; source paths do not grant access to the original folders."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer, maximum 200", "cursor": "opaque asset-bound cursor"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"locations": "array<PhotoAssetLocation>", "next_cursor": "string"}},
	},
	{
		ID: "photo_asset_thumbnail", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/thumbnail", Method: "GET",
		Summary: "Read Photo Thumbnail", Description: "Returns a cached JPEG preview up to 320 pixels on each side, rendering it from the original on the first request.", Category: "library",
		RESTException: module.BrowserRESTException("Thumbnail reads are owner-checked before cache access; cache data is regenerable and stored in the cache placement."),
		Response:      &module.Schema{Type: "binary", Properties: map[string]string{"content-type": "image/jpeg", "etag": "derivative content hash"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The asset is absent or not owned by this identity"}, {Status: 422, Code: "thumbnail_unavailable", Description: "The stored original cannot be safely decoded into a thumbnail"}},
	},
	{ID: "photo_thumbnail_cache_status", Path: "/api/v1/library/libraries/{library_id}/thumbnail-cache", Method: "GET", Summary: "Read Thumbnail Cache and Retention Status", Description: "Returns the latest measured bytes and outcome written by the existing image-tools cache-retention owner. Measurements are instance-wide and timestamped; the endpoint does not scan storage or expose paths.", Category: "library", RESTException: module.BrowserRESTException("Requires read access to an owned photo collection; status covers the shared thumbnail cache for this image-tools instance."), Response: &module.Schema{Type: "object", Properties: map[string]string{"status": "ThumbnailRetentionStatus; available=false until a retention cycle receipt exists"}}},
	{
		ID: "photo_asset_tags_list", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/tags", Method: "GET",
		Summary: "List Photo Tags", Description: "Lists active and removed user assignments plus model tag suggestions for recovery on an owned photo asset.", Category: "library",
		RESTException: module.BrowserRESTException("The browser tag editor uses an explicit JSON contract."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"tags": "array<PhotoTag> (includes removed user rows; removed_at is present only for removed rows)", "imported_evidence": "array<ImportedTagEvidence> (unverified source claims; never applied as destination user tags or deletes)", "imported_evidence_truncated": "boolean"}},
	},
	{
		ID: "photo_asset_source_state_evidence", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/source-state-evidence", Method: "GET",
		Summary: "Read Imported Asset Metadata and Lifecycle Evidence", Description: "Returns bounded owner-scoped source metadata, media facts, and active/trash claims separately from the destination asset. Claims never overwrite destination metadata or lifecycle state.", Category: "library",
		RESTException: module.BrowserRESTException("Requires read access to an owned photo asset."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"evidence": "array<ImportedAssetStateEvidence>", "truncated": "boolean"}},
	},
	{
		ID: "photo_asset_tags_assign", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/tags", Method: "POST",
		Summary: "Assign a User Tag", Description: "Adds a normalized user-authored tag without overwriting machine suggestions.", Category: "library",
		RESTException: module.BrowserRESTException("The browser tag editor uses an explicit JSON contract."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"label": "string, maximum 64 characters"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "label": "string", "assignment_source": "user"}},
	},
	{
		ID: "photo_tags_catalog", Path: "/api/v1/library/libraries/{library_id}/tags", Method: "GET",
		Summary: "Browse Collection User Tags", Description: "Returns cursor-paged collection tag labels and counts for active/removed user assignments and model review states, scoped to the verified owner.", Category: "library",
		RESTException: module.BrowserRESTException("The browser and CLI share the collection tag inventory read model."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"q": "optional label substring", "limit": "page size, maximum 200", "cursor": "next-page cursor bound to search"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"tags": "array<UserTagSummary>", "next_cursor": "string"}},
	},
	{
		ID: "photo_tags_batch_assign", Path: "/api/v1/library/libraries/{library_id}/tags/batch", Method: "POST",
		Summary: "Apply a User Tag to Selected Photos", Description: "Atomically assigns one normalized user-authored tag to up to 200 owned assets in a collection; model suggestions remain separate.", Category: "library",
		RESTException: module.BrowserRESTException("The photo selection toolbar submits an owner-checked bounded batch."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_ids": "array<string>, 1–200 distinct assets", "label": "string, maximum 64 characters"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"assigned_count": "integer"}},
	},
	{
		ID: "photo_tags_batch_remove", Path: "/api/v1/library/libraries/{library_id}/tags/batch-remove", Method: "POST",
		Summary: "Remove a User Tag from Selected Photos", Description: "Atomically soft-removes one normalized user-authored tag from up to 200 owned assets; removed assignments remain recoverable and model suggestions remain separate.", Category: "library",
		RESTException: module.BrowserRESTException("The photo selection toolbar submits an owner-checked bounded batch."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_ids": "array<string>, 1–200 distinct assets", "label": "string, maximum 64 characters"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"removed_count": "integer"}},
	},
	{
		ID: "photo_asset_tags_remove", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/tags/{tag_id}", Method: "DELETE",
		Summary: "Remove a User Tag", Description: "Soft-removes the user-authored tag assignment for one owned asset; removed assignments remain recoverable and model suggestions are not changed.", Category: "library",
		RESTException: module.BrowserRESTException("The browser tag editor uses an explicit HTTP delete contract."),
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The tag assignment is absent or not owned by this identity"}},
	},
	{
		ID: "photo_asset_tags_restore", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/tags/{tag_id}/restore", Method: "POST",
		Summary: "Restore a Removed User Tag", Description: "Restores one previously removed user-authored assignment for an owned asset; model suggestions are not changed.", Category: "library",
		RESTException: module.BrowserRESTException("The browser recovery list uses an explicit JSON restore contract."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"restored": "boolean"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The removed user tag assignment is absent or not owned by this identity"}},
	},
	{
		ID: "photo_tags_batch_restore", Path: "/api/v1/library/libraries/{library_id}/tags/batch-restore", Method: "POST",
		Summary: "Restore a User Tag on Selected Photos", Description: "Atomically restores one normalized user-authored tag on up to 200 owned assets; model suggestions remain separate.", Category: "library",
		RESTException: module.BrowserRESTException("The photo recovery toolbar submits an owner-checked bounded batch."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_ids": "array<string>, 1–200 distinct assets", "label": "string, maximum 64 characters"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"restored_count": "integer"}},
	},
	{
		ID: "photo_tags_remove_all", Path: "/api/v1/library/libraries/{library_id}/tags/remove-all", Method: "POST",
		Summary: "Recoverably Remove a Tag Across a Collection", Description: "Soft-removes all user-authored assignments for a normalized tag label in one owned collection. Assignment rows remain recoverable; model assignments are untouched.", Category: "library",
		RESTException: module.BrowserRESTException("This owner-scoped operation is a reversible collection-wide curation action."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"label": "string, maximum 64 characters"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"removed_count": "integer"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The user tag has no active assignments in this owned collection"}},
	},
	{
		ID: "photo_tags_restore_all", Path: "/api/v1/library/libraries/{library_id}/tags/restore-all", Method: "POST",
		Summary: "Restore a Tag Across a Collection", Description: "Restores all soft-removed user-authored assignments for a normalized tag label in one owned collection. Model assignments are untouched.", Category: "library",
		RESTException: module.BrowserRESTException("This owner-scoped operation reverses a collection-wide user-tag removal."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"label": "string, maximum 64 characters"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"restored_count": "integer"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The tag has no removed user assignments in this owned collection"}},
	},
	{
		ID: "photo_tags_rename", Path: "/api/v1/library/libraries/{library_id}/tags/rename", Method: "POST",
		Summary: "Rename or Merge User Tags", Description: "Moves user-authored assignments to a new collection tag in one transaction; model suggestions retain their original labels.", Category: "library",
		RESTException: module.BrowserRESTException("The operation is scoped to the verified owner and collection."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"old_label": "string", "new_label": "string"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"moved_count": "integer"}},
	},
	{
		ID: "photo_category_suggestions_list", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/categories/suggestions", Method: "GET",
		Summary: "List Photo Category Suggestions", Description: "Lists collection-scoped model category suggestions and their review states for an owned photo asset.", Category: "library",
		RESTException: module.BrowserRESTException("The browser review queue uses an explicit JSON contract."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"suggestions": "array<PhotoCategorySuggestion; locally generated and owner reviewed>", "imported_evidence": "array<ImportedCategoryEvidence; always unverified and not used for effective categories>", "imported_evidence_truncated": "boolean; capped at 100 rows"}},
	},
	{
		ID: "photo_category_override_get", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/categories/override", Method: "GET",
		Summary: "Read Effective Photo Category Override", Description: "Reads the owner-authored category list for one photo. When override_set is false, model suggestions remain effective; an explicitly empty list suppresses them.", Category: "library",
		RESTException: module.BrowserRESTException("The category correction is scoped to the authenticated owner and collection."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"override": "PhotoCategoryOverride including override_set, categories and updated_at"}},
	},
	{
		ID: "photo_category_override_set", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/categories/override", Method: "PUT",
		Summary: "Set User Photo Categories", Description: "Replaces the effective category list with up to ten unique taxonomy values. The user override remains authoritative when model suggestions are rerun; model evidence is retained separately.", Category: "library",
		RESTException: module.BrowserRESTException("The request accepts taxonomy values only and the API derives ownership from the authenticated context."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"categories": "array of 0–10 unique photo taxonomy values"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"override": "PhotoCategoryOverride"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The category list is invalid or contains duplicate/unknown values"}, {Status: 404, Code: "not_found", Description: "The photo is absent or not owned by this identity"}},
	},
	{
		ID: "photo_category_override_clear", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/categories/override", Method: "DELETE",
		Summary: "Clear User Photo Categories", Description: "Removes the user override and restores model suggestions as the effective categories without deleting suggestion or review evidence.", Category: "library",
		RESTException: module.BrowserRESTException("The operation is owner-scoped and idempotent."),
	},
	{
		ID: "photo_category_override_batch_set", Path: "/api/v1/library/libraries/{library_id}/assets/categories/override/batch", Method: "PUT",
		Summary: "Set Categories for Selected Photos", Description: "Atomically replaces effective categories for up to 200 uniquely selected photos. An empty category list intentionally suppresses model suggestions; originals and model evidence are retained.", Category: "library",
		RESTException: module.BrowserRESTException("Ownership of every photo is checked before any selected category is changed."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_ids": "array<string>, 1–200 unique photo IDs", "categories": "array of 0–10 unique photo taxonomy values"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"updated_count": "integer"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The selection or category list is invalid"}, {Status: 404, Code: "not_found", Description: "One or more photos are absent or not owned by this identity"}},
	},
	{
		ID: "photo_category_override_batch_clear", Path: "/api/v1/library/libraries/{library_id}/assets/categories/override/batch-clear", Method: "POST",
		Summary: "Clear Categories for Selected Photos", Description: "Atomically removes user category overrides for up to 200 uniquely selected photos, restoring model suggestions as effective categories where they exist.", Category: "library",
		RESTException: module.BrowserRESTException("Ownership of every photo is checked before any selected override is cleared."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_ids": "array<string>, 1–200 unique photo IDs"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"cleared_count": "integer"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The selection is empty, duplicated, or exceeds 200 photos"}, {Status: 404, Code: "not_found", Description: "One or more photos are absent or not owned by this identity"}},
	},
	{
		ID: "photo_category_suggestions_job_start", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/categories/suggestions/jobs", Method: "POST",
		Summary: "Start Local Photo Categorization", Description: "Submits the owned photo to the shared AI admission path for local-only tagging with BYOK and auto-acquire disabled; returns a durable job to wait on before saving its suggestions.", Category: "library",
		RESTException: module.BrowserRESTException("The API resolves the asset blob reference from owner-scoped collection state; callers never supply a blob ref or filesystem path."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"operation_id": "stable UUID for the durable tagging job"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"job_id": "durable job ID", "model_id": "selected tagger", "tier": "local-cpu|local-gpu", "estimated_seconds": "initial ETA"}},
	},
	{
		ID: "photo_category_suggestions_save", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/categories/suggestions", Method: "POST",
		Summary: "Save Photo Category Suggestions", Description: "Stores pending categories only when a successful local tagging job proves it analyzed the owned asset; user tags remain separate.", Category: "library",
		RESTException: module.BrowserRESTException("The browser review queue posts a JSON suggestion batch."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"model_id": "string, must match the verified tagging job", "source_job_id": "UUID; categories are derived from its stored output"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"suggestions": "array<PhotoCategorySuggestion>"}},
	},
	{
		ID: "photo_category_suggestion_review", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/categories/suggestions/{suggestion_id}", Method: "PATCH",
		Summary: "Review Photo Category Suggestion", Description: "Accepts or rejects one category suggestion for an owned asset without changing model provenance.", Category: "library",
		RESTException: module.BrowserRESTException("The browser review queue updates one suggestion's review state."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"review_state": "accepted|rejected"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"suggestion": "PhotoCategorySuggestion"}},
	},
	{
		ID: "photo_subjects_list", Path: "/api/v1/library/libraries/{library_id}/subjects", Method: "GET",
		Summary: "List People and Pets", Description: "Lists user-named person and pet groups in one owned photo collection. These groups do not imply model recognition.", Category: "library",
		RESTException: module.BrowserRESTException("Subject names and assignments are user-authored collection metadata."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"subjects": "array<PhotoSubject>"}},
	},
	{
		ID: "photo_subjects_create", Path: "/api/v1/library/libraries/{library_id}/subjects", Method: "POST",
		Summary: "Create a Person or Pet Group", Description: "Creates a private, user-named person or pet group within one owned collection; it performs no recognition or cross-collection matching.", Category: "library",
		RESTException: module.BrowserRESTException("Subject groups are explicit user-authored metadata."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"kind": "person|pet", "label": "string, maximum 64 characters"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "kind": "person|pet", "label": "string"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The subject kind or label is invalid"}},
	},
	{
		ID: "photo_subjects_merge", Path: "/api/v1/library/libraries/{library_id}/subjects/{source_subject_id}/merge", Method: "POST",
		Summary: "Merge Duplicate Person or Pet Groups", Description: "Moves the source group's photo and detected-region assignments into an owned same-kind target group, then removes the source group atomically.", Category: "library",
		RESTException: module.BrowserRESTException("The operation is scoped to one authenticated collection owner and cannot merge people with pets or groups across collections."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"target_subject_id": "string"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"subject": "PhotoSubject"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The source and target must be different groups of the same kind"}, {Status: 404, Code: "not_found", Description: "A group is absent or not owned by this identity"}},
	},
	{
		ID: "photo_subjects_split", Path: "/api/v1/library/libraries/{library_id}/subjects/{subject_id}/split", Method: "POST",
		Summary: "Split Selected Photos into a Person or Pet Group", Description: "Creates a same-kind group and moves selected owned photo assignments and matching assigned face or pet-region links atomically; other source assignments stay in place.", Category: "library",
		RESTException: module.BrowserRESTException("The split is owner-scoped, accepts at most 200 unique photos, and creates a uniquely named group in the same collection."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"label": "string, unique same-kind label, maximum 64 characters", "asset_ids": "array<string>, 1–200 unique owned photo IDs"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"subject": "PhotoSubject", "moved_photo_count": "integer", "moved_region_count": "integer"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The label or 1–200 unique photo selection is invalid"}, {Status: 404, Code: "not_found", Description: "The source group or a selected photo is absent or not owned by this identity"}, {Status: 409, Code: "already_exists", Description: "A same-kind group with this label already exists"}},
	},
	{
		ID: "photo_subject_assets_batch_assign", Path: "/api/v1/library/libraries/{library_id}/subjects/{subject_id}/assets/batch", Method: "POST",
		Summary: "Assign Selected Photos to a Person or Pet", Description: "Adds up to 200 selected owned photos to one named group atomically.", Category: "library",
		RESTException: module.BrowserRESTException("The operation is collection-owner scoped and creates user-authored assignments only."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_ids": "array<string>, 1–200 unique IDs"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"assigned_count": "integer"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The selection must contain 1–200 unique photo IDs"}, {Status: 404, Code: "not_found", Description: "A photo or subject is absent or not owned by this identity"}},
	},
	{
		ID: "photo_subject_assets_batch_remove", Path: "/api/v1/library/libraries/{library_id}/subjects/{subject_id}/assets/batch-remove", Method: "POST",
		Summary: "Remove Selected Photos from a Person or Pet", Description: "Removes up to 200 selected photo assignments from one named group atomically; photos and other group assignments remain.", Category: "library",
		RESTException: module.BrowserRESTException("The operation is collection-owner scoped and removes user-authored assignment records only."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"asset_ids": "array<string>, 1–200 unique IDs"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"removed_count": "integer"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_request", Description: "The selection must contain 1–200 unique photo IDs"}, {Status: 404, Code: "not_found", Description: "A photo or subject is absent or not owned by this identity"}},
	},
	{
		ID: "photo_subjects_delete", Path: "/api/v1/library/libraries/{library_id}/subjects/{subject_id}", Method: "DELETE",
		Summary: "Delete a Person or Pet Group", Description: "Deletes one owned collection's named group and its photo assignments.", Category: "library",
		RESTException: module.BrowserRESTException("Deletion cascades only within the owning collection."),
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The subject is absent or not owned by this identity"}},
	},
	{
		ID: "photo_subject_assets_list", Path: "/api/v1/library/libraries/{library_id}/subjects/{subject_id}/assets", Method: "GET",
		Summary: "Browse a Person or Pet Group", Description: "Returns a cursor-paged set of photos manually assigned to one owned collection subject.", Category: "library",
		RESTException: module.BrowserRESTException("The subject gallery uses the same stable timestamp-and-ID cursor contract as the collection gallery."),
		Request:       &module.Schema{Type: "query", Properties: map[string]string{"limit": "integer, maximum 200", "cursor": "opaque cursor bound to all filters", "search": "optional path, metadata, tag, category, or subject text", "sort": "newest|oldest|largest|smallest|path_asc|path_desc|capture_asc|capture_desc", "state": "active|private|trash", "preview": "true includes indexed miniature JPEGs for visible originals", "subject_id": "optional subject ID", "album_id": "optional album ID", "media_kind": "image|video", "year": "integer", "month": "integer 1–12", "favorite": "optional true|false", "review_state": "optional unreviewed|keep|reject", "min_rating": "optional integer 1–5", "min_width": "optional integer 1–30000 pixels", "max_width": "optional integer 1–30000 pixels", "min_height": "optional integer 1–30000 pixels", "max_height": "optional integer 1–30000 pixels", "format": "optional exact format token or unknown", "media_type": "optional exact MIME type or unknown", "orientation_state": "known|unknown"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"assets": "array<PhotoAsset>", "next_cursor": "string"}},
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The subject is absent or not owned by this identity"}},
	},
	{
		ID: "photo_asset_subjects_list", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/subjects", Method: "GET",
		Summary: "List Photo People and Pets", Description: "Lists user-assigned person and pet groups for one owned photo.", Category: "library",
		RESTException: module.BrowserRESTException("Assignments are explicit user-authored metadata."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"subjects": "array<PhotoSubject>"}},
	},
	{
		ID: "photo_asset_subject_assign", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/subjects/{subject_id}", Method: "PUT",
		Summary: "Assign a Photo to a Person or Pet", Description: "Adds a user-authored collection-scoped photo assignment to a named person or pet group.", Category: "library",
		RESTException: module.BrowserRESTException("The same photo can be assigned to multiple named groups."),
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The photo or subject is absent or not owned by this identity"}},
	},
	{
		ID: "photo_asset_subject_remove", Path: "/api/v1/library/libraries/{library_id}/assets/{asset_id}/subjects/{subject_id}", Method: "DELETE",
		Summary: "Remove a Photo from a Person or Pet", Description: "Removes one user-authored assignment without deleting the photo or named group.", Category: "library",
		RESTException: module.BrowserRESTException("The operation deletes one collection-scoped assignment."),
		Errors:        []module.ErrorDesc{{Status: 404, Code: "not_found", Description: "The assignment is absent or not owned by this identity"}},
	},
}
