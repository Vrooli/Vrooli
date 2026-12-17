package browsertargets

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image/jpeg"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

const (
	checkpointCadence        = 300 * time.Millisecond
	checkpointCaptureTimeout = 2 * time.Second
)

type screenshotBrowser interface {
	CaptureScreenshotWithOptions(context.Context, *driver.CaptureScreenshotRequest) (*driver.CaptureScreenshotResponse, error)
}

type checkpointCaptureState struct {
	revision uint64
	running  bool
	pending  *checkpointAttempt
}

type checkpointAttempt struct {
	policy    AgentPolicy
	turn      *agentTurn
	controlID string
	revision  uint64
	action    string
}

// queueCheckpoint runs under the target lock. One worker owns capture and
// publication for this target. Fast input can replace the pending request.
func (s *Service) queueCheckpoint(target *runtimeTarget, policy AgentPolicy, controlID, action string) {
	if !policy.View || s.history.profile == nil || target.agentTurn.checkAuthority == nil {
		return
	}
	capture := &target.historyCapture
	policy.AllowedOrigins = slices.Clone(policy.AllowedOrigins)
	capture.pending = &checkpointAttempt{
		policy: policy, turn: target.agentTurn, controlID: controlID,
		action: action, revision: capture.revision,
	}
	if capture.running {
		return
	}
	// Serialize worker admission with shutdown. Never hold the service
	// lock during a read, encryption, authority check or disk operation.
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.historyCtx.Err() != nil {
		capture.pending = nil
		return
	}
	capture.running = true
	s.historyWorkers.Go(func() { s.captureTargetHistory(target) })
}

// Stop publishing into this owner's profile before a replacement opens
// the same files. A disconnected viewer does not stop a browser owner.
func (s *Service) stopHistory() {
	s.mu.Lock()
	s.cancelHistory()
	s.mu.Unlock()
	s.historyWorkers.Wait()
}

func (s *Service) captureTargetHistory(target *runtimeTarget) {
	for {
		target.mu.Lock()
		capture := &target.historyCapture
		attempt := capture.pending
		capture.pending = nil
		if attempt == nil || s.historyCtx.Err() != nil {
			capture.running = false
			target.mu.Unlock()
			return
		}
		browser, hasCapture := target.browser.(screenshotBrowser)
		if !hasCapture || !s.canCapture(target, attempt) {
			target.mu.Unlock()
			continue
		}
		checkAuthority := attempt.turn.checkAuthority
		target.mu.Unlock()

		ctx, cancel := context.WithDeadline(driver.WithWorkspaceControl(s.historyCtx, attempt.controlID),
			attempt.policy.ExpiresAt)
		captureCtx, endCapture := context.WithTimeout(ctx, checkpointCaptureTimeout)
		image, config := takeHistoryScreenshot(captureCtx, browser)
		capturedAt := s.now().UTC()
		endCapture()
		if ctx.Err() != nil {
			cancel()
			continue
		}
		authorityCtx, endAuthority := context.WithTimeout(ctx, checkpointCaptureTimeout)
		revoked, err := checkAuthority(authorityCtx)
		authorityValid := err == nil && !revoked && authorityCtx.Err() == nil
		endAuthority()
		cancel()

		target.mu.Lock()
		current := s.canCapture(target, attempt)
		target.mu.Unlock()
		if current && authorityValid {
			entry := HistoryCheckpoint{
				ID: uuid.New(), AgentRunID: attempt.policy.RunID, ControlID: attempt.controlID,
				Action: attempt.action, CapturedAt: capturedAt,
				Availability: config.availability, Width: config.width, Height: config.height,
			}
			storeCtx, endStore := context.WithTimeout(s.historyCtx, maintenanceTimeout)
			err := s.history.save(storeCtx, target.owner, target.id, entry, image)
			endStore()
			if err != nil && !errors.Is(err, context.Canceled) {
				s.log.WithField("target_id", target.id).Warn("Browser history checkpoint could not be saved")
			}
		}

		select {
		case <-s.historyCtx.Done():
		case <-time.After(checkpointCadence):
		}
	}
}

func (s *Service) canCapture(target *runtimeTarget, attempt *checkpointAttempt) bool {
	return target.agentTurn == attempt.turn && target.historyCapture.revision == attempt.revision &&
		target.matchesAgent(s.now(), attempt.policy.RunBinding, attempt.controlID) &&
		matchesAgentScope(attempt.turn.policy, attempt.policy)
}

type checkpointImage struct {
	availability  string
	width, height int
}

func takeHistoryScreenshot(ctx context.Context, browser screenshotBrowser) ([]byte, checkpointImage) {
	result, err := browser.CaptureScreenshotWithOptions(ctx, &driver.CaptureScreenshotRequest{
		Format: "jpeg", Quality: 65, HistoryRedaction: true,
	})
	if err != nil {
		var provider *driver.Error
		if errors.As(err, &provider) && provider.Status == http.StatusForbidden {
			return nil, checkpointImage{availability: checkpointWithheld}
		}
		return nil, checkpointImage{availability: checkpointUnavailable}
	}
	if result == nil || !result.HistoryRedacted {
		return nil, checkpointImage{availability: checkpointWithheld}
	}
	if result.MediaType != "image/jpeg" || len(result.Data) > base64.StdEncoding.EncodedLen(checkpointFrameLimit) {
		return nil, checkpointImage{availability: checkpointUnavailable}
	}
	image, err := base64.StdEncoding.DecodeString(result.Data)
	if err != nil || len(image) > checkpointFrameLimit {
		return nil, checkpointImage{availability: checkpointUnavailable}
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(image))
	if err != nil {
		return nil, checkpointImage{availability: checkpointUnavailable}
	}
	return image, checkpointImage{availability: checkpointAvailable, width: config.Width, height: config.Height}
}
