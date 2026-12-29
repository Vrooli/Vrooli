package validation

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestJoinChecksHostPortabilityMatrix(t *testing.T) {
	now := time.Now()
	for name, details := range map[string]map[string]any{
		"complete":       completeHostMatrixDetails(false),
		"incomplete":     {},
		"no-accelerator": {"d1_cpu": map[string]any{"state": "available", "inference": "passed"}, "d2": map[string]any{"state": "available", "inference": "passed"}},
		"unavailable":    {"d2": map[string]any{"state": "unavailable", "inference": "not_run"}},
	} {
		item := ownerReceipt(t, now, name, "current", "host-portability")
		item.Kind = experimentv1.QualificationEvidenceKind_QUALIFICATION_EVIDENCE_KIND_DEVICE
		editOwnerReceipt(t, item, func(doc map[string]any) { doc["details"] = details })
		report := assessReceipts([]*experimentv1.QualificationEvidence{item}, "current", now)
		if name == "complete" {
			require.NotContains(t, report.Missing, "host-portability")
		} else {
			require.Contains(t, report.Missing, "host-portability", name)
		}
	}
}

func TestJoinRejectsPriorTargetRevision(t *testing.T) {
	now := time.Now()
	item := ownerReceipt(t, now, "prior", "current", "dictation-trust")
	editOwnerReceipt(t, item, func(doc map[string]any) { doc["target_revision"] = "portable-voice-v1" })
	report := assessReceipts([]*experimentv1.QualificationEvidence{item}, "current", now)
	require.Empty(t, report.Rows)
	require.Equal(t, 1, report.Excluded["unrelated_or_invalid"])
}

func TestHostPortabilityReceiptRequiresMatchingPassedCells(t *testing.T) {
	valid := func() map[string]any {
		return map[string]any{"details": completeHostMatrixDetails(false)}
	}
	require.True(t, hostPortabilityMatrixComplete(valid()))
	for name, mutate := range map[string]func(map[string]any){
		"missing details": func(e map[string]any) { delete(e, "details") },
		"D1 CPU unavailable": func(e map[string]any) {
			e["details"].(map[string]any)["d1_cpu"].(map[string]any)["state"] = "unavailable"
		},
		"D1 CPU not run": func(e map[string]any) {
			e["details"].(map[string]any)["d1_cpu"].(map[string]any)["inference"] = "not_run"
		},
		"D1 CPU wrong model": func(e map[string]any) {
			e["details"].(map[string]any)["d1_cpu"].(map[string]any)["model_id"] = "whisper-large"
		},
		"accelerator missing": func(e map[string]any) { delete(e["details"].(map[string]any), "d1_accelerator") },
		"accelerator wrong engine": func(e map[string]any) {
			e["details"].(map[string]any)["d1_accelerator"].(map[string]any)["engine_id"] = "whisper-local"
		},
		"accelerator missing model": func(e map[string]any) {
			delete(e["details"].(map[string]any)["d1_accelerator"].(map[string]any), "model_id")
		},
		"accelerator wrong model": func(e map[string]any) {
			e["details"].(map[string]any)["d1_accelerator"].(map[string]any)["model_id"] = "kyutai-stt-1b-en-fr"
		},
		"D2 unavailable": func(e map[string]any) { e["details"].(map[string]any)["d2"].(map[string]any)["state"] = "unavailable" },
		"D2 wrong route": func(e map[string]any) {
			e["details"].(map[string]any)["d2"].(map[string]any)["selected_route"] = "other"
		},
		"D2 missing model": func(e map[string]any) { delete(e["details"].(map[string]any)["d2"].(map[string]any), "model_id") },
		"D1 CPU missing product path": func(e map[string]any) {
			delete(e["details"].(map[string]any)["d1_cpu"].(map[string]any), "product_path_receipt")
		},
		"D1 CPU missing browser version": func(e map[string]any) {
			delete(e["details"].(map[string]any)["d1_cpu"].(map[string]any), "browser_version")
		},
		"D1 CPU mismatched artifact": func(e map[string]any) {
			e["details"].(map[string]any)["d1_cpu"].(map[string]any)["product_path_receipt"].(map[string]any)["artifact_ref"] = "other"
		},
		"D2 wrong constrained CPU limit": func(e map[string]any) { e["details"].(map[string]any)["d2"].(map[string]any)["resource_cpu_limit"] = 4 },
		"D2 wrong constrained memory limit": func(e map[string]any) {
			e["details"].(map[string]any)["d2"].(map[string]any)["resource_memory_limit_bytes"] = int64(2 * 1024 * 1024 * 1024)
		},
		"D2 non-specific host": func(e map[string]any) {
			e["details"].(map[string]any)["d2"].(map[string]any)["device_identity"] = "unknown"
		},
	} {
		t.Run(name, func(t *testing.T) {
			envelope := valid()
			mutate(envelope)
			require.False(t, hostPortabilityMatrixComplete(envelope))
		})
	}
}

