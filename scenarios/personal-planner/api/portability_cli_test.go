package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"

	"personal-planner/internal/portability"
)

func TestPrivateWorkspacePortabilityCLI(t *testing.T) {
	binary := os.Getenv("PLANNER_PRIVATE_TEST_CLI")
	if binary == "" {
		t.Skip("set PLANNER_PRIVATE_TEST_CLI to the compiled Planner CLI")
	}
	root := t.TempDir()
	files := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	deadline := time.Now().Add(time.Hour)
	source := workspaceJWT(t, key, "cli-backup-source", testAudience, deadline)
	target := workspaceJWT(t, key, "cli-backup-target", testAudience, deadline)
	other := workspaceJWT(t, key, "cli-backup-other", testAudience, deadline)
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(func() { stop() })
	ctx := t.Context()

	invoke := func(token string, args ...string) ([]byte, error) {
		t.Helper()
		command := append([]string{"--api-base", server.URL}, args...)
		cmd := exec.CommandContext(ctx, binary, append(command, "--json")...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + files, "PERSONAL_PLANNER_API_TOKEN=" + token}
		return cmd.CombinedOutput()
	}
	runJob := func(token string, dst any, args ...string) {
		t.Helper()
		output, err := invoke(token, append([]string{"portability"}, args...)...)
		require.NoError(t, err, "%s", output)
		require.NoError(t, json.Unmarshal(output, dst), "%s", output)
	}
	checkList := func(token string, want int) {
		t.Helper()
		client := workconnect.NewWorkServiceClient(server.Client(), server.URL)
		result, err := client.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{}, token))
		require.NoError(t, err)
		require.Len(t, result.Msg.GetWorkItems(), want)
		if want != 0 {
			require.Equal(t, "Synthetic CLI recovery canary", result.Msg.GetWorkItems()[0].GetTitle())
		}
	}

	client := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	_, err := client.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Synthetic CLI recovery canary", RemainingMinutes: 30}, source))
	require.NoError(t, err)
	var latest *portability.ExportJob
	runJob(target, &latest, "backup-status")
	require.Nil(t, latest)

	backupKey := uuid.NewString()
	var backup, retry portability.ExportJob
	runJob(source, &backup, "backup-start", "--request-key", backupKey)
	runJob(source, &retry, "backup-start", "--request-key", backupKey)
	require.Equal(t, backup.ID, retry.ID)
	file := filepath.Join(files, "backup.json")
	// Test transport failures via normal CLI calls to the owner-protected routes.
	for _, token := range []string{target, ""} {
		out, err := invoke(token, "portability", "backup-download", "--job-id", backup.ID, "--output", file)
		require.Error(t, err, "%s", out)
		require.NoFileExists(t, file)
		matches, err := filepath.Glob(filepath.Join(files, ".planner-backup-*"))
		require.NoError(t, err)
		require.Empty(t, matches)
	}
	require.Eventually(t, func() bool {
		runJob(source, &backup, "backup-status")
		return backup.State == "ready"
	}, 10*time.Second, 25*time.Millisecond)
	var downloaded struct {
		Path  string `json:"path"`
		Bytes int64  `json:"bytes"`
	}
	runJob(source, &downloaded, "backup-download", "--job-id", backup.ID, "--output", file)
	require.Equal(t, file, downloaded.Path)
	require.Equal(t, backup.Bytes, downloaded.Bytes)
	info, err := os.Stat(file)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Contains(t, string(raw), "Synthetic CLI recovery canary")
	out, err := invoke(source, "portability", "backup-download", "--job-id", backup.ID, "--output", file)
	require.Error(t, err, "%s", out)
	unchanged, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Equal(t, raw, unchanged)

	restoreKey := uuid.NewString()
	var restore portability.RestoreJob
	runJob(target, &restore, "restore-start", "--file", file, "--request-key", restoreKey)
	originalID := restore.ID
	require.Eventually(t, func() bool {
		runJob(target, &restore, "restore-status", "--job-id", originalID)
		return restore.State == "previewed"
	}, 10*time.Second, 25*time.Millisecond)
	require.True(t, restore.Preview.CanRestore)
	require.Equal(t, 1, restore.Preview.Counts["work_items"])
	checkList(target, 0)
	stop()
	server, stop = openWorkspaceRuntime(t, root, config)

	runJob(target, &restore, "restore-start", "--file", file, "--request-key", restoreKey)
	require.Equal(t, originalID, restore.ID)
	runJob(target, &restore, "restore-status")
	require.Equal(t, originalID, restore.ID)
	digest := restore.Preview.Digest
	for _, blocked := range []struct {
		token  string
		digest string
	}{
		{other, digest},
		{target, strings.Repeat("0", 64)},
	} {
		out, err := invoke(blocked.token, "portability", "restore-apply", "--job-id", originalID, "--preview-digest", blocked.digest)
		require.Error(t, err, "%s", out)
	}
	checkList(target, 0)
	runJob(target, &restore, "restore-apply", "--job-id", originalID, "--preview-digest", digest)
	require.Eventually(t, func() bool {
		runJob(target, &restore, "restore-status", "--job-id", originalID)
		return restore.State == "restored"
	}, 10*time.Second, 25*time.Millisecond)
	runJob(target, &restore, "restore-apply", "--job-id", originalID, "--preview-digest", digest)
	require.Equal(t, "restored", restore.State)
	checkList(target, 1)
	checkList(other, 0)

	var cancel portability.RestoreJob
	runJob(other, &cancel, "restore-start", "--file", file, "--request-key", uuid.NewString())
	runJob(other, &cancel, "restore-cancel", "--job-id", cancel.ID)
	require.Equal(t, "canceled", cancel.State)
	checkList(other, 0)
	runJob(source, &backup, "backup-cancel", "--job-id", backup.ID)
	require.Equal(t, "canceled", backup.State)
	out, err = invoke(source, "portability", "backup-download", "--job-id", backup.ID, "--output", filepath.Join(files, "discarded.json"))
	require.Error(t, err, "%s", out)
	response, _ := portabilityRequest(t, server, http.MethodGet, "/api/v1/portability/exports/native/"+backup.ID+"/download", source, nil, "")
	require.Equal(t, http.StatusConflict, response.StatusCode)
	t.Log("Compiled CLI proved private download, no-clobber save, preview and confirmation across restart, replay, and cancellation.")
}
