package uiruntime

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	apiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basexec "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const testExecutionID = "2d6ae1c9-36ab-4e02-b6a7-8382f8f7c09d"

type runtimeTestWorkflows struct {
	apiconnect.UnimplementedWorkflowsServiceHandler
	call func(context.Context, *connect.Request[basexec.ExecuteAdhocRequest]) (*connect.Response[basexec.ExecuteAdhocResponse], error)
}

func (s runtimeTestWorkflows) ExecuteAdhocWorkflow(ctx context.Context, req *connect.Request[basexec.ExecuteAdhocRequest]) (*connect.Response[basexec.ExecuteAdhocResponse], error) {
	return s.call(ctx, req)
}

type runtimeTestExecutions struct {
	apiconnect.UnimplementedExecutionsServiceHandler
	wait func(*basapi.WaitForExecutionRequest) (*basexec.Execution, error)
	call func(context.Context, *connect.Request[basapi.GetExecutionTimelineRequest]) (*connect.Response[bastimeline.ExecutionTimeline], error)
}

func (s runtimeTestExecutions) WaitForExecution(_ context.Context, req *connect.Request[basapi.WaitForExecutionRequest]) (*connect.Response[basapi.GetExecutionResponse], error) {
	if s.wait != nil {
		receipt, err := s.wait(req.Msg)
		if err != nil {
			return nil, err
		}
		return connect.NewResponse(&basapi.GetExecutionResponse{Execution: receipt}), nil
	}
	return connect.NewResponse(&basapi.GetExecutionResponse{Execution: &basexec.Execution{ExecutionId: req.Msg.GetExecutionId(), Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED, CompletedAt: timestamppb.Now()}}), nil
}

func (s runtimeTestExecutions) GetExecutionTimeline(ctx context.Context, req *connect.Request[basapi.GetExecutionTimelineRequest]) (*connect.Response[bastimeline.ExecutionTimeline], error) {
	return s.call(ctx, req)
}

