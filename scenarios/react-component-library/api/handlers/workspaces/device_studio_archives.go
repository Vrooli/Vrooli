package workspaces

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	"react-component-library/internal/httprest"
	"react-component-library/internal/module"
	domain "react-component-library/internal/workspaces"
)

const deviceStudioArchivePath = "/api/device-studio-shot-archives"

func mountDeviceStudioArchives(router *mux.Router, handler *Handler) {
	router.HandleFunc(deviceStudioArchivePath, handler.putDeviceStudioArchive).Methods(http.MethodPost)
	router.HandleFunc(deviceStudioArchivePath+"/{id}", handler.getDeviceStudioArchive).Methods(http.MethodGet)
	router.HandleFunc(deviceStudioArchivePath+"/{id}/bundle", handler.getDeviceStudioArchiveBundle).Methods(http.MethodGet)
}

func (h *Handler) putDeviceStudioArchive(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/zip") {
		http.Error(w, "Content-Type must be application/zip", http.StatusUnsupportedMediaType)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, domain.MaxDeviceStudioArchiveBytes)
	bundle, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "Device Studio archive ZIP exceeds 128 MiB", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "could not read Device Studio archive ZIP", http.StatusBadRequest)
		}
		return
	}
	archive, created, err := h.archives.Put(r.Context(), bundle)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrDeviceStudioArchiveInvalid):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, domain.ErrDeviceStudioArchiveConflict):
			http.Error(w, err.Error(), http.StatusConflict)
		default:
			h.logger.Printf("workspaces: persist Device Studio archive: %v", err)
			http.Error(w, "Device Studio archive could not be stored", http.StatusInternalServerError)
		}
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeDeviceStudioArchiveJSON(w, status, archive)
}

func (h *Handler) getDeviceStudioArchive(w http.ResponseWriter, r *http.Request) {
	archive, _, err := h.archives.Get(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		h.writeDeviceStudioArchiveReadError(w, err)
		return
	}
	writeDeviceStudioArchiveJSON(w, http.StatusOK, archive)
}

func (h *Handler) getDeviceStudioArchiveBundle(w http.ResponseWriter, r *http.Request) {
	archive, bundle, err := h.archives.Get(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		h.writeDeviceStudioArchiveReadError(w, err)
		return
	}
	w.Header().Set("ETag", `"`+archive.BundleSHA256+`"`)
	w.Header().Set("X-Content-SHA256", archive.BundleSHA256)
	w.Header().Set("Cache-Control", "private, no-store")
	if httprest.EtagMatches(r.Header.Get("If-None-Match"), archive.BundleSHA256) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(bundle)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(bundle)
}

func (h *Handler) writeDeviceStudioArchiveReadError(w http.ResponseWriter, err error) {
	if errors.Is(err, domain.ErrDeviceStudioArchiveNotFound) {
		http.Error(w, "Device Studio shot archive not found", http.StatusNotFound)
		return
	}
	h.logger.Printf("workspaces: read Device Studio archive: %v", err)
	http.Error(w, "stored Device Studio archive failed verification", http.StatusInternalServerError)
}

func writeDeviceStudioArchiveJSON(w http.ResponseWriter, status int, archive domain.DeviceStudioShotArchive) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(archive)
}

var deviceStudioArchiveEndpoints = []module.EndpointDescriptor{
	{ID: "device_studio_archive_create", Path: deviceStudioArchivePath, Method: http.MethodPost, Summary: "Store an immutable, verified Device Studio shot package", Category: "workspaces", Request: &module.Schema{Type: "binary", Properties: map[string]string{"body": "ZIP containing device-studio.shot-package/v1"}}, Response: &module.Schema{Type: "object", Properties: map[string]string{"archive": "DeviceStudioShotArchive"}}, Errors: []module.ErrorDesc{{Status: http.StatusBadRequest, Code: "invalid_package", Description: "Package identity, hashes, media inventory or UNKNOWN rights are invalid"}, {Status: http.StatusConflict, Code: "source_revision_conflict", Description: "A different immutable package already exists for this source shot revision"}, {Status: http.StatusRequestEntityTooLarge, Code: "size_limit", Description: "ZIP exceeds the 128 MiB bound"}}, RESTException: deviceStudioArchiveREST(module.RESTReasonMultipartUpload, "A ZIP is accepted as opaque package bytes so the owner-native manifest, payload, packet, and media are retained without base64 or semantic conversion.", module.RESTPayload{Transport: "binary", Conformance: "external_shape"}, module.RESTPayload{Transport: "json", Conformance: "external_shape"})},
	{ID: "device_studio_archive_get", Path: deviceStudioArchivePath + "/{id}", Method: http.MethodGet, Summary: "Read verified Device Studio archive identity and media inventory", Category: "workspaces", Response: &module.Schema{Type: "object", Properties: map[string]string{"archive": "DeviceStudioShotArchive; media rightsStatus is UNKNOWN"}}, RESTException: deviceStudioArchiveREST(module.RESTReasonThirdPartyShape, "The RCL-local archive metadata response is an owner-specific immutable record, not a Workspace Connect message.", module.RESTPayload{Transport: "none", Conformance: "none"}, module.RESTPayload{Transport: "json", Conformance: "external_shape"})},
	{ID: "device_studio_archive_bundle", Path: deviceStudioArchivePath + "/{id}/bundle", Method: http.MethodGet, Summary: "Retrieve the exact verified Device Studio package ZIP", Category: "workspaces", Response: &module.Schema{Type: "binary", Properties: map[string]string{"body": "original ZIP bytes; X-Content-SHA256 header contains hex SHA-256"}}, RESTException: deviceStudioArchiveREST(module.RESTReasonMultipartUpload, "This resource route streams the exact verified native package ZIP and returns its SHA-256 in X-Content-SHA256.", module.RESTPayload{Transport: "none", Conformance: "none"}, module.RESTPayload{Transport: "binary", Conformance: "external_shape"})},
}

func deviceStudioArchiveREST(reason module.RESTReason, note string, request, response module.RESTPayload) *module.RESTException {
	return &module.RESTException{Reason: reason, Note: note, ProtoPayloads: &module.RESTProtoPayloads{Request: request, Response: response, Error: module.RESTPayload{Transport: "text", Conformance: "external_shape"}}}
}
