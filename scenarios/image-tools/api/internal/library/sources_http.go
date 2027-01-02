package library

import (
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
)

func (h *HTTPHandler) registerSources(mux *http.ServeMux, base string) {
	local := func(method, suffix string, handle func(http.ResponseWriter, *http.Request, string)) {
		cap := WriteCapability
		if method == http.MethodGet {
			cap = ReadCapability
		}
		mux.HandleFunc(method+" "+base+suffix, func(w http.ResponseWriter, r *http.Request) {
			owner, ok := h.owner(w, r, cap)
			if !ok {
				return
			}
			if owner != localOwnerKey || !localSourcesAllowed(r.Context()) {
				writeLibraryError(w, ErrPermissionDenied)
				return
			}
			lib := r.PathValue("library")
			if err := h.repository.requireOwnedLibrary(r.Context(), owner, lib); err != nil {
				writeLibraryError(w, err)
				return
			}
			handle(w, r, lib)
		})
	}
	local("POST", "/pair", func(w http.ResponseWriter, r *http.Request, lib string) {
		token, expires, err := h.repository.issuePairToken(r.Context(), lib)
		catalogResult(w, http.StatusCreated, map[string]any{"token": token, "expires_at": expires}, err)
	})
	local("POST", "/pair/import", h.pairedImport)
	local("GET", "/sources", func(w http.ResponseWriter, r *http.Request, lib string) {
		list, err := sources(r.Context())
		catalogResult(w, http.StatusOK, map[string]any{"sources": list}, err)
	})
	local("GET", "/sources/{id}", func(w http.ResponseWriter, r *http.Request, lib string) {
		h.jobStatus(w, r, lib, r.PathValue("id"), http.StatusOK)
	})
	local("POST", "/sources", func(w http.ResponseWriter, r *http.Request, lib string) {
		id, err := h.queueSource(w, r, lib)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		h.jobStatus(w, r, lib, id, http.StatusAccepted)
	})
}

func (h *HTTPHandler) queueSource(w http.ResponseWriter, r *http.Request, lib string) (string, error) {
	var input struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
		Keep *bool  `json:"keep_copy"`
	}
	defaultCopy := true
	input.Keep = &defaultCopy
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF || input.Keep == nil || !slices.Contains([]string{"folder", "immich", "takeout"}, input.Kind) {
		return "", ErrInvalid
	}
	ctx := r.Context()
	source, err := getSource(ctx, input.ID)
	if err != nil {
		return "", err
	}
	folder, err := h.repository.useFolder(ctx, localOwnerKey, lib, source.Label)
	if err != nil {
		return "", err
	}
	manifest, err := h.repository.openManifest(ctx, localOwnerKey, folder, input.Kind, source.ID, *input.Keep, 0, "")
	return manifest.ID, err
}

func (h *HTTPHandler) jobStatus(w http.ResponseWriter, r *http.Request, lib, id string, status int) {
	job, err := h.repository.sourceStatus(r.Context(), lib, id)
	catalogResult(w, status, job, err)
}

// The one-use grant travels in the multipart body, never a query string.
func (h *HTTPHandler) readPairBatch(w http.ResponseWriter, r *http.Request, lib string) error {
	r.Body = http.MaxBytesReader(w, r.Body, 512<<20)
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) || errors.Is(err, multipart.ErrMessageTooLarge) {
			return multipart.ErrMessageTooLarge
		}
		return ErrInvalid
	}
	if len(r.MultipartForm.File["file"]) == 0 {
		return ErrInvalid
	}
	tokens := r.MultipartForm.Value["token"]
	if len(tokens) != 1 {
		return ErrPermissionDenied
	}
	return h.repository.consumePairToken(r.Context(), lib, tokens[0])
}

func (h *HTTPHandler) pairedImport(w http.ResponseWriter, r *http.Request, lib string) {
	owner := localOwnerKey
	err := h.readPairBatch(w, r, lib)
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if err != nil {
		if errors.Is(err, multipart.ErrMessageTooLarge) {
			http.Error(w, "Choose a smaller batch of files.", http.StatusRequestEntityTooLarge)
		} else {
			writeLibraryError(w, err)
		}
		return
	}
	ctx := r.Context()
	items := r.MultipartForm.File["file"]
	folder, err := h.repository.useFolder(ctx, owner, lib, "Phone")
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	library, err := h.repository.GetLibrary(ctx, owner, lib)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	// Every submitted file gets exactly one outcome. A duplicate can add a
	// location without adding another picture. A retry needs a new grant.
	imported, skipped := 0, 0
	missed := []string{}
	for _, item := range items {
		duplicate, err := h.storePhoneFile(r, lib, folder, library.Timezone, item)
		switch {
		case err != nil:
			missed = append(missed, item.Filename)
		case duplicate:
			skipped++
		default:
			imported++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"imported": imported, "skipped": skipped, "failed": len(missed), "missed": missed,
	})
}

func (h *HTTPHandler) storePhoneFile(r *http.Request, lib string, folder SourceFolder, timezone string, item *multipart.FileHeader) (bool, error) {
	file, err := item.Open()
	if err != nil {
		return false, err
	}
	defer file.Close()
	media, err := h.inspectMedia(r.Context(), file)
	if err != nil {
		return false, err
	}
	if media.Format == "" || !folder.Settings.acceptsFormat(media.Format) {
		return false, ErrInvalid
	}
	_, duplicate, err := h.storeMedia(r.Context(), localOwnerKey, AssetInput{
		LibraryID: lib, SourceFolderID: folder.ID, RelativePath: item.Filename,
	}, media, timezone, folder.Settings.MetadataPolicy, "", "")
	return duplicate, err
}
