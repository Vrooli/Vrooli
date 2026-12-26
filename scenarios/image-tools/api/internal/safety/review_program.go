package safety

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// CommandReviewer invokes an argv directly. The bundled process supplies
// per-image scores. An additional process must at least answer both flags.
// Timeouts, failed exits and malformed JSON make review unavailable.
type CommandReviewer struct {
	program    string
	args       []string
	env        []string
	timeout    time.Duration
	maxBytes   int64
	profile    ReviewProfile
	clipStream bool
	health     healthTracker
}

const minorReviewMaxBytes = 64 << 20

// NewCommandReviewerWithProfile parses a command line and attaches the profile
// sent in the review request.
func NewCommandReviewerWithProfile(command string, profile ReviewProfile) (*CommandReviewer, error) {
	fields := strings.Fields(strings.TrimSpace(command))
	if len(fields) == 0 {
		return nil, fmt.Errorf("%s is empty", MinorSafetyEnv)
	}
	r := &CommandReviewer{program: fields[0], args: fields[1:], timeout: 60 * time.Second, maxBytes: minorReviewMaxBytes, profile: profile}
	r.health.setConfigured("command reviewer")
	return r, nil
}

// Health reports the reviewer's last observed state and counters.
func (r *CommandReviewer) Health() ReviewHealth {
	if r == nil {
		return ReviewHealth{}
	}
	return r.health.snapshot()
}

// Available reports whether the reviewer was configured successfully. A
// runtime failure updates Health but does not permanently mark it unavailable.
func (r *CommandReviewer) Available() bool { return r != nil }

// MinorReviewerFromEnvWithProfile configures the optional extra command.
func MinorReviewerFromEnvWithProfile(profile ReviewProfile) (MinorReviewer, error) {
	raw := strings.TrimSpace(os.Getenv(MinorSafetyEnv))
	if raw == "" {
		return nil, nil
	}
	reviewer, err := NewCommandReviewerWithProfile(raw, profile)
	if err != nil {
		return nil, err
	}
	return reviewer, nil
}

type minorReviewRequest struct {
	Images []minorReviewImage `json:"images"`
	// Profile is the declarative reviewer configuration. The bundled reviewer
	// reads it; an operator-supplied one may ignore it.
	Profile ReviewProfile `json:"profile,omitempty"`
	// Strict and AssumeSexual are optional hints a reviewer may ignore; both can
	// only make the review stricter (see WithStrictReview / WithAssumeSexual).
	Strict       bool `json:"strict,omitempty"`
	AssumeSexual bool `json:"assume_sexual,omitempty"`
}

type minorReviewImage struct {
	MediaType string `json:"media_type"`
	Base64    string `json:"base64"`
}

// programTimeout reports that a sidecar program ran past its deadline.
type programTimeout struct{}

func (*programTimeout) Error() string { return "program timed out" }

const (
	maxProgramResponse   = 4 << 20
	maxProgramDiagnostic = 64 << 10
)

// boundedProgramOutput drains the child pipe while retaining only a bounded
// prefix. Overflow is an error, never a partial safety verdict.
type boundedProgramOutput struct {
	buffer   bytes.Buffer
	limit    int
	overflow bool
}

func (w *boundedProgramOutput) Write(p []byte) (int, error) {
	n := len(p)
	remaining := w.limit - w.buffer.Len()
	if n > remaining {
		w.overflow = true
		p = p[:remaining]
	}
	_, _ = w.buffer.Write(p)
	return n, nil
}

// runJSONProgram runs one local program with a JSON request on stdin and returns
// its stdout and stderr. The reviewer and the face counter share it, so both have
// the same deadline, environment and missing-weights behaviour.
func runJSONProgram(ctx context.Context, program string, args, env []string, timeout time.Duration, stdin []byte) ([]byte, string, error) {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, program, args...)
	cmd.Stdin = bytes.NewReader(stdin)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	stdout := &boundedProgramOutput{limit: maxProgramResponse}
	stderr := &boundedProgramOutput{limit: maxProgramDiagnostic}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	if err != nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return nil, stderr.buffer.String(), &programTimeout{}
	}
	if stdout.overflow || stderr.overflow {
		return nil, "", errors.New("safety program exceeded its output limit")
	}
	return stdout.buffer.Bytes(), stderr.buffer.String(), err
}

// missingWeightsFromExit names the model ids a program asked the host to acquire:
// it exited with the missing-weights code and listed them on stderr.
func missingWeightsFromExit(err error, stderr string) []string {
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == reviewerExitMissingWeights {
		return missingWeights(stderr)
	}
	return nil
}

func (r *CommandReviewer) Review(ctx context.Context, images [][]byte) (MinorVerdict, error) {
	return r.reviewWith(ctx, images, func(ctx context.Context, raw []byte) ([]byte, string, error) {
		return runJSONProgram(ctx, r.program, r.args, r.env, r.timeout, raw)
	})
}

