package library

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

const catalogPath = "/api/v1/library/libraries"

type libraryCommands struct {
	core     *cliapp.ScenarioApp
	commands map[string]cliapp.Command
}

func newLibraryCommands(t *testing.T, mock http.HandlerFunc) *libraryCommands {
	t.Helper()
	core := cliapptest.NewTestApp(t, mock)
	group, err := Register(core, cliapptest.ReadManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	fixture := &libraryCommands{core: core, commands: map[string]cliapp.Command{}}
	for _, command := range group.Subcommands {
		fixture.commands[command.Name] = command
	}
	return fixture
}

type args = map[string]string

func (f *libraryCommands) run(t *testing.T, name string, positionals, flags args) (string, error) {
	t.Helper()
	c, ok := f.commands[name]
	if !ok {
		t.Fatalf("missing library command %s", name)
	}
	var stdout bytes.Buffer
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Schema: c.Args, Flags: flags, Positionals: positionals, Stdout: &stdout, Stderr: io.Discard, Core: f.core, JSON: true})
	err := c.RunCtx(ctx)
	return stdout.String(), err
}

// Drive commands registered from the same manifest as the CLI. Each request
// goes only to a loopback fixture. Check the method, path and material inputs.
func TestLibraryCommandRequests(t *testing.T) {
	ids := args{"library-id": "lib", "folder-id": "f", "asset-id": "a", "album-id": "alb", "action": "pause", "subject-id": "s", "source-subject-id": "s", "search-id": "view", "run-id": "run", "face-id": "face", "detection-id": "dog", "suggestion-id": "x"}
	batch := args{"asset-ids": "a,b", "label": "Summer"}
	for _, tc := range []struct {
		name, method, path string
		flags              args
		input              string
	}{
		{"list", "GET", "", nil, ""},
		{"create", "POST", "", args{"name": "Trips", "timezone": "UTC"}, `"timezone":"UTC"`},
		{"update", "PUT", "/lib", args{"name": "Trips", "timezone": "UTC", "default-metadata-policy": "basic"}, `"default_metadata_policy":"basic"`},
		{"summary", "GET", "/lib/summary", nil, ""},
		{"analysis", "GET", "/lib/analysis", nil, ""},
		{"analysis-control", "POST", "/lib/analysis", nil, `"action":"pause"`},
		{"thumbnail-cache-status", "GET", "/lib/thumbnail-cache", nil, ""},
		{"audit", "GET", "/lib/audit-events", args{"cursor": "next mark"}, "cursor=next+mark"},
		{"folders", "GET", "/lib/folders", args{"state": "removed"}, "state=removed"},
		{"folder-create", "POST", "/lib/folders", args{"label": "Camera", "settings": `{"recursive":true}`}, `"recursive":true`},
		{"folder-update", "PUT", "/lib/folders/f", args{"label": "Camera", "settings": "{}"}, `"label":"Camera"`},
		{"folder-archive", "DELETE", "/lib/folders/f", nil, ""},
		{"folder-restore", "POST", "/lib/folders/f/restore", nil, ""},
		{"folder-reconciliations", "GET", "/lib/folders/f/reconciliations", args{"cursor": "next mark"}, "cursor=next+mark"},
		{"folder-reconciliation-items", "GET", "/lib/folders/f/reconciliations/run/items", args{"limit": "20"}, "limit=20"},
		{"folder-locations", "GET", "/lib/folders/f/locations", args{"limit": "20"}, "limit=20"},
		{"assets", "GET", "/lib/assets", args{"q": "Kofi at the beach"}, "q=Kofi+at+the+beach"},
		{"repair-queue", "GET", "/lib/repair-queue", args{"limit": "25"}, "limit=25"},
		{"trash-batch", "POST", "/lib/assets/trash/batch", batch, `"asset_ids":["a","b"]`},
		{"restore-batch", "POST", "/lib/assets/restore/batch", batch, `"asset_ids":["a","b"]`},
		{"searches", "GET", "/lib/saved-searches", nil, ""},
		{"search-create", "POST", "/lib/saved-searches", args{"label": "Starred", "review-filters": `{"favorite":true}`}, `"favorite":true`},
		{"search-delete", "DELETE", "/lib/saved-searches/view", nil, ""},
		{"albums", "GET", "/lib/albums", nil, ""},
		{"album-create", "POST", "/lib/albums", batch, `"label":"Summer"`},
		{"album-delete", "DELETE", "/lib/albums/alb", nil, ""},
		{"album-assets", "GET", "/lib/albums/alb/assets", args{"limit": "25"}, "limit=25"},
		{"album-add", "POST", "/lib/albums/alb/assets", batch, `"asset_ids":["a","b"]`},
		{"album-remove", "DELETE", "/lib/albums/alb/assets", batch, `"asset_ids":["a","b"]`},
		{"subjects", "GET", "/lib/subjects", nil, ""},
		{"subject-create", "POST", "/lib/subjects", args{"kind": "pet", "label": "Fido"}, `"kind":"pet"`},
		{"subject-merge", "POST", "/lib/subjects/s/merge", args{"target-subject-id": "t"}, `"target_subject_id":"t"`},
		{"subject-split", "POST", "/lib/subjects/s/split", batch, `"asset_ids":["a","b"]`},
		{"subject-assets", "GET", "/lib/subjects/s/assets", args{"limit": "25"}, "limit=25"},
		{"subject-assign", "PUT", "/lib/assets/a/subjects/s", nil, ""},
		{"subject-remove", "DELETE", "/lib/assets/a/subjects/s", nil, ""},
		{"subject-batch-assign", "POST", "/lib/subjects/s/assets/batch", batch, `"asset_ids":["a","b"]`},
		{"subject-batch-remove", "POST", "/lib/subjects/s/assets/batch-remove", batch, `"asset_ids":["a","b"]`},
		{"tags", "GET", "/lib/assets/a/tags", nil, ""},
		{"tag-catalog", "GET", "/lib/tags", args{"limit": "25"}, "limit=25"},
		{"tags-add", "POST", "/lib/tags/batch", batch, `"label":"Summer"`},
		{"tags-remove", "POST", "/lib/tags/batch-remove", batch, `"asset_ids":["a","b"]`},
		{"tags-restore", "POST", "/lib/tags/batch-restore", batch, `"asset_ids":["a","b"]`},
		{"tags-remove-all", "POST", "/lib/tags/remove-all", batch, `"label":"Summer"`},
		{"tags-restore-all", "POST", "/lib/tags/restore-all", batch, `"label":"Summer"`},
		{"tags-rename", "POST", "/lib/tags/rename", args{"old-label": "A", "new-label": "B"}, `"new_label":"B"`},
		{"review", "GET", "/lib/assets/a/review", nil, ""},
		{"review-save", "PUT", "/lib/assets/a/review", args{"favorite": "true", "rating": "5"}, `"favorite":true`},
		{"review-batch", "POST", "/lib/assets/review/batch", args{"favorite": "false", "rating": "5", "asset-ids": "a,b"}, `"rating":5`},
		{"categories", "GET", "/lib/assets/a/categories/suggestions", nil, ""},
		{"category-review", "PATCH", "/lib/assets/a/categories/suggestions/x", args{"state": "accepted"}, `"review_state":"accepted"`},
		{"category-override", "GET", "/lib/assets/a/categories/override", nil, ""},
		{"category-override-set", "PUT", "/lib/assets/a/categories/override", args{"categories": "beach,water"}, `"categories":["beach","water"]`},
		{"category-override-clear", "DELETE", "/lib/assets/a/categories/override", nil, ""},
		{"category-override-batch-set", "PUT", "/lib/assets/categories/override/batch", args{"asset-ids": "a,b", "categories": "water"}, `"categories":["water"]`},
		{"category-override-batch-clear", "POST", "/lib/assets/categories/override/batch-clear", batch, `"asset_ids":["a","b"]`},
		{"face-policy", "GET", "/lib/face-policy", nil, ""},
		{"face-policy-set", "PUT", "/lib/face-policy", args{"enabled": "true"}, `"face_detection_enabled":true`},
		{"face-detect", "POST", "/lib/assets/a/faces", nil, ""},
		{"faces", "GET", "/lib/assets/a/faces", nil, ""},
		{"face-assign", "PUT", "/lib/assets/a/faces/face/subject", nil, `"subject_id":"s"`},
		{"face-unassign", "DELETE", "/lib/assets/a/faces/face/subject", nil, ""},
		{"pet-policy", "GET", "/lib/pet-policy", nil, ""},
		{"pet-policy-set", "PUT", "/lib/pet-policy", args{"enabled": "false"}, `"pet_detection_enabled":false`},
		{"pets", "GET", "/lib/assets/a/pets", nil, ""},
		{"pet-assign", "PUT", "/lib/assets/a/pets/dog/subject", nil, `"subject_id":"s"`},
		{"pet-unassign", "DELETE", "/lib/assets/a/pets/dog/subject", nil, ""},
		{"data-export-snapshot", "POST", "/lib/data-exports", nil, "{}"},
		{"data-export-snapshots", "GET", "/lib/data-exports", args{"limit": "20"}, "limit=20"},
		{"data-export-show", "GET", "/lib/data-exports/run", nil, ""},
		{"data-export-items", "GET", "/lib/data-exports/run/items", args{"cursor": "next"}, "cursor=next"},
		{"data-export-delete", "DELETE", "/lib/data-exports/run", nil, ""},
		{"data-import-runs", "GET", "/lib/data-import-runs", args{"limit": "25"}, "limit=25"},
		{"data-import-status", "GET", "/lib/data-import-runs/run", nil, ""},
		{"data-import-cancel", "POST", "/lib/data-import-runs/run/cancel", nil, ""},
		{"data-import-assets", "GET", "/lib/data-import-runs/run/assets", args{"limit": "25"}, "limit=25"},
		{"data-import-records", "GET", "/lib/data-import-runs/run/records", args{"limit": "25"}, "limit=25"},
		{"source-state-evidence", "GET", "/lib/assets/a/source-state-evidence", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil || r.Method != tc.method || r.URL.Path != catalogPath+tc.path || !bytes.Contains(append(body, r.URL.RawQuery...), []byte(tc.input)) {
					t.Errorf("request %s %s %s err=%v", r.Method, r.URL, body, err)
				}
				_, _ = io.WriteString(w, `{"ok":true}`)
			})
			output, err := f.run(t, tc.name, ids, tc.flags)
			if err != nil || !json.Valid([]byte(output)) || !bytes.Contains([]byte(output), []byte(`"ok"`)) {
				t.Fatalf("output %s, error %v", output, err)
			}
		})
	}
}

func TestLibraryRejectsBadInputBeforeWrites(t *testing.T) {
	f := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) { t.Errorf("unexpected request %s", r.URL) })
	for _, tc := range []struct {
		name  string
		flags args
	}{
		{"analysis-control", nil},
		{"face-policy-set", args{"enabled": "later"}},
		{"review-save", args{"rating": "no"}},
		{"subject-batch-assign", args{"asset-ids": "a,a"}},
		{"tags-add", args{"asset-ids": "a,,b"}},
		{"folder-create", args{"settings": "[]"}},
		{"search-create", args{"review-filters": "null"}},
		{"data-export-snapshots", args{"limit": "201"}},
		{"data-import-assets", args{"limit": "0"}},
	} {
		if _, err := f.run(t, tc.name, args{"library-id": "lib", "action": "erase"}, tc.flags); err == nil {
			t.Errorf("%s accepted invalid inputs", tc.name)
		}
	}
}
