package portability

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
)

func TestBackupDownloadLeavesNoFileOnInterruptedTransfer(t *testing.T) {
	const id = "fae978b9-efaf-40ba-a104-0fa80fd18d30"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1"+exportJobs+"/"+id+"/download" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, `{"unfinished":`)
	}))
	t.Cleanup(server.Close)
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{
		Name: "planner-test", DefaultAPIBase: server.URL, AllowAnonymous: true,
	})
	require.NoError(t, err)

	dir := t.TempDir()
	target := filepath.Join(dir, "native.json")
	op := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Core:   core,
		Flags:  map[string]string{"job-id": id, "output": target},
		Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "job-id"}, {Name: "output"}}},
	})
	_, err = backupDownload(op)
	require.Error(t, err)
	require.True(t, errors.Is(err, io.ErrUnexpectedEOF), "want interrupted stream error, got %v", err)
	require.NoFileExists(t, target)
	remaining, err := filepath.Glob(filepath.Join(dir, ".planner-backup-*"))
	require.NoError(t, err)
	require.Empty(t, remaining)
}

func TestBackupDownloadRefusesRedirect(t *testing.T) {
	var forwarded atomic.Bool
	unexpected := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		forwarded.Store(true)
	}))
	t.Cleanup(unexpected.Close)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, unexpected.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	target := filepath.Join(dir, "native.json")
	_, err := backupDownload(downloadContext(t, server.URL, target))
	require.ErrorContains(t, err, "redirect refused")
	require.False(t, forwarded.Load())
	require.NoFileExists(t, target)
}

func TestBackupDownloadRefusesReplacedOutputDirectory(t *testing.T) {
	parent := t.TempDir()
	active := filepath.Join(parent, "active")
	moved := filepath.Join(parent, "moved")
	require.NoError(t, os.Mkdir(active, 0700))
	require.NoError(t, os.Mkdir(filepath.Join(parent, "replacement"), 0700))
	backup := `{"version":1}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := os.Rename(active, moved); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := os.Rename(filepath.Join(parent, "replacement"), active); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, backup)
	}))
	t.Cleanup(server.Close)
	target := filepath.Join(active, "native.json")
	_, err := backupDownload(downloadContext(t, server.URL, target))
	require.ErrorContains(t, err, "backup output directory changed")
	require.NoFileExists(t, target)
	entries, err := os.ReadDir(moved)
	require.NoError(t, err)
	require.Empty(t, entries)
}

func downloadContext(t *testing.T, base, target string) cliapp.RunContext {
	t.Helper()
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{
		Name: "planner-test", DefaultAPIBase: base, AllowAnonymous: true,
	})
	require.NoError(t, err)
	return cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Core:   core,
		Flags:  map[string]string{"job-id": "fae978b9-efaf-40ba-a104-0fa80fd18d30", "output": target},
		Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "job-id"}, {Name: "output"}}},
	})
}

func TestRestoreUploadSendsExactBytesAndRetryKey(t *testing.T) {
	const jobID = "00000000-0000-4000-8000-000000000001"
	const key = "restore-copy"
	const original = "{ \"version\": 1 }\n"
	type upload struct {
		path, key, mediaType, body string
		length                     int64
	}
	received := make(chan upload, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read failed", http.StatusBadRequest)
			return
		}
		received <- upload{r.URL.Path, r.Header.Get("X-Planner-Import-Key"), r.Header.Get("Content-Type"), string(data), r.ContentLength}
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"id":"`+jobID+`","state":"queued"}`)
	}))
	t.Cleanup(server.Close)
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{
		Name: "planner-test", DefaultAPIBase: server.URL, AllowAnonymous: true,
	})
	require.NoError(t, err)
	dir := t.TempDir()
	file := filepath.Join(dir, "native.json")
	require.NoError(t, os.WriteFile(file, []byte(original), 0600))
	input := func(path string) cliapp.RunContext {
		return cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
			Core: core, Flags: map[string]string{"file": path, "request-key": key},
			Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "file"}, {Name: "request-key"}}},
		})
	}
	_, err = restoreStart(input(dir))
	require.ErrorContains(t, err, "regular file")
	require.Empty(t, received)

	job, err := restoreStart(input(file))
	require.NoError(t, err)
	require.Equal(t, jobID, job.ID)
	require.Equal(t, "queued", job.State)
	require.Equal(t, upload{"/api/v1" + importJobs, key, "application/json", original, int64(len(original))}, <-received)
}