func TestHostPortabilityAllowsOnlyProvenUnavailableAcceleratorWithProductFallback(t *testing.T) {
	details := completeHostMatrixDetails(true)
	receipt := map[string]any{"details": details}
	require.True(t, hostPortabilityMatrixComplete(receipt))

	for name, mutate := range map[string]func(map[string]any){
		"inventory only":     func(d map[string]any) { delete(d["d1_accelerator"].(map[string]any), "fallback_product_path") },
		"missing reason":     func(d map[string]any) { delete(d["d1_accelerator"].(map[string]any), "reason") },
		"failed inference":   func(d map[string]any) { d["d1_accelerator"].(map[string]any)["inference"] = "failed" },
		"missing provenance": func(d map[string]any) { delete(d["d1_accelerator"].(map[string]any), "browser_version") },
		"artifact mismatch": func(d map[string]any) {
			d["d1_accelerator"].(map[string]any)["fallback_product_path"].(map[string]any)["artifact_ref"] = "other"
		},
		"wrong fallback": func(d map[string]any) {
			d["d1_accelerator"].(map[string]any)["fallback_product_path"].(map[string]any)["engine_id"] = "inventory-only"
		},
		"fallback not visible": func(d map[string]any) {
			d["d1_accelerator"].(map[string]any)["fallback_product_path"].(map[string]any)["visible_fallback"] = false
		},
		"unavailable Kyutai revision missing": func(d map[string]any) {
			delete(d["d1_accelerator"].(map[string]any), "model_revision")
		},
		"unavailable Kyutai engine version missing": func(d map[string]any) {
			delete(d["d1_accelerator"].(map[string]any), "engine_version")
		},
		"fallback missing transcript artifact": func(d map[string]any) {
			delete(d["d1_accelerator"].(map[string]any)["fallback_product_path"].(map[string]any), "visible_transcript_ref")
		},
		"fallback digest mismatch": func(d map[string]any) {
			d["d1_accelerator"].(map[string]any)["fallback_product_path"].(map[string]any)["artifact_sha256"] = strings.Repeat("d", 64)
		},
	} {
		t.Run(name, func(t *testing.T) {
			copy, err := json.Marshal(details)
			require.NoError(t, err)
			var cloned map[string]any
			require.NoError(t, json.Unmarshal(copy, &cloned))
			mutate(cloned)
			require.False(t, hostPortabilityMatrixComplete(map[string]any{"details": cloned}))
		})
	}
}

func completeHostMatrixDetails(unavailableAccelerator bool) map[string]any {
	cell := func(profile, engine, model, route, accelerator, artifact, digest, transcript string, cpuLimit int64, memoryLimit int64) map[string]any {
		productPath := map[string]any{
			"outcome": "passed", "engine_id": engine, "model_id": model, "selected_route": route,
			"artifact_ref": artifact, "artifact_sha256": digest, "visible_transcript_ref": transcript,
		}
		return map[string]any{
			"profile_id": profile, "state": "available", "inference": "passed",
			"engine_id": engine, "model_id": model, "selected_route": route,
			"os": "linux", "os_version": "Linux 6.8.0", "architecture": "amd64",
			"browser": "Chromium", "browser_version": "150.0.0.0", "device_identity": "named-d1-d2-host",
			"cpu_count": 8, "memory_total_bytes": int64(16 * 1024 * 1024 * 1024), "accelerator_identity": accelerator,
			"engine_version": "engine-v1", "model_revision": "sha256:model-revision",
			"artifact_ref": artifact, "artifact_sha256": digest,
			"resource_cpu_limit": cpuLimit, "resource_memory_limit_bytes": memoryLimit,
			"product_path": "Dictation Studio microphone input", "product_path_status": "passed",
			"product_path_receipt": productPath,
		}
	}
	d1CPUArtifact, d1GPUArtifact, d2Artifact := "d1-cpu", "d1-accelerator", "d2-constrained"
	d1CPUDigest, d1GPUDigest, d2Digest := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	details := map[string]any{
		"d1_cpu":         cell("D1-linux-amd64-cpu", "whisper-local", "whisper-small", "whisper.cpp-cpu", "none", d1CPUArtifact, d1CPUDigest, "trace:d1-cpu", 0, 0),
		"d1_accelerator": cell("D1-linux-amd64-accelerator", "kyutai", "kyutai/stt-1b-en_fr", "kyutai", "NVIDIA GPU named device", d1GPUArtifact, d1GPUDigest, "trace:d1-accelerator", 0, 0),
		"d2":             cell("D2-linux-amd64-constrained", "sherpa-streaming", "sherpa-onnx-streaming-zipformer-en-2023-06-26", "sherpa-streaming-zipformer-en-2023-06-26", "none", d2Artifact, d2Digest, "trace:d2", 2, 4*1024*1024*1024),
	}
	if unavailableAccelerator {
		fallback := map[string]any{
			"outcome": "passed", "engine_id": "sherpa-streaming",
			"model_id":       "sherpa-onnx-streaming-zipformer-en-2023-06-26",
			"selected_route": "sherpa-streaming-zipformer-en-2023-06-26", "visible_fallback": true,
			"visible_transcript_ref": "trace:d1-fallback", "artifact_ref": d1GPUArtifact,
			"artifact_sha256": d1GPUDigest, "engine_version": "sherpa-v1.13.2", "model_revision": "sha256:sherpa-model",
		}
		accelerator := details["d1_accelerator"].(map[string]any)
		accelerator["state"] = "unavailable"
		accelerator["inference"] = "not_run"
		accelerator["reason"] = "no accelerator device assigned"
		accelerator["accelerator_identity"] = "none"
		accelerator["fallback_product_path"] = fallback
	}
	return details
}

