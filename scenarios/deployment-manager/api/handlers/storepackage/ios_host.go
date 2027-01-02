package storepackage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"deployment-manager/internal/storepackage"
	"github.com/vrooli/api-core/discovery"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

type appleHost struct {
	source func(string) (string, error)
	base   string
	output string
	verify func(context.Context, string, storepackage.IOSPlan) error
}

func (host appleHost) connect(ctx context.Context) (appleHost, error) {
	if host.base == "" {
		port, err := discovery.ResolveScenarioPortDefault(ctx, "scenario-to-ios")
		if err != nil {
			return host, err
		}
		host.base = fmt.Sprintf("http://127.0.0.1:%d/api/v1/ios/", port)
	}
	if host.output == "" {
		host.output = filepath.Join(os.TempDir(), "vrooli-ios-builds")
	}
	if host.verify == nil {
		host.verify = verifyAppleSignature
	}
	return host, nil
}

func (host appleHost) call(ctx context.Context, path string, body io.Reader, out any) error {
	method := "GET"
	if body != nil {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(ctx, method, host.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New("iOS owner unavailable")
	}
	dec := json.NewDecoder(io.LimitReader(res.Body, 1<<20))
	if dec.Decode(out) != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("invalid owner response")
	}
	return nil
}

func (host appleHost) prerequisites(ctx context.Context) []string {
	var ladder struct{ Rungs []struct{ ID, State string } }
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if host.call(ctx, "readiness", nil, &ladder) != nil {
		return []string{"Check the iOS builder connection."}
	}
	states := map[string]string{}
	for _, r := range ladder.Rungs {
		if _, seen := states[r.ID]; seen {
			return []string{"Refresh the iOS builder’s readiness report."}
		}
		states[r.ID] = r.State
	}
	var missing []string
	for _, item := range [][2]string{
		{"developer-program", "Confirm Apple Developer Program enrollment."},
		{"verified-identity", "Verify the Apple developer identity."},
		{"macos-build-host", "Connect a Mac with Xcode."},
		{"signing-reference", "Provision an App Store signing identity."},
	} {
		if states[item[0]] != "ready" {
			missing = append(missing, item[1])
		}
	}
	return missing
}

func (host appleHost) export(ctx context.Context, dir string, plan storepackage.IOSPlan) (*storepackage.IOSReceipt, error) {
	req := mobileRequest(dir, plan.IOSIdentity)
	payload, err := json.Marshal(map[string]any{"source_ref": req.SourceRef, "parameters": req.Parameters})
	if err != nil {
		return nil, err
	}
	var artifact ramp.Artifact
	start := time.Now()
	if err = host.call(ctx, "build", bytes.NewReader(payload), &artifact); err != nil {
		return nil, err
	}
	if !matchesIPA(artifact, plan, start) {
		return nil, errors.New("unexpected iOS artifact")
	}
	return host.inspect(ctx, artifact, plan, dir)
}

var iosHash = regexp.MustCompile(`^[0-9a-f]{64}$`)
var iosOutput = regexp.MustCompile(`^[0-9a-f]{16}/ios/archive-[0-9]+/export/App\.ipa$`)

func matchesIPA(a ramp.Artifact, plan storepackage.IOSPlan, start time.Time) bool {
	m := a.Metadata
	if a.Kind != "ipa" || !iosHash.MatchString(m["sha256"]) || a.ImmutableRef != "ios-build:sha256:"+m["sha256"] {
		return false
	}
	if a.CreatedAt.Before(start.Add(-time.Second)) || a.CreatedAt.After(time.Now().Add(time.Second)) {
		return false
	}
	return m["bundle_id"] == plan.Bundle && m["app_name"] == plan.Name && m["version_name"] == plan.Version && m["version_code"] == plan.Code
}
