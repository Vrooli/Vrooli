package main

import (
	"context"
	"net/http"
	"time"
)

const workspaceFrameStreamMediaType = "application/octet-stream"

func serveWorkspaceFrameStream(w http.ResponseWriter, request *http.Request, providerClient *http.Client, expires time.Time) {
	deadline := time.Now().Add(10 * time.Minute)
	if !expires.IsZero() && expires.Before(deadline) {
		deadline = expires
	}
	ctx, cancel := context.WithDeadline(request.Context(), deadline)
	defer cancel()
	client := *providerClient
	client.Timeout = 0
	response, err := client.Do(request.WithContext(ctx))
	if err != nil {
		http.Error(w, "Live frame stream unavailable", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != workspaceFrameStreamMediaType {
		http.Error(w, "Live frame stream unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", workspaceFrameStreamMediaType)
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	buffer := make([]byte, 32<<10)
	for {
		n, err := response.Body.Read(buffer)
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
			return
		}
	}
}
