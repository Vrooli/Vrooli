/**
 * Preflight section - orchestrates and displays preflight validation.
 * Consolidated from BundledPreflightSection to reduce duplication.
 *
 * This component handles:
 * 1. Load bundle + validate manifest structure
 * 2. Apply secrets required by services
 * 3. Start runtime control API
 * 4. Check service readiness
 * 5. Collect diagnostics (ports, logs, fingerprints)
 */

import { forwardRef, useCallback, useEffect, useMemo, useState } from "react";
import { Braces, Copy, Download, LayoutList } from "lucide-react";
import type { PipelineConfig } from "../../../lib/api";
import { writeToClipboard, triggerBlobDownload } from "../../../lib/browser";
import {
  getDiagnosticsStatus,
  getRuntimeStatus,
  getSecretsStatus,
  getServicesStatus,
  getValidationStatus,
  resolveJobStepStatus,
} from "../../../lib/preflight-status";
import type { PreflightJobStep } from "../../../lib/preflight-status";
import {
  detectLikelyRootMismatch,
  formatDuration,
  formatPortSummary,
  getBundleRootFromManifestPath,
  parseTimestamp,
} from "../../../lib/preflight-utils";
import { presentPreflight } from "../../../lib/preflightPresentation";
import { Button } from "@vrooli/react-component-library/Button/2";
import { selectors } from "../../../consts/selectors";
import { Checkbox } from "@vrooli/react-component-library/Checkbox/1";
import type { StageResult } from "@vrooli/proto-types/scenario-to-desktop/v1/pipeline/types_pb";
import type { ResourceDeploymentPlan } from "@vrooli/proto-types/scenario-to-desktop/v1/pipeline/types_pb";
import { StageStatus } from "@vrooli/proto-types/scenario-to-desktop/v1/shared/common_pb";
import {
  CoverageMap,
  FingerprintsPanel,
  LogTailsPanel,
  MissingSecretsForm,
  PortSummaryPanel,
  PreflightCheckList,
  PreflightStepHeader,
  RuntimeInfoPanel,
  ServicesReadinessGrid,
  ValidationIssuesPanel,
  ValidationWarningsPanel,
} from "../../preflight";
import { SectionCard, StagePlaceholder } from "../shared";
import {
  usePipelineStore,
  selectIsRunning,
  selectPreflightOk,
  selectMissingSecrets,
} from "../../../store";

type HostRequirementPresentation = {
  name: string;
  kind: string;
  os: string;
  privilege: string;
  bundling: string;
  required: boolean;
  verdict: string;
  reason: string;
};

type DeploymentPlanPresentation = ResourceDeploymentPlan & {
  hostRequirements?: HostRequirementPresentation[];
};

interface PreflightSectionProps {
  scenarioName: string;
  /** Bundle manifest path (required to run preflight) */
  bundleManifestPath?: string;
  /** Parsed bundle manifest for display */
  bundleManifest?: unknown;
  /** Whether the deployment mode uses bundled runtime */
  isBundled?: boolean;
}

export const PreflightSection = forwardRef<
  HTMLDivElement,
  PreflightSectionProps