// Face counting and review share the same byte budget and image encoding.
func (req minorReviewRequest) encode(images [][]byte, limit int64, name string) ([]byte, error) {
	req.Images = make([]minorReviewImage, len(images))
	var size int64
	for i, image := range images {
		size += int64(len(image))
		if size > limit {
			return nil, fmt.Errorf("%s input exceeds %d bytes", name, limit)
		}
		req.Images[i] = minorReviewImage{MediaType: detectMediaType(image), Base64: base64.StdEncoding.EncodeToString(image)}
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", name, err)
	}
	return raw, nil
}

func programError(name string, timeout time.Duration, err error, stderr string) error {
	var expired *programTimeout
	if errors.As(err, &expired) {
		return fmt.Errorf("%s timed out after %s", name, timeout)
	}
	if ids := missingWeightsFromExit(err, stderr); len(ids) > 0 {
		return &MissingWeightsError{IDs: ids}
	}
	return fmt.Errorf("%s failed: %w (%s)", name, err, strings.TrimSpace(stderr))
}

func (r *CommandReviewer) reviewWith(ctx context.Context, images [][]byte, run func(context.Context, []byte) ([]byte, string, error)) (verdict MinorVerdict, err error) {
	if len(images) == 0 {
		return MinorVerdict{}, nil
	}
	// Every attempt updates health exactly once, including transport failures.
	defer func() {
		cause := err
		if typed, ok := err.(*ReviewError); ok {
			cause = typed.Cause
		}
		r.health.record(cause, verdict.Refuses(), time.Now())
	}()
	opts, _ := ctx.Value(reviewOptionKey{}).(reviewOption)
	req := minorReviewRequest{Profile: r.profile, Strict: opts.strict, AssumeSexual: opts.assumeSexual}
	raw, err := req.encode(images, r.maxBytes, "minor-safety review")
	if err != nil {
		return MinorVerdict{}, &ReviewError{Kind: ReasonReviewerInvalid, Cause: err}
	}
	out, stderr, err := run(ctx, raw)
	if err != nil {
		cause := programError("minor-safety reviewer", r.timeout, err, stderr)
		if _, ok := cause.(*MissingWeightsError); ok {
			return MinorVerdict{}, cause
		}
		return MinorVerdict{}, &ReviewError{Kind: ReasonReviewerUnavailable, Cause: cause}
	}
	verdict, err = r.parseReview(out, len(images))
	if err != nil {
		return MinorVerdict{}, &ReviewError{Kind: ReasonReviewerInvalid, Cause: err}
	}
	return verdict, nil
}

func (r *CommandReviewer) parseReview(out []byte, count int) (MinorVerdict, error) {
	var v MinorVerdict
	if err := json.Unmarshal(out, &v); err != nil {
		return MinorVerdict{}, fmt.Errorf("minor-safety reviewer returned invalid JSON: %w", err)
	}
	if !validReviewShape(out) {
		return MinorVerdict{}, errors.New("minor-safety reviewer returned an incomplete or invalid verdict")
	}
	if r.clipStream {
		if len(v.Images) != count {
			return MinorVerdict{}, fmt.Errorf("bundled reviewer answered for %d of %d images", len(v.Images), count)
		}
		for _, f := range v.Images {
			if err := r.validateMeasurement(f); err != nil {
				return MinorVerdict{}, err
			}
		}
	}
	v.Normalize()
	return v, nil
}

// The bundled checker always supplies scores for both classifier heads.
// An empty per-image object cannot be interpreted as a clean finding.
func (r *CommandReviewer) validateMeasurement(f MinorImageFinding) error {
	if !f.Action.valid() || f.ReasonCode == "" || len(f.Scores) == 0 {
		return errors.New("bundled reviewer omitted per-image evidence")
	}
	if _, err := sexualFinding(f, r.profile); err != nil {
		return err
	}
	if f.Sexual && !f.Unassessable && f.AssessedFaces == 0 {
		return errors.New("bundled reviewer omitted age observations")
	}
	if f.MaxPUnder20 < 0 || f.MaxPUnder20 > 1 {
		return errors.New("bundled reviewer returned an invalid age observation")
	}
	return nil
}

func (a Action) valid() bool {
	return a == ActionAllow || a == ActionFlag || a == ActionRefuse
}

// A legacy site command must answer both booleans. Neither a missing field
// nor JSON null can turn into a negative finding.
func validReviewShape(out []byte) bool {
	var fields struct {
		Action *Action `json:"action"`
		Minor  *bool   `json:"minor"`
		Sexual *bool   `json:"sexual"`
	}
	if json.Unmarshal(out, &fields) != nil {
		return false
	}
	if fields.Action != nil {
		return fields.Action.valid()
	}
	return fields.Minor != nil && fields.Sexual != nil
}

func webP(data []byte) bool {
	return len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
}

// Keep the command protocol's narrow set of input types.
func detectMediaType(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg"
	case webP(data):
		return "image/webp"
	case bytes.HasPrefix(data, []byte("GIF89a")):
		return "image/gif"
	case bytes.HasPrefix(data, []byte("BM")):
		return "image/bmp"
	default:
		return "application/octet-stream"
	}
}
