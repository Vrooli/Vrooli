package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"image-tools/internal/capability"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"connectrpc.com/connect"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/catalog"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
)

type testPrincipal struct{}
type openInputs struct{ opened, closed int }
type source struct {
	io.Reader
	opened *openInputs
}

func (s *source) Close() error { s.opened.closed++; return nil }
func (b *openInputs) Get(ctx context.Context, key string) (io.ReadCloser, string, error) {
	if ctx.Value(testPrincipal{}) != "caller" || key == "missing" {
		return nil, "", errors.New("unavailable")
	}
	b.opened++
	return &source{strings.NewReader(key), b}, "image/png", nil
}
func toolCall(t *testing.T, id string, inputs map[string]string, settings map[string]any) *connect.Request[catalogv1.RunToolRequest] {
	t.Helper()
	fields, err := structpb.NewStruct(settings)
	if err != nil {
		t.Fatal(err)
	}
	return connect.NewRequest(&catalogv1.RunToolRequest{Operation: id, Inputs: inputs, Settings: fields, OperationId: "retry-key"})
}

func TestToolInputBinding(t *testing.T) {
	ctx := context.WithValue(context.Background(), testPrincipal{}, "caller")
	for _, tc := range []struct {
		id, path string
		inputs   map[string]string
		settings map[string]any
		parts    []string
	}{
		{"inpaint", "/api/v1/ai/inpaint", map[string]string{"image": "a", "mask": "m"}, map[string]any{"prompt": "garden", "negative": "clouds", "inpaint_crop_to_mask": true}, []string{"file=a", "mask=m"}},
		{"mask_composite", "/api/v1/ai/mask_composite", map[string]string{"image": "a", "mask": "m", "reference": "b"}, nil, []string{"file=a", "mask=m", "reference=b"}},
		{"probe", "/api/v1/analysis/probe", map[string]string{"image": "a"}, nil, []string{"file=a"}},
		{"text_to_video", "/api/v1/video/generate", nil, map[string]any{"prompt": "falling leaves"}, nil},
		{"video_stills", "/api/v1/video/stills", map[string]string{"video": "v"}, map[string]any{"timestamps_ms": []any{0, 100}}, []string{"file=v"}},
		{"video_join", "/api/v1/video/join", map[string]string{"video": "v", "next": "w"}, nil, []string{"file=v", "next=w"}},
		{"video_edit", "/api/v1/video/edit", map[string]string{"video": "v", "overlay": "p"}, nil, []string{"file=v", "overlay=p"}},
		{"video_segment", "/api/v1/video/segment", map[string]string{"video": "v", "background": "b"}, map[string]any{"mode": "cutout"}, []string{"file=v", "background=b"}},
		{"composite", "/api/v1/ops/composite", map[string]string{"image": "x", "plate0": "under", "plate1": "over"}, nil, []string{"file=x", "plate0=under", "plate1=over"}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			b := &openInputs{}
			h := &runner{store: b, routes: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path || r.Context().Value(testPrincipal{}) != "caller" || r.Header.Get("Idempotency-Key") != "retry-key" || r.Method != "POST" {
					t.Errorf("dispatch %v", r)
				}
				if tc.parts == nil {
					data, err := io.ReadAll(r.Body)
					if err != nil || r.Header.Get("Content-Type") != "application/json" || !bytes.Contains(data, []byte("falling leaves")) {
						t.Errorf("generation body %q: %v", data, err)
					}
				} else {
					reader, err := r.MultipartReader()
					if err != nil {
						t.Fatal(err)
					}
					var parts []string
					for {
						part, err := reader.NextPart()
						if err == io.EOF {
							break
						}
						if err != nil {
							t.Fatal(err)
						}
						data, err := io.ReadAll(part)
						if err != nil {
							t.Fatal(err)
						}
						if part.FormName() == "params" {
							if tc.id == "inpaint" {
								var options sharedv1.AIParams
								if err := protojson.Unmarshal(data, &options); err != nil {
									t.Fatal(err)
								}
								if options.GetPrompt() != "garden" || options.GetNegativePrompt() != "clouds" || options.ModelOverride != "pinned" || options.GetOpParams().AsMap()["inpaint_crop_to_mask"] != true {
									t.Errorf("AI options: %s", data)
								}
							}
							continue
						}
						parts = append(parts, part.FormName()+"="+string(data))
					}
					if !reflect.DeepEqual(parts, tc.parts) {
						t.Fatalf("got %v want %v", parts, tc.parts)
					}
				}
				_, _ = io.WriteString(w, `{"jobId":"one"}`)
			})}
			request := toolCall(t, tc.id, tc.inputs, tc.settings)
			if tc.id == "inpaint" {
				request.Msg.Ai = &sharedv1.AIParams{ModelOverride: "pinned"}
			}
			resp, err := h.RunTool(ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			if b.opened != b.closed || b.closed != len(tc.parts) {
				t.Fatalf("leaked inputs %+v", b)
			}
			got := resp.Msg.GetAnalysis().GetJobId() + resp.Msg.GetJob().GetJobId() + resp.Msg.GetResult().GetJobId()
			if got != "one" {
				t.Errorf("response: %+v", resp.Msg)
			}
		})
	}
}

