package library

import (
	"fmt"
	"net/http"
	"testing"
)

func TestPortableCommandPages(t *testing.T) {
	ids := args{"library-id": "one", "run-id": "second", "asset-id": "frame"}
	pages := args{"cursor": "stage+1", "limit": "3"}
	records := args{"after-sequence": "4", "limit": "5"}
	for _, tc := range []struct {
		command, method, path string
		flags                 args
	}{
		{"data-export-snapshot", "POST", "/data-exports", nil},
		{"data-export-snapshots", "GET", "/data-exports?cursor=stage%2B1&limit=3", pages},
		{"data-export-show", "GET", "/data-exports/second", nil},
		{"data-export-items", "GET", "/data-exports/second/items?cursor=stage%2B1&limit=3", pages},
		{"data-export-delete", "DELETE", "/data-exports/second", nil},
		{"data-import-runs", "GET", "/data-import-runs?cursor=stage%2B1&limit=3", pages},
		{"data-import-status", "GET", "/data-import-runs/second", nil},
		{"data-import-cancel", "POST", "/data-import-runs/second/cancel", nil},
		{"data-import-assets", "GET", "/data-import-runs/second/assets?after_sequence=4&limit=5", records},
		{"data-import-records", "GET", "/data-import-runs/second/records?after_sequence=4&limit=5", records},
		{"source-state-evidence", "GET", "/assets/frame/source-state-evidence", nil},
	} {
		t.Run(tc.command, func(t *testing.T) {
			client := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != catalogPath+"/one"+tc.path {
					t.Errorf("unexpected %s %s", r.Method, r.URL)
				}
				fmt.Fprint(w, `{"ok":true}`)
			})
			if _, err := client.run(t, tc.command, ids, tc.flags); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPortableInvalidPagesNeverReachLibrary(t *testing.T) {
	ids := args{"library-id": "one", "run-id": "saved"}
	client := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) { t.Errorf("invalid page reached the server: %s", r.URL) })
	for _, name := range []string{"data-export-snapshots", "data-export-items", "data-import-runs", "data-import-assets", "data-import-records"} {
		for _, limit := range []string{"0", "201", "many"} {
			if _, err := client.run(t, name, ids, args{"limit": limit}); err == nil {
				t.Errorf("%s accepted limit %q", name, limit)
			}
		}
	}
	if _, err := client.run(t, "data-import-records", ids, args{"after-sequence": "-1"}); err == nil {
		t.Fatal("accepted negative sequence")
	}
}
