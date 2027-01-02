package heartbeat

import (
	"context"
	"net/http"
	"prompt-manager/internal/testsqlite"
	"prompt-manager/internal/threads"
	"testing"
)

func TestGetRunTask(t *testing.T) {
	const id = "b63ee16c-925e-4658-8691-1e6c14d14291"
	const task = "965fa515-8330-4d02-893c-4c3c67ee66d6"
	const other = "c3ba0d13-50ee-4104-aabc-ee97a9d17fbb"
	run := &Run{ID: id, TaskID: task}
	c := newMockAgentClient().WithGetRunResponse(id, run)
	c.getTasks = map[string]*Task{task: {ID: task, CurrentRunID: other, Title: "Fix notes", Status: "TASK_STATUS_RUNNING", Description: "private", ScopePath: "private"}}
	h := &Handlers{agentClient: c}
	ctx := context.Background()
	got, err := h.GetRunTask(ctx, nil, id)
	if err != nil || got != (RunTask{RunID: id, TaskID: task, CurrentRunID: other, Title: "Fix notes", Status: "TASK_STATUS_RUNNING"}) {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"", "../runs", "00000000-0000-0000-0000-000000000000"} {
		if _, err := h.GetRunTask(ctx, nil, bad); err != ErrInvalidRunID {
			t.Fatal(err)
		}
	}
	if len(c.getRunCalls) != 1 {
		t.Fatal("invalid request reached owner")
	}
	run.ID = other
	if _, err := h.GetRunTask(ctx, nil, id); err != errTaskUnavailable {
		t.Fatal(err)
	}
	run.ID = id
	c.getTasks[task].ID = other
	if _, err := h.GetRunTask(ctx, nil, id); err != errTaskUnavailable {
		t.Fatal(err)
	}
	delete(c.getTasks, task)
	if _, err := h.GetRunTask(ctx, nil, id); err != ErrRunTaskMissing {
		t.Fatal(err)
	}
}

func TestGetRunTaskThreadOwner(t *testing.T) {
	h, client, send := conversationFixture(t)
	h.runCallerValidator = threadVerifier{}
	db := testsqlite.Open(t)
	if _, err := db.Primary().Exec(threads.Schema()); err != nil {
		t.Fatal(err)
	}
	h.threads = threads.New(db)
	const id = "64a4f360-95a7-4786-ae55-bad60c079972"
	client.WithCreateRunResponse(&Run{ID: id, Status: "running"})
	if w := send(conversationBody); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	ctx := context.Background()
	client.WithGetRunResponse(id, &Run{ID: id, TaskID: client.createRunCalls[0].TaskID})
	n := len(client.getRunCalls)
	if _, err := h.GetRunTask(ctx, http.Header{"Authorization": {"Bearer another"}}, id); err != ErrThreadMember || len(client.getRunCalls) != n {
		t.Fatal("foreign owner", err)
	}
	got, err := h.GetRunTask(ctx, http.Header{"Authorization": {"Bearer fixture-owner"}}, id)
	if err != nil || got.Title != "Member conversation" {
		t.Fatal(got, err)
	}
}
