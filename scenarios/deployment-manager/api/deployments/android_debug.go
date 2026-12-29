package deployments

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// Preview applications must not collide with another preview or with a
// store build. Scenario IDs consist of lowercase letters, digits and dashes.
func previewPackage(scenario string) string {
	return "com.vrooli.preview.app_" + strings.ReplaceAll(scenario, "-", "_")
}

// BuildDebug requests a retained Android validation package. File paths
// in the builder response stay private to the producer.
func (c *HTTPAndroidRamp) BuildDebug(ctx context.Context, scenario, source, version string) (string, int64, error) {
	s, err := c.service(ctx)
	if err != nil {
		return "", 0, err
	}
	defer s.client.CloseIdleConnections()
	var artifact struct {
		Ref      string            `json:"immutable_ref"`
		Checksum string            `json:"checksum"`
		Size     int64             `json:"size_bytes"`
		Metadata map[string]string `json:"metadata"`
	}
	err = s.send(ctx, "/api/v1/android/build", nil, map[string]string{"scenario_name": scenario, "app_name": scenario, "package_name": previewPackage(scenario), "source_ref": source, "version_name": version}, &artifact)
	if err != nil {
		return "", 0, err
	}
	hash, ok := strings.CutPrefix(artifact.Ref, "android-debug:")
	if !ok || !installerHash.MatchString(hash) || artifact.Checksum != "sha256:"+hash || artifact.Size <= 0 {
		return "", 0, errAndroidReceipt
	}
	if artifact.Metadata["package_name"] != previewPackage(scenario) || artifact.Metadata["version_name"] != version || artifact.Metadata["signing"] != "debug-only" {
		return "", 0, errAndroidReceipt
	}
	return hash, artifact.Size, nil
}

// DebugAPK streams only the APK for a verified pair retained by the Android
// builder. The APK digest is distinct from the package pair digest.
func (c *HTTPAndroidRamp) DebugAPK(ctx context.Context, hash string) (*http.Response, error) {
	if !installerHash.MatchString(hash) {
		return nil, errors.New("invalid package digest")
	}
	s, err := c.service(ctx)
	if err != nil {
		return nil, err
	}
	ref := "android-debug:" + hash
	endpoint := "http://" + androidHost + "/api/v1/android/artifacts/apk?" + url.Values{"immutable_ref": {ref}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if err = s.authorize(ctx, req); err != nil {
		return nil, err
	}
	req.Close = true
	res, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	if mismatchedAPK(res, hash, ref) {
		_ = res.Body.Close()
		return nil, errors.New("unconfirmed Android APK")
	}
	return res, nil
}

func mismatchedAPK(res *http.Response, hash, ref string) bool {
	apk, ok := strings.CutPrefix(res.Header.Get("X-Vrooli-APK-Checksum"), "sha256:")
	return res.StatusCode != 200 || res.Header.Get("X-Vrooli-Immutable-Ref") != ref || res.Header.Get("X-Vrooli-Artifact-Checksum") != "sha256:"+hash || !ok || !installerHash.MatchString(apk) || res.ContentLength <= 0
}
