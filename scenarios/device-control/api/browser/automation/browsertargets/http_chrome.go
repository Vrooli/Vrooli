package browsertargets

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/http"
	"path"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
)

// chromeTargetMiddleware routes the owner's own shared Chrome tab through the
// same browser target contract as every other browser, so Web Console's pane is
// the single place the owner watches and controls it. Targets that are not an
// owner Chrome share fall through to the managed browser service unchanged.
func chromeTargetMiddleware(chrome ChromeSharing) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if chrome == nil {
				next.ServeHTTP(w, req)
				return
			}
			owner := req.Header.Get(OwnerHeader)
			id := chi.URLParam(req, "id")
			if _, owned := chrome.State(owner, id); !owned {
				next.ServeHTTP(w, req)
				return
			}
			action := path.Base(req.URL.Path)
			switch {
			case req.Method == http.MethodGet && action == "state":
				target, _ := chrome.State(owner, id)
				writeResult(w, http.StatusOK, target, nil)
			case req.Method == http.MethodPost && action == "open":
				// The tab is already shared; opening only re-confirms its state.
				target, _ := chrome.State(owner, id)
				writeResult(w, http.StatusOK, target, nil)
			case req.Method == http.MethodGet && action == "frame":
				chromeFrame(w, req, chrome, owner, id)
			case req.Method == http.MethodGet && action == "frame-stream":
				chromeFrameStream(w, req, chrome, owner, id)
			case req.Method == http.MethodPost && action == "claim":
				target, err := chrome.Claim(owner, id, req.Header.Get(LeaseHeader))
				writeResult(w, http.StatusOK, target, err)
			case req.Method == http.MethodPost && action == "release":
				if err := chrome.Release(owner, id, req.Header.Get(LeaseHeader)); err != nil {
					writeError(w, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			case req.Method == http.MethodPost && action == "input":
				var event InputEvent
				if err := decodeBody(w, req, &event, 8<<10); err != nil || event.RecordingHint {
					writeError(w, ErrInvalid)
					return
				}
				if err := chrome.Input(req.Context(), owner, id, req.Header.Get(LeaseHeader), event); err != nil {
					writeError(w, err)
					return
				}
				writeResult(w, http.StatusOK, map[string]string{"status": "ok"}, nil)
			case req.Method == http.MethodGet && action == "navigation-history":
				history, err := chrome.NavigationHistory(req.Context(), owner, id, req.Header.Get(LeaseHeader))
				writeResult(w, http.StatusOK, history, err)
			case req.Method == http.MethodPost && action == "navigate":
				var body NavigationRequest
				if err := decodeBody(w, req, &body, 8<<10); err != nil || !body.valid() {
					writeError(w, ErrInvalid)
					return
				}
				address, err := chrome.Navigate(req.Context(), owner, id, req.Header.Get(LeaseHeader), body)
				writeResult(w, http.StatusOK, map[string]string{"url": address}, err)
			default:
				next.ServeHTTP(w, req)
			}
		})
	}
}

// chromeFrame serves one conditional JPEG. The tag is derived from the pixels,
// not the document revision, so a page that loads more content without
// navigating still produces a new ETag and is never mistaken for unchanged.
func chromeFrame(w http.ResponseWriter, req *http.Request, chrome ChromeSharing, owner, id string) {
	frame, err := chrome.Frame(req.Context(), owner, id)
	if err != nil {
		writeError(w, err)
		return
	}
	tag := `"` + chromeFrameTag(frame.JPEG) + `"`
	w.Header().Set("ETag", tag)
	if req.Header.Get("If-None-Match") == tag {
		// A conditional read still carries the tag so the gateway can confirm
		// the frame is unchanged instead of treating 304 as a provider error.
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Browser-Frame-Width", strconv.Itoa(frame.Width))
	w.Header().Set("X-Browser-Frame-Height", strconv.Itoa(frame.Height))
	_, _ = w.Write(frame.JPEG)
}

func chromeFrameTag(jpeg []byte) string {
	sum := sha256.Sum256(jpeg)
	return hex.EncodeToString(sum[:16])
}

const (
	// The owner's shared tab streams on the same octet-stream contract managed
	// browsers use, so Web Console keeps one live path for every target.
	chromeStreamCadence   = 220 * time.Millisecond
	chromeStreamHeartbeat = 4 * time.Second
	// A navigation briefly fails previews while the new document commits. Keep
	// the stream (and the viewer's deadline) alive through that gap instead of
	// dropping the connection and forcing a slow reconnect.
	chromeStreamStall = 15 * time.Second
)

// chromeFrameStream presents the owner's shared tab on the managed frame stream:
// a 12-byte big-endian (length, width, height) header followed by one JPEG.
// An empty (zero-length) record is a heartbeat. Every rendered change is sent,
// so progressive loads and in-page updates are visible even though the document
// (and its revision) has not changed; only content-identical frames collapse to
// a heartbeat. A transient capture gap is retried behind heartbeats and only a
// sustained stall ends the stream, so Web Console reconnects only when the tab
// is truly gone.
func chromeFrameStream(w http.ResponseWriter, req *http.Request, chrome ChromeSharing, owner, id string) {
	ctx := req.Context()
	controller := http.NewResponseController(w)

	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")

	// One identity for a frame everywhere: the same content hash that stamps the
	// /frame ETag is compared here, so "unchanged" means the same bytes and a
	// changed page (even inside one document) always streams a fresh record.
	var last string
	beaten := time.Now()
	framed := time.Now()
	for {
		if ctx.Err() != nil {
			return
		}
		started := time.Now()
		frame, err := chrome.Frame(ctx, owner, id)
		valid := err == nil && len(frame.JPEG) > 0 && frame.Width > 0 && frame.Height > 0
		switch {
		case errors.Is(err, ErrPrivateContent), errors.Is(err, ErrOffline), errors.Is(err, ErrNotFound):
			// Never keep a viewer showing the old page behind heartbeats.
			// Once streaming, EOF sends the viewer back to a fresh status check.
			if last == "" {
				writeError(w, err)
			}
			return
		case valid:
			if last == "" {
				w.Header().Set("Content-Type", "application/octet-stream")
			}
			framed = started
			tag := chromeFrameTag(frame.JPEG)
			if tag == last {
				break
			}
			last = tag
			record := make([]byte, 12, 12+len(frame.JPEG))
			binary.BigEndian.PutUint32(record[0:4], uint32(len(frame.JPEG)))
			binary.BigEndian.PutUint32(record[4:8], uint32(frame.Width))
			binary.BigEndian.PutUint32(record[8:12], uint32(frame.Height))
			record = append(record, frame.JPEG...)
			if writeChromeStream(w, controller, record) != nil {
				return
			}
			beaten = time.Now()
		case time.Since(framed) >= chromeStreamStall:
			if last == "" {
				writeError(w, ErrUnavailable)
			}
			return
		}
		// Keep the viewer's deadline alive during a quiet page or a transient
		// capture gap.
		if last != "" && time.Since(beaten) >= chromeStreamHeartbeat {
			if writeChromeStream(w, controller, make([]byte, 12)) != nil {
				return
			}
			beaten = time.Now()
		}
		if wait := chromeStreamCadence - time.Since(started); wait > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
	}
}

func writeChromeStream(w http.ResponseWriter, controller *http.ResponseController, record []byte) error {
	// Not every ResponseWriter supports deadlines; a stream that does not need
	// them must still work.
	_ = controller.SetWriteDeadline(time.Now().Add(5 * time.Second))
	defer controller.SetWriteDeadline(time.Time{})
	if _, err := w.Write(record); err != nil {
		return err
	}
	return controller.Flush()
}
