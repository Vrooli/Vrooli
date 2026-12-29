package heartbeat

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

var ErrRunTaskMissing = errors.New("no execution task found for this run")
var ErrInvalidRunID = errors.New("expected a canonical run UUID")
var errTaskUnavailable = errors.New("could not verify the execution task")

// RunTask deliberately excludes the assembled agent prompt and working paths.
type RunTask struct {
	RunID, TaskID, Title, Status, CurrentRunID string
}

func canonicalID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && id.String() == value
}

// Resolve the task through its originating run. The browser never chooses
// which owner task is read or supplies the binding for a conversation.
func (h *Handlers) GetRunTask(ctx context.Context, header http.Header, id string) (RunTask, error) {
	if !canonicalID(id) {
		return RunTask{}, ErrInvalidRunID
	}
	if err := h.checkThreadRun(ctx, header, id); err != nil {
		return RunTask{}, err
	}
	if h.agentClient == nil {
		return RunTask{}, errTaskUnavailable
	}
	run, err := h.agentClient.GetRun(ctx, id)
	if err != nil || (run != nil && run.ID != id) {
		return RunTask{}, errTaskUnavailable
	}
	if run == nil || run.TaskID == "" {
		return RunTask{}, ErrRunTaskMissing
	}
	if !canonicalID(run.TaskID) {
		return RunTask{}, errTaskUnavailable
	}
	task, err := h.agentClient.GetTask(ctx, run.TaskID)
	if err != nil {
		return RunTask{}, errTaskUnavailable
	}
	if task == nil {
		return RunTask{}, ErrRunTaskMissing
	}
	if task.ID != run.TaskID || (task.CurrentRunID != "" && !canonicalID(task.CurrentRunID)) {
		return RunTask{}, errTaskUnavailable
	}
	if task.CurrentRunID != "" && task.CurrentRunID != id {
		if err := h.checkThreadRun(ctx, header, task.CurrentRunID); err != nil {
			return RunTask{}, err
		}
	}
	title := strings.TrimSpace(task.Title)
	if strings.HasPrefix(title, "Member conversation · ") {
		title = "Member conversation"
	}
	return RunTask{RunID: id, TaskID: task.ID, Title: title, Status: task.Status, CurrentRunID: task.CurrentRunID}, nil
}