func serveRuntimeBrowser(t *testing.T, workflows runtimeTestWorkflows, executions runtimeTestExecutions) *httptest.Server {
	t.Helper()
	workflowPath, workflowHandler := apiconnect.NewWorkflowsServiceHandler(workflows)
	executionPath, executionHandler := apiconnect.NewExecutionsServiceHandler(executions)
	mux := http.NewServeMux()
	mux.Handle(workflowPath, workflowHandler)
	mux.Handle(executionPath, executionHandler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

type failLiveOwner struct{ t *testing.T }

func (f failLiveOwner) Do(*http.Request) (*http.Response, error) {
	f.t.Error("unavailable test attempted a real browser operation")
	return nil, errors.New("unexpected request")
}

func TestRunUsesExplicitTestOnlyLoopbackBrowserWithoutLiveDiscovery(t *testing.T) {
	ctx, err := WithTestBrowserUnavailableEndpoint(context.Background(), testBrowserUnavailableEndpoint)
	if err != nil {
		t.Fatal(err)
	}
	resolveCalls := 0
	runner := &connectRunner{
		resolveBrowser: func(context.Context) (string, error) {
			resolveCalls++
			return "http://localhost:17116", nil
		},
		httpClient: failLiveOwner{t},
	}
	_, runErr := runner.Run(ctx, map[string]any{})
	var unavailable *runtimeUnavailableError
	if !errors.As(runErr, &unavailable) || unavailable.stage != runtimeUnavailableExecute {
		t.Fatalf("loopback:1 should fail at the Device Control execute call, got %v", runErr)
	}
	if resolveCalls != 0 {
		t.Fatalf("test-only override must not consult live Device Control discovery; calls=%d", resolveCalls)
	}
}

func TestTestBrowserUnavailableEndpointRejectsNonLoopbackAddress(t *testing.T) {
	if _, err := WithTestBrowserUnavailableEndpoint(context.Background(), "http://localhost:17116"); err == nil {
		t.Fatal("test-only Device Control override must reject live or arbitrary addresses")
	}
}

func TestConnectRunnerReportsSanitizedFailureStageAndCorrelation(t *testing.T) {
	def := buildHandshakeWorkflow("http://127.0.0.1:5173", nil, nil, 0, 1280, 720)
	tests := []struct {
		name            string
		stage           runtimeUnavailableStage
		workflows       func(*testing.T) runtimeTestWorkflows
		executions      func() runtimeTestExecutions
		wantConnectCode string
		wantExecutionID string
	}{
		{
			name:  "discovery",
			stage: runtimeUnavailableDiscovery,
		},
		{
			name:  "execute",
			stage: runtimeUnavailableExecute,
			workflows: func(t *testing.T) runtimeTestWorkflows {
				return runtimeTestWorkflows{call: func(_ context.Context, req *connect.Request[basexec.ExecuteAdhocRequest]) (*connect.Response[basexec.ExecuteAdhocResponse], error) {
					if !strings.Contains(req.Msg.GetMetadata().GetDescription(), "correlation=") {
						t.Error("Device Control request metadata did not carry the safe correlation id")
					}
					return nil, connect.NewError(connect.CodePermissionDenied, errors.New("https://private.example/path?secret=do-not-export"))
				}}
			},
			executions:      func() runtimeTestExecutions { return runtimeTestExecutions{} },
			wantConnectCode: "permission_denied",
		},
		{
			name:  "missing execution id",
			stage: runtimeUnavailableNoID,
			workflows: func(*testing.T) runtimeTestWorkflows {
				return runtimeTestWorkflows{call: func(context.Context, *connect.Request[basexec.ExecuteAdhocRequest]) (*connect.Response[basexec.ExecuteAdhocResponse], error) {
					return connect.NewResponse(&basexec.ExecuteAdhocResponse{}), nil
				}}
			},
			executions:      func() runtimeTestExecutions { return runtimeTestExecutions{} },
			wantConnectCode: "",
		},
		{
			name:  "timeline",
			stage: runtimeUnavailableTimeline,
			workflows: func(*testing.T) runtimeTestWorkflows {
				return runtimeTestWorkflows{call: func(context.Context, *connect.Request[basexec.ExecuteAdhocRequest]) (*connect.Response[basexec.ExecuteAdhocResponse], error) {
					return connect.NewResponse(&basexec.ExecuteAdhocResponse{ExecutionId: testExecutionID}), nil
				}}
			},
			executions: func() runtimeTestExecutions {
				return runtimeTestExecutions{call: func(_ context.Context, req *connect.Request[basapi.GetExecutionTimelineRequest]) (*connect.Response[bastimeline.ExecutionTimeline], error) {
					if req.Msg.GetExecutionId() != testExecutionID {
						return nil, fmt.Errorf("unexpected execution id %q", req.Msg.GetExecutionId())
					}
					return nil, connect.NewError(connect.CodeUnavailable, errors.New("credential=do-not-export"))
				}}
			},
			wantConnectCode: "unavailable",
			wantExecutionID: testExecutionID,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var runner *connectRunner
			var requestDescription string
			if tc.name == "discovery" {
				runner = &connectRunner{resolveBrowser: func(context.Context) (string, error) {
					return "", errors.New("http://private.example/?secret=do-not-export")
				}}
			} else {
				workflows := tc.workflows(t)
				if tc.stage == runtimeUnavailableExecute {
					originalCall := workflows.call
					workflows.call = func(ctx context.Context, req *connect.Request[basexec.ExecuteAdhocRequest]) (*connect.Response[basexec.ExecuteAdhocResponse], error) {
						requestDescription = req.Msg.GetMetadata().GetDescription()
						return originalCall(ctx, req)
					}
				}
				server := serveRuntimeBrowser(t, workflows, tc.executions())
				runner = &connectRunner{
					resolveBrowser: func(context.Context) (string, error) { return server.URL, nil },
				}
			}
			_, err := runner.Run(context.Background(), def)
			var unavailable *runtimeUnavailableError
			if !errors.As(err, &unavailable) || unavailable.stage != tc.stage {
				t.Fatalf("failure = %#v, want stage %q", err, tc.stage)
			}
			if unavailable.attemptID == "" || safeExecutionID(unavailable.attemptID) == "" {
				t.Fatalf("invalid correlation id %q", unavailable.attemptID)
			}
			if unavailable.connectCode != tc.wantConnectCode || unavailable.executionID != tc.wantExecutionID {
				t.Fatalf("diagnostic = %+v, want code %q execution %q", unavailable, tc.wantConnectCode, tc.wantExecutionID)
			}
			if tc.stage == runtimeUnavailableExecute && !strings.Contains(requestDescription, "correlation="+unavailable.attemptID) {
				t.Fatalf("Device Control request correlation %q does not match returned diagnostic %q", requestDescription, unavailable.attemptID)
			}
			if strings.Contains(err.Error(), "private.example") || strings.Contains(err.Error(), "secret=") || strings.Contains(err.Error(), "credential=") {
				t.Fatalf("typed error leaked private cause: %q", err.Error())
			}
		})
	}
}

func TestResolveBrowserScreenshotURLRequiresExactOwnerAndExecution(t *testing.T) {
	base := "http://127.0.0.1:19893"
	valid := "/api/v1/browser/screenshots/" + testExecutionID + "/artifacts/screenshots/step.png"
	got, err := resolveBrowserScreenshotURL(base, valid, testExecutionID)
	if err != nil || got != base+valid {
		t.Fatalf("valid owner screenshot = %q, %v", got, err)
	}
	for _, ref := range []string{
		"http://attacker.invalid" + valid,
		"/api/v1/screenshots/" + testExecutionID + "/artifacts/screenshots/step.png",
		"/api/v1/browser/screenshots/" + testExecutionID + "/artifacts/screenshots/%2e%2e/step.png",
		"/api/v1/browser/screenshots/other-execution/artifacts/screenshots/step.png",
		"/api/v1/browser/screenshots/" + testExecutionID + "/artifacts/../secret.png",
		"/api/v1/browser/screenshots/" + testExecutionID + "/artifacts/screenshots/step.png?download=1",
		"//attacker.invalid" + valid,
	} {
		t.Run(ref, func(t *testing.T) {
			if got, err := resolveBrowserScreenshotURL(base, ref, testExecutionID); err == nil {
				t.Fatalf("unsafe screenshot reference accepted as %q", got)
			}
		})
	}
}

func TestDownloadAssetBoundsAndVerifiesImage(t *testing.T) {
	var imageBytes bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(&imageBytes, img); err != nil {
		t.Fatal(err)
	}

	t.Run("valid PNG", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/browser/screenshots/"+testExecutionID+"/artifacts/screenshots/step.png" {
				t.Errorf("unexpected Device Control asset path: %s", r.URL.Path)
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(imageBytes.Bytes())
		}))
		defer server.Close()
		got, err := (&connectRunner{}).downloadAsset(context.Background(), server.URL, "/api/v1/browser/screenshots/"+testExecutionID+"/artifacts/screenshots/step.png", testExecutionID)
		if err != nil || !bytes.Equal(got, imageBytes.Bytes()) {
			t.Fatalf("downloadAsset() error=%v, bytes=%d", err, len(got))
		}
	})

	t.Run("mismatched media type", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(imageBytes.Bytes())
		}))
		defer server.Close()
		_, err := (&connectRunner{}).downloadAsset(context.Background(), server.URL, "/api/v1/browser/screenshots/"+testExecutionID+"/artifacts/screenshots/step.png", testExecutionID)
		if err == nil || !strings.Contains(err.Error(), "do not match") {
			t.Fatalf("mismatched media type error = %v", err)
		}
	})

	t.Run("JPEG normalizes to PNG evidence", func(t *testing.T) {
		var jpegBytes bytes.Buffer
		if err := jpeg.Encode(&jpegBytes, img, nil); err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpegBytes.Bytes())
		}))
		defer server.Close()
		got, err := (&connectRunner{}).downloadAsset(context.Background(), server.URL, "/api/v1/browser/screenshots/"+testExecutionID+"/artifacts/screenshots/step.jpg", testExecutionID)
		if err != nil {
			t.Fatal(err)
		}
		if _, format, err := image.Decode(bytes.NewReader(got)); err != nil || format != "png" {
			t.Fatalf("normalized format=%q error=%v", format, err)
		}
	})

	t.Run("oversize declared response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "16777217")
			w.Header().Set("Content-Type", "image/png")
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		_, err := (&connectRunner{}).downloadAsset(context.Background(), server.URL, "/api/v1/browser/screenshots/"+testExecutionID+"/artifacts/screenshots/step.png", testExecutionID)
		if err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("oversize response error = %v", err)
		}
	})

	t.Run("decoded pixel budget", func(t *testing.T) {
		// A valid PNG IHDR can declare a decompression-bomb-sized canvas in a
		// tiny response. DecodeConfig must reject it before allocating pixels.
		header := []byte{137, 80, 78, 71, 13, 10, 26, 10, 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
		ihdr := make([]byte, 13)
		binary.BigEndian.PutUint32(ihdr[0:4], 10000)
		binary.BigEndian.PutUint32(ihdr[4:8], 5000)
		ihdr[8], ihdr[9] = 8, 2
		header = append(header, ihdr...)
		crc := crc32.ChecksumIEEE(append([]byte{'I', 'H', 'D', 'R'}, ihdr...))
		header = binary.BigEndian.AppendUint32(header, crc)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(header)
		}))
		defer server.Close()
		_, err := (&connectRunner{}).downloadAsset(context.Background(), server.URL, "/api/v1/browser/screenshots/"+testExecutionID+"/artifacts/screenshots/step.png", testExecutionID)
		if err == nil || !strings.Contains(err.Error(), "pixel limit") {
			t.Fatalf("oversized decoded dimensions error = %v", err)
		}
	})

	t.Run("redirect is not followed", func(t *testing.T) {
		followed := false
		destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { followed = true }))
		defer destination.Close()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, destination.URL+"/collect", http.StatusFound)
		}))
		defer server.Close()
		_, err := (&connectRunner{}).downloadAsset(context.Background(), server.URL, "/api/v1/browser/screenshots/"+testExecutionID+"/artifacts/screenshots/step.png", testExecutionID)
		if err == nil || followed {
			t.Fatalf("redirect error=%v; destination followed=%v", err, followed)
		}
	})
}

