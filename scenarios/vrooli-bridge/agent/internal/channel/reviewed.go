package channel

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"vrooli-bridge/agent/internal/lab"
	agentplatform "vrooli-bridge/agent/internal/platform"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach/jobcase"
	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/platform-go/nodestate"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
	"google.golang.org/protobuf/proto"
)

var runIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

// A review arrives only in its own signed oneof. Reconstruct its scope from
// this computer, including its local key. The node never receives a token.
func (c *Client) checkReview(review *channelv1.ReviewedJob, system string) (time.Time, error) {
	job := review.GetJob()
	if c.cred == nil || !runIDPattern.MatchString(job.GetRunId()) || len(job.GetCredentialInjections()) != 0 {
		return time.Time{}, jobcase.ErrInvalid
	}
	pub, err := base64.StdEncoding.DecodeString(c.cred.PublicKeyBase64())
	if err != nil {
		return time.Time{}, jobcase.ErrInvalid
	}
	local := jobcase.Job{NodeID: c.cfg.NodeID, EnrollmentKeyDigest: jobcase.KeyDigest(pub), EnrollmentGeneration: review.EnrollmentGeneration,
		OS: system, Arch: c.machineArch, RequestID: review.RequestId, Scenario: job.Scenario, Verb: job.Verb, Args: job.Args, TimeoutSeconds: job.TimeoutSeconds}
	until, err := local.Check(review.Subject, review.Scope)
	if err != nil {
		return time.Time{}, err
	}
	if local.Verb == jobcase.LifecycleQualify && (c.cfg.ManagedConnection || !lab.Approved(c.cfg.StateDir)) {
		return time.Time{}, jobcase.ErrInvalid
	}
	if local.Verb == jobcase.Inventory {
		if len(job.Outputs) != 0 {
			return time.Time{}, jobcase.ErrInvalid
		}
	} else {
		if len(job.Outputs) != 1 {
			return time.Time{}, jobcase.ErrInvalid
		}
		out := job.Outputs[0]
		maxBytes, ok := jobcase.CaseOutputLimit(local.Verb, out.GetName(), out.GetMediaType(), out.GetOutputFlag(), out.GetMaxBytes())
		if !ok || maxBytes != out.GetMaxBytes() {
			return time.Time{}, jobcase.ErrInvalid
		}
	}
	return until, nil
}

func disposableLab(stateDir string, managed bool, goos, goarch string) bool {
	return !managed && goos == "windows" && goarch == "amd64" && lab.Approved(stateDir)
}

func reviewedLevel(verb, level string) bool {
	return verb == jobcase.Inventory && level == nodestate.LevelLook ||
		(verb == jobcase.Validate || verb == jobcase.QualifyWindows || verb == jobcase.LifecycleQualify) && level == nodestate.LevelOperate
}

func (c *Client) reviewDir() string {
	id := c.cpVerifier.PairingID(c.cfg.NodeID)
	if id == "" || c.cred == nil || c.cfg.StateDir == "" {
		return ""
	}
	pair := sha256.Sum256([]byte(id + c.cred.PublicKeyBase64()))
	return filepath.Join(c.cfg.StateDir, "reviewed", fmt.Sprintf("%x", pair))
}

func (c *Client) jobReporter(scope string) *runEventReporter {
	return &runEventReporter{rpc: c.runsRPC, cred: c.cred, nodeID: c.cfg.NodeID, now: c.now, scope: scope}
}

func (c *Client) acceptReview(frame *channelv1.ServerFrame) {
	review := frame.GetReviewedJob()
	until, err := c.checkReview(review, runtime.GOOS)
	if err != nil || c.reviewDir() == "" || frame.FrameId == "" {
		c.logger.Printf("channel: rejected mismatched reviewed assignment")
		return
	}
	receipt, err := c.reserveReview(review, until)
	if err != nil {
		c.logger.Printf("channel: refusing reviewed run %q: %v", review.Job.RunId, err)
		return
	}
	if !c.sendDeliveryAck(frame) || !jobcase.AllowsStart(c.now(), until, review.Job.TimeoutSeconds) {
		ctx, cancel := context.WithTimeout(c.baseCtxOrBackground(), 10*time.Second)
		defer cancel()
		c.refuseJob(ctx, receipt, review.Job, errors.New("reviewed assignment unavailable or expired"))
		return
	}
	c.startJob(review.Job, receipt, until)
}

// An exclusive reservation survives restarts. Only the terminal fact is
// saved for retry. There are no commands, logs, artifacts or credentials to
// replay. A crash without an exit remains unconfirmed.
type reviewedReporter struct {
	*runEventReporter
	path   string
	client *Client
	bytes  int
	cancel context.CancelFunc
}

func reviewName(scope string, until time.Time) string {
	return fmt.Sprintf("%d-%x", until.Unix(), sha256.Sum256([]byte(scope)))
}

