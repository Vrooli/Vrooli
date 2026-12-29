package validation

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func ownerReceipt(t *testing.T, at time.Time, ref, build string, rows ...string) *experimentv1.QualificationEvidence {
	t.Helper()
	claims := map[string]any{}
	for _, row := range rows {
		claims[row] = map[string]any{"target_id": row, "target_revision": acceptanceTargetRevision, "method": "audio-tools-acceptance-v2",
			"receipt_reference": ref, "execution_lane": "native", "simulated_as_native": false, "in_band": true, "negative_controls_passed": true}
	}
	env := map[string]any{"target_revision": acceptanceTargetRevision, "method": "audio-tools-acceptance-v2", "cohort": "voice-pilot-en-v1", "build": build, "policy_revision": "policy-v1", "corpus_revision": "voice-pilot-en-v1", "device_profile": "D1", "execution_lane": "native", "simulated_as_native": false,
		"provider_cell": map[string]string{"engine_id": "whisper-local", "model_id": "whisper-small", "strategy": "vad_segment", "device_profile": "D1"}, "acceptance": claims}
	machine, err := json.Marshal(env)
	require.NoError(t, err)
	return &experimentv1.QualificationEvidence{EngineId: "whisper-local", ModelId: "whisper-small", Strategy: "vad_segment", PolicyProfile: "policy-v1",
		Kind: experimentv1.QualificationEvidenceKind_QUALIFICATION_EVIDENCE_KIND_BROWSER_PRODUCT_PATH, ObservedAt: timestamppb.New(at), Passed: true, ArtifactRef: ref, MachineJson: string(machine)}
}

func editOwnerReceipt(t *testing.T, item *experimentv1.QualificationEvidence, edit func(map[string]any)) {
	t.Helper()
	var doc map[string]any
	require.NoError(t, json.Unmarshal([]byte(item.MachineJson), &doc))
	edit(doc)
	payload, err := json.Marshal(doc)
	require.NoError(t, err)
	item.MachineJson = string(payload)
}

func TestJoinCannotEraseAFailedAttempt(t *testing.T) {
	now := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	const row = "dictation-trust"
	failed := ownerReceipt(t, now.Add(-time.Minute), "failed", "current", row)
	failed.Passed = false
	passed := ownerReceipt(t, now, "passed", "current", row)
	for _, items := range [][]*experimentv1.QualificationEvidence{{failed, passed}, {passed, failed}} {
		report := assessReceipts(items, "current", now)
		require.Len(t, report.Rows[row], 2)
		require.Contains(t, report.Missing, row)
		require.ElementsMatch(t, []string{"passed", "failed"}, []string{report.Rows[row][0].Result, report.Rows[row][1].Result})
	}
}

func TestJoinCannotMixBuildsOrProviderCells(t *testing.T) {
	now := time.Now()
	a := ownerReceipt(t, now, "a", "current", "dictation-trust")
	for _, name := range []string{"another build", "another model", "another device", "missing proof", "unknown lane", "wrong artifact", "future observation", "simulated as native"} {
		t.Run(name, func(t *testing.T) {
			b := ownerReceipt(t, now, "b", "current", "interactive-latency")
			editOwnerReceipt(t, b, func(doc map[string]any) {
				c := doc["provider_cell"].(map[string]any)
				claim := doc["acceptance"].(map[string]any)["interactive-latency"].(map[string]any)
				switch name {
				case "another build":
					doc["build"] = "old"
				case "another model":
					b.ModelId = "whisper-base"
					c["model_id"] = b.ModelId
				case "another device":
					c["device_profile"] = "D2"
					doc["device_profile"] = "D2"
				case "missing proof":
					delete(doc, "simulated_as_native")
				case "unknown lane":
					doc["execution_lane"] = "unknown"
				case "wrong artifact":
					claim["receipt_reference"] = "a"
				case "future observation":
					b.ObservedAt = timestamppb.New(now.Add(time.Minute))
				case "simulated as native":
					doc["simulated_as_native"] = true
				}
			})
			report := assessReceipts([]*experimentv1.QualificationEvidence{a, b}, "current", now)
			require.Contains(t, report.Missing, "interactive-latency")
			require.Equal(t, name == "another model" || name == "another device", report.Mixed)
			if !report.Mixed {
				require.NotContains(t, report.Missing, "dictation-trust")
			}
		})
	}
}