func TestCompositeRequiredRowsMatchCurrentSetpointInventory(t *testing.T) {
	wantRows := []string{
		"dictation-trust", "provider-parity", "speaker-policy", "provider-evidence", "mobile-recovery",
		"interactive-latency", "corpus-quality", "owned-settlement", "explicit-routing", "host-portability",
		"private-lifecycle", "acceptance-integrity", "desktop-dictation-parity", "adapter-maintainability",
		"efficient-model-selection", "advanced-voice-workflows", "standalone-offer-upgrade", "offline-install-lifecycle",
	}
	require.ElementsMatch(t, wantRows, compositeRequiredRows)
	now := time.Now().UTC()
	require.False(t, assessReceipts(nil, "current", now).complete())
	var items []*experimentv1.QualificationEvidence
	for _, row := range wantRows {
		item := ownerReceipt(t, now.Add(-time.Hour), "source-"+row, "current", row)
		switch row {
		case "host-portability":
			item.Kind = experimentv1.QualificationEvidenceKind_QUALIFICATION_EVIDENCE_KIND_DEVICE
			editOwnerReceipt(t, item, func(doc map[string]any) { doc["details"] = completeHostMatrixDetails(false) })
		case "corpus-quality":
			item.Kind = experimentv1.QualificationEvidenceKind_QUALIFICATION_EVIDENCE_KIND_CORPUS_QUALITY
			editOwnerReceipt(t, item, func(doc map[string]any) {
				doc["quality_measurement"] = map[string]any{
					"schema_version": "corpus-quality-subgroups-v3", "passed": true,
					"corpus":        map[string]any{"eligible": true, "revision": "voice-pilot-en-v1"},
					"provider_cell": map[string]any{"capability": "stt", "policy_profile": "policy-v1", "engine_id": item.EngineId, "model_id": item.ModelId, "strategy": item.Strategy},
				}
			})
		}
		items = append(items, item)
	}
	require.False(t, assessReceipts(items[1:], "current", now).complete())
	report := assessReceipts(items, "current", now)
	require.True(t, report.complete(), report.Missing)
	machine, err := report.machineJSON()
	require.NoError(t, err)
	var envelope map[string]any
	require.NoError(t, json.Unmarshal(machine, &envelope))
	require.Equal(t, "D1", envelope["device_profile"])
	require.Equal(t, envelope["device_profile"], envelope["provider_cell"].(map[string]any)["device_profile"])
	require.Contains(t, string(machine), now.Add(-time.Hour).Format(time.RFC3339Nano))
	require.Contains(t, string(machine), "source-dictation-trust")
	composite := &experimentv1.QualificationEvidence{EngineId: "acceptance-join", Strategy: "composite", Passed: true, ArtifactRef: "join", ObservedAt: timestamppb.New(now), MachineJson: string(machine)}
	expired := assessReceipts(append(items, composite), "current", now.Add(23*time.Hour+time.Nanosecond))
	require.Empty(t, expired.Rows)
	require.Equal(t, 1, expired.Excluded["composite_or_missing"])
	require.Equal(t, len(wantRows), expired.Excluded["outside_time_window"])
	items[0].Passed = false
	require.False(t, assessReceipts(items, "current", now).complete())
}

func TestHostPortabilityDetailsDoNotPromoteAvailableInventoryToInference(t *testing.T) {
	details := hostPortabilityDetails(map[string]*sttv1.EngineInfo{
		"whisper-local": {Id: "whisper-local", Available: true, Verdict: "selected"},
		"kyutai":        {Id: "kyutai", Available: true, Verdict: "selected"},
	}, d1CPUUnavailable("test not run"), d2Unavailable("test unavailable"))
	require.False(t, hostPortabilityMatrixComplete(map[string]any{"details": details}))
	require.Equal(t, true, details["engine_inventory"].(map[string]any)["whisper-local"].(map[string]any)["available"])
	require.Equal(t, "not_run", details["d1_cpu"].(map[string]any)["inference"])
	require.Equal(t, "unavailable", details["d1_cpu"].(map[string]any)["state"])
}

