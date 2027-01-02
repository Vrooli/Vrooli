package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/vrooli/api-core/surfaceactivity"
)

const workspaceActivityMediaType = "application/x-ndjson"

func workspaceStreamType(action string) string {
	switch action {
	case "frame-stream":
		return "application/octet-stream"
	case "activity":
		return workspaceActivityMediaType
	default:
		return ""
	}
}

// Stream from the private, owner-bound provider until either the viewer
// expires or the provider closes this turn. No cookies or grants cross over.
func serveWorkspaceStream(w http.ResponseWriter, request *http.Request, providerClient *http.Client, expires time.Time, operation, mediaType string) {
	deadline := time.Now().Add(10 * time.Minute)
	if !expires.IsZero() && expires.Before(deadline) {
		deadline = expires
	}
	ctx, cancel := context.WithDeadline(request.Context(), deadline)
	defer cancel()
	client := *providerClient
	client.Timeout = 0
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request.WithContext(ctx))
	if err != nil {
		writeTargetProxyError(w, request, operation, "target_provider_failed", "Live stream unavailable")
		return
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != mediaType {
		code, message := targetProviderError(response.StatusCode)
		if response.StatusCode == http.StatusOK {
			code, message = "dependency_unavailable", "Live stream unavailable"
		}
		writeTargetProxyError(w, request, operation, code, message)
		return
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	var source io.Reader = response.Body
	if mediaType == workspaceActivityMediaType {
		source = activityReader{bufio.NewReaderSize(source, 514)}
	}
	buffer := make([]byte, 32<<10)
	for {
		n, err := source.Read(buffer)
		if n > 0 {
			if ctx.Err() != nil {
				return
			}
			writeDeadline := time.Now().Add(5 * time.Second)
			if deadline.Before(writeDeadline) {
				writeDeadline = deadline
			}
			_ = controller.SetWriteDeadline(writeDeadline)
			if _, writeErr := w.Write(buffer[:n]); writeErr != nil {
				return
			}
			if flushErr := controller.Flush(); flushErr != nil {
				return
			}
			_ = controller.SetWriteDeadline(time.Time{})
		}
		if err != nil {
			if err != io.EOF && ctx.Err() == nil {
				logRequestCatalogFailure(request, operation, "target_provider_failed", http.StatusOK, false, err)
			}
			return
		}
	}
}

// An event always fits a single bounded line. Re-encode the validated
// value so that private peer fields never reach a browser, even on errors.
type activityReader struct {
	input *bufio.Reader
}

func (r activityReader) Read(out []byte) (int, error) {
	line, err := r.input.ReadSlice('\n')
	if err != nil {
		return 0, err
	}
	if len(line) != 1 {
		event, ok := surfaceactivity.Decode(line[:len(line)-1])
		if !ok {
			return 0, io.ErrUnexpectedEOF
		}
		line, err = json.Marshal(event)
		if err != nil {
			return 0, err
		}
		line = append(line, '\n')
	}
	if len(out) < len(line) {
		return 0, io.ErrShortBuffer
	}
	return copy(out, line), nil
}
