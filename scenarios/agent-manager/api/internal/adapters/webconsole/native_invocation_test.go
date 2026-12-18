package webconsole

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	testInvocationSession = "6f2c8e8e-5d0b-4b8a-9f62-6d0e8f1d2a11"
	testInvocationBinding = `"session_id":"` + testInvocationSession + `","owner_subject":"owner","thread_id":"thread","generation":"generation"`
	testInvocationProcess = `"pid":42,"uid":0,"start":"123","boot":"6f2c8e8e-5d0b-4b8a-9f62-6d0e8f1d2a12","cgroup":"0::/fixture.scope"`
	testInvocationIdle    = `{` + testInvocationBinding + `}`
	testInvocationActive  = `{` + testInvocationBinding + `,"turn_id":"turn","process":{` + testInvocationProcess + `}}`
)

func TestNativeInvocationReaderUsesPrivateServiceAndExactProof(t *testing.T) {
	for _, tc := range []struct {
		name   string
		body   string
		active bool
	}{
		{"idle owner", testInvocationIdle, false},
		{"active owner", testInvocationActive, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/candidate/api/v1/internal/workspace/sessions/"+testInvocationSession+"/invocation" ||
					r.Method != http.MethodGet || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer service-token" ||
					r.Header.Get("Cookie") != "" || r.Header.Get("X-Agent-Identity-Token") != "" {
					t.Error("request did not use the private, owner-resolved service path")
				}
				w.Header().Set(nativeInvocationProtocolHeader, "1")
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			t.Setenv("WEB_CONSOLE_URL", server.URL+"/candidate")
			reader := newTestInvocationReader()
			// The initial observation supplies the generation. Later calls pin it.
			expected := NativeInvocationBinding{SessionID: testInvocationSession, Owner: "owner", ThreadID: "thread"}
			got, err := reader.ReadNativeInvocation(context.Background(), expected)
			expected.Generation = "generation"
			if err != nil || got.NativeInvocationBinding != expected {
				t.Fatalf("proof = %+v, error = %v", got, err)
			}
			if tc.active {
				if got.TurnID != "turn" || got.Process == nil || got.Process.PID != 42 || got.Process.UID != 0 || got.Process.Cgroup != "0::/fixture.scope" {
					t.Fatalf("active proof = %+v, process = %+v", got, got.Process)
				}
			} else if got.TurnID != "" || got.Process != nil {
				t.Fatalf("idle proof advertised process authority: %+v", got)
			}
		})
	}
}

func TestNativeInvocationReaderDistinguishesEndFromUncertainProof(t *testing.T) {
	for _, tc := range []struct {
		name   string
		body   string
		status int
		marker bool
		ended  bool
	}{
		{"owner-confirmed missing", "", http.StatusNotFound, true, true},
		{"owner-confirmed replacement", "", http.StatusConflict, true, true},
		{"valid replacement generation", strings.Replace(testInvocationActive, `"generation":"generation"`, `"generation":"next"`, 1), http.StatusOK, true, true},
		{"valid replacement thread and generation", strings.NewReplacer(`"generation":"generation"`, `"generation":"next"`, `"thread_id":"thread"`, `"thread_id":"next-thread"`).Replace(testInvocationIdle), http.StatusOK, true, true},
		{"route not present", "", http.StatusNotFound, false, false},
		{"generic conflict", "", http.StatusConflict, false, false},
		{"authentication refused", "", http.StatusForbidden, false, false},
		{"provider unavailable", "", http.StatusServiceUnavailable, true, false},
		{"unmarked proof", testInvocationActive, http.StatusOK, false, false},
		{"wrong session", strings.Replace(testInvocationActive, testInvocationSession, "another-session", 1), http.StatusOK, true, false},
		{"wrong owner", strings.Replace(testInvocationActive, `"owner_subject":"owner"`, `"owner_subject":"other"`, 1), http.StatusOK, true, false},
		{"wrong thread", strings.Replace(testInvocationActive, `"thread_id":"thread"`, `"thread_id":"other"`, 1), http.StatusOK, true, false},
		{"no generation", strings.Replace(testInvocationActive, `"generation":"generation"`, `"generation":""`, 1), http.StatusOK, true, false},
		{"active without process", `{` + testInvocationBinding + `,"turn_id":"turn"}`, http.StatusOK, true, false},
		{"invalid null turn", `{` + testInvocationBinding + `,"turn_id":null}`, http.StatusOK, true, false},
		{"idle with process", `{` + testInvocationBinding + `,"process":{` + testInvocationProcess + `}}`, http.StatusOK, true, false},
		{"missing uid", strings.Replace(testInvocationActive, `"uid":0,`, "", 1), http.StatusOK, true, false},
		{"invalid start", strings.Replace(testInvocationActive, `"start":"123"`, `"start":"unknown"`, 1), http.StatusOK, true, false},
		{"malformed JSON", testInvocationActive + `{}`, http.StatusOK, true, false},
		{"oversize JSON", testInvocationActive + strings.Repeat(" ", maxNativeInvocationReply), http.StatusOK, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.marker {
					w.Header().Set(nativeInvocationProtocolHeader, "1")
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			t.Setenv("WEB_CONSOLE_URL", server.URL)
			expected := NativeInvocationBinding{SessionID: testInvocationSession, Owner: "owner", ThreadID: "thread", Generation: "generation"}
			got, err := newTestInvocationReader().ReadNativeInvocation(context.Background(), expected)
			if err == nil || errors.Is(err, ErrNativeInvocationEnded) != tc.ended || got != (NativeInvocation{}) {
				t.Fatalf("proof = %+v, err = %v, want ended = %v", got, err, tc.ended)
			}
		})
	}
}

func TestNativeInvocationReaderDoesNotFollowRedirect(t *testing.T) {
	destination := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("redirected invocation request reached another origin")
	}))
	defer destination.Close()
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer owner.Close()
	t.Setenv("WEB_CONSOLE_URL", owner.URL)
	expected := NativeInvocationBinding{SessionID: testInvocationSession, Owner: "owner", ThreadID: "thread", Generation: "generation"}
	_, err := newTestInvocationReader().ReadNativeInvocation(context.Background(), expected)
	if err == nil || errors.Is(err, ErrNativeInvocationEnded) {
		t.Fatalf("redirect returned %v, want unavailable", err)
	}
}

func newTestInvocationReader() NativeInvocationReader {
	return NewNativeInvocationReader(NewServiceTokens(credential("service-credential"),
		exchanging(func(string) (string, time.Time, error) {
			return "service-token", time.Now().Add(time.Hour), nil
		})))
}
