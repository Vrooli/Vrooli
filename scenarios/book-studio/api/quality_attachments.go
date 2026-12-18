package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vrooli/api-core/storage"
)

// Feedback attachments (docs/reference/feedback-api.md). The quality worker owns
// storage, media-type sniffing and the inline/download policy from
// config/quality.json; this layer bounds the upload, hands the bytes over, and
// serves the stored file with hardened headers.

// maxAttachmentBytes is the transport bound; the worker enforces the configured limit too.
const maxAttachmentBytes = 25 << 20

const maxAttachmentNameRunes = 200

// Exit statuses of `python -m book_studio.quality` (EXIT_* in quality.py).
const (
	qualityExitInvalid  = 2
	qualityExitNotFound = 3
	qualityExitConflict = 4
)

var attachmentID = findingID

// qualityWorkerError carries the worker's exit status and its one-line reason.
type qualityWorkerError struct {
	Code    int
	Message string
}

func (e *qualityWorkerError) Error() string {
	return fmt.Sprintf("quality worker exited %d: %s", e.Code, e.Message)
}

// qualityWorkerFailure converts a failed worker command into a qualityWorkerError.
func qualityWorkerFailure(err error) error {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	message := strings.TrimSpace(string(exit.Stderr))
	if index := strings.LastIndex(message, "\n"); index >= 0 {
		message = message[index+1:]
	}
	message = strings.TrimPrefix(message, "quality failed: ")
	if utf8.RuneCountInString(message) > 300 {
		message = string([]rune(message)[:300])
	}
	return &qualityWorkerError{Code: exit.ExitCode(), Message: message}
}

// writeQualityFailure maps worker exit statuses to HTTP and appends the worker's reason.
func writeQualityFailure(w http.ResponseWriter, err error, status int, message string) {
	var failure *qualityWorkerError
	if errors.As(err, &failure) {
		switch failure.Code {
		case qualityExitNotFound:
			status = http.StatusNotFound
		case qualityExitConflict:
			status = http.StatusConflict
		}
		if failure.Message != "" {
			message += ": " + failure.Message
		}
	}
	http.Error(w, message, status)
}

// sanitizeAttachmentName keeps the base name only, drops control and format
// characters, and caps the length while keeping a short extension.
func sanitizeAttachmentName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if index := strings.LastIndex(name, "/"); index >= 0 {
		name = name[index+1:]
	}
	var builder strings.Builder
	for _, r := range name {
		if r == utf8.RuneError || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co, unicode.Cs) {
			continue
		}
		builder.WriteRune(r)
	}
	name = strings.Trim(strings.Join(strings.Fields(builder.String()), " "), " .")
	if runes := []rune(name); len(runes) > maxAttachmentNameRunes {
		ext := filepath.Ext(name)
		extRunes := utf8.RuneCountInString(ext)
		if ext != "" && extRunes <= 17 && extRunes < len(runes) {
			stem := []rune(strings.TrimSuffix(name, ext))
			name = strings.TrimRight(string(stem[:maxAttachmentNameRunes-extRunes]), " ") + ext
		} else {
			name = string(runes[:maxAttachmentNameRunes])
		}
	}
	if name == "" {
		return "attachment"
	}
	return name
}

type spooledAttachment struct {
	// dir is the private temporary directory that holds the spooled bytes.
	dir       string
	file      *os.File
	name      string
	mediaType string
	sha256    string
	size      int64
}

func (upload *spooledAttachment) discard() {
	if upload == nil {
		return
	}
	if upload.file != nil {
		_ = upload.file.Close()
	}
	if upload.dir != "" {
		_ = storage.RemoveTree(upload.dir)
	}
}

// spoolAttachment copies the single `file` part into a private temporary
// directory so a truncated or oversized upload never reaches the ledger.
func spoolAttachment(reader *multipart.Reader) (*spooledAttachment, int, string) {
	var upload *spooledAttachment
	fail := func(status int, message string) (*spooledAttachment, int, string) {
		upload.discard()
		return nil, status, message
	}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return fail(http.StatusRequestEntityTooLarge, "Attachments are limited to 25 MB")
			}
			return fail(http.StatusBadRequest, "Malformed multipart body")
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}
		if upload != nil {
			return fail(http.StatusBadRequest, "Send exactly one file part")
		}
		dir, err := storage.CreateTempDir(os.TempDir(), "book-studio-attachment-")
		if err != nil {
			return fail(http.StatusInternalServerError, "Could not receive attachment")
		}
		upload = &spooledAttachment{dir: dir, name: sanitizeAttachmentName(part.FileName()),
			mediaType: part.Header.Get("Content-Type")}
		hash := sha256.New()
		spooled := filepath.Join(dir, "upload")
		upload.size, err = storage.WriteReaderAtomic(spooled, io.TeeReader(io.LimitReader(part, maxAttachmentBytes+1), hash), 0o600)
		var tooLarge *http.MaxBytesError
		if upload.size > maxAttachmentBytes || errors.As(err, &tooLarge) {
			return fail(http.StatusRequestEntityTooLarge, "Attachments are limited to 25 MB")
		}
		if err != nil {
			return fail(http.StatusBadRequest, "Malformed multipart body")
		}
		upload.sha256 = hex.EncodeToString(hash.Sum(nil))
		if upload.file, err = os.Open(spooled); err != nil {
			return fail(http.StatusInternalServerError, "Could not receive attachment")
		}
	}
	if upload == nil {
		return fail(http.StatusBadRequest, "Expected a multipart file part named file")
	}
	if upload.size == 0 {
		return fail(http.StatusBadRequest, "Attachment is empty")
	}
	return upload, 0, ""
}