func TestRejectedCalls(t *testing.T) {
	ctx := context.WithValue(context.Background(), testPrincipal{}, "caller")
	b := &openInputs{}
	sent := 0
	h := runner{store: b, routes: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent++
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"review required"}`)
	})}
	in := map[string]string{"image": "x"}
	dup := toolCall(t, "text_to_image", nil, map[string]any{"prompt": "two"})
	dup.Msg.Ai = &sharedv1.AIParams{Prompt: "one"}
	wrong := toolCall(t, "crop", in, nil)
	wrong.Msg.Ai = &sharedv1.AIParams{Host: true}
	for _, req := range []*connect.Request[catalogv1.RunToolRequest]{
		dup, wrong,
		toolCall(t, "inpaint", in, nil),
		toolCall(t, "inpaint", map[string]string{"image": "x", "mask": "missing"}, nil),
		toolCall(t, "probe", map[string]string{"image": "x", "extra": "bad"}, nil),
		toolCall(t, "video_stills", map[string]string{"video": "v"}, map[string]any{"timestamps_ms": "[0]"}),
		toolCall(t, "video_edit", map[string]string{"video": "v"}, map[string]any{"speed": 20}),
		toolCall(t, "text_to_image", nil, map[string]any{"unknown": 1}),
		toolCall(t, "composite", map[string]string{"image": "x", "plate": "y", "plate0": "z"}, nil),
	} {
		if _, err := h.RunTool(ctx, req); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%v returned %v", req.Msg, err)
		}
	}
	if sent != 0 || b.closed != b.opened {
		t.Fatalf("admitted %d calls, storage %+v", sent, b)
	}
	_, err := h.RunTool(ctx, toolCall(t, "probe", in, nil))
	if connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), "review required") {
		t.Fatalf("lost refusal: %v", err)
	}
}

func TestToolCallFailureMapping(t *testing.T) {
	ctx := context.WithValue(t.Context(), testPrincipal{}, "caller")
	b := &openInputs{}
	h := runner{store: b}
	if _, err := h.RunTool(ctx, toolCall(t, "age_estimate", nil, nil)); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("retired tool: %v", err)
	}
	for _, c := range []struct {
		status int
		code   connect.Code
	}{{429, connect.CodeResourceExhausted}, {503, connect.CodeUnavailable}, {500, connect.CodeInternal}, {200, connect.CodeInternal}} {
		h.routes = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "not a structured tool response", c.status)
		})
		if _, err := h.RunTool(ctx, toolCall(t, "probe", map[string]string{"image": "fixture"}, nil)); connect.CodeOf(err) != c.code {
			t.Errorf("status %d: %v", c.status, err)
		}
	}
	if b.opened != b.closed {
		t.Fatalf("leaked inputs %+v", b)
	}
}

func TestAIControlsBindToTheTypedRequest(t *testing.T) {
	for _, m := range capability.ByEngine(capability.EngineAI) {
		values := map[string]any{}
		for _, s := range m.Settings {
			if m.Preset != nil && len(m.Preset.PostSteps) > 0 && (s.ID == "width_in" || s.ID == "height_in") {
				continue
			}
			var value any
			if err := json.Unmarshal(s.Default, &value); err != nil {
				t.Fatal(err)
			}
			values[s.ID] = value
		}
		data, err := toolParams(m, &catalogv1.RunToolRequest{}, values)
		if err != nil {
			t.Fatalf("%s: %v", m.ID, err)
		}
		if err := protojson.Unmarshal(data, &sharedv1.AIParams{}); err != nil {
			t.Errorf("%s: %v", m.ID, err)
		}
	}
}
