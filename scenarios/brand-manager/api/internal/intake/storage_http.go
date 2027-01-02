package intake

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"

	"brand-manager/internal/httpx"
)

const uploadLimit = 2 << 30

func backupError(w http.ResponseWriter, err error) {
	if errors.Is(err, errExternal) {
		httpx.WriteError(w, 409, "external_assets", "Back up the library and its external assets together while Brand Manager is stopped.")
		return
	}
	log.Printf("Brand library backup: %v", err)
	httpx.WriteError(w, 500, "backup_failed", "Could not create and verify the backup. Check the library, available space and backup logs.")
}

func backups(w http.ResponseWriter, r *http.Request) {
	storageMu.Lock()
	defer storageMu.Unlock()
	if interrupted(w, r) {
		return
	}
	m, err := current()
	if err != nil {
		httpx.WriteError(w, 500, "storage_error", "Library storage unavailable.")
		return
	}
	if r.Method == http.MethodPost {
		if err = m.backup("manual"); err != nil {
			backupError(w, err)
			return
		}
	}
	list, err := m.list()
	if err != nil {
		message := "Cannot list saved backups."
		if r.Method == http.MethodPost {
			message = "Backup saved. Refresh the list before creating another copy."
		}
		httpx.WriteError(w, 500, "backup_list_unavailable", message)
		return
	}
	result := map[string]any{"copies": list, "path": m.folder(), "error": backupFailure}
	// A damaged restart request must not hide recovery copies.
	plan, err := m.pending()
	if plan != nil && plan.Destination == m.root {
		result["pendingError"] = "The requested library is active, but its restart record remains. Check the control folder permissions."
		plan = nil
	}
	result["pending"] = plan
	if err != nil {
		log.Printf("Brand library request: %v", err)
		result["pendingError"] = "Cannot read the pending library change. Preserve the control folder and inspect the startup log before restarting."
	}
	send(w, result)
}

func changes(w http.ResponseWriter, r *http.Request) {
	m, err := current()
	if err != nil {
		httpx.WriteError(w, 500, "storage_error", "Library storage unavailable.")
		return
	}
	if r.Method == http.MethodDelete {
		storageMu.Lock()
		defer storageMu.Unlock()
		if !interrupted(w, r) {
			m.cancelChange(w, r.Header.Get("If-Match"))
		}
		return
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media == "application/zip" {
		m.upload(w, r)
		return
	}
	var input struct {
		Kind, Destination, Backup string
		Confirmed                 bool
	}
	if !decode(w, r, &input) {
		return
	}
	if !input.Confirmed {
		httpx.WriteError(w, 400, "confirmation_required", "Confirm the library change first.")
		return
	}
	var file string
	switch input.Kind {
	case "restore":
		if !backupName.MatchString(input.Backup) || input.Destination != "" {
			httpx.WriteError(w, 400, "invalid_backup", "Select one saved backup to restore.")
			return
		}
		file = filepath.Join(m.folder(), input.Backup)
		info, err := os.Lstat(file)
		if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
			httpx.WriteError(w, 404, "backup_not_found", "That backup is unavailable. Refresh the list and choose another copy.")
			return
		}
		if err != nil {
			httpx.WriteError(w, 500, "storage_error", "Cannot inspect the saved backup.")
			return
		}
	case "move":
		if input.Backup != "" || input.Destination == "" {
			httpx.WriteError(w, 400, "invalid_destination", "Choose a new folder for the library.")
			return
		}
	default:
		httpx.WriteError(w, 400, "invalid_operation", "Choose a move or restore.")
		return
	}
	m.submit(w, r, input.Kind, input.Destination, file)
}