func TestHostPortabilityDetailsStillRecordReceiptWhenEnginesAreAbsent(t *testing.T) {
	details := hostPortabilityDetails(map[string]*sttv1.EngineInfo{}, d1CPUUnavailable("test not run"), d2Unavailable("test unavailable"))
	require.Empty(t, details["engine_inventory"])
	require.Equal(t, "not_run", details["d1_cpu"].(map[string]any)["inference"])
	require.Equal(t, "not_run", details["d1_accelerator"].(map[string]any)["inference"])
	require.Equal(t, "Kyutai engine is absent from the live engine inventory", details["d1_accelerator"].(map[string]any)["reason"])
	require.False(t, hostPortabilityMatrixComplete(map[string]any{"details": details}))
}

func TestUnavailableAcceleratorDiagnosticsNameObservedFallbackWithoutPromotion(t *testing.T) {
	details := hostPortabilityDetails(map[string]*sttv1.EngineInfo{
		"kyutai":           {Id: "kyutai", Available: false, Verdict: "rejected", Reason: "not_serviceable: provider health reports unavailable"},
		"sherpa-streaming": {Id: "sherpa-streaming", Available: true, Verdict: "selected"},
	}, d1CPUUnavailable("not run"), d2Unavailable("not run"))
	accelerator := details["d1_accelerator"].(map[string]any)
	require.Equal(t, "not_serviceable: provider health reports unavailable", accelerator["reason"])
	require.Equal(t, "sherpa-streaming", accelerator["fallback_candidate"])
	require.Equal(t, true, accelerator["fallback_available"])
	require.Equal(t, "not_run", accelerator["inference"])
	require.False(t, hostPortabilityMatrixComplete(map[string]any{"details": details}))
}

func TestD2InferenceDoesNotPromoteWholeMatrixWithoutD1Cells(t *testing.T) {
	for _, result := range []map[string]any{
		d2Unavailable("cached image unavailable"),
		{"state": "available", "inference": "passed", "selected_route": "sherpa-streaming-zipformer-en-2023-06-26"},
	} {
		details := hostPortabilityDetails(map[string]*sttv1.EngineInfo{"sherpa-streaming": {Id: "sherpa-streaming", Available: true}}, d1CPUUnavailable("test not run"), result)
		d2 := details["d2"].(map[string]any)
		require.Equal(t, "sherpa-streaming-zipformer-en-2023-06-26", d2["selected_route"])
		require.False(t, hostPortabilityMatrixComplete(map[string]any{"details": details}))
	}
}

func TestD1CPUInferencePassDoesNotCompleteMatrixWithoutAccelerator(t *testing.T) {
	d1CPU := map[string]any{"engine_id": "whisper-local", "model_id": "whisper-small", "state": "available", "inference": "passed"}
	details := hostPortabilityDetails(map[string]*sttv1.EngineInfo{}, d1CPU, d2Unavailable("test unavailable"))
	require.Equal(t, "whisper-local", details["d1_cpu"].(map[string]any)["engine_id"])
	require.False(t, hostPortabilityMatrixComplete(map[string]any{"details": details}))
}

func TestD2PeakMemoryReceiptRequiresMeasuredCgroupValue(t *testing.T) {
	require.EqualValues(t, 123456, parseD2PeakMemory("PASS\nD2_MEMORY_PEAK_BYTES=123456\n"))
	require.Zero(t, parseD2PeakMemory("PASS\nD2_MEMORY_PEAK_BYTES=unavailable\n"))
	require.Zero(t, parseD2PeakMemory("PASS\n"))
}

func TestD2SherpaUsesAndReportsInt8ModelArtifacts(t *testing.T) {
	require.Equal(t, []string{
		"encoder-epoch-99-avg-1-chunk-16-left-128.int8.onnx",
		"decoder-epoch-99-avg-1-chunk-16-left-128.int8.onnx",
		"joiner-epoch-99-avg-1-chunk-16-left-128.int8.onnx",
		"tokens.txt",
	}, d2SherpaInt8ModelFiles)
	require.Equal(t, "/models/asr/"+d2SherpaInt8ModelFiles[0], d2SherpaModelPath(d2SherpaInt8ModelFiles[0]))
	require.Equal(t, "/models/asr/"+d2SherpaInt8ModelFiles[3], d2SherpaModelPath(d2SherpaInt8ModelFiles[3]))
}