>(
  (
    { scenarioName, bundleManifestPath = "", bundleManifest, isBundled = true },
    ref,
  ) => {
    const [viewMode, setViewMode] = useState<"summary" | "json">("summary");
    const [copyStatus, setCopyStatus] = useState<"idle" | "copied" | "error">(
      "idle",
    );
    const [tick, setTick] = useState(() => Date.now());

    // Pipeline store state
    const preflightResult = usePipelineStore((s) => s.preflightResult);
    const preflightSecrets = usePipelineStore((s) => s.preflightSecrets);
    const preflightOverride = usePipelineStore((s) => s.preflightOverride);
    const pipelineStatus = usePipelineStore((s) => s.pipelineStatus);
    const preflightError = usePipelineStore(
      (s) => s.errorInfo?.message ?? null,
    );
    const preflightPending = usePipelineStore(selectIsRunning);
    const preflightOk = usePipelineStore(selectPreflightOk);
    const missingSecrets = usePipelineStore(selectMissingSecrets);

    // Pipeline store actions
    const runPreflightStage = usePipelineStore((s) => s.runPreflightStage);
    const cancelPipeline = usePipelineStore((s) => s.cancelPipeline);
    const setPreflightSecret = usePipelineStore((s) => s.setPreflightSecret);
    const setPreflightOverride = usePipelineStore(
      (s) => s.setPreflightOverride,
    );

    // ============================================================================
    // Run preflight callback
    // ============================================================================
    const runPreflight = useCallback(
      async (
        secretsOverride?: Record<string, string>,
        configOverride?: Partial<PipelineConfig>,
      ) => {
        if (!scenarioName) return;
        const manifestPath = bundleManifestPath.trim();
        if (!manifestPath && isBundled) return;

        const filteredSecrets = Object.entries(
          secretsOverride ?? preflightSecrets,
        )
          .filter(([, value]) => value.trim())
          .reduce<Record<string, string>>((acc, [key, value]) => {
            acc[key] = value;
            return acc;
          }, {});

        setPreflightOverride(false);

        await runPreflightStage({
          bundleManifestPath: manifestPath || undefined,
          preflightSecrets:
            Object.keys(filteredSecrets).length > 0
              ? filteredSecrets
              : undefined,
          ...configOverride,
        });
      },
      [
        scenarioName,
        bundleManifestPath,
        isBundled,
        preflightSecrets,
        runPreflightStage,
        setPreflightOverride,
      ],
    );

    // ============================================================================
    // Derived State
    // ============================================================================

    // Map pipeline stages to preflight steps for compatibility with existing UI
    const jobStepById = useMemo(() => {
      const map = new Map<string, PreflightJobStep>();
      if (!pipelineStatus?.stages) return map;

      // Map pipeline stages to preflight step format
      const stageToStep = (
        stageName: string,
        stage: StageResult,
      ): PreflightJobStep | null => {
        const stateMap: Partial<
          Record<StageStatus, PreflightJobStep["state"]>
        > = {
          [StageStatus.PENDING]: "pending",
          [StageStatus.RUNNING]: "running",
          [StageStatus.COMPLETED]: "pass",
          [StageStatus.FAILED]: "fail",
          [StageStatus.CANCELLED]: "fail",
          [StageStatus.SKIPPED]: "skipped",
        };
        return {
          id: stageName,
          name: stageName.charAt(0).toUpperCase() + stageName.slice(1),
          state: stateMap[stage.status] || "pending",
          detail: stage.error,
        };
      };

      // Add bundle and preflight stages
      if (pipelineStatus.stages.bundle) {
        const step = stageToStep("bundle", pipelineStatus.stages.bundle);
        if (step) map.set("validation", step); // Bundle maps to validation
      }
      if (pipelineStatus.stages.preflight) {
        const step = stageToStep("preflight", pipelineStatus.stages.preflight);
        if (step) {
          map.set("secrets", step);
          map.set("runtime", step);
          map.set("services", step);
          map.set("diagnostics", step);
        }
      }

      return map;
    }, [pipelineStatus?.stages]);

    const preflight = useMemo(
      () => (preflightResult ? presentPreflight(preflightResult) : undefined),
      [preflightResult],
    );
    const validation = preflight?.validation;
    const readiness = preflight?.ready;
    const ports = preflight?.ports;
    const telemetry = preflight?.telemetry;
    const runtimeInfo = preflight?.runtime;
    const fingerprints = preflight?.fingerprints ?? [];
    const logTails = preflight?.logTails;
    const checks = preflight?.checks ?? [];
    const preflightErrors = preflight?.errors ?? [];
    const deploymentPlan = useMemo<DeploymentPlanPresentation | null>(() => {
      const details = pipelineStatus?.stages.resolveDeployment?.details;
      return details?.kind.case === "resolveDeployment"
        ? (details.kind.value as DeploymentPlanPresentation)
        : null;
    }, [pipelineStatus?.stages]);

    const bundleRootPreview = getBundleRootFromManifestPath(bundleManifestPath);
    const readinessDetails = readiness?.details
      ? Object.entries(readiness.details)
      : [];
    const portSummary = formatPortSummary(ports);

    const latestServiceUpdate = readinessDetails.reduce(
      (latest, [, status]) => {
        const ts = parseTimestamp(status.updated_at);
        return ts ? Math.max(latest, ts) : latest;
      },
      0,
    );
    const snapshotTs =
      parseTimestamp(readiness?.snapshot_at) || latestServiceUpdate || 0;
    const snapshotLabel = snapshotTs
      ? new Date(snapshotTs).toLocaleTimeString()
      : "";
    const snapshotAge = snapshotTs
      ? formatDuration(Math.max(0, tick - snapshotTs))
      : "";

    const likelyRootMismatch = detectLikelyRootMismatch(
      validation?.valid,
      validation?.missing_assets.length ?? 0,
      validation?.missing_binaries.length ?? 0,
      bundleManifestPath,
    );

    const diagnosticsAvailable = Boolean(
      portSummary || telemetry?.path || (logTails && logTails.length > 0),
    );

    const hasRun = Boolean(preflightResult || preflightError || pipelineStatus);

    // Filter checks by step
    const validationChecks = checks.filter(
      (check) => check.step === "validation",
    );
    const secretChecks = checks.filter((check) => check.step === "secrets");
    const runtimeChecks = checks.filter((check) => check.step === "runtime");
    const serviceChecks = checks.filter((check) => check.step === "services");
    const diagnosticsChecks = checks.filter(
      (check) => check.step === "diagnostics",
    );

    // Resolve step statuses
    const resolvedValidationStatus =
      resolveJobStepStatus(jobStepById, "validation") ??
      getValidationStatus(
        preflightPending,
        preflightError,
        hasRun,
        validation?.valid,
      );
    const resolvedSecretsStatus =
      resolveJobStepStatus(jobStepById, "secrets") ??
      getSecretsStatus(
        preflightPending,
        preflightError,
        hasRun,
        missingSecrets.length,
      );
    const resolvedRuntimeStatus =
      resolveJobStepStatus(jobStepById, "runtime") ??
      getRuntimeStatus(
        preflightPending,
        preflightError,
        Boolean(preflightResult),
        hasRun,
      );
    const resolvedServicesStatus =
      resolveJobStepStatus(jobStepById, "services") ??
      getServicesStatus(
        preflightPending,
        preflightError,
        hasRun,
        readiness?.ready,
      );
    const resolvedDiagnosticsStatus =
      resolveJobStepStatus(jobStepById, "diagnostics") ??
      getDiagnosticsStatus(
        preflightPending,
        preflightError,
        hasRun,
        diagnosticsAvailable,
      );

    const resolveJobStepDetail = (stepId: string) =>
      jobStepById.get(stepId)?.detail;

    // JSON export payload
    const preflightPayload = useMemo(
      () => ({
        bundle_manifest_path: bundleManifestPath,
        start_services: true,
        result: preflightResult,
        error: preflightError || undefined,
        resource_deployment_plan: deploymentPlan ?? undefined,
        missing_secrets: missingSecrets,
      }),
      [
        bundleManifestPath,
        deploymentPlan,
        preflightResult,
        preflightError,
        missingSecrets,
      ],
    );

    // ============================================================================
    // Effects
    // ============================================================================

    useEffect(() => {
      if (!preflightResult) {
        return;
      }
      const interval = window.setInterval(() => {
        setTick(Date.now());
      }, 1000);
      return () => {
        window.clearInterval(interval);
      };
    }, [preflightResult]);

    // ============================================================================
    // Handlers
    // ============================================================================

    const copyJson = async () => {
      if (!preflightResult && !preflightError) {
        return;
      }
      const result = await writeToClipboard(
        JSON.stringify(preflightPayload, null, 2),
      );
      if (result.success) {
        setCopyStatus("copied");
        setTimeout(() => {
          setCopyStatus("idle");
        }, 1500);
      } else {
        console.warn("Failed to copy preflight JSON", result.error);
        setCopyStatus("error");
        setTimeout(() => {
          setCopyStatus("idle");
        }, 2000);
      }
    };

    const downloadJson = () => {
      const blob = new Blob([JSON.stringify(preflightPayload, null, 2)], {
        type: "application/json",
      });
      triggerBlobDownload(blob, "preflight.json");
    };

    // ============================================================================
    // Non-bundled mode: Show placeholder
    // ============================================================================
    if (!isBundled) {
      return (
        <SectionCard
          ref={ref}
          sectionId="preflight"
          title="Preflight"
          subtitle="Validate environment readiness"
          variant="pipeline"
          collapsible={true}
        >
          <StagePlaceholder
            scenarioName={scenarioName}
            withScenarioText="Preflight validation is only required for bundled deployment mode."
          />
        </SectionCard>
      );
    }

    // ============================================================================
    // Render
    // ============================================================================

    return (
      <SectionCard
        ref={ref}
        sectionId="preflight"
        title="Preflight"
        subtitle="Validate environment readiness"
        variant="pipeline"
        collapsible={true}
        contentClassName="space-y-3"
      >
        {/* Header */}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <p className="text-sm font-semibold text-[color:var(--color-neutral-slate-100)]">
              Preflight validation
            </p>
            <p className="text-xs text-app-muted-foreground">
              Validates the bundle manifest + staged assets by running the
              bundled runtime (no desktop wrapper needed).
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <div className="flex items-center gap-1 rounded-full border border-[color:var(--color-neutral-slate-800)]/70 bg-[color:var(--color-neutral-slate-950)]/60 p-1 text-[11px]">
              <Button
                type="button"
                size="sm"
                variant={viewMode === "summary" ? "default" : "ghost"}
                onClick={() => {
                  setViewMode("summary");
                }}
                aria-label="Show preflight summary"
                className="h-10 w-10 p-0"
               shape="square">
                <LayoutList className="h-4 w-4" />
              </Button>
              <Button
                type="button"
                size="sm"
                variant={viewMode === "json" ? "default" : "ghost"}
                onClick={() => {
                  setViewMode("json");
                }}
                aria-label="Show preflight JSON"
                className="h-10 w-10 p-0"
               shape="square">
                <Braces className="h-4 w-4" />
              </Button>
            </div>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => {
                void runPreflight();
              }}
              disabled={preflightPending || !bundleManifestPath.trim()}
              className="gap-2"
              data-testid={selectors.generator.preflightRun}
             shape="square">
              {preflightPending ? "Running..." : "Run preflight"}
            </Button>
            {preflightPending && (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                onClick={() => {
                  void cancelPipeline();
                }}
               shape="square">
                Cancel
              </Button>
            )}
          </div>
        </div>

        {/* Warnings */}
        {!bundleManifestPath.trim() && (
          <p className="text-xs text-[color:var(--color-warning-amber-200)]">
            Configure the bundle manifest path in the Configuration section
            above to enable preflight checks.
          </p>
        )}

        {preflightError && (
          <div className="rounded-md border border-[color:var(--color-danger-red-800)] bg-[color:var(--color-danger-red-950)]/40 p-3 text-sm text-[color:var(--color-danger-red-200)]">
            {preflightError}
          </div>
        )}

        {/* Summary View */}
        {viewMode === "summary" && (
          <div className="space-y-4">
            {/* Bundle Context */}
            <div className="rounded-md border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-neutral-slate-950)]/40 p-3 text-xs text-[color:var(--color-neutral-slate-200)] space-y-2">
              <p className="font-semibold text-[color:var(--color-neutral-slate-100)]">Bundle context</p>
              <div className="space-y-1 text-[11px] text-[color:var(--color-neutral-slate-300)]">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="text-app-muted-foreground">Manifest</span>
                  <span className="text-[color:var(--color-neutral-slate-200)]">
                    {bundleManifestPath.trim() || "Not set"}
                  </span>
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="text-app-muted-foreground">Bundle root</span>
                  <span className="text-[color:var(--color-neutral-slate-200)]">
                    {bundleRootPreview || "Unknown"}
                  </span>
                </div>
              </div>
              {likelyRootMismatch && (
                <p className="text-[11px] text-[color:var(--color-warning-amber-200)]">
                  Missing artifacts detected. If your bundle assets live
                  elsewhere, re-export the bundle so the manifest and staged
                  files sit in the same directory.
                </p>
              )}
              {preflightErrors.length > 0 && (
                <div className="rounded-md border border-[color:var(--color-warning-amber-800)]/60 bg-[color:var(--color-warning-amber-950)]/20 p-2 text-[11px] text-[color:var(--color-warning-amber-100)]">
                  <p className="font-semibold text-[color:var(--color-warning-amber-100)]">
                    Preflight warnings
                  </p>
                  <ul className="mt-1 space-y-1">
                    {preflightErrors.map((err, idx) => (
                      <li key={`preflight-error-${String(idx)}`}>{err}</li>
                    ))}
                  </ul>
                </div>
              )}
            </div>

            {/* Runtime Info */}
            {runtimeInfo && <RuntimeInfoPanel runtimeInfo={runtimeInfo} />}

            {deploymentPlan && (
              <div className="rounded-md border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-neutral-slate-950)]/40 p-3 text-xs text-[color:var(--color-neutral-slate-200)]">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <p className="font-semibold text-[color:var(--color-neutral-slate-100)]">
                    Target deployment eligibility
                  </p>
                  <span
                    className={
                      deploymentPlan.promotable
                        ? "text-[color:var(--color-success-emerald-200)]"
                        : "text-[color:var(--color-warning-amber-200)]"
                    }
                  >
                    {deploymentPlan.promotable
                      ? "Promotable"
                      : "Non-promotable"}
                  </span>
                </div>
                <p className="mt-1 text-[11px] text-app-muted-foreground">
                  This is the resolved resource substrate for the selected
                  target. Unsupported resources remain recorded here, but make
                  the resulting bundle non-promotable.
                </p>
                <div className="mt-3 space-y-2">
                  {deploymentPlan.resources.map((resource) => (
                    <div
                      key={`${resource.requestedResource}-${resource.os}-${resource.architecture}`}
                      className="rounded border border-[color:var(--color-neutral-slate-800)]/70 bg-[color:var(--color-neutral-slate-950)]/70 p-2 text-[11px]"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="font-medium text-[color:var(--color-neutral-slate-100)]">
                          {resource.requestedResource || resource.resource}
                        </span>
                        <span
                          className={
                            resource.eligibility === "eligible"
                              ? "text-[color:var(--color-success-emerald-200)]"
                              : "text-[color:var(--color-warning-amber-200)]"
                          }
                        >
                          {resource.eligibility ||
                            resource.support ||
                            "unknown"}
                        </span>
                      </div>
                      <p className="mt-1 text-app-muted-foreground">
                        {resource.os}/{resource.architecture} · bundling:{" "}
                        {resource.bundling || "unspecified"} · privilege:{" "}
                        {resource.privilege || "unspecified"}
                      </p>
                      {resource.eligibilityReason && (
                        <p className="mt-1 text-[color:var(--color-warning-amber-100)]">
                          {resource.eligibilityReason}
                        </p>
                      )}
                      {resource.requires.length > 0 && (
                        <p className="mt-1 text-[color:var(--color-neutral-slate-300)]">
                          Requires: {resource.requires.join(", ")}
                        </p>
                      )}
                    </div>
                  ))}
                </div>
                {deploymentPlan.hostRequirements.length > 0 && (
                  <div className="mt-3 border-t border-[color:var(--color-neutral-slate-800)] pt-3">
                    <p className="font-medium text-[color:var(--color-neutral-slate-100)]">
                      Host requirements
                    </p>
                    <div className="mt-2 space-y-2">
                      {deploymentPlan.hostRequirements.map(
                        (requirement) => (
                          <div
                            key={`${requirement.kind}-${requirement.name}-${requirement.os}`}
                            className="rounded border border-[color:var(--color-neutral-slate-800)]/70 bg-[color:var(--color-neutral-slate-950)]/70 p-2 text-[11px]"
                          >
                            <div className="flex flex-wrap items-center justify-between gap-2">
                              <span className="font-medium text-[color:var(--color-neutral-slate-100)]">
                                {requirement.kind}: {requirement.name}
                              </span>
                              <span
                                className={
                                  requirement.verdict === "eligible"
                                    ? "text-[color:var(--color-success-emerald-200)]"
                                    : "text-[color:var(--color-warning-amber-200)]"
                                }
                              >
                                {requirement.verdict}
                              </span>
                            </div>
                            <p className="mt-1 text-app-muted-foreground">
                              {requirement.os} · bundling:{" "}
                              {requirement.bundling} · privilege:{" "}
                              {requirement.privilege}
                            </p>
                            <p className="mt-1 text-[color:var(--color-warning-amber-100)]">
                              {requirement.reason}
                            </p>
                          </div>
                        ),
                      )}
                    </div>
                  </div>
                )}
              </div>
            )}

            {/* Steps */}
            <div className="space-y-3">
              {/* Step 1: Validation */}
              <div className="rounded-md border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-neutral-slate-950)]/40 p-3 space-y-3">
                <PreflightStepHeader
                  index={1}
                  title="Load bundle + validate"
                  subtitle="Manifest structure and staged binaries/assets"
                  status={resolvedValidationStatus}
                />
                <p className="text-[11px] text-app-muted-foreground">
                  Confirms the manifest is valid and staged files exist with
                  matching checksums.
                </p>
                {resolveJobStepDetail("validation") && (
                  <p className="text-[11px] text-[color:var(--color-neutral-slate-300)]">
                    {resolveJobStepDetail("validation")}
                  </p>
                )}
                {validation?.valid && !preflightError && (
                  <p className="text-[11px] text-[color:var(--color-neutral-slate-300)]">
                    No validation issues detected.
                  </p>
                )}
                {preflightError && !validation && (
                  <p className="text-[11px] text-[color:var(--color-danger-red-200)]">
                    Validation did not complete. Review the error above and
                    re-run preflight.
                  </p>
                )}
                {validation && !validation.valid && (
                  <ValidationIssuesPanel validation={validation} />
                )}
                {validation?.warnings && (
                  <ValidationWarningsPanel warnings={validation.warnings} />
                )}
                <PreflightCheckList checks={validationChecks} />
              </div>

              {/* Step 2: Secrets */}
              <div className="rounded-md border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-neutral-slate-950)]/40 p-3 space-y-3">
                <PreflightStepHeader
                  index={2}
                  title="Apply secrets"
                  subtitle="Required secrets must be present for readiness"
                  status={resolvedSecretsStatus}
                />
                {!hasRun && (
                  <p className="text-[11px] text-app-muted-foreground">
                    Run preflight to detect required secrets.
                  </p>
                )}
                {resolveJobStepDetail("secrets") && (
                  <p className="text-[11px] text-[color:var(--color-neutral-slate-300)]">
                    {resolveJobStepDetail("secrets")}
                  </p>
                )}
                {preflightError && (
                  <p className="text-[11px] text-[color:var(--color-danger-red-200)]">
                    Secrets were not checked because preflight failed.
                  </p>
                )}
                {hasRun && !preflightError && missingSecrets.length === 0 && (
                  <p className="text-[11px] text-[color:var(--color-neutral-slate-300)]">
                    All required secrets are present for this run.
                  </p>
                )}
                <MissingSecretsForm
                  missingSecrets={missingSecrets}
                  secretInputs={preflightSecrets}
                  preflightPending={preflightPending}
                  onSecretChange={setPreflightSecret}
                  onApplySecrets={(secrets) => {
                    void runPreflight(secrets);
                  }}
                />
                <PreflightCheckList checks={secretChecks} />
              </div>

              {/* Step 3: Runtime */}
              <div className="rounded-md border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-neutral-slate-950)]/40 p-3 space-y-3">
                <PreflightStepHeader
                  index={3}
                  title="Start runtime control API"
                  subtitle="IPC auth token + control API readiness"
                  status={resolvedRuntimeStatus}
                />
                {preflightPending && (
                  <p className="text-[11px] text-app-muted-foreground">
                    Starting the runtime supervisor and waiting for the control
                    API.
                  </p>
                )}
                {resolveJobStepDetail("runtime") && (
                  <p className="text-[11px] text-[color:var(--color-neutral-slate-300)]">
                    {resolveJobStepDetail("runtime")}
                  </p>
                )}
                {!preflightPending && preflightResult && (
                  <p className="text-[11px] text-[color:var(--color-neutral-slate-300)]">
                    Control API is responding. Runtime supervisor initialized.
                  </p>
                )}
                {!preflightPending && !preflightResult && !preflightError && (
                  <p className="text-[11px] text-app-muted-foreground">
                    Run preflight to boot the runtime supervisor.
                  </p>
                )}
                {preflightError && (
                  <p className="text-[11px] text-[color:var(--color-danger-red-200)]">
                    Control API failed to start. Review the error above.
                  </p>
                )}
                <PreflightCheckList checks={runtimeChecks} />
              </div>

              {/* Step 4: Services */}
              <div className="rounded-md border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-neutral-slate-950)]/40 p-3 space-y-3">
                <PreflightStepHeader
                  index={4}
                  title="Services ready"
                  subtitle="Optional service startup + readiness checks"
                  status={resolvedServicesStatus}
                />
                {readiness && readinessDetails.length > 0 && (
                  <details
                    className="rounded-md border border-[color:var(--color-neutral-slate-800)]/70 bg-[color:var(--color-neutral-slate-950)]/70 p-3 text-xs text-[color:var(--color-neutral-slate-200)]"
                    open={!readiness.ready}
                  >
                    <summary className="cursor-pointer text-xs font-semibold text-[color:var(--color-neutral-slate-100)]">
                      Readiness details
                    </summary>
                    <p className="mt-1 text-[11px] text-app-muted-foreground">
                      Snapshot{" "}
                      {snapshotLabel
                        ? `at ${snapshotLabel}`
                        : "captured during this preflight run"}
                      {snapshotAge ? ` (${snapshotAge} ago)` : ""}.
                      {typeof readiness.waited_seconds === "number" &&
                      readiness.waited_seconds > 0
                        ? ` Waited ${String(readiness.waited_seconds)}s before capturing status.`
                        : ""}
                    </p>
                    <ServicesReadinessGrid
                      readinessDetails={readinessDetails}
                      ports={ports}
                      bundleManifest={bundleManifest}
                      snapshotTs={snapshotTs}
                      tick={tick}
                    />
                    {!readiness.ready && (
                      <p className="mt-2 text-[11px] text-[color:var(--color-neutral-slate-300)]">
                        Readiness is a snapshot from preflight. Services shut
                        down after this run, so re-run to refresh status or
                        inspect log tails for why a service is waiting.
                      </p>
                    )}
                  </details>
                )}
                {(!readiness || readinessDetails.length === 0) && (
                  <p className="text-[11px] text-app-muted-foreground">
                    No service readiness details yet. Re-run preflight or verify
                    the bundle defines services for this target.
                  </p>
                )}
                {resolveJobStepDetail("services") && (
                  <p className="text-[11px] text-[color:var(--color-neutral-slate-300)]">
                    {resolveJobStepDetail("services")}
                  </p>
                )}
                <PreflightCheckList checks={serviceChecks} />
              </div>

              {/* Step 5: Diagnostics */}
              <div className="rounded-md border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-neutral-slate-950)]/40 p-3 space-y-3">
                <PreflightStepHeader
                  index={5}
                  title="Diagnostics"
                  subtitle="Ports, telemetry, and optional log tails"
                  status={resolvedDiagnosticsStatus}
                />
                {!hasRun && (
                  <p className="text-[11px] text-app-muted-foreground">
                    Run preflight to collect diagnostics.
                  </p>
                )}
                {resolveJobStepDetail("diagnostics") && (
                  <p className="text-[11px] text-[color:var(--color-neutral-slate-300)]">
                    {resolveJobStepDetail("diagnostics")}
                  </p>
                )}
                {hasRun && !diagnosticsAvailable && (
                  <p className="text-[11px] text-app-muted-foreground">
                    No diagnostics reported yet.
                  </p>
                )}
                <PortSummaryPanel
                  portSummary={portSummary}
                  telemetryPath={telemetry?.path}
                />
                {logTails && <LogTailsPanel logTails={logTails} />}
                {fingerprints.length > 0 && (
                  <FingerprintsPanel fingerprints={fingerprints} />
                )}
                <PreflightCheckList checks={diagnosticsChecks} />
              </div>
            </div>

            {/* Coverage Map */}
            <CoverageMap />

            {/* Override */}
            {!preflightOk && (
              <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-[color:var(--color-warning-amber-800)] bg-[color:var(--color-warning-amber-950)]/20 p-3 text-xs text-[color:var(--color-warning-amber-100)]">
                <span>Override preflight and allow generation anyway.</span>
                <Checkbox
                  checked={preflightOverride}
                  onChange={(e) => {
                    setPreflightOverride(e.target.checked);
                  }}
                  label="Override"
                />
              </div>
            )}
          </div>
        )}

        {/* JSON View */}
        {viewMode === "json" && (
          <div className="rounded-md border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-neutral-slate-950)]/60 p-3 space-y-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="text-xs font-semibold text-[color:var(--color-neutral-slate-200)]">
                Preflight JSON
              </p>
              <div className="flex items-center gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    void copyJson();
                  }}
                  disabled={!preflightResult && !preflightError}
                  aria-label="Copy preflight JSON"
                  className="h-10 w-10 p-0"
                 shape="square">
                  <Copy className="h-4 w-4" />
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={downloadJson}
                  disabled={!preflightResult && !preflightError}
                  aria-label="Download preflight JSON"
                  className="h-10 w-10 p-0"
                 shape="square">
                  <Download className="h-4 w-4" />
                </Button>
              </div>
            </div>
            <pre className="max-h-96 overflow-auto whitespace-pre-wrap rounded-md border border-[color:var(--color-neutral-slate-800)]/70 bg-[color:var(--color-neutral-slate-950)]/80 p-3 text-[11px] text-[color:var(--color-neutral-slate-200)]">
              {JSON.stringify(preflightPayload, null, 2)}
            </pre>
            {copyStatus !== "idle" && (
              <p className="text-[11px] text-app-muted-foreground">
                {copyStatus === "copied"
                  ? "Copied to clipboard."
                  : "Copy failed."}
              </p>
            )}
            <p className="text-[11px] text-app-muted-foreground">
              Use this view to share the full preflight snapshot with an agent
              or teammate.
            </p>
          </div>
        )}
      </SectionCard>
    );
  },
);

PreflightSection.displayName = "PreflightSection";
