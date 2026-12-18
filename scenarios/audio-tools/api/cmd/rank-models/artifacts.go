package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"audio-tools/internal/modelcatalog"
	"audio-tools/internal/sttengine"
	"github.com/vrooli/binaryfetch"
)

type dataArtifactTarget struct {
	SizeBytes       int64                   `json:"size_bytes"`
	Name            string                  `json:"name"`
	Group           string                  `json:"group"`
	AcquisitionMode string                  `json:"acquisition_mode"`
	Acquisition     binaryfetch.Acquisition `json:"acquisition"`
}

// artifactFacts reads the same acquisition target contract as the resource
// owner. It can identify an output file or an explicitly pinned output tree.
func artifactFacts(root string, model modelcatalog.Model, host modelcatalog.Platform) (modelcatalog.ArtifactFacts, error) {
	ref := model.Artifact
	raw, err := os.ReadFile(filepath.Join(root, "resources", ref.Resource, "resource.json"))
	if err != nil {
		return modelcatalog.ArtifactFacts{}, fmt.Errorf("read %s owner manifest: %w", ref.Resource, err)
	}
	var manifest struct {
		Name           string `json:"name"`
		ManagedService struct {
			Acquisition binaryfetch.Acquisition `json:"acquisition"`
			Artifact    struct {
				PlatformDigests map[string]string `json:"sha256_by_platform"`
				SHA256          string            `json:"sha256"`
			} `json:"artifact"`
			DataArtifacts []dataArtifactTarget `json:"data_artifacts"`
		} `json:"managed_service"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return modelcatalog.ArtifactFacts{}, fmt.Errorf("decode %s owner manifest: %w", ref.Resource, err)
	}
	if manifest.Name != ref.Resource {
		return modelcatalog.ArtifactFacts{}, fmt.Errorf("owner manifest identifies %q instead of %q", manifest.Name, ref.Resource)
	}
	for _, artifact := range manifest.ManagedService.DataArtifacts {
		if artifact.Name != ref.Name {
			continue
		}
		target, err := resolveDataTarget(artifact.Acquisition, host)
		if err != nil {
			return modelcatalog.ArtifactFacts{}, err
		}
		digest := target.ArtifactSHA256
		facts := modelcatalog.ArtifactFacts{
			SHA256: digest, NativeStreaming: supportsNativeStreaming(model),
			OfflineBatch: model.BatchAdapterID != "" || (model.Runtime == "whisper.cpp" && ref.Resource == "whisper"),
		}
		if rawDataTarget(artifact.Acquisition, target) {
			if digest == "" {
				facts.SHA256 = target.SHA256
			}
		}
		peak, err := boundedDataReservation(artifact, target)
		if err != nil {
			return modelcatalog.ArtifactFacts{}, err
		}
		facts.MinimumPeakDiskBytes = uint64(peak)
		if artifact.Group != "" {
			groupPeak, err := selectedDataGroupReservation(manifest.ManagedService.DataArtifacts, artifact.Group, host)
			if err != nil {
				return modelcatalog.ArtifactFacts{}, err
			}
			facts.MinimumPeakDiskBytes = max(facts.MinimumPeakDiskBytes, groupPeak)
		}
		facts.RequiredDataPeakDiskBytes = requiredDataReservation(manifest.ManagedService.DataArtifacts, artifact.Group, host)
		if facts.SHA256 == "" {
			return modelcatalog.ArtifactFacts{}, fmt.Errorf("resolved acquisition target has no pinned output digest")
		}
		fallback := manifest.ManagedService.Artifact.PlatformDigests[host.OS+"-"+host.Arch]
		if fallback == "" && len(manifest.ManagedService.Artifact.PlatformDigests) == 0 {
			fallback = manifest.ManagedService.Artifact.SHA256
		}
		target, runtimeErr := resolveRuntimeTarget(manifest.ManagedService.Acquisition, host)
		if runtimeErr == nil {
			facts.RuntimeSHA256 = target.ArtifactSHA256
			if facts.RuntimeSHA256 == "" {
				facts.RuntimeSHA256 = fallback
			}
			facts.FreshInstallPeakDiskBytes, facts.FreshInstallIssue = freshInstallReservation(
				manifest.ManagedService.Acquisition, target, facts.RuntimeSHA256, facts.RequiredDataPeakDiskBytes)
		} else {
			facts.FreshInstallIssue = "owner runtime target: " + runtimeErr.Error()
		}
		return facts, nil
	}
	return modelcatalog.ArtifactFacts{}, fmt.Errorf("owner manifest does not declare artifact %q", ref.Name)
}

func resolveDataTarget(acquisition binaryfetch.Acquisition, host modelcatalog.Platform) (binaryfetch.AcquisitionTarget, error) {
	return resolveTargetWithKnownFacts(acquisition, binaryfetch.Facts{"os": host.OS, "arch": host.Arch})
}

func rawDataTarget(acquisition binaryfetch.Acquisition, target binaryfetch.AcquisitionTarget) bool {
	return acquisition.EffectiveKind(target) == "url" && (target.Archive == "" || target.Archive == "none") && !target.IsDir()
}

func rawDataReservation(artifact dataArtifactTarget, target binaryfetch.AcquisitionTarget) (int64, error) {
	size := target.DownloadBytes
	if artifact.SizeBytes > 0 {
		if size > 0 && size != artifact.SizeBytes {
			return 0, fmt.Errorf("installed size differs from the pinned raw download size")
		}
		size = artifact.SizeBytes
	}
	if size == 0 {
		return 0, nil
	}
	return binaryfetch.PlanRawManagedDataFile(size)
}

// A compressed archive's checksum identifies the download, not the installed
// model. A shortlist needs the installed digest and explicit extraction caps.
func boundedDataReservation(artifact dataArtifactTarget, target binaryfetch.AcquisitionTarget) (int64, error) {
	if rawDataTarget(artifact.Acquisition, target) {
		return rawDataReservation(artifact, target)
	}
	if artifact.Acquisition.EffectiveKind(target) != "url" || target.Archive == "" || target.Archive == "none" ||
		target.SHA256 == "" || target.ArtifactSHA256 == "" || target.DownloadBytes <= 0 || target.MaxExpandedBytes <= 0 || target.MaxEntries <= 0 {
		return 0, nil
	}
	installed, staging, err := binaryfetch.PlanArchivedManagedData(target.DownloadBytes, target.MaxExpandedBytes, target.MaxEntries, !target.IsDir() && target.Archive != binaryfetch.SingleZstdFile)
	if err != nil {
		return 0, err
	}
	if installed > math.MaxInt64-staging {
		return 0, fmt.Errorf("managed data peak exceeds the supported byte range")
	}
	return installed + staging, nil
}

// selectedDataGroupReservation conservatively sums the peaks of a multi-file
// group. The owner may reuse staging space across successive files.
func selectedDataGroupReservation(declarations []dataArtifactTarget, group string, host modelcatalog.Platform) (uint64, error) {
	var members []dataArtifactTarget
	for _, declaration := range declarations {
		if declaration.Group == group {
			members = append(members, declaration)
		}
	}
	if len(members) <= 1 {
		return 0, nil
	}
	var total int64
	for _, member := range members {
		target, err := resolveDataTarget(member.Acquisition, host)
		if err != nil {
			return 0, fmt.Errorf("resolve data group %q member %q: %w", group, member.Name, err)
		}
		peak, err := boundedDataReservation(member, target)
		if err != nil {
			return 0, fmt.Errorf("bound data group %q member %q: %w", group, member.Name, err)
		}
		if peak <= 0 || total > math.MaxInt64-peak {
			return 0, fmt.Errorf("data group %q member %q lacks a usable disk bound", group, member.Name)
		}
		total += peak
	}
	return uint64(total), nil
}

// requiredDataReservation counts eager artifacts and the selected on-demand group.
// It excludes runtime staging. One unbounded required artifact makes the sum unknown.
func requiredDataReservation(declarations []dataArtifactTarget, group string, host modelcatalog.Platform) uint64 {
	var total int64
	for _, artifact := range declarations {
		if artifact.AcquisitionMode == "on-demand" && (group == "" || artifact.Group != group) {
			continue
		}
		target, err := resolveDataTarget(artifact.Acquisition, host)
		if err != nil || target.SHA256 == "" {
			return 0
		}
		peak, err := boundedDataReservation(artifact, target)
		if err != nil || peak == 0 || total > math.MaxInt64-peak {
			return 0
		}
		total += peak
	}
	return uint64(total)
}

func supportsNativeStreaming(model modelcatalog.Model) bool {
	registry := sttengine.Default()
	for _, id := range model.EngineIDs {
		engine, ok := registry.Engine(id)
		if ok && engine.Resource == model.Artifact.Resource && engine.Provides.NativeStreaming {
			return true
		}
	}
	return false
}

// resolveRuntimeTarget refuses device-dependent targets when the request cannot
// distinguish them. A CPU tier explicitly selects the force-CPU policy.
func resolveRuntimeTarget(acquisition binaryfetch.Acquisition, host modelcatalog.Platform) (binaryfetch.AcquisitionTarget, error) {
	facts := binaryfetch.Facts{"os": host.OS, "arch": host.Arch}
	if !host.Accelerated {
		facts[binaryfetch.FactOperatorAccelPreference] = "force_cpu"
	}
	return resolveTargetWithKnownFacts(acquisition, facts)
}

// Stop at the first possible owner target. A later definite match cannot
// resolve an earlier target that depends on facts the request does not carry.
func resolveTargetWithKnownFacts(acquisition binaryfetch.Acquisition, facts binaryfetch.Facts) (binaryfetch.AcquisitionTarget, error) {
	for _, target := range acquisition.Targets {
		if strings.TrimSpace(target.Channel) != "" {
			continue
		}
		projection := target
		projection.When = map[string]string{}
		for name, value := range target.When {
			if _, known := facts[name]; known {
				projection.When[name] = value
			}
		}
		_, err := (binaryfetch.Acquisition{Targets: []binaryfetch.AcquisitionTarget{projection}}).Resolve(facts)
		if _, unmatched := err.(*binaryfetch.NoMatchingTargetError); unmatched {
			continue
		}
		_, unsupported := err.(*binaryfetch.UnsupportedError)
		if (err == nil || unsupported) && len(projection.When) != len(target.When) {
			return binaryfetch.AcquisitionTarget{}, fmt.Errorf("target requires additional device facts")
		}
		return target, err
	}
	return binaryfetch.AcquisitionTarget{}, &binaryfetch.NoMatchingTargetError{}
}

func freshInstallReservation(acquisition binaryfetch.Acquisition, target binaryfetch.AcquisitionTarget, digest string, dataPeak uint64) (uint64, string) {
	if digest == "" {
		return 0, "owner runtime target has no pinned output digest"
	}
	runtimePeak, err := runtimeReservation(acquisition, target)
	if err != nil {
		return 0, err.Error()
	}
	if dataPeak == 0 {
		return 0, "required model data has no complete staging bound"
	}
	if dataPeak > math.MaxInt64-runtimePeak {
		return 0, "runtime and model data reservation overflows"
	}
	return runtimePeak + dataPeak, ""
}

// runtimeReservation recognizes only owner-declared sizes for supported target
// shapes. Composed recipes report the first step with no verified write bound.
func runtimeReservation(acquisition binaryfetch.Acquisition, target binaryfetch.AcquisitionTarget) (uint64, error) {
	if target.Auth != nil {
		return 0, fmt.Errorf("authenticated runtime targets have no offline staging bound")
	}
	switch kind := acquisition.EffectiveKind(target); kind {
	case "composed":
		plan, err := binaryfetch.PlanCompositionCapacity(target.Compose)
		return uint64(plan.PeakBytes), err
	case "url":
		if target.SHA256 == "" {
			return 0, fmt.Errorf("runtime download has no pinned checksum")
		}
		expanded := int64(0)
		if target.Archive != "" && target.Archive != "none" {
			if target.MaxExpandedBytes <= 0 || target.MaxEntries <= 0 {
				return 0, fmt.Errorf("runtime archive lacks pinned expansion and entry limits")
			}
			expanded = target.MaxExpandedBytes
		} else if target.IsDir() {
			return 0, fmt.Errorf("runtime directory has no archive expansion bound")
		}
		peak, err := binaryfetch.PlanManagedRuntimePeak(target.DownloadBytes, expanded)
		return uint64(peak), err
	default:
		return 0, fmt.Errorf("runtime acquisition kind %q has no verified staging bound", kind)
	}
}
