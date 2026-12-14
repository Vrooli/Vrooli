package delivery

import (
	"encoding/json"
	"net/http"

	component "github.com/vrooli/vrooli/packages/desktop-component"
	internal "landing-page-business-suite-api/internal/delivery"
)

// Components publishes signed code metadata through the app's existing LPBS
// artifact store. Only explicitly free component assets use this public route.
func Components(bundleKey func() string, catalog *internal.CatalogService, storage *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rows, err := catalog.ComponentAssets(r.Context(), bundleKey())
		if err != nil {
			http.Error(w, "component catalog unavailable", http.StatusServiceUnavailable)
			return
		}
		entries := make([]component.SignedEntry, 0, len(rows))
		id := r.URL.Query().Get("id")
		osName, arch := r.URL.Query().Get("os"), r.URL.Query().Get("arch")
		if id == "" && (osName != "" || arch != "") {
			http.Error(w, "id is required with os and arch", http.StatusBadRequest)
			return
		}
		matches := make([]struct {
			asset internal.Asset
			entry component.SignedEntry
		}, 0, 1)
		for _, row := range rows {
			if row.RequiresEntitlement {
				continue
			}
			entry, err := internal.ComponentEntry(row)
			if err != nil {
				http.Error(w, "invalid component catalog entry", http.StatusServiceUnavailable)
				return
			}
			if id == "" {
				entries = append(entries, entry)
				continue
			}
			if !matchesComponentSelector(entry, id, osName, arch) {
				continue
			}
			matches = append(matches, struct {
				asset internal.Asset
				entry component.SignedEntry
			}{asset: row, entry: entry})
		}
		if id != "" {
			if (osName == "") != (arch == "") {
				http.Error(w, "os and arch must be provided together", http.StatusBadRequest)
				return
			}
			if len(matches) == 0 {
				http.NotFound(w, r)
				return
			}
			if len(matches) > 1 {
				http.Error(w, "component selector is ambiguous; provide os and arch", http.StatusBadRequest)
				return
			}
			match := matches[0]
			if match.asset.ArtifactID == nil {
				http.Error(w, "component artifact missing", http.StatusNotFound)
				return
			}
			artifact, err := storage.GetArtifact(r.Context(), bundleKey(), *match.asset.ArtifactID)
			if err != nil || artifact == nil || artifact.SHA256 != match.entry.Entry.SHA256 || artifact.SizeBytes != match.entry.Entry.Size {
				http.Error(w, "component artifact verification failed", http.StatusServiceUnavailable)
				return
			}
			target, err := storage.PresignGetArtifact(r.Context(), bundleKey(), *artifact)
			if err != nil {
				http.Error(w, "component storage unavailable", http.StatusServiceUnavailable)
				return
			}
			http.Redirect(w, r, target, http.StatusTemporaryRedirect)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(entries)
	}
}

func matchesComponentSelector(entry component.SignedEntry, id, osName, arch string) bool {
	return entry.Entry.ID == id && (osName == "" || entry.Entry.OS == osName) && (arch == "" || entry.Entry.Arch == arch)
}
