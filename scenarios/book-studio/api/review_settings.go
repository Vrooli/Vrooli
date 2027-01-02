package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/studioreview"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func readReviewSettings(path string) (studioreview.Settings, error) {
	var prefs studioreview.Settings
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return studioreview.Defaults(10), nil
	}
	if err != nil {
		return prefs, err
	}
	if err = json.Unmarshal(raw, &prefs); err != nil {
		return prefs, err
	}
	return prefs, prefs.Validate()
}

func withReviewSchedule(ctx context.Context, dir string, worker reviewWorker, next http.Handler) http.Handler {
	path := filepath.Join(dir, "review-settings.json")
	url := os.Getenv("BOOK_STUDIO_REVIEW_URL")
	if url == "" {
		base, err := discovery.ResolveExternalURLForNotice(ctx, "book-studio")
		if err != nil || base == "" {
			base = "http://localhost:" + os.Getenv("UI_PORT")
		}
		url = strings.TrimRight(base, "/") + "/review"
	}
	service := studioreview.Start(ctx, "book-studio", "Book Studio", url, credentialauthority.ServiceCredential, func(ctx context.Context) (studioreview.Settings, int, error) {
		prefs, err := readReviewSettings(path)
		if err != nil {
			return prefs, 0, err
		}
		count, err := pendingConcepts(ctx, worker)
		return prefs, count, err
	})
	mux := http.NewServeMux()
	mux.HandleFunc("/api/review-settings", noStore(reviewSettingsHandler(path, service)))
	mux.Handle("/", next)
	return mux
}

func reviewSettingsHandler(path string, service *studioreview.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			if requestActor(r) != localActor {
				http.Error(w, "Only the operator can change review settings", 403)
				return
			}
			media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if media != "application/json" {
				http.Error(w, "Expected JSON", 415)
				return
			}
			var prefs studioreview.Settings
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			dec.DisallowUnknownFields()
			if dec.Decode(&prefs) != nil || dec.Decode(new(any)) != io.EOF || prefs.Validate() != nil {
				http.Error(w, "Invalid review settings", 400)
				return
			}
			data, _ := json.Marshal(prefs)
			if err := storage.WriteFileAtomic(path, data, 0600); err != nil {
				http.Error(w, "Cannot save review settings", 500)
				return
			}
			service.Refresh()
		case http.MethodGet:
		default:
			w.Header().Set("Allow", "GET, PUT")
			w.WriteHeader(405)
			return
		}
		prefs, err := readReviewSettings(path)
		if err != nil {
			http.Error(w, "Cannot read review settings", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"settings": prefs, "status": service.Status()})
	}
}
