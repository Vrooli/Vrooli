package handlers

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"workspace-sandbox/internal/types"
)

var taskScopeKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

type taskScopeRequest struct {
	TaskID string `json:"taskId"`
	Name   string `json:"name,omitempty"`
}

// CreateTaskScope creates a sandbox for a logical task. The caller chooses
// only a task key; paths and ownership are resolved from server configuration.
func (h *Handlers) CreateTaskScope(w http.ResponseWriter, r *http.Request) {
	var req taskScopeRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		h.JSONError(w, "invalid task scope request", http.StatusBadRequest)
		return
	}
	if !taskScopeKey.MatchString(req.TaskID) || req.TaskID == "." || req.TaskID == ".." {
		h.JSONError(w, "taskId must be a simple task key", http.StatusBadRequest)
		return
	}
	root := strings.TrimSpace(h.Config.TaskScope.Root)
	owner := strings.TrimSpace(h.Config.TaskScope.Owner)
	if root == "" || !filepath.IsAbs(root) || owner == "" {
		h.JSONError(w, "task scope service is not configured", http.StatusServiceUnavailable)
		return
	}
	root = filepath.Clean(root)
	// This is a trusted, server-configured data root. Provision its directory
	// tree and each task child here so callers need only present the logical
	// task key; never accept a path or owner from the request.
	if err := os.MkdirAll(root, 0o700); err != nil {
		h.JSONError(w, "task scope root is unavailable", http.StatusServiceUnavailable)
		return
	}
	root, err := filepath.EvalSymlinks(filepath.Clean(root))
	if err != nil {
		h.JSONError(w, "task scope root is unavailable", http.StatusServiceUnavailable)
		return
	}
	rootInfo, err := os.Stat(root)
	if err != nil || !rootInfo.IsDir() {
		h.JSONError(w, "task scope root is unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := os.Chmod(root, 0o700); err != nil {
		h.JSONError(w, "task scope root is unavailable", http.StatusServiceUnavailable)
		return
	}
	scope := filepath.Join(root, req.TaskID)
	if err := os.Mkdir(scope, 0o700); err != nil && !os.IsExist(err) {
		h.JSONError(w, "task workspace could not be provisioned", http.StatusInternalServerError)
		return
	}
	resolved, err := filepath.EvalSymlinks(scope)
	if err != nil {
		h.JSONError(w, "task workspace is unavailable", http.StatusNotFound)
		return
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		h.JSONError(w, "task workspace escapes configured root", http.StatusBadRequest)
		return
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		h.JSONError(w, "task workspace is unavailable", http.StatusNotFound)
		return
	}
	if err := os.Chmod(resolved, 0o700); err != nil {
		h.JSONError(w, "task workspace is unavailable", http.StatusInternalServerError)
		return
	}
	create := &types.CreateRequest{
		Name:           req.Name,
		ScopePath:      resolved,
		ProjectRoot:    root,
		Owner:          owner + ":" + req.TaskID,
		OwnerType:      types.OwnerTypeTask,
		IdempotencyKey: "task-scope:" + req.TaskID,
	}
	sb, err := h.Service.Create(r.Context(), create)
	if h.HandleDomainError(w, err) {
		return
	}
	level, containment := h.workspaceLayoutInputs(r.Context())
	stampWorkspaceLayout(sb, level, containment)
	h.JSONCreated(w, sb)
}
