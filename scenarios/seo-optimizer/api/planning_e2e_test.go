//go:build editorial_e2e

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
	"path/filepath"
	"seo-optimizer-api/internal/testutil"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/boottest"
	"github.com/vrooli/api-core/servicetoken"
	"github.com/vrooli/api-core/timerequests"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
	desk "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts/artifacts_v1connect"
	"seo-optimizer-api/internal/planning"
)

// Run through scripts/check-editorial.sh. Every peer has its own temporary
// store and loopback listener. No command can fall back to live discovery.
func TestPrivateEditorial(t *testing.T) {
	root := os.Getenv("EDITORIAL_FIXTURES")
	if root == "" {
		t.Fatal("use scripts/check-editorial.sh")
	}
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	app := testutil.Workspace(t)
	var err error
	prior := workspaceAccessPolicy
	defer func() { workspaceAccessPolicy = prior }()
	workspaceAccessPolicy, err = accessPolicy(func(k string) string {
		if k == "VROOLI_AUTH_PROVIDERS" {
			return "scenario_authenticator"
		}
		return ""
	})
	check(err)
	addresses := map[string]string{}
	const slug = "seo-optimizer"
	pp := timerequests.NewClient(slug, func(context.Context) (string, error) { return "fixture", nil },
		timerequests.WithBaseURL(func(context.Context) (string, error) { return os.Getenv("SEO_TEST_PLANNER"), nil }),
		timerequests.WithTokenOptions(servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
			return servicetoken.Exchanged{AccessToken: os.Getenv("SEO_TEST_PLANNER_TOKEN"), ExpiresAt: time.Now().Add(time.Minute), Subject: timerequests.Principal(slug), Audience: timerequests.Audience, Scopes: []string{timerequests.Scope}}, nil
		})))
	mux := http.NewServeMux()
	workspaceRoutes(mux, app)
	planningRoutes(mux, app, planning.Owners{Planner: pp, Resolve: func(ctx context.Context, owner string) (string, error) {
		if addresses[owner] == "" {
			return "", fmt.Errorf("unexpected owner %s", owner)
		}
		return addresses[owner], nil
	}})
	seo := httptest.NewServer(mux)
	defer seo.Close()
	call := func(method, endpoint string, payload any, status int) map[string]any {
		t.Helper()
		raw, err := json.Marshal(payload)
		check(err)
		req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(raw))
		check(err)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		check(err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		check(err)
		if resp.StatusCode != status {
			t.Fatalf("%s %s got %d %s", method, endpoint, resp.StatusCode, body)
		}
		var out map[string]any
		check(json.Unmarshal(body, &out))
		return out
	}
	api := seo.URL + "/api/v1/"
	p := call("POST", api+"projects", map[string]string{"name": "Disposable editorial check", "url": "https://example.org/"}, 200)
	key := p["id"].(string)
	day := time.Now().AddDate(0, 0, 3).Format(time.DateOnly)
	task := planning.Task{ID: "proof", Title: "Disposable editorial check", Type: 1, Question: "Which flowers?", Path: "/a%20guide", Day: day, Target: day, Proof: "Check varieties", Min: 30, Body: "Isolated draft. Never publish."}
	save := func(rev int) {
		call("PUT", api+"projects/"+key+"/records/planning/board", map[string]any{"revision": rev, "data": planning.Board{Limit: 120, Tasks: []planning.Task{task}}}, 200)
	}
	save(0)
	cmd := planning.Command{Project: key, Revision: 1, Task: task.ID, Time: "14:00", Caption: "Isolated copy. Never publish."}
	dispatch := func(action string, status int) map[string]any {
		t.Helper()
		cmd.Action = action
		return call("POST", api+"planning", cmd, status)
	}
	first := dispatch("reserve", 200)
	if first["State"] != "waiting_for_owner" || first["Revision"] != dispatch("reserve", 200)["Revision"] {
		t.Fatalf("review state %v", first)
	}
	task.Min = 45
	save(1)
	dispatch("reserve", 409)
	cmd.Revision = 2
	if dispatch("reserve", 200)["ID"] != first["ID"] || dispatch("review", 200)["Minutes"] != float64(45) {
		t.Fatal("review update")
	}
	if dispatch("withdraw", 200)["State"] != "withdrawn" || dispatch("review", 200)["State"] != "withdrawn" {
		t.Fatal("withdrawal")
	}
	t.Log("Planner asked first, replayed safely, changed 30 to 45 minutes, rejected stale plan, confirmed withdrawal")
	data, err := filepath.Abs("../../channel-manager/data")
	check(err)
	run := func(owner string, fn func(string)) {
		boottest.Run(t, boottest.Config{Binary: filepath.Join(root, owner), Service: owner + "-api", Variant: "editorialtest", Env: []string{"CHANNEL_MANAGER_DATA_DIR=" + data}, AfterHealthy: func(ctx context.Context, url string) error { addresses[owner] = url; fn(url); return nil }})
	}
	run("content-desk", func(url string) {
		draft := dispatch("draft", 200)
		if draft["id"] != dispatch("draft", 200)["id"] {
			t.Fatal("duplicate draft")
		}
		current, err := desk.NewArtifactsServiceClient(http.DefaultClient, url).GetDraftCurrentRevision(ctx, connect.NewRequest(&v1.GetDraftCurrentRevisionRequest{Id: draft["id"].(string)}))
		check(err)
		if current.Msg.CurrentRevision.Body != task.Body || current.Msg.CurrentRevision.HasApplicableApproval {
			t.Fatal("draft mismatch or unexpected approval")
		}
		t.Log("Content Desk returned identical draft on retry and exact private body without approval")
	})
	run("channel-manager", func(url string) {
		endpoint := url + "/api/v1/workspace"
		dispatch("channels", 502)
		var state any
		check(json.Unmarshal([]byte(`{"revision":0,"state":{"s":{"name":"Disposable campaign","goal":"Check","url":"https://example.org/","accounts":[{"p":"Website","h":"Fixture","url":"https://example.org/","proof":"Isolated fixture","mode":"Ready"}],"posts":[],"msgs":[],"logs":[],"checks":[],"paused":false},"prefs":{"zone":"UTC","gap":30,"theme":"Dark"}}}`), &state))
		call("PUT", endpoint, state, 200)
		info := dispatch("channels", 200)
		cmd.Version = int64(info["revision"].(float64))
		post := dispatch("propose", 200)
		if post["st"] != "Review" || post["link"] != "https://example.org/a%20guide" {
			t.Fatalf("unexpected proposal %v", post)
		}
		dispatch("propose", 502)
		info = dispatch("channels", 200)
		if len(info["posts"].([]any)) != 1 {
			t.Fatal(info)
		}
		cmd.Version = int64(info["revision"].(float64))
		if dispatch("cancel", 200)["st"] != "Canceled" {
			t.Fatal("cancellation")
		}
		if dispatch("channels", 200)["posts"].([]any)[0].(map[string]any)["st"] != "Canceled" {
			t.Fatal("readback")
		}
		t.Log("Channel Manager blocked missing campaign, proposed a private post for review, rejected stale replay, confirmed cancellation")
	})
}
