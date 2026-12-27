package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/catalog"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"image-tools/internal/capability"
	"image-tools/internal/steps"
	"image-tools/internal/storage"
)

type blobs interface {
	Get(context.Context, string) (io.ReadCloser, string, error)
}

type runner struct {
	engine *steps.Engine
	store  blobs
	routes http.Handler
}

// RunTool forwards a typed request through the mounted execution handler.
// Only the catalog can select a route. Neither a URL nor a filesystem path
// comes from the request. A caller retains their original identity, deadlines,
// job admission and safety checks without a network hop.
func (h *runner) RunTool(ctx context.Context, req *connect.Request[catalogv1.RunToolRequest]) (*connect.Response[catalogv1.RunToolResponse], error) {
	in := req.Msg
	m, ok := capability.Get(in.Operation)
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("unknown tool"))
	}
	values := in.GetSettings().AsMap()
	if err := capability.Default().ValidateSettings(m.ID, values); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	key := in.OperationId
	if key == "" {
		key = uuid.NewString()
	}
	if m.Preset != nil && len(m.Preset.PostSteps) > 0 {
		return h.runSteps(ctx, m, in, values, key)
	}
	params, err := toolParams(m, in, values)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	path := "/api/v1/" + string(m.Engine) + "/" + m.ID
	out := &catalogv1.RunToolResponse{}
	var target proto.Message
	switch m.Engine {
	case capability.EngineAI:
		job := &sharedv1.SubmitAIResponse{}
		out.Outcome = &catalogv1.RunToolResponse_Job{Job: job}
		target = job
	case capability.EngineAnalysis:
		report := &sharedv1.AnalyzeResponse{}
		out.Outcome = &catalogv1.RunToolResponse_Analysis{Analysis: report}
		target = report
	case capability.EngineCompute, capability.EngineVideo:
		if m.Engine == capability.EngineCompute {
			path = "/api/v1/ops/" + m.ID + "?output=blob"
		} else {
			path = "/api/v1/video/" + m.CLI.Verb
		}
		result := &sharedv1.RunOpResponse{}
		out.Outcome = &catalogv1.RunToolResponse_Result{Result: result}
		target = result
	default:
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("tool has no runner"))
	}
	body, content, closeInputs, err := h.multipart(ctx, m, in.Inputs, params)
	if err != nil {
		return nil, err
	}
	defer closeInputs()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", content)
	request.Header.Set("Idempotency-Key", key)
	if m.Engine == capability.EngineAnalysis {
		request.Header.Set("Prefer", req.Header().Get("Prefer"))
	}
	capture := &response{headers: make(http.Header)}
	h.routes.ServeHTTP(capture, request)
	if capture.status >= 400 {
		var failure struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(capture.Bytes(), &failure)
		if failure.Message == "" {
			failure.Message = http.StatusText(capture.status)
		}
		code := map[int]connect.Code{400: connect.CodeInvalidArgument, 403: connect.CodePermissionDenied, 404: connect.CodeNotFound, 409: connect.CodeFailedPrecondition, 422: connect.CodeInvalidArgument, 413: connect.CodeResourceExhausted, 429: connect.CodeResourceExhausted, 503: connect.CodeUnavailable}[capture.status]
		if code == 0 {
			code = connect.CodeInternal
		}
		return nil, connect.NewError(code, errors.New(failure.Message))
	}
	if err := protojson.Unmarshal(capture.Bytes(), target); err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("invalid tool response: %w", err))
	}
	reply := connect.NewResponse(out)
	if applied := capture.Header().Get("Preference-Applied"); applied != "" {
		reply.Header().Set("Preference-Applied", applied)
	}
	return reply, nil
}

type response struct {
	bytes.Buffer
	headers http.Header
	status  int
}

func (w *response) Header() http.Header { return w.headers }
func (w *response) WriteHeader(n int)   { w.status = n }

func toolParams(m capability.Manifest, in *catalogv1.RunToolRequest, values map[string]any) ([]byte, error) {
	if m.Engine != capability.EngineAI && in.Ai != nil {
		return nil, errors.New("AI options apply to image model tools only")
	}
	var fields map[string]any
	if m.Engine == capability.EngineAI {
		fields = map[string]any{}
		if in.Ai != nil {
			raw, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(in.Ai)
			if err != nil {
				return nil, err
			}
			if err := json.Unmarshal(raw, &fields); err != nil {
				return nil, err
			}
		}
		return m.AISettings(values, fields)
	}
	return json.Marshal(values)
}

// Buffered multipart headers are small. Each image or video streams from
// managed storage into the receiving handler's bounded ingest checks.
func (h *runner) multipart(ctx context.Context, m capability.Manifest, refs map[string]string, params []byte) (io.Reader, string, func(), error) {
	var files []io.ReadCloser
	closeAll := func() {
		for _, f := range files {
			_ = f.Close()
		}
	}
	var parts []io.Reader
	var headers bytes.Buffer
	writer := multipart.NewWriter(&headers)
	if err := writer.WriteField("params", string(params)); err != nil {
		return nil, "", nil, err
	}
	flush := func() { parts = append(parts, bytes.NewReader(bytes.Clone(headers.Bytes()))); headers.Reset() }
	invalid := func(reason string) (io.Reader, string, func(), error) {
		closeAll()
		return nil, "", nil, connect.NewError(connect.CodeInvalidArgument, errors.New(reason))
	}
	count := 0
	add := func(port, part string) error {
		key := refs[port]
		if !storage.CanReadArtifact(key) {
			return errors.New("input is unavailable")
		}
		rc, _, err := h.store.Get(ctx, key)
		if err != nil {
			return fmt.Errorf("no managed input for %s", port)
		}
		files = append(files, rc)
		if _, err := writer.CreateFormFile(part, "asset"); err != nil {
			return err
		}
		flush()
		parts = append(parts, rc)
		count++
		return nil
	}
	media := false
	for _, p := range m.IO.Inputs {
		if p.Kind == "text" {
			continue
		}
		media = true
		if refs[p.Name] == "" {
			if p.Required {
				return invalid("missing " + p.Name + " input")
			}
			continue
		}
		name := p.Name
		if name == "image" || name == "images" || name == "video" || name == "vector" || name == "sequence" {
			name = "file"
		}
		if name == "plate" {
			if refs["plate0"] != "" {
				return invalid("use plate or plate0, not both")
			}
			name = "plate0"
		}
		if err := add(p.Name, name); err != nil {
			return invalid(err.Error())
		}
	}
	if m.Layered {
		start := 0
		if refs["plate"] != "" {
			start = 1
		}
		for i := start; i < 8; i++ {
			key := "plate" + strconv.Itoa(i)
			if refs[key] == "" {
				break
			}
			if err := add(key, key); err != nil {
				return invalid(err.Error())
			}
		}
	}
	if count != len(refs) {
		return invalid("unknown input port")
	}
	if !media && m.Engine == capability.EngineVideo {
		return bytes.NewReader(params), "application/json", closeAll, nil
	}
	if err := writer.Close(); err != nil {
		return invalid(err.Error())
	}
	flush()
	return io.MultiReader(parts...), writer.FormDataContentType(), closeAll, nil
}
