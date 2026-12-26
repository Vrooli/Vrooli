package ops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"

	"image-tools/internal/httpx"
	"image-tools/internal/jobs"
	"image-tools/internal/steps"
	"image-tools/internal/video"
)

type clipError struct {
	status int
	error
}

func (e *clipError) Unwrap() error             { return e.error }
func rejectClip(status int, text string) error { return &clipError{status, errors.New(text)} }

func (h videoJobs) submitGeneration(q retainedJobQueue) http.HandlerFunc {
	return h.submit(q, video.GenerateOperation)
}

func (h videoJobs) submit(q retainedJobQueue, op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		job, err := h.upload(w, r, q, op)
		if err == nil {
			respondRetainedJob(w, job)
			return
		}
		var problem *clipError
		if !errors.As(err, &problem) {
			problem = &clipError{500, errors.New("Could not submit the video job")}
		}
		code := httpx.CodeInvalidRequest
		if problem.status >= 500 {
			code = httpx.CodeInternal
		}
		httpx.WriteError(w, problem.status, code, problem.Error())
	}
}

// Only the upload edge knows multipart. Settings, attachment requirements,
// retries and queue submission follow the same path as an editor step.
func (h videoJobs) upload(w http.ResponseWriter, r *http.Request, q retainedJobQueue, op string) (jobs.Job, error) {
	id := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if id == "" || len(id) > 128 {
		return jobs.Job{}, rejectClip(400, "Video requires an Idempotency-Key of 1..128 characters")
	}
	s := steps.Submission{Operation: op, OperationID: id}
	if op == video.GenerateOperation {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			return jobs.Job{}, rejectClip(400, "Expected bounded video generation parameters")
		}
		s.Params = data
		return h.enqueue(r.Context(), q, s, nil, false)
	}
	if requiresClipModel(op) && !h.modeled.enabled(op) {
		return jobs.Job{}, modelUnavailable
	}
	limit := videoInputLimit(op)
	if op == video.JoinOperation || op == video.AnalyzeOperation {
		limit *= 2
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit+videoParamsBytes+maxClipReferenceBytes+(64<<10))
	parts, err := r.MultipartReader()
	if err != nil {
		return jobs.Job{}, rejectClip(400, "Expected a multipart video request")
	}
	params, err := parts.NextPart()
	if err != nil || params.FormName() != "params" {
		return jobs.Job{}, rejectClip(400, "Send a params part followed by a file part")
	}
	s.Params, err = io.ReadAll(io.LimitReader(params, videoParamsBytes+1))
	if err != nil || len(s.Params) > videoParamsBytes {
		return jobs.Job{}, rejectClip(400, "Invalid video parameters")
	}
	return h.enqueue(r.Context(), q, s, parts, false)
}

type clipUpload struct {
	*clipWork
	files   []*os.File
	sources map[string]io.ReadSeeker
}

func (u *clipUpload) finish() {
	for _, f := range u.files {
		_ = f.Close()
	}
	if err := u.close(false); err != nil {
		u.logger.Printf("video: ingest cleanup: %v", err)
	}
}

func (h videoJobs) ingest(ctx context.Context, p *clipCommand, parts *multipart.Reader) (*clipUpload, error) {
	first, err := parts.NextPart()
	if err != nil || first.FormName() != "file" {
		return nil, rejectClip(400, "Missing source file part")
	}
	root, err := h.store.ImportReservationRoot(ctx)
	if err != nil {
		return nil, rejectClip(503, "Could not prepare video ingest storage")
	}
	space, err := h.workspace(ctx, root, "video-ingest", "", 2*(p.mediaBudget()+1)+maxClipReferenceBytes)
	if err != nil {
		return nil, rejectClip(503, "Video ingest storage capacity is unavailable")
	}
	u := &clipUpload{clipWork: space, sources: make(map[string]io.ReadSeeker)}
	if err := u.read(p, parts, first); err != nil {
		u.finish()
		return nil, err
	}
	return u, nil
}

func (u *clipUpload) stage(src io.Reader, op string) (string, error) {
	f, err := os.CreateTemp(u.dir, "source-")
	if err != nil {
		return "", rejectClip(500, "Could not stage the video")
	}
	u.files = append(u.files, f)
	digest := sha256.New()
	limit := videoInputLimit(op)
	n, err := io.Copy(io.MultiWriter(f, digest), io.LimitReader(src, limit+1))
	if n > limit {
		return "", rejectClip(413, fmt.Sprintf("Source media exceeds %d MiB", limit>>20))
	}
	if err != nil || n == 0 {
		return "", rejectClip(400, "Could not read the source media")
	}
	if op == video.AnimateOperation {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return "", rejectClip(500, "Could not reopen the staged image")
		}
		if err := inspectAnimationStill(f); err != nil {
			return "", rejectClip(422, err.Error())
		}
	}
	key := videoInputPrefix + hex.EncodeToString(digest.Sum(nil))
	u.sources[key] = f
	return key, nil
}

func (u *clipUpload) read(p *clipCommand, parts *multipart.Reader, first io.Reader) error {
	var err error
	p.Input, err = u.stage(first, p.operation)
	if err != nil {
		return err
	}
	if field := p.imagePart(); field != "" {
		part, err := parts.NextPart()
		if err != nil || part.FormName() != field {
			return rejectClip(400, "Missing image part named "+field)
		}
		inspected, err := inspectVideoAttachment(part, field != "reference")
		if err != nil {
			return rejectClip(422, err.Error())
		}
		digest := sha256.Sum256(inspected.Bytes)
		p.Reference = videoStillPrefix + hex.EncodeToString(digest[:])
		u.sources[p.Reference] = bytes.NewReader(inspected.Bytes)
	}
	if p.pair() {
		part, err := parts.NextPart()
		if err != nil || part.FormName() != "next" {
			return rejectClip(400, "Missing second video part named next")
		}
		p.NextInput, err = u.stage(part, p.operation)
		if err != nil {
			return err
		}
	}
	if _, err := parts.NextPart(); !errors.Is(err, io.EOF) {
		return rejectClip(400, "Unexpected multipart field")
	}
	return nil
}

func (u *clipUpload) retain(h videoJobs) error {
	for key, file := range u.sources {
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return rejectClip(500, "Could not reopen the staged clip")
		}
		if err := h.store.Put(u.ctx, key, file, "application/octet-stream"); err != nil {
			u.pending = true
			return rejectClip(500, "Could not retain the source media")
		}
	}
	return nil
}

func respondRetainedJob(w http.ResponseWriter, job jobs.Job) {
	body, _ := protojson.Marshal(&sharedv1.RunOpResponse{JobId: job.ID})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Image-Tools-Job-Id", job.ID)
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write(body)
}