func TestDownloadAssetHonorsCallerCancellation(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := (&connectRunner{}).downloadAsset(ctx, server.URL, "/api/v1/browser/screenshots/"+testExecutionID+"/artifacts/screenshots/step.png", testExecutionID)
		done <- err
	}()
	<-started
	cancel()
	if err := <-done; err == nil {
		t.Fatal("downloadAsset() succeeded after caller cancellation")
	}
}

func TestConnectRunnerRejectsForeignReceiptAndTimeline(t *testing.T) {
	for _, stage := range []runtimeUnavailableStage{runtimeUnavailableWait, runtimeUnavailableTimeline} {
		t.Run(string(stage), func(t *testing.T) {
			var waits, timelines atomic.Int32
			server := serveRuntimeBrowser(t,
				runtimeTestWorkflows{call: func(context.Context, *connect.Request[basexec.ExecuteAdhocRequest]) (*connect.Response[basexec.ExecuteAdhocResponse], error) {
					return connect.NewResponse(&basexec.ExecuteAdhocResponse{ExecutionId: testExecutionID}), nil
				}},
				runtimeTestExecutions{
					wait: func(req *basapi.WaitForExecutionRequest) (*basexec.Execution, error) {
						waits.Add(1)
						if req.ExecutionId != testExecutionID || req.TimeoutMs != 75000 {
							t.Errorf("wait request = %+v", req)
						}
						id := testExecutionID
						if stage == runtimeUnavailableWait {
							id = "other"
						}
						return &basexec.Execution{ExecutionId: id, Status: basbase.ExecutionStatus_EXECUTION_STATUS_FAILED, CompletedAt: timestamppb.Now()}, nil
					},
					call: func(context.Context, *connect.Request[basapi.GetExecutionTimelineRequest]) (*connect.Response[bastimeline.ExecutionTimeline], error) {
						timelines.Add(1)
						return connect.NewResponse(&bastimeline.ExecutionTimeline{ExecutionId: "other"}), nil
					},
				})
			runner := &connectRunner{resolveBrowser: func(context.Context) (string, error) { return server.URL, nil }}
			_, err := runner.Run(t.Context(), buildHandshakeWorkflow("http://127.0.0.1:5173", nil, nil, 0, 1280, 720))
			var unavailable *runtimeUnavailableError
			if !errors.As(err, &unavailable) || unavailable.stage != stage || unavailable.executionID != testExecutionID || unavailable.connectCode != "data_loss" {
				t.Fatalf("unexpected failure %+v", err)
			}
			if waits.Load() != 1 || (stage == runtimeUnavailableWait && timelines.Load() != 0) || (stage == runtimeUnavailableTimeline && timelines.Load() != 1) {
				t.Fatalf("waits=%d timelines=%d", waits.Load(), timelines.Load())
			}
		})
	}
}