// scriptCapableMedia never renders inline, whatever the stored policy says.
func scriptCapableMedia(media string) bool {
	for _, marker := range []string{"html", "xml", "svg", "javascript", "ecmascript"} {
		if strings.Contains(media, marker) {
			return true
		}
	}
	return false
}

// openAttachmentContent opens the worker-reported content path only when it
// resolves to a regular file directly inside <quality dir>/attachments/<id>/.
func openAttachmentContent(dir, id, path string) (*os.File, os.FileInfo, bool) {
	if dir == "" || path == "" || !filepath.IsAbs(path) {
		return nil, nil, false
	}
	base, err := filepath.EvalSymlinks(filepath.Join(dir, "attachments", id))
	if err != nil {
		return nil, nil, false
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil || filepath.Dir(target) != base {
		return nil, nil, false
	}
	info, err := os.Lstat(target)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil, false
	}
	file, err := os.Open(target)
	if err != nil {
		return nil, nil, false
	}
	return file, info, true
}

func registerQualityAttachmentRoutes(mux *http.ServeMux, quality *qualitySupport) {
	mux.HandleFunc("POST /api/quality/attachments", func(w http.ResponseWriter, r *http.Request) {
		if quality == nil {
			http.Error(w, "Quality ledger unavailable", http.StatusServiceUnavailable)
			return
		}
		query := r.URL.Query()
		edition := query.Get("edition")
		if len(query) != 1 || !editionID.MatchString(edition) {
			http.Error(w, "Expected ?edition=<edition id>", http.StatusBadRequest)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "multipart/form-data" {
			http.Error(w, "Expected multipart/form-data", http.StatusUnsupportedMediaType)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxAttachmentBytes+1<<20)
		reader, err := r.MultipartReader()
		if err != nil {
			http.Error(w, "Malformed multipart body", http.StatusBadRequest)
			return
		}
		upload, status, message := spoolAttachment(reader)
		if upload == nil {
			http.Error(w, message, status)
			return
		}
		defer upload.discard()
		data, err := quality.worker(r.Context(), upload.file, "attach", "--edition", edition,
			"--name="+upload.name, "--media-type="+upload.mediaType, "--sha256", upload.sha256, "--actor", localActor)
		log.Printf("book-studio.quality.attachment.create source=%q actor=%q edition=%s size=%d success=%t",
			localActor, localActor, edition, upload.size, err == nil && json.Valid(data))
		if err != nil || !json.Valid(data) {
			writeQualityFailure(w, err, http.StatusUnprocessableEntity, "Could not store attachment")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /api/quality/attachments/{attachment}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("attachment")
		if !attachmentID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		if quality == nil {
			http.Error(w, "Quality ledger unavailable", http.StatusServiceUnavailable)
			return
		}
		data, err := quality.worker(r.Context(), nil, "attachment", id)
		var meta struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			MediaType   string `json:"media_type"`
			Path        string `json:"path"`
			Disposition string `json:"disposition"`
		}
		if err != nil || json.Unmarshal(data, &meta) != nil || meta.ID != id {
			http.NotFound(w, r)
			return
		}
		file, info, ok := openAttachmentContent(quality.dir, id, meta.Path)
		if !ok {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		media, _, err := mime.ParseMediaType(meta.MediaType)
		if err != nil {
			media = "application/octet-stream"
		}
		contentType := media
		if strings.HasPrefix(media, "text/") {
			contentType = mime.FormatMediaType(media, map[string]string{"charset": "utf-8"})
		}
		disposition := "attachment"
		if meta.Disposition == "inline" && !scriptCapableMedia(media) {
			disposition = "inline"
		}
		header := mime.FormatMediaType(disposition, map[string]string{"filename": sanitizeAttachmentName(meta.Name)})
		if header == "" {
			header = disposition
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", header)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		http.ServeContent(w, r, "", info.ModTime(), file)
	})
	mux.HandleFunc("DELETE /api/quality/attachments/{attachment}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("attachment")
		if !attachmentID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		if quality == nil {
			http.Error(w, "Quality ledger unavailable", http.StatusServiceUnavailable)
			return
		}
		data, err := quality.worker(r.Context(), nil, "detach", id)
		log.Printf("book-studio.quality.attachment.delete source=%q actor=%q attachment=%s success=%t",
			localActor, localActor, id, err == nil && json.Valid(data))
		if err != nil || !json.Valid(data) {
			writeQualityFailure(w, err, http.StatusUnprocessableEntity, "Could not delete attachment")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	})
}
