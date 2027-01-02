package deployments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/vrooli/api-core/servicetoken"
)

func TestAndroidBuildMissingGrantDoesNotSendRequest(t *testing.T) {
	producer := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("sent request without proof") }))
	defer producer.Close()
	client := &HTTPAndroidRamp{port: androidTestPort(producer), Authorization: func(context.Context) (string, error) {
		return "", servicetoken.Kind(servicetoken.ErrNotIssued, errors.New("private store location"))
	}}
	_, _, err := client.BuildDebug(t.Context(), "example", "/bundle", "1.0.0")
	message := AndroidBuildMessage(err)
	if !errors.Is(err, servicetoken.ErrNotIssued) || !strings.Contains(message, deploymentManagerAndroidPrincipal) || strings.Contains(message, "private store location") {
		t.Fatalf("lost or leaked authorization failure: %q", message)
	}
}

func TestAndroidBuildFailureRecovery(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   string
	}{{401, "write access"}, {403, "write access"}, {422, "bundle"}, {503, "HTTP 503"}} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			producer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "private build details", tc.status) }))
			defer producer.Close()
			client := &HTTPAndroidRamp{port: androidTestPort(producer), Authorization: androidTestToken}
			_, _, err := client.BuildDebug(t.Context(), "example", "/bundle", "1.0.0")
			message := AndroidBuildMessage(err)
			if !strings.Contains(message, tc.want) || strings.Contains(message, "private build details") {
				t.Fatal(message)
			}
		})
	}
}

func TestAndroidBuildRejectsMismatchedReceipt(t *testing.T) {
	for field, bad := range map[string]string{"package_name": "com.vrooli.generated.app", "version_name": "3.4.5", "signing": "release"} {
		t.Run(field, func(t *testing.T) {
			hash := strings.Repeat("a", 64)
			metadata := map[string]string{"package_name": "com.vrooli.preview.app_web_console", "version_name": "0.0.1", "signing": "debug-only"}
			metadata[field] = bad
			body, err := json.Marshal(map[string]any{"immutable_ref": "android-debug:" + hash, "checksum": "sha256:" + hash, "size_bytes": 200, "metadata": metadata})
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = replayAndroidPreview(t, body)
			if !errors.Is(err, errAndroidReceipt) {
				t.Fatal("unexpected preview accepted", err)
			}
		})
	}
}

// Replay only the builder's JSON. No local artifact paths in the receipt
// are opened, and the test process never accesses the operator's keys.
func TestAndroidProducerReceipt(t *testing.T) {
	path := os.Getenv("NASHIRA_ANDROID_PREVIEW_RECEIPT")
	if path == "" {
		t.Skip("set NASHIRA_ANDROID_PREVIEW_RECEIPT to the Web Console 0.0.1 preview JSON")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	digest, size, err := replayAndroidPreview(t, body)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("Private Android pair", digest, size)
}

func replayAndroidPreview(t *testing.T, body []byte) (string, int64, error) {
	t.Helper()
	producer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		if json.NewDecoder(r.Body).Decode(&in) != nil || in["package_name"] != "com.vrooli.preview.app_web_console" || in["version_name"] != "0.0.1" || in["scenario_name"] != "web-console" || in["signing"] != "" {
			t.Error("unexpected preview request")
		}
		w.Write(body)
	}))
	defer producer.Close()
	client := &HTTPAndroidRamp{port: androidTestPort(producer), Authorization: androidTestToken}
	return client.BuildDebug(t.Context(), "web-console", "/bundle", "0.0.1")
}
func TestAndroidBuilderUnavailable(t *testing.T) {
	client := &HTTPAndroidRamp{port: func(context.Context) (int, error) { return 0, errors.New("private discovery failure") }}
	_, _, err := client.BuildDebug(t.Context(), "example", "/bundle", "1.0.0")
	if msg := AndroidBuildMessage(err); !strings.Contains(msg, "Start the Android builder") || strings.Contains(msg, "private discovery") {
		t.Fatal(msg)
	}
}
