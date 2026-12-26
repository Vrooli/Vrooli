package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/conformance"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type ConformanceChapterResult struct {
	ID          string               `json:"id"`
	Purpose     string               `json:"purpose"`
	Expected    string               `json:"expected"`
	Disposition string               `json:"disposition"`
	Message     string               `json:"message"`
	DurationMS  int64                `json:"duration_ms"`
	Evidence    []evidence.Reference `json:"evidence,omitempty"`
}

type AndroidCapabilitySelfTestResult struct {
	PlanID        string                     `json:"plan_id"`
	DeviceID      string                     `json:"device_id"`
	Serial        string                     `json:"serial,omitempty"`
	HostNodeID    string                     `json:"host_node_id,omitempty"`
	RunID         string                     `json:"run_id"`
	Disposition   string                     `json:"disposition"`
	Reason        string                     `json:"reason,omitempty"`
	EvidenceClass string                     `json:"evidence_class,omitempty"`
	Chapters      []ConformanceChapterResult `json:"chapters"`
	Verdict       *commonv1.TargetVerdict    `json:"verdict,omitempty"`
}

func (s *Service) AndroidCapabilitySelfTestPlan() conformance.Plan {
	return conformance.AndroidCapabilityPlan()
}

func (s *Service) RunAndroidCapabilitySelfTest(ctx context.Context, deviceID, actor, leaseToken string) (AndroidCapabilitySelfTestResult, error) {
	plan := conformance.AndroidCapabilityPlan()
	result := AndroidCapabilitySelfTestResult{PlanID: plan.ID, DeviceID: deviceID, RunID: fmt.Sprintf("%s-%d", plan.ID, time.Now().UTC().UnixNano()), Disposition: "not_run", Chapters: make([]ConformanceChapterResult, 0, len(plan.Chapters))}
	var session Session
	var err error
	if leaseToken != "" {
		session, err = s.sessionToken(ctx, deviceID, leaseToken, false)
		if err != nil {
			return result, err
		}
	}
	record, found := s.devices.Get(deviceID)
	// A self-test names one target. A Bridge attachment can prove identity
	// for the verdict, but cannot grant a local ADB session.
	if !found && s.attached != nil && strings.TrimSpace(deviceID) != "" {
		_, _ = s.refreshInventory(ctx, inventoryScan{scope: "bridge", id: deviceID})
		record, found = s.devices.Get(deviceID)
	}
	if !found || record.ID != deviceID {
		result.Disposition = "unavailable"
		result.Reason = fmt.Sprintf("Android target %s is not present in device-control inventory", deviceID)
		result.Verdict = conformanceVerdict(result, nil)
		return result, nil
	}
	result.Serial = record.Serial
	result.HostNodeID = record.HostNodeID
	if (record.Kind != "" && record.Kind != "physical" && record.Kind != "emulator") || (record.StrategyID != "" && !localAndroidTarget(record)) {
		result.Disposition = "unavailable"
		result.Reason = fmt.Sprintf("Android capability self-test requires a local Android device or emulator. Check the connection for %s.", deviceID)
		result.Verdict = conformanceVerdict(result, nil)
		return result, nil
	}
	if localAndroidTarget(record) {
		if _, _, err := s.requireCurrentDeviceObservation(deviceID); err != nil {
			if _, err := s.ReconnectDevice(ctx, deviceID); err != nil {
				result.Disposition = "unavailable"
				result.Reason = "Reconnect the selected Android device before running the self-test."
				result.Verdict = conformanceVerdict(result, nil)
				return result, nil
			}
		}
	}
	if err := plan.Validate(); err != nil {
		result.Disposition, result.Reason = "failed", err.Error()
		result.Verdict = conformanceVerdict(result, nil)
		return result, nil
	}
	if _, ok := s.strategyForDevice(deviceID); !ok {
		result.Disposition = "unavailable"
		result.Reason = fmt.Sprintf("device-control strategy for %s is unavailable", deviceID)
		result.Verdict = conformanceVerdict(result, nil)
		return result, nil
	}

	if leaseToken == "" {
		session, err = s.AcquireContext(ctx, deviceID, actor, 15*time.Minute)
		if err != nil {
			return result, err
		}
		defer func() { _, _ = s.ReleaseContext(ctx, session.ID) }()
	}
	if err = s.checkLeaseAttachment(ctx, session); err != nil {
		result.Disposition, result.Reason = "failed", "The current device connection could not be authorized."
		result.Verdict = conformanceVerdict(result, nil)
		return result, nil
	}
	result.RunID = fmt.Sprintf("%s-%s", plan.ID, session.ID)
	if adapter, ok := s.strategyForFlow(deviceID, ""); ok {
		if declaration, err := strategy.DescribeInventory(ctx, adapter); err == nil {
			result.EvidenceClass = declaration.EvidenceClass
		}
	}

	allPassed := true
	var refs []evidence.Reference
	for _, chapter := range plan.Chapters {
		chapterResult := ConformanceChapterResult{ID: chapter.ID, Purpose: chapter.Purpose, Expected: chapter.Expected, Disposition: "not_run"}
		chapterStarted := time.Now()
		flowResult, runErr := s.execute(ctx, chapter.Flow(), deviceID, actor, session, false, false)
		chapterResult.DurationMS = time.Since(chapterStarted).Milliseconds()
		if runErr != nil {
			chapterResult.Disposition, chapterResult.Message = "failed", runErr.Error()
			allPassed = false
		} else {
			chapterResult.Disposition = flowResult.Disposition
			chapterResult.Message = chapter.Expected
			chapterResult.Evidence = append(chapterResult.Evidence, flowResult.Evidence...)
			refs = append(refs, flowResult.Evidence...)
			if flowResult.Disposition != "passed" {
				if flowResult.Disposition == "capability_gap" {
					chapterResult.Disposition = "unavailable"
					if len(flowResult.Chapters) > 0 {
						chapterResult.Message = flowResult.Chapters[0].Message
					}
				}
				allPassed = false
			}
		}
		result.Chapters = append(result.Chapters, chapterResult)
	}
	result.Disposition = "failed"
	if allPassed {
		result.Disposition = "passed"
	}
	finalizeAndroidSelfTest(&result, refs)
	result.Verdict = conformanceVerdict(result, refs)
	return result, nil
}

