package library

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"image-tools/cli/internal/testutil/clitest"

	j "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
)

func TestLibraryObservationCommandsBindTheCompletedJob(t *testing.T) {
	for command, route := range map[string]string{"pet-detect": "pets", "category-suggest": "categories/suggestions"} {
		for _, outcome := range []string{"success", "mismatched", "no-result", "failure"} {
			t.Run(command+"/"+outcome, func(t *testing.T) {
				job := &j.Job{Id: "accepted", State: j.JobState_JOB_STATE_SUCCEEDED, ResultRef: "result"}
				switch outcome {
				case "mismatched":
					job.Id = "different"
				case "no-result":
					job.ResultRef = ""
				case "failure":
					job.State = j.JobState_JOB_STATE_FAILED
				}
				mux := http.NewServeMux()
				clitest.Unary(t, mux, api.JobsServiceWaitJobProcedure, &j.WaitJobRequest{Id: "accepted"}, &j.WaitJobResponse{Job: job})
				base := catalogPath + "/lib/assets/a/" + route
				mux.HandleFunc("POST "+base+"/jobs", func(w http.ResponseWriter, r *http.Request) {
					var req args
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req["operation_id"]) != 36 {
						t.Error(req, err)
					}
					io.WriteString(w, `{"job_id":"accepted","model_id":"test","revision":3}`)
				})
				applied := false
				mux.HandleFunc("POST "+base, func(w http.ResponseWriter, r *http.Request) {
					var req map[string]any
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req["source_job_id"] != "accepted" || req["model_id"] != "test" || command == "pet-detect" && req["revision"] != float64(3) {
						t.Error(req, err)
					}
					applied = true
					io.WriteString(w, `{}`)
				})
				h := newLibraryCommands(t, mux.ServeHTTP)
				_, err := h.run(t, command, args{"library-id": "lib", "asset-id": "a"}, nil)
				if (err == nil) != (outcome == "success") || applied != (outcome == "success") {
					t.Errorf("applied=%v err=%v", applied, err)
				}
			})
		}
	}
}

func selectedPhotos(t *testing.T, library, photo string) []byte {
	t.Helper()
	var result bytes.Buffer
	w := zip.NewWriter(&result)
	add := func(name string, data any) {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if raw, ok := data.(string); ok {
			_, err = io.WriteString(f, raw)
		} else {
			err = json.NewEncoder(f).Encode(data)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	record := map[string]any{"id": "a", "archive_path": "photos/a/p.png", "sha256": fmt.Sprintf("%x", sha256.Sum256([]byte("photo"))), "size_bytes": 5, "sidecar_path": "metadata/a.json"}
	add("manifest.json", map[string]any{"format_version": 1, "library_id": library, "asset_count": 1, "assets": []any{record}})
	add("photos/a/p.png", photo)
	add("metadata/a.json", record)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return result.Bytes()
}

func TestLibraryDownload(t *testing.T) {
	config := []byte(`{"format":"image-tools-photo-library-configuration","schema_version":1,"collection":{"name":"Photos","timezone":"UTC"}}`)
	archive := selectedPhotos(t, "lib", "photo")
	for _, tc := range []struct {
		name   string
		config bool
		data   []byte
		ok     bool
	}{
		{"photo", false, archive, true},
		{"wrong collection", false, selectedPhotos(t, "other", "photo"), false},
		{"wrong bytes", false, selectedPhotos(t, "lib", "wrong"), false},
		{"truncated", false, archive[:len(archive)-3], false},
		{"html", false, []byte("<html>login</html>"), false},
		{"settings", true, config, true},
		{"settings error", true, []byte(`{"error":"failed"}`), false},
		{"new schema", true, bytes.Replace(config, []byte(":1"), []byte(":2"), 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name, method, route := "export", "POST", "assets/export"
			path := filepath.Join(t.TempDir(), "file")
			flags := args{"out": path, "asset-ids": "a"}
			pos := args{"library-id": "lib"}
			if tc.config {
				name, method, route = "configuration-export", "GET", "configuration/export"
				delete(flags, "asset-ids")
			}
			h := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == catalogPath+"/lib/configuration/import" && r.Method == "POST" {
					data, _ := io.ReadAll(r.Body)
					if !strings.Contains(string(data), `"apply_detection_policies":true`) || !bytes.Contains(data, config) {
						t.Error(string(data))
					}
					io.WriteString(w, `{}`)
					return
				}
				if r.Method != method || r.URL.Path != catalogPath+"/lib/"+route {
					t.Error(r.Method, r.URL.Path)
				}
				w.Write(tc.data)
			})
			_, err := h.run(t, name, pos, flags)
			if (err == nil) != tc.ok {
				t.Fatalf("download: %v", err)
			}
			if !tc.ok {
				if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 0 {
					t.Errorf("left partial: %v %v", entries, err)
				}
				return
			}
			if _, err := h.run(t, name, pos, flags); err == nil {
				t.Errorf("overwrote destination")
			}
			if raw, err := os.ReadFile(path); err != nil || !bytes.Equal(raw, tc.data) {
				t.Fatal(err)
			}
			if tc.config {
				for _, policy := range []string{"true", "invalid"} {
					if _, err := h.run(t, "configuration-import", pos, args{"config": path, "apply-detection-policies": policy}); (err == nil) != (policy == "true") {
						t.Error(policy, err)
					}
				}
			}
		})
	}
}
