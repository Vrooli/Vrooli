package main

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/vrooli/api-core/storage"
)

// An edition ID binds immutable proof bytes. Render a display-only page,
// never register it as a cover candidate or mutate the edition.
func previewHandler(worker reviewWorker) http.HandlerFunc {
	slots := make(chan struct{}, 3)
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("edition")
		if !editionID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-r.Context().Done():
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		dir, err := storage.CreateTempDir(os.TempDir(), "book-studio-preview-")
		if err != nil {
			http.Error(w, "Preview unavailable", 500)
			return
		}
		defer storage.RemoveTree(dir)
		pdf := filepath.Join(dir, id+".pdf")
		if _, err := worker(ctx, nil, "download", id, "pdf", pdf); err != nil {
			http.NotFound(w, r)
			return
		}
		data, err := exec.CommandContext(ctx, "pdftoppm", "-f", "1", "-l", "1", "-singlefile", "-scale-to", "640", "-jpeg", pdf).Output()
		if err != nil || len(data) == 0 {
			http.Error(w, "Preview unavailable", http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		w.Write(data)
	}
}
