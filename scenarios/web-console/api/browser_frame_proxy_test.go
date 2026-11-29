package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
)

func TestBrowserFrameProxyRelaysOnlyBoundedConditionalReceipts(t *testing.T) {
	const frameTag = `"0189bd10972299c37e1a104a42a44ece"`
	path := browserTargetsPath + "/" + uuid.NewString() + "/frame"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", frameTag)
		w.Header().Set("Set-Cookie", "provider=private")
		switch r.Header.Get("If-None-Match") {
		case frameTag:
			w.WriteHeader(http.StatusNotModified)
		case "":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("X-Browser-Frame-Width", "1280")
			w.Header().Set("X-Browser-Frame-Height", "720")
			_, _ = w.Write([]byte{0xff, 0xd8, 0xff, 0xd9})
		default:
			t.Error("unbounded conditional header reached the provider")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer provider.Close()
	p := &browserTargetsProxy{
		resolve: func(context.Context) (string, error) { return provider.URL, nil },
		client:  provider.Client(),
	}
	router := mux.NewRouter()
	p.mount(router)
	for _, check := range []struct {
		tag  string
		code int
		size int
	}{
		{"", http.StatusOK, 4},
		{"*", http.StatusOK, 4},
		{frameTag, http.StatusNotModified, 0},
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{
			Kind: identity.ActorHuman, Subject: "human-owner", Source: identity.SourcePersonalLocal, Verified: true,
			Scopes: []string{"web-console:read"},
		}))
		req.Header.Set("If-None-Match", check.tag)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != check.code || res.Body.Len() != check.size || res.Header().Get("ETag") != frameTag ||
			res.Header().Get("Cache-Control") != "no-store" || res.Header().Get("Set-Cookie") != "" {
			t.Fatalf("conditional read %q returned status %d, %d bytes, headers %v", check.tag, res.Code, res.Body.Len(), res.Header())
		}
	}
}

func TestBrowserFrameStreamBindsTheOwnerAndCancelsUpstream(t *testing.T) {
	path := browserTargetsPath + "/" + uuid.NewString() + "/frame-stream"
	disconnected := make(chan struct{})
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		wantOwner := fmt.Sprintf("%x", sha256.Sum256([]byte("human-owner")))
		if r.URL.Path != path || r.Header.Get("X-Browser-Target-Owner") != wantOwner ||
			r.Header.Get("Authorization") != "" {
			t.Errorf("provider received unexpected request scope or headers")
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Set-Cookie", "provider=private")
		_, _ = w.Write(make([]byte, 12))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(disconnected)
	}))
	defer provider.Close()
	p := &browserTargetsProxy{
		resolve: func(context.Context) (string, error) { return provider.URL, nil },
		client:  provider.Client(),
	}
	router := mux.NewRouter()
	p.mount(router)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "synthetic-cookie-proof" {
			r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{
				Kind: identity.ActorHuman, Subject: "human-owner", Source: identity.SourcePersonalLocal,
				Verified: true, Scopes: []string{"web-console:read"},
			}))
		}
		router.ServeHTTP(w, r)
	}))
	defer gateway.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gateway.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := gateway.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || calls.Load() != 0 {
		t.Fatalf("unverified caller reached provider: status %d, calls %d", resp.StatusCode, calls.Load())
	}
	req.Header.Set("Authorization", "synthetic-cookie-proof")
	req.Header.Set("X-Browser-Target-Owner", "untrusted-owner")
	resp, err = gateway.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/octet-stream" ||
		resp.Header.Get("Set-Cookie") != "" || resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("unexpected stream response: status %d, headers %v", resp.StatusCode, resp.Header)
	}
	var heartbeat [12]byte
	if _, err := io.ReadFull(resp.Body, heartbeat[:]); err != nil || heartbeat != [12]byte{} {
		t.Fatalf("stream did not flush a complete heartbeat: %v", err)
	}
	cancel()
	select {
	case <-disconnected:
	case <-time.After(time.Second):
		t.Fatal("provider stream kept running after the viewer canceled")
	}
}
