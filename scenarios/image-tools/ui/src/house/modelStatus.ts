import type { CandidateModel, HostSummary, Model, ModelStorageCandidate } from "../api/models";
import { toolById } from "../api/tools.generated";

export function readinessLabel(candidate: CandidateModel): string {
  switch (candidate.readyState) {
    case "ready":
      return "Ready";
    case "disabled":
      return "Off";
    case "needs_model_install":
      return "Download needed";
    case "needs_both":
      return "Download and setup needed";
    case "needs_backend":
    case "env_not_provisioned":
      return "Setup needed";
    case "needs_backend_manual":
    case "manual_install":
      return "Manual setup needed";
    case "installing":
    case "installed":
      return "Setting up…";
    case "smoke_pending":
      return "Needs a check";
    case "build_not_ready":
      return "Build needed";
    case "smoke_failed":
      return "Load check failed";
    case "smoke_unsupported":
      return "No load check available";
    case "artifact_pin_changed":
      return "Model files have changed";
    case "unsupported":
      return "Unavailable on this system";
    case "insufficient":
      return candidate.fit?.fitClass === "no_gpu" ? "Graphics card needed" : "Needs more memory";
    case "commercial_rights_review_required":
      return "Check the terms";
    case "derived_pipeline_unproven":
      return "Not verified for this tool";
    default:
      return "Readiness unknown";
  }
}

export const taskName = (op: string) => toolById[op]?.name || op.replace(/_/g, " ");
export const remote = (model: Model) => model.backend === "openrouter";
export const managed = (model: Model) => model.backend === "gateway-vision";
export const localWeights = (m: Model) =>
  !remote(m) && !managed(m) && (m.sizeMbApprox > 0 || m.custom || !!m.install?.sizeBytes);
// Install planning interprets the catalog estimate in binary megabytes.
export const catalogBytes = (megabytes: number) => megabytes * 2 ** 20;
export const size = (m: Model, storage?: ModelStorageCandidate) =>
  Number(m.install?.installed && (storage?.bytes || m.install.sizeBytes)) || catalogBytes(m.sizeMbApprox);

// Cheap catalog screening only. Per-operation decisions come from
// ListOperationModels, including broker-managed GPU fit and derived tools.
export function requirement(m: Model, h?: HostSummary | null) {
  const hw = m.hardware;
  if (!hw || !h || remote(m) || managed(m)) return "";
  if (h.os && h.arch && hw.osArch.length && !hw.osArch.includes(h.os + "/" + h.arch))
    return "Unavailable on this system";
  if (h.ramGb > 0 && hw.minRamGb > h.ramGb) return "Needs more memory";
  if (hw.gpuRequired && !hw.cpuCapable) {
    if (!h.hasGpu) return "Graphics card needed";
    if (h.vramKnown && hw.minVramGb > h.vramTotalGb) return "Needs more memory";
  }
  return "";
}

export function setupAction(candidate: CandidateModel) {
  const m = candidate.model;
  if (!m?.enabled || remote(m) || managed(m) || candidate.fit?.runnable === false) return;
  switch (candidate.readyState) {
    case "needs_model_install":
    case "artifact_pin_changed":
    case "needs_both":
      return "get";
    case "env_not_provisioned":
    case "needs_backend":
    case "smoke_pending":
    case "smoke_failed":
    case "build_not_ready":
      return "prepare";
  }
}

export const kept = (c?: ModelStorageCandidate) => !!c?.protected.includes("kept_by_operator");
export const busy = (c?: ModelStorageCandidate) =>
  !!c?.protected.some((reason) => reason === "in_use" || reason === "held_by_active_job");

// Editor return paths are session state. Never carry links to other origins.
export function studioReturn(state: unknown) {
  return state &&
    typeof state === "object" &&
    "studio" in state &&
    typeof state.studio === "string" &&
    state.studio.startsWith("/studio/")
    ? state.studio
    : undefined;
}