func (c *Client) reserveReview(review *channelv1.ReviewedJob, until time.Time) (*reviewedReporter, error) {
	root := c.reviewDir()
	if root == "" {
		return nil, jobcase.ErrInvalid
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	dir := filepath.Join(root, reviewName(review.Scope, until))
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	return &reviewedReporter{runEventReporter: c.jobReporter(review.Scope), path: filepath.Join(dir, "exit.pb"), client: c}, nil
}

func (r *reviewedReporter) Report(ctx context.Context, ev *sharedv1.RunEvent) error {
	if ev.Kind != sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT {
		if ev.Kind == sharedv1.RunEventKind_RUN_EVENT_KIND_LOG {
			r.bytes += len(ev.LogChunk)
			if r.bytes > jobcase.MaxInventoryBytes {
				r.cancel()
				return errors.New("reviewed run exceeded its output budget")
			}
		}
		err := r.runEventReporter.Report(ctx, ev)
		if err != nil {
			r.cancel()
		}
		return err
	}
	// Never include a refusal message or a log in durable retry state.
	exit := &sharedv1.RunEvent{Kind: ev.Kind, RunId: ev.RunId, Sequence: ev.Sequence, EmittedAt: ev.EmittedAt, ExitCode: ev.ExitCode}
	data, err := proto.Marshal(&runsv1.ReportRunEventRequest{CaseScope: r.scope, Event: exit})
	if err == nil {
		err = platform.WriteFileAtomic(r.path, data, 0600)
	}
	if err != nil {
		r.client.logger.Printf("channel: cannot save exit for %q: %v", ev.RunId, err)
	}
	// Send exactly the fact stored for retransmission. A lost reply must
	// allow the controller to match every field on the next delivery.
	if err := r.runEventReporter.Report(ctx, exit); err != nil {
		if retryReceipt(err) {
			r.client.receiptsPending.Store(true)
		}
		return err
	}
	return removeReceipt(r.path)
}

// Permission and shape refusals cannot be fixed by a heartbeat. Keep the
// local fact for inspection or a new session without retrying continuously.
func retryReceipt(err error) bool {
	switch connect.CodeOf(err) {
	case connect.CodePermissionDenied, connect.CodeUnauthenticated, connect.CodeInvalidArgument,
		connect.CodeFailedPrecondition, connect.CodeNotFound, connect.CodeUnimplemented:
		return false
	}
	return true
}

func removeReceipt(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Successful heartbeats wake pending receipt delivery. Never start another
// command on reconnect. Bound retries to one in flight and the dial context.
func (c *Client) retryReceipts(ctx context.Context, first bool) {
	if (!first && !c.receiptsPending.Load()) || c.reviewDir() == "" || !c.flushingReceipts.CompareAndSwap(false, true) {
		return
	}
	c.receiptsPending.Store(false)
	go func() {
		defer c.flushingReceipts.Store(false)
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := c.flushReceipts(ctx); err != nil {
			c.receiptsPending.Store(true)
			c.logger.Printf("channel: pending reviewed exit: %v", err)
		}
	}()
}

func (c *Client) flushReceipts(ctx context.Context) error {
	root := c.reviewDir()
	dirs, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var retry error
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !dir.IsDir() {
			continue
		}
		path := filepath.Join(root, dir.Name(), "exit.pb")
		// Scope, timestamp, sequence, run id and exit code fit in 1 KiB.
		data, err := agentplatform.ReadRegular(path, 1024)
		if errors.Is(err, agentplatform.ErrNotRegular) || errors.Is(err, agentplatform.ErrSizeLimit) {
			c.logger.Printf("channel: ignoring invalid reviewed exit file")
			continue
		}
		if errors.Is(err, os.ErrNotExist) {
			// An empty reservation can be dropped once its approval has expired.
			seconds, _, ok := strings.Cut(dir.Name(), "-")
			if end, e := strconv.ParseInt(seconds, 10, 64); ok && e == nil && end <= c.now().Unix() {
				_ = os.Remove(filepath.Dir(path)) // only removes an empty directory
			}
			continue
		}
		if err != nil {
			retry = err
			continue
		}
		var req runsv1.ReportRunEventRequest
		if proto.Unmarshal(data, &req) != nil || req.GetEvent().GetKind() != sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT ||
			len(req.ProtoReflect().GetUnknown()) != 0 || len(req.Event.ProtoReflect().GetUnknown()) != 0 ||
			req.Event.Sequence == 0 || !req.Event.EmittedAt.IsValid() || len(req.Event.EmittedAt.ProtoReflect().GetUnknown()) != 0 ||
			!runIDPattern.MatchString(req.Event.RunId) || req.Event.LogChunk != "" || req.Event.Status != "" || req.Event.ArtifactRef != "" {
			c.logger.Printf("channel: ignoring invalid reviewed exit record")
			continue
		}
		until, err := jobcase.Deadline(req.CaseScope)
		if err != nil || dir.Name() != reviewName(req.CaseScope, until) {
			continue
		}
		if err := c.jobReporter(req.CaseScope).Report(ctx, req.Event); err != nil {
			if retryReceipt(err) {
				retry = err
			} else {
				c.logger.Printf("channel: reviewed exit declined (%s), retained locally", connect.CodeOf(err))
			}
		} else if err := removeReceipt(path); err != nil {
			retry = err
		}
	}
	return retry
}
