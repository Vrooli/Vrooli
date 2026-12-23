package control

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	testutil "github.com/vrooli/cli-core/cliapptest"
	"github.com/vrooli/vrooli/scenarios/device-control/mediabundle"
)

func mediaCommand(t *testing.T, core *cliapp.ScenarioApp, name string) cliapp.Command {
	t.Helper()
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == name {
			if candidate.RunCtx == nil {
				t.Fatalf("device %s command missing handler", name)
			}
			return candidate
		}
	}
	t.Fatalf("device %s command missing", name)
	return cliapp.Command{}
}

func TestDeviceMediaCommandsDriveOpenPullClose(t *testing.T) {
	var opened, pulled, closed map[string]any
	var bundle bytes.Buffer
	if err := mediabundle.Write(&bundle, mediabundle.Bundle{
		SessionID: "sess-1", Mode: mediabundle.ModeFrames, Status: mediabundle.StatusFrames, NextSeq: 7,
		Frames: []mediabundle.Frame{{Seq: 7, Width: 2, Height: 2, MediaType: "image/png", CapturedAt: time.Now().UTC(), Bytes: []byte("png")}},
	}); err != nil {
		t.Fatal(err)
	}
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/api/v1/devices/phone-1/media-sessions":
			opened = body
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"session_id":"sess-1","device_id":"phone-1","mode":"frames"}`))
		case "/api/v1/devices/phone-1/media-sessions/sess-1/pull":
			pulled = body
			w.Header().Set("Content-Type", "application/vnd.vrooli.media-bundle")
			_, _ = w.Write(bundle.Bytes())
		case "/api/v1/devices/phone-1/media-sessions/sess-1/close":
			closed = body
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"closed":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, args []string) string {
		t.Helper()
		cmd := mediaCommand(t, core, name)
		var stdout bytes.Buffer
		ctx, err := cliapp.NewTestRunContextFromArgs(cmd.Args, args, core, &stdout, &stdout)
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.RunCtx(ctx); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return stdout.String()
	}
	out := run("media-open", []string{"phone-1", "--lease", "held", "--actor", "viewer", "--mode", "frames", "--json"})
	if !strings.Contains(out, "sess-1") || opened["lease_token"] != "held" || opened["mode"] != "frames" {
		t.Fatalf("open out=%s request=%v", out, opened)
	}
	bundlePath := filepath.Join(t.TempDir(), "media.bin")
	out = run("media-pull", []string{"phone-1", "--lease", "held", "--actor", "viewer", "--session", "sess-1", "--after", "6", "--max-ms", "500", "--bundle-out", bundlePath, "--json"})
	var pullReply map[string]any
	if err := json.Unmarshal([]byte(out), &pullReply); err != nil {
		t.Fatalf("pull out=%s: %v", out, err)
	}
	if fmt.Sprint(pullReply["next_seq"]) != "7" || fmt.Sprint(pullReply["status"]) != mediabundle.StatusFrames {
		t.Fatalf("pull reply=%v", pullReply)
	}
	if pulled["lease_token"] != "held" || pulled["after"] != float64(6) || pulled["max_ms"] != float64(500) {
		t.Fatalf("pull request=%v", pulled)
	}
	data, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := mediabundle.Read(bytes.NewReader(data))
	if err != nil || decoded.NextSeq != 7 || len(decoded.Frames) != 1 {
		t.Fatalf("written bundle = %+v, %v", decoded, err)
	}
	out = run("media-close", []string{"phone-1", "--lease", "held", "--actor", "viewer", "--session", "sess-1", "--json"})
	if !strings.Contains(out, "closed") || closed["lease_token"] != "held" {
		t.Fatalf("close out=%s request=%v", out, closed)
	}
}

func TestDeviceMediaCommandsRejectInvalidOptions(t *testing.T) {
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: "http://127.0.0.1:1", AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	open := mediaCommand(t, core, "media-open")
	pull := mediaCommand(t, core, "media-pull")
	cases := []struct {
		name string
		cmd  cliapp.Command
		args []string
	}{
		{"bad mode", open, []string{"phone-1", "--lease", "l", "--mode", "webrtc"}},
		{"negative after", pull, []string{"phone-1", "--lease", "l", "--session", "s", "--after", "-1", "--bundle-out", "out"}},
		{"tiny window", pull, []string{"phone-1", "--lease", "l", "--session", "s", "--max-ms", "1", "--bundle-out", "out"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			ctx, err := cliapp.NewTestRunContextFromArgs(tc.cmd.Args, tc.args, core, &output, &output)
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.cmd.RunCtx(ctx); err == nil {
				t.Fatalf("args %v should be refused before a request", tc.args)
			}
		})
	}
}

type cancelAfterWrite struct {
	bytes.Buffer
	cancel context.CancelFunc
}

func (w *cancelAfterWrite) Write(p []byte) (int, error) {
	n, err := w.Buffer.Write(p)
	if w.cancel != nil {
		w.cancel()
	}
	return n, err
}

func TestDeviceMediaStreamWritesFramedBundleAndClosesNodeSession(t *testing.T) {
	var closed bool
	var pullBody map[string]any
	var bundleBuffer bytes.Buffer
	if err := mediabundle.WriteRecord(&bundleBuffer, mediabundle.Bundle{
		SessionID: "sess-stream", Mode: mediabundle.ModeFrames, Status: mediabundle.StatusFrames, NextSeq: 1,
		Frames: []mediabundle.Frame{{Seq: 1, Width: 2, Height: 2, MediaType: "image/png", CapturedAt: time.Now().UTC(), Bytes: []byte("png")}},
	}); err != nil {
		t.Fatal(err)
	}
	singleBundle := append([]byte(nil), bundleBuffer.Bytes()[4:]...)
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/api/v1/devices/phone-1/media-sessions":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"session_id":"sess-stream","device_id":"phone-1","mode":"frames"}`))
		case "/api/v1/devices/phone-1/media-sessions/sess-stream/pull":
			pullBody = body
			w.Header().Set("Content-Type", "application/vnd.vrooli.media-bundle")
			_, _ = w.Write(singleBundle)
		case "/api/v1/devices/phone-1/media-sessions/sess-stream/close":
			closed = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"closed":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	out := &cancelAfterWrite{cancel: cancel}
	if err := streamMedia(ctx, core, "phone-1", "held", "viewer", mediabundle.ModeFrames, out); err != nil {
		t.Fatalf("streamMedia: %v", err)
	}
	if !closed {
		t.Fatal("stream did not close its node-local media session")
	}
	if pullBody["lease_token"] != "held" || pullBody["after"] != float64(0) {
		t.Fatalf("pull request = %v", pullBody)
	}
	decoded, err := mediabundle.ReadRecord(bytes.NewReader(out.Bytes()))
	if err != nil || decoded.Status != mediabundle.StatusFrames || len(decoded.Frames) != 1 || string(decoded.Frames[0].Bytes) != "png" {
		t.Fatalf("streamed record = %+v, %v", decoded, err)
	}
}
