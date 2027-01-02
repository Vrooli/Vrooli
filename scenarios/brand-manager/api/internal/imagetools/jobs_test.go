package imagetools

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"brand-manager/internal/generation"

	"connectrpc.com/connect"
	jobsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	jobsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
)

func TestGenerateChecksEachReceiptBeforeContinuing(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	const accepted = `{"jobId":"job-a","modelId":"gateway"}`
	for _, tc := range []struct {
		name, receipt, id, op, blob string
		waits, downloads            int32
		ok                          bool
	}{
		{"missing id", "{}", "", "", "", 0, 0, false},
		{"wrong job", accepted, "job-b", opTextToImage, "", 1, 0, false},
		{"wrong operation", accepted, "job-a", opEditInstruct, "", 1, 0, false},
		{"empty image", accepted, "job-a", opTextToImage, "", 1, 1, false},
		{"gateway page", accepted, "job-a", opTextToImage, "<html>maintenance</html>", 1, 1, false},
		{"truncated pixels", accepted, "job-a", opTextToImage, picture.String()[:40], 1, 1, false},
		{"real image", accepted, "job-a", opTextToImage, picture.String(), 1, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var waits, downloads, submits atomic.Int32
			mux := http.NewServeMux()
			mux.HandleFunc("POST /api/v1/ai/text_to_image", func(w http.ResponseWriter, r *http.Request) {
				submits.Add(1)
				w.WriteHeader(http.StatusAccepted)
				io.WriteString(w, tc.receipt)
			})
			mux.Handle(jobsconnect.JobsServiceWaitJobProcedure, connect.NewUnaryHandler(jobsconnect.JobsServiceWaitJobProcedure, func(_ context.Context, req *connect.Request[jobsv1.WaitJobRequest]) (*connect.Response[jobsv1.WaitJobResponse], error) {
				waits.Add(1)
				if req.Msg.GetId() != "job-a" {
					t.Errorf("unexpected wait for %q", req.Msg.GetId())
				}
				job := &jobsv1.Job{Id: tc.id, Operation: tc.op, State: jobsv1.JobState_JOB_STATE_SUCCEEDED, ResultRef: "out/result", ResultMeta: map[string]string{"model": "renderer"}}
				return connect.NewResponse(&jobsv1.WaitJobResponse{Job: job}), nil
			}))
			mux.HandleFunc("GET /api/v1/blobs/out/result", func(w http.ResponseWriter, r *http.Request) {
				downloads.Add(1)
				w.Header().Set("Content-Type", "application/octet-stream")
				io.WriteString(w, tc.blob)
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()
			client := NewClientWithResolver(func(context.Context) (string, error) { return srv.URL, nil }, srv.Client())
			out, err := client.Generate(t.Context(), generation.ImageGenerateRequest{Prompt: "paper boat"})
			if submits.Load() != 1 || waits.Load() != tc.waits || downloads.Load() != tc.downloads {
				t.Fatalf("submit %d wait %d download %d: %v", submits.Load(), waits.Load(), downloads.Load(), err)
			}
			if tc.ok {
				if err != nil || !bytes.Equal(out.Data, picture.Bytes()) || out.ModelID != "renderer" || out.MimeType != "image/png" {
					t.Fatalf("result %+v, error %v", out, err)
				}
			} else if _, failed := errors.AsType[generation.ErrImageJobFailed](err); !failed || len(out.Data) != 0 {
				t.Fatalf("unexpected result %+v error %v", out, err)
			}
		})
	}
}

func TestOperationRejectsIncompleteSuccess(t *testing.T) {
	for _, body := range []string{"", "<svg>", "<html>bad gateway</html>"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) }))
		client := NewClientWithResolver(func(context.Context) (string, error) { return srv.URL, nil }, srv.Client())
		got, err := client.runOp(t.Context(), "vectorize", []byte("input"), "{}")
		srv.Close()
		if err == nil || got != nil {
			t.Fatalf("accepted %q", body)
		}
	}
	if data, err := readResponse(strings.NewReader("abcd"), 3); err == nil || data != nil {
		t.Fatal("kept a truncated result")
	}
	if !errors.Is(submitStatusError(opTextToImage, 429, "details"), generation.ErrImageRateLimited) {
		t.Fatal("rate limit lost")
	}
}
