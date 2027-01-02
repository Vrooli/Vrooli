package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/executioninventory"
)

func setMinIOEnvironment(t *testing.T, endpoint, host, port, accessKey, secretKey, bucket string) {
	t.Helper()
	keys := []string{"MINIO_ENDPOINT", "MINIO_HOST", "MINIO_PORT", "MINIO_ACCESS_KEY", "MINIO_SECRET_KEY", "MINIO_BUCKET_NAME"}
	values := []string{endpoint, host, port, accessKey, secretKey, bucket}
	for i, key := range keys {
		t.Setenv(key, values[i])
	}
}

// Exercise a real object server without bringing Docker and its runtime
// into the service dependency graph. A test never uses a configured bucket.
func startObjectServer(t *testing.T) (string, string) {
	t.Helper()
	binary := os.Getenv("DEVICE_CONTROL_TEST_MINIO_BIN")
	if binary == "" {
		t.Skip("set DEVICE_CONTROL_TEST_MINIO_BIN to a local MinIO server executable")
	}
	if !filepath.IsAbs(binary) {
		t.Fatal("test server must be an absolute path")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	endpoint := listener.Addr().String()
	dir := t.TempDir()
	password := rand.Text()
	cmd := exec.CommandContext(t.Context(), binary, "server", "--address", endpoint, filepath.Join(dir, "data"))
	cmd.Env = []string{"HOME=" + dir, "MINIO_BROWSER=off", "MINIO_ROOT_USER=scopecheck", "MINIO_ROOT_PASSWORD=" + password}
	require.NoError(t, listener.Close())
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	// An HTTP 200 from the health probe can arrive before S3 is available.
	client, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4("scopecheck", password, ""), Secure: false})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		if _, err := client.ListBuckets(ctx); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("test server did not accept authenticated requests")
		case <-time.After(50 * time.Millisecond):
		}
	}
	return endpoint, password
}

func TestObjectEndpoint(t *testing.T) {
	for _, tc := range []struct {
		raw, host string
		tls       bool
	}{
		{"127.0.0.1:8443", "127.0.0.1:8443", false},
		{"https://objects.example.org:443/", "objects.example.org:443", true},
		{"http://[::1]:9000", "[::1]:9000", false},
	} {
		host, secure, err := objectEndpoint(tc.raw)
		require.NoError(t, err)
		require.Equal(t, tc.host, host)
		require.Equal(t, tc.tls, secure)
	}
	for _, raw := range []string{"https://user:private@example.org", "ftp://objects", "http://objects/bucket", "https://objects?token=private", "https://", " "} {
		_, _, err := objectEndpoint(raw)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "private")
	}
}

func TestMinIOEvidenceIsBoundToDestination(t *testing.T) {
	endpoint, password := startObjectServer(t)
	t.Setenv(selector, "minio")
	root := filepath.Join(t.TempDir(), "local")
	provider := func(bucket string) StorageInterface {
		host, port, err := net.SplitHostPort(endpoint)
		require.NoError(t, err)
		setMinIOEnvironment(t, "", host, port, "scopecheck", password, bucket)
		s, err := NewScreenshotStorage(nil, root)
		require.NoError(t, err)
		require.NoError(t, s.HealthCheck(t.Context()))
		return s
	}
	first, second := provider("first-test"), provider("second-test")
	ctx := t.Context()
	id := uuid.New()
	key := id.String() + "/artifacts/screenshots/frame.png"
	image := mustPNG(t)
	shot, err := first.StoreScreenshot(ctx, id, "frame", image, "image/png")
	require.NoError(t, err)
	require.Empty(t, shot.Path)
	prefix := executioninventory.RemotePrefix("http://"+endpoint, "first-test")
	require.Equal(t, prefix+key, shot.ObjectName)
	require.Equal(t, "/api/v1/browser/screenshots/"+shot.ObjectName, shot.URL)
	require.NotContains(t, shot.URL, "first-test")
	require.True(t, executioninventory.IsExecutionObjectKey(shot.ObjectName, id.String()))
	require.False(t, executioninventory.IsExecutionObjectKey(shot.ObjectName, uuid.NewString()))
	reader, info, err := first.GetScreenshot(ctx, shot.ObjectName)
	require.NoError(t, err)
	actual, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	require.Equal(t, image, actual)
	require.Equal(t, int64(len(image)), info.Size)
	require.Equal(t, "image/png", info.ContentType)
	// Namespace identity survives a fresh client, also with an explicit scheme.
	setMinIOEnvironment(t, "http://"+endpoint+"/", "", "", "scopecheck", password, "first-test")
	reopened, err := NewScreenshotStorage(nil, root)
	require.NoError(t, err)
	reader, _, err = reopened.GetScreenshot(ctx, shot.ObjectName)
	require.NoError(t, err)
	reader.Close()

	_, err = second.StoreScreenshot(ctx, id, "frame", []byte("other bucket"), "image/png")
	require.NoError(t, err)
	_, _, err = second.GetScreenshot(ctx, shot.ObjectName)
	require.ErrorIs(t, err, ErrInvalidAsset)
	_, _, err = first.GetScreenshot(ctx, key)
	require.ErrorIs(t, err, ErrInvalidAsset)
	_, _, err = first.GetArtifact(ctx, shot.ObjectName)
	require.ErrorIs(t, err, ErrInvalidAsset)
	_, err = first.StoreArtifact(ctx, id.String()+"/result.json", image, "application/json")
	require.ErrorIs(t, err, ErrInvalidAsset)

	data := []byte("private trace")
	file := filepath.Join(t.TempDir(), "trace.zip")
	require.NoError(t, os.WriteFile(file, data, 0600))
	trace, err := first.StoreArtifactFromFile(ctx, id, "trial/trace", file, "application/zip")
	require.NoError(t, err)
	netlog, err := first.StoreArtifact(ctx, id.String()+"/artifacts/network/log.json", data, "application/json")
	require.NoError(t, err)
	for _, artifact := range []*ArtifactInfo{trace, netlog} {
		sum := sha256.Sum256(data)
		require.Empty(t, artifact.Path)
		require.Equal(t, hex.EncodeToString(sum[:]), artifact.SHA256)
		require.Equal(t, "/api/v1/browser/artifacts/"+artifact.ObjectName, artifact.URL)
		require.True(t, strings.HasPrefix(artifact.ObjectName, prefix))
		require.True(t, executioninventory.IsExecutionObjectKey(artifact.ObjectName, id.String()))
		reader, _, err := first.GetArtifact(ctx, artifact.ObjectName)
		require.NoError(t, err)
		got, err := io.ReadAll(reader)
		require.NoError(t, reader.Close())
		require.NoError(t, err)
		require.Equal(t, data, got)
		_, _, err = second.GetArtifact(ctx, artifact.ObjectName)
		require.ErrorIs(t, err, ErrInvalidAsset)
	}
	testCtx := coredb.WithTestModeRequest(ctx, "test", func(context.Context) bool { return true })
	_, err = first.StoreScreenshot(testCtx, id, "test", image, "image/png")
	require.Error(t, err)
	_, _, err = first.GetScreenshot(testCtx, shot.ObjectName)
	require.Error(t, err)
	require.NoDirExists(t, root)
	local, err := NewFileStorage(root, nil)
	require.NoError(t, err)
	_, err = local.StoreScreenshot(ctx, id, "frame", []byte("local"), "image/png")
	require.NoError(t, err)
	_, _, err = local.GetScreenshot(ctx, shot.ObjectName)
	require.ErrorIs(t, err, ErrInvalidAsset)
}