func (m maintenance) cancelChange(w http.ResponseWriter, match string) {
	p, err := m.pending()
	if err != nil {
		httpx.WriteError(w, 500, "pending_unreadable", "Cannot read the pending change. Preserve the control folder before recovery.")
		return
	}
	if p == nil || p.Destination == m.root {
		httpx.WriteError(w, 409, "no_pending_change", "No pending library change. Refresh the list.")
		return
	}
	if match != "" && match != "\""+p.ID+"\"" {
		httpx.WriteError(w, 412, "change_conflict", "The pending library change has been replaced. Refresh before cancelling.")
		return
	}
	if err = os.Remove(m.requestFile()); err != nil {
		httpx.WriteError(w, 500, "storage_error", "Could not cancel the change. Check the control folder before restarting.")
		return
	}
	if err = os.RemoveAll(m.staging(p)); err != nil {
		log.Printf("Clean up cancelled library change %s: %v", p.ID, err)
		httpx.WriteError(w, 500, "cleanup_incomplete", "Change cancelled. Some staging files remain. See the server log.")
		return
	}
	send(w, map[string]bool{"cancelled": true})
}

func (m maintenance) upload(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Confirm-Restore") != "true" {
		httpx.WriteError(w, 400, "confirmation_required", "Confirm restore first.")
		return
	}
	if r.ContentLength > uploadLimit {
		httpx.WriteError(w, 413, "payload_too_large", "Choose a ZIP no larger than 2 GB.")
		return
	}
	if err := os.MkdirAll(m.control(), 0700); err != nil {
		httpx.WriteError(w, 500, "storage_error", "Storage unavailable.")
		return
	}
	tmp, err := os.CreateTemp(m.control(), ".upload-")
	if err != nil {
		httpx.WriteError(w, 500, "storage_error", "Staging unavailable.")
		return
	}
	file := tmp.Name()
	defer os.Remove(file)
	n, err := io.Copy(tmp, http.MaxBytesReader(w, r.Body, uploadLimit))
	closeErr := tmp.Close()
	var overflow *http.MaxBytesError
	var disk *os.PathError
	switch {
	case errors.As(err, &overflow):
		httpx.WriteError(w, 413, "payload_too_large", "Choose a ZIP no larger than 2 GB.")
	case closeErr != nil || errors.As(err, &disk):
		httpx.WriteError(w, 500, "storage_error", "Cannot stage the archive. Check available space and permissions.")
	case err != nil || (r.ContentLength >= 0 && n != r.ContentLength):
		httpx.WriteError(w, 400, "upload_interrupted", "The upload was interrupted. Send the complete ZIP again.")
	default:
		m.submit(w, r, "restore", "", file)
	}
}

// Read the request before serializing storage operations. A stalled upload
// cannot block a status read or hold the scheduler's lock.
func (m maintenance) submit(w http.ResponseWriter, r *http.Request, kind, destination, file string) {
	storageMu.Lock()
	defer storageMu.Unlock()
	if interrupted(w, r) {
		return
	}
	p, err := m.queue(r.Context(), kind, destination, file)
	var invalid invalidDestination
	switch {
	case err == nil:
		send(w, p)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		httpx.WriteError(w, 408, "request_interrupted", "No change was scheduled. Review the library before retrying.")
	case errors.Is(err, errPending):
		httpx.WriteError(w, 409, "change_pending", "Cancel the existing change before scheduling another.")
	case errors.Is(err, errExternal):
		httpx.WriteError(w, 409, "external_assets", "Migrate the separately configured assets before changing library storage.")
	case errors.Is(err, errInvalidArchive):
		log.Printf("Invalid library archive: %v", err)
		httpx.WriteError(w, 422, "invalid_archive", "The ZIP does not contain a complete Brand Manager library. Choose another verified copy.")
	case errors.As(err, &invalid):
		httpx.WriteError(w, 422, "invalid_destination", invalid.Error())
	default:
		log.Printf("Schedule library change: %v", err)
		httpx.WriteError(w, 500, "storage_error", "Cannot schedule this change. Check library storage and the pending request.")
	}
}

func interrupted(w http.ResponseWriter, r *http.Request) bool {
	if r.Context().Err() == nil {
		return false
	}
	httpx.WriteError(w, 408, "request_interrupted", "The storage request was interrupted before it started.")
	return true
}
