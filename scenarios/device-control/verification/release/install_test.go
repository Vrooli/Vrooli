package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/cli-core/mcpstdio"
)

// A release owner can run this same probe on a different physical host.
// Require an explicit independent digest before executing any candidate.
func TestInstalledServiceClient(t *testing.T) {
	root := os.Getenv("VROOLI_VERIFICATION_CLIENT_CHECK")
	if root == "" {
		t.Skip("select a trusted private rehearsal output and digest")
	}
	id, err := lookupTarget(nativeTarget())
	if err != nil || !filepath.IsAbs(root) {
		t.Fatal("use the absolute directory for this native target")
	}
	dir, hash := filepath.Join(root, "rehearsal"), os.Getenv("VROOLI_VERIFICATION_CLIENT_SHA256")
	trust := authority{id, filepath.Join(root, "rehearsal-public.pem"), testKeyID, true}
	dest := filepath.Join(t.TempDir(), "plugin with spaces")
	for range 2 {
		if err := trust.manage(dir, hash, dest, "", false); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	exe := filepath.Join(dest, filepath.FromSlash(id.executable()))
	home := t.TempDir()
	run := func(input string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, exe, append([]string{"--service"}, args...)...)
		cmd.Dir, cmd.Env = home, []string{"HOME=" + home, "USERPROFILE=" + home, "TEMP=" + home, "TMP=" + home}
		cmd.Stdin = bytes.NewBufferString(input)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("client execution: %v (%q)", err, out)
		}
		return out
	}
	const request = `{"jsonrpc":"2.0","method":"%s","id":%d,"params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"%s","io.modelcontextprotocol/clientInfo":{"name":"native-probe","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}` + "\n"
	call := func(method string, id int) string { return fmt.Sprintf(request, method, id, mcpstdio.Modern) }
	raw := run(call("server/discover", 1) + call("tools/list", 2))
	d := json.NewDecoder(bytes.NewReader(raw))
	var discovery struct {
		ID     int
		Result struct{ ServerInfo struct{ Name string } }
	}
	var listing struct {
		ID     int
		Result struct{ Tools []struct{ Name string } }
	}
	if d.Decode(&discovery) != nil || discovery.ID != 1 || discovery.Result.ServerInfo.Name != "device-control-verification" ||
		d.Decode(&listing) != nil || listing.ID != 2 || d.Decode(new(any)) != io.EOF || len(listing.Result.Tools) == 0 ||
		listing.Result.Tools[0].Name != "website-verification" {
		t.Fatal("installed service did not advertise website verification")
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/api/v1/service-orders/availability?offer_id=website-verification&offer_version=1" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected request from read-only client")
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"mode":"sandbox","offer_id":"website-verification","offer_version":1,"amount_minor":1,"currency":"USD","capacity":{"status":"ready","slots":1,"available":1}}`)
	}))
	defer s.Close()
	var ready struct{ Status, Check string }
	if json.Unmarshal(run("", "--sandbox-origin", s.URL, "--ready"), &ready) != nil || ready.Status != "READY" || ready.Check != "offer_discovery" {
		t.Fatal("installed client failed to discover the isolated offer")
	}
	t.Logf("%s %s repeated install, MCP discovery (%d tools), read-only loopback READY", id, hash, len(listing.Result.Tools))

	for _, name := range []string{manifestName, signatureName, id.executable(), "mcp.json", "skills/verify-website/SKILL.md", "extra"} {
		file := filepath.Join(dest, filepath.FromSlash(name))
		before, err := os.ReadFile(file)
		if err != nil && name != "extra" {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("changed"), dataMode); err != nil {
			t.Fatal(err)
		}
		if trust.manage(dir, hash, dest, "", false) == nil || trust.manage(dir, hash, dest, "", true) == nil {
			t.Fatalf("accepted modified %s", name)
		}
		if name == "extra" {
			err = os.Remove(file)
		} else {
			err = os.WriteFile(file, before, dataMode)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := trust.manage(dir, hash, dest, "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatal("install remains after removal")
	}
	t.Log("refused altered receipt, executable, configuration, skill and extra content, removed exact installation")
}
