package adapters

import (
	"encoding/json"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	internaladapters "image-tools/internal/adapters"
	"image-tools/internal/httpx"
)

const foldersURL = "/api/v1/adapters/folders"

func (h *connectHandler) folders(store internaladapters.Folders) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if r.Method == http.MethodPut {
			var move struct {
				ID     string  `json:"id"`
				Folder *string `json:"folder"`
			}
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&move) != nil || move.Folder == nil || utf8.RuneCountInString(*move.Folder) > 80 || strings.IndexFunc(*move.Folder, unicode.IsControl) != -1 {
				httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "choose a folder name with at most 80 characters")
				return
			}
			if _, _, found := h.resolve(ctx, move.ID); !found {
				httpx.WriteError(w, 404, httpx.CodeInvalidRequest, "choose an existing style or helper")
				return
			}
			if err := store.Move(ctx, move.ID, strings.TrimSpace(*move.Folder)); err != nil {
				httpx.WriteError(w, 500, httpx.CodeInternal, "could not move the style")
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		names, err := store.List(ctx)
		if err != nil {
			httpx.WriteError(w, 500, httpx.CodeInternal, "could not open style folders")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(names)
	}
}
