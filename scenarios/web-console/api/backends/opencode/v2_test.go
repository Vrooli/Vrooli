package opencode

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestV2ClientProjectsSessionsAndMessages(t *testing.T) {
	var sawAuth bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, password, ok := r.BasicAuth(); !ok || user != "opencode" || password != "secret" {
			t.Errorf("basic auth = %q/%q/%v", user, password, ok)
		}
		sawAuth = true
		switch r.URL.Path {
		case "/api/session":
			if r.URL.Query().Get("directory") != "/work" {
				t.Errorf("directory = %q", r.URL.Query().Get("directory"))
			}
			_, _ = w.Write([]byte(`{"data":[{"id":"ses_a","title":"T","location":{"directory":"/work"},"time":{"created":10,"updated":20}}],"cursor":{"previous":null,"next":null}}`))
		case "/api/session/ses_a/message":
			if r.URL.Query().Get("order") != "asc" {
				t.Errorf("order = %q", r.URL.Query().Get("order"))
			}
			_, _ = w.Write([]byte(`{"data":[
				{"id":"msg_u","type":"user","text":"hi","time":{"created":11}},
				{"id":"msg_a","type":"assistant","finish":"tool-calls","time":{"created":12,"completed":13},"content":[{"type":"reasoning","text":"thinking"},{"type":"text","text":"hello"},{"type":"text","text":"there"}]}
			],"cursor":{"previous":null,"next":null}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewV2HTTPClient(server.URL, "secret")
	sessions, err := client.ListSessions(context.Background(), "/work")
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].ID != "ses_a" || sessions[0].Directory != "/work" || sessions[0].Time.Created != 10 {
		t.Fatalf("sessions = %+v", sessions)
	}
	messages, err := client.SessionMessages(context.Background(), "ses_a")
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 || messages[0].Info.Role != "user" || messages[0].Parts[0].Text != "hi" {
		t.Fatalf("messages = %+v", messages)
	}
	if messages[1].Info.Role != "assistant" || messages[1].Info.Finish != "tool-calls" || messages[1].Info.Time.Completed != 13 || len(messages[1].Parts) != 2 {
		t.Fatalf("assistant = %+v", messages[1])
	}
	if !sawAuth {
		t.Fatal("client did not authenticate")
	}
}

func TestV2ClientPermissionRevertStatusAndEvents(t *testing.T) {
	var got map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		switch r.URL.Path {
		case "/api/session/active":
			_, _ = w.Write([]byte(`{"data":{"ses_a":{"type":"running"},"ses_b":{"type":"idle"}}}`))
		case "/api/session/ses_a/interrupt":
			got = map[string]string{"method": r.Method, "resume": r.URL.Query().Get("resume")}
			_, _ = w.Write([]byte(`{}`))
		case "/api/session/ses_a/revert/stage":
			got = map[string]string{"method": r.Method, "messageID": payload["messageID"].(string)}
			_, _ = w.Write([]byte(`{"data":{}}`))
		case "/api/session/ses_a/permission/per_1/reply":
			got = map[string]string{"method": r.Method, "decision": payload["decision"].(string)}
			w.WriteHeader(http.StatusNoContent)
		case "/api/event":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"type\":\"session.execution.started\",\"data\":{\"sessionID\":\"ses_a\"}}\n\n"))
			_, _ = w.Write([]byte("data: {\"type\":\"permission.asked\",\"data\":{\"sessionID\":\"ses_a\",\"id\":\"per_1\",\"action\":\"bash\",\"resources\":[\"git push *\"]}}\n\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := NewV2HTTPClient(server.URL, "")
	ctx := context.Background()

	status, err := client.SessionStatus(ctx)
	if err != nil || status["ses_a"].Type != "busy" {
		t.Fatalf("status = %+v, err=%v", status, err)
	}
	if err := client.AbortSession(ctx, "ses_a"); err != nil || got["resume"] != "false" {
		t.Fatalf("abort = %v %v", got, err)
	}
	if err := client.RevertMessage(ctx, "ses_a", "msg_1", ""); err != nil || got["messageID"] != "msg_1" {
		t.Fatalf("revert = %v %v", got, err)
	}
	if err := client.ReplyPermission(ctx, "ses_a", "per_1", "once"); err != nil || got["decision"] != "once" {
		t.Fatalf("reply = %v %v", got, err)
	}

	var events []Event
	if err := client.Events(ctx, func(event Event) {
		events = append(events, event)
		if len(events) == 2 {
			return
		}
	}); err != nil && !strings.Contains(err.Error(), "200") {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("events = %+v", events)
	}
	if events[0].Type != "session.status" || events[0].SessionID() != "ses_a" {
		t.Fatalf("execution event = %+v", events[0])
	}
	if events[1].Type != "permission.asked" || events[1].Properties["permission"] != "bash" {
		t.Fatalf("permission event = %+v", events[1])
	}
}

// The fixture is a verbatim GET /api/session page from OpenCode 2.3.2 (only the
// project directory is replaced): a root session plus a subagent child created
// through session.create with parentID. Subagent children share the parent's
// directory and keep updating while the parent pane works, so attribution must
// be able to tell them apart from the roots a pane starts.
func TestV2ClientReportsSubagentParentFromRealSessionList(t *testing.T) {
	fixture, err := os.ReadFile("testdata/v2-2.3.2-session-list-with-subagent.json")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/session" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("cursor") != "" {
			// OpenCode 2.3.2 returns a non-null next cursor on a complete page;
			// following it yields this empty terminal page.
			_, _ = w.Write([]byte(`{"data":[],"cursor":{"previous":null,"next":null}}`))
			return
		}
		_, _ = w.Write(fixture)
	}))
	defer server.Close()

	sessions, err := NewV2HTTPClient(server.URL, "secret").ListSessions(context.Background(), "/work/project")
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Session{}
	for _, s := range sessions {
		byID[s.ID] = s
	}
	child, root := byID["ses_de7bddeddffeyTBnHkVSvmSHJI"], byID["ses_de7be9cdcffeTrIk1FI2jraGUg"]
	if len(sessions) != 2 || child.ParentID != "ses_de7be9cdcffeTrIk1FI2jraGUg" || root.ParentID != "" {
		t.Fatalf("sessions = %+v", sessions)
	}
	if root.Directory != "/work/project" || root.Time.Created != 1795703298680 || root.Time.Updated != 1795703298843 {
		t.Fatalf("root = %+v", root)
	}
}

func TestV2CompactionStateRequiresMatchingSummary(t *testing.T) {
	for _, tc := range []struct {
		body, want string
		invalid    bool
	}{
		{`{"id":"ref","type":"compaction","status":"completed","summary":"handoff"}`, "completed", false},
		{`{"id":"ref","type":"compaction","status":"completed","summary":" "}`, "failed", false},
		{`{"id":"ref","type":"compaction","status":"failed","error":{"type":"compaction.failed","message":"Compaction summary reached the output token limit"}}`, "summary_output_limit", false},
		{`{"id":"ref","type":"compaction","status":"running"}`, "running", false},
		{`{"id":"other","type":"compaction","status":"completed","summary":"handoff"}`, "", true},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/api/session/ses_a/message/ref" {
				t.Errorf("wrong readback: %s %s", r.Method, r.URL.Path)
			}
			io.WriteString(w, `{"data":`+tc.body+"}")
		}))
		got, err := NewV2HTTPClient(server.URL, "").CompactionState(t.Context(), "ses_a", "ref")
		server.Close()
		if got != tc.want || (err != nil) != tc.invalid {
			t.Fatalf("%s: %q %v", tc.body, got, err)
		}
	}
}

func TestCompactionForReplyReconcilesRetry(t *testing.T) {
	const completed = `{"type":"compaction","id":"verified","status":"completed","summary":"handoff"}`
	const reply = `{"type":"assistant","id":"latest"}`
	for _, tc := range []struct {
		name, rows, want string
		posts            int
	}{
		{"first", reply, "new", 1},
		{"retry", `{"type":"idle"},` + completed + "," + reply, "verified", 0},
		{"nothing left", `{"type":"idle"},{"type":"compaction","id":"second","status":"failed"},{"type":"idle"},` + completed + "," + reply, "verified", 0},
		{"prior turn", reply + "," + completed, "new", 1},
		{"changed input", `{"type":"user"},` + completed + "," + reply, "", 0},
		{"changed reply", `{"type":"assistant","id":"other"},` + completed + "," + reply, "", 0},
		{"in progress", `{"type":"compaction","status":"running"},` + reply, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			posts := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "POST" {
					posts++
					io.WriteString(w, `{"data":{"id":"new","sessionID":"thread","type":"compaction"}}`)
					return
				}
				if r.URL.Query().Get("order") != "desc" || r.URL.Path != "/api/session/thread/message" {
					t.Error(r.URL)
				}
				io.WriteString(w, `{"data":[`+tc.rows+`]}`)
			}))
			defer srv.Close()
			got, err := NewV2HTTPClient(srv.URL, "").CompactionForReply(t.Context(), "thread", "latest")
			if got != tc.want || posts != tc.posts || (err != nil) != (tc.want == "") {
				t.Fatal(got, posts, err)
			}
		})
	}
}

func TestInterruptedCompaction(t *testing.T) {
	const failed = `{"type":"idle","outcome":"succeeded"},{"type":"idle","outcome":"failed"},{"type":"compaction","status":"failed","reason":"auto"},`
	const step = `{"id":"step","type":"assistant","finish":"tool-calls"}`
	for _, tc := range []struct{ rows, want string }{
		{failed + step, "step"},
		{`{"type":"idle"},{"type":"compaction","status":"completed","summary":"ok"},` + failed + step, "step"},
		{step, ""}, {`{"type":"user"},` + failed + step, ""}, {`{"type":"compaction","status":"running"},` + failed + step, ""},
		{failed + `{"type":"assistant","finish":"stop"}`, ""},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"data":[`+tc.rows+`]}`) }))
		got, err := NewV2HTTPClient(srv.URL, "").InterruptedCompaction(t.Context(), "thread")
		srv.Close()
		if err != nil || got != tc.want {
			t.Fatal(tc.rows, got, err)
		}
	}
}
