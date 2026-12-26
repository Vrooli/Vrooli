package control

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	testutil "github.com/vrooli/cli-core/cliapptest"
	"github.com/vrooli/vrooli/scenarios/device-control/framebundle"
)

func TestDeviceFramesCommandPostsLeaseAndWritesValidatedBundle(t *testing.T) {
	var received struct {
		Actor      string `json:"actor"`
		LeaseToken string `json:"lease_token"`
		Count      int    `json:"count"`
		MaxMS      int64  `json:"max_ms"`
	}
	payload := []byte("encoded-frame")
	var bundle bytes.Buffer
	if err := framebundle.Write(&bundle, []framebundle.Frame{
		{Width: 2, Height: 2, MediaType: "image/png", CapturedAt: time.Now().UTC(), Bytes: payload},
		{Width: 2, Height: 2, MediaType: "image/png", CapturedAt: time.Now().UTC(), Bytes: payload},
	}); err != nil {
		t.Fatal(err)
	}
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/devices/phone-1/frames" {
			http.NotFound(w, r)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/vnd.vrooli.frame-bundle")
		_, _ = w.Write(bundle.Bytes())
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var frames cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "frames" {
			frames = candidate
			break
		}
	}
	if frames.RunCtx == nil {
		t.Fatal("device frames command missing")
	}
	out := filepath.Join(t.TempDir(), "frames.bin")
	var stdout bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(frames.Args, []string{
		"phone-1", "--lease", "held-lease", "--actor", "viewer", "--count", "2", "--max-ms", "500", "--bundle-out", out, "--json",
	}, core, &stdout, &stdout)
	if err != nil {
		t.Fatal(err)
	}
	if err := frames.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if received.Actor != "viewer" || received.LeaseToken != "held-lease" || received.Count != 2 || received.MaxMS != 500 {
		t.Fatalf("request = %+v", received)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := framebundle.Read(bytes.NewReader(data))
	if err != nil || len(decoded) != 2 || string(decoded[0].Bytes) != string(payload) {
		t.Fatalf("bundle = %+v, %v", decoded, err)
	}
}

func TestDeviceFramesCommandRejectsOutOfBoundsOptions(t *testing.T) {
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: "http://127.0.0.1:1", AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var frames cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "frames" {
			frames = candidate
		}
	}
	for name, args := range map[string][]string{
		"zero count":  {"phone-1", "--lease", "l", "--count", "0", "--bundle-out", "out"},
		"huge count":  {"phone-1", "--lease", "l", "--count", "999", "--bundle-out", "out"},
		"tiny window": {"phone-1", "--lease", "l", "--max-ms", "1", "--bundle-out", "out"},
	} {
		t.Run(name, func(t *testing.T) {
			var output bytes.Buffer
			ctx, err := cliapp.NewTestRunContextFromArgs(frames.Args, args, core, &output, &output)
			if err != nil {
				t.Fatal(err)
			}
			if err := frames.RunCtx(ctx); err == nil {
				t.Fatalf("args %v should be refused before a request", args)
			}
		})
	}
}