func finalizeAndroidSelfTest(result *AndroidCapabilitySelfTestResult, refs []evidence.Reference) {
	if result == nil || result.Disposition != "passed" {
		return
	}
	if len(refs) == 0 || strings.TrimSpace(result.EvidenceClass) == "" {
		result.Disposition = "failed"
		result.Reason = "self-test passed without an evidence class and checksum-bearing artifact reference"
	}
}

func conformanceVerdict(result AndroidCapabilitySelfTestResult, refs []evidence.Reference) *commonv1.TargetVerdict {
	disposition := commonv1.Disposition_DISPOSITION_FAILED
	if result.Disposition == "passed" {
		disposition = commonv1.Disposition_DISPOSITION_PASSED
	}
	protoRefs := make([]*commonv1.EvidenceRef, 0, len(refs))
	for _, ref := range refs {
		protoRefs = append(protoRefs, &commonv1.EvidenceRef{Producer: ref.Producer, ArtifactId: ref.ID, Kind: ref.Kind, Checksum: ref.Checksum, SizeBytes: ref.SizeBytes, CreatedAt: timestamppb.New(ref.CreatedAt)})
	}
	detail := fmt.Sprintf("device_id=%s serial=%s host_node_id=%s disposition=%s", result.DeviceID, result.Serial, result.HostNodeID, result.Disposition)
	if result.Reason != "" {
		detail += " reason=" + result.Reason
	}
	deviceKind := commonv1.DeviceKind_DEVICE_KIND_PHYSICAL
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(result.Serial)), "emulator-") {
		deviceKind = commonv1.DeviceKind_DEVICE_KIND_EMULATOR
	}
	target := &commonv1.EvidenceTarget{Ramp: "device-control", Platform: "android", Os: "Android", DeviceKind: deviceKind}
	if strings.TrimSpace(result.HostNodeID) != "" {
		node := result.HostNodeID
		target.BridgeNodeId = &node
	}
	return &commonv1.TargetVerdict{Target: target, Disposition: disposition, Refs: protoRefs, RunId: result.RunID, Detail: detail, EvidenceClass: result.EvidenceClass}
}
