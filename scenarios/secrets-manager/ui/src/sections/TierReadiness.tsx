import { useState } from "react";
import { SelectControl } from "../components/ui/select-control";
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Layers, AlertCircle, Rocket, PlayCircle, FileOutput, Download, Search, FileEdit, X } from "lucide-react";
import { Button } from '@vrooli/react-component-library/Button/2';
import { LoadingStatCard } from "../components/ui/LoadingStates";
import { HelpDialog } from "../components/ui/HelpDialog";
import { ManifestEditor } from "../features/manifest-editor";
import type { DeploymentManifestResponse } from "../lib/api";

interface TierReadinessData {
  tier: string;
  label: string;
  ready_percent: number;
  strategized: number;
  total: number;
  blocking_secret_sample: string[];
}

interface ResourceInsight {
  resource_name: string;
  total_secrets: number;
  valid_secrets: number;
  missing_secrets: number;
}

interface TierReadinessProps {
  tierReadiness: TierReadinessData[];
  isLoading: boolean;
  onOpenResource: (resourceName: string, secretKey?: string, tier?: string) => void;
  resourceInsights: ResourceInsight[];
  resourceStatuses: Array<{
    resource_name: string;
    secrets_total: number;
    secrets_found: number;
    secrets_missing: number;
    secrets_optional: number;
    health_status: string;
    last_checked: string;
  }>;
}

const getFirstResourceNeedingAttention = (insights: ResourceInsight[]) => {
  const resourceWithMissing = insights.find((resource) => resource.missing_secrets > 0);
  return resourceWithMissing?.resource_name ?? insights[0]?.resource_name;
};

interface DeploymentFlowState {
  scenario: string;
  tier: string;
  resourcesInput: string;
  manifestData?: DeploymentManifestResponse;
  manifestIsLoading: boolean;
  manifestIsError: boolean;
  manifestError?: Error;
  onSetScenario: (value: string) => void;
  onSetTier: (value: string) => void;
  onSetResourcesInput: (value: string) => void;
  onGenerateManifest: () => void;
}

interface DeploymentReadinessPanelProps {
  tierReadiness: TierReadinessData[];
  resourceInsights: ResourceInsight[];
  manifestState: DeploymentFlowState;
  onOpenResource: (resourceName: string, secretKey?: string, tier?: string) => void;
  onStartJourney?: () => void;
}

const suggestedScenarios = [
  "secrets-manager",
  "deployment-manager",
  "scenario-auditor",
  "scenario-authenticator",
  "scenario-dependency-analyzer",
  "system-monitor",
  "brand-manager"
];

export const DeploymentReadinessPanel = ({
  tierReadiness,
  resourceInsights,
  manifestState,
  onOpenResource,
  onStartJourney
}: DeploymentReadinessPanelProps) => {
  const [isEditorOpen, setIsEditorOpen] = useState(false);
  const blockedTiers = tierReadiness.filter((tier) => tier.ready_percent < 100 || tier.strategized < tier.total);
  const topBlockedTier = blockedTiers.sort((a, b) => a.ready_percent - b.ready_percent)[0];
  const firstResourceNeedingAttention = getFirstResourceNeedingAttention(resourceInsights);
  const manifestSummary = manifestState.manifestData?.summary;
  const filteredSuggestions = suggestedScenarios.filter((scenario) =>
    scenario.toLowerCase().includes(manifestState.scenario.toLowerCase())
  );

  const handleExportManifest = () => {
    if (!manifestState.manifestData) return;
    const blob = new Blob([JSON.stringify(manifestState.manifestData, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = `${manifestState.manifestData.scenario}-manifest-${manifestState.manifestData.tier}.json`;
    link.click();
    URL.revokeObjectURL(url);
  };

  return (
    <section id="anchor-deployment" className="rounded-3xl border border-app-foreground/10 bg-app-foreground/5 p-6">
      <div className="flex flex-col gap-3 md:flex-row md:items-start md:justify-between">
        <div>
          <p className="text-xs uppercase tracking-[0.3em] text-app-success">Deployment Readiness</p>
          <h2 className="mt-1 text-2xl font-semibold text-app-foreground">Scenario deployment quickstart</h2>
          <p className="mt-1 max-w-2xl text-sm text-app-foreground/70">
            Resource readiness answers “are my resources strategized per tier?” Scenario readiness answers “can this
            scenario ship to a target tier right now?”. Use this panel to generate manifests and clear blockers per scenario.
          </p>
          <p className="text-xs text-app-foreground/50 mt-1">
            Currently focused on: <span className="font-semibold text-app-foreground">{manifestState.scenario || "Select a scenario"}</span>
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          {onStartJourney ? (
            <Button variant="secondary" size="sm" className="gap-2" onClick={onStartJourney}>
              <PlayCircle className="h-4 w-4" />
              Guided prep flow
            </Button>
          ) : null}
          {firstResourceNeedingAttention ? (
            <Button variant="secondary" size="sm" className="gap-2" onClick={() => onOpenResource(firstResourceNeedingAttention)} style={({ background: "transparent" })}>
              <Rocket className="h-4 w-4" />
              Open top blocker
            </Button>
          ) : null}
        </div>
      </div>

      <div className="mt-4 grid gap-4 md:grid-cols-3">
        <div className="rounded-2xl border border-app-success/30 bg-app-success/5 p-4">
          <p className="text-[11px] uppercase tracking-[0.2em] text-app-success/80">Tiers tracked</p>
          <p className="mt-1 text-3xl font-semibold text-app-foreground">{tierReadiness.length || 0}</p>
          <p className="text-xs text-app-foreground/60">Vrooli Tier 1-5 coverage</p>
        </div>
        <div className="rounded-2xl border border-app-info/30 bg-app-info/5 p-4">
          <p className="text-[11px] uppercase tracking-[0.2em] text-app-info/80">Blocks to clear</p>
          <p className="mt-1 text-3xl font-semibold text-app-foreground">
            {blockedTiers.length > 0 ? `${blockedTiers.length} tier${blockedTiers.length === 1 ? "" : "s"}` : "None"}
          </p>
          <p className="text-xs text-app-foreground/60">
            {topBlockedTier
              ? `${topBlockedTier.label} at ${topBlockedTier.ready_percent}% (${topBlockedTier.strategized}/${topBlockedTier.total})`
              : "No blocking tiers detected"}
          </p>
        </div>
        <div className="rounded-2xl border border-app-warning/30 bg-app-warning/5 p-4">
          <p className="text-[11px] uppercase tracking-[0.2em] text-app-warning/80">Next action</p>
          <p className="mt-1 text-lg font-semibold text-app-foreground">
            {firstResourceNeedingAttention ? `Configure ${firstResourceNeedingAttention}` : "Generate manifest"}
          </p>
          <p className="text-xs text-app-foreground/60">
            {firstResourceNeedingAttention
              ? "Open the resource panel to assign strategies for blocked tiers."
              : "Use the manifest generator to verify bundle coverage."}
          </p>
        </div>
      </div>

      <div className="mt-5 grid gap-4 md:grid-cols-2">
        <div id="anchor-manifest" className="rounded-2xl border border-app-foreground/10 bg-app-background/30 p-4">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-[11px] uppercase tracking-[0.2em] text-app-foreground/60">Manifest generator</p>
              <p className="text-sm text-app-foreground/70">Select scope and emit deployment bundle</p>
              <p className="text-[11px] text-app-foreground/50">Shared with the guided journey selection.</p>
            </div>
            <FileOutput className="h-4 w-4 text-app-foreground/60" />
          </div>
          <div className="mt-3 space-y-3 text-sm text-app-foreground/80">
            <label className="flex flex-col gap-1 text-[11px] uppercase tracking-[0.2em] text-app-foreground/60">
              Scenario
              <div className="relative">
                <RclInput
                  type="text"
                  value={manifestState.scenario}
                  onChange={(event) => manifestState.onSetScenario(event.target.value)}
                  className="w-full rounded-2xl border border-app-foreground/10 bg-app-foreground/5 px-3 py-2 pr-10 text-sm text-app-foreground"
                  placeholder="picker-wheel, scenario-name"
                />
                <Search className="pointer-events-none absolute right-3 top-2.5 h-4 w-4 text-app-foreground/40" />
              </div>
              <div className="mt-2 flex flex-wrap gap-2">
                {(filteredSuggestions.length > 0 ? filteredSuggestions : suggestedScenarios.slice(0, 4)).map((scenario) => (
                  <RclButton
                    key={scenario}
                    type="button"
                    className="rounded-full border border-app-foreground/15 bg-app-foreground/5 px-3 py-1 text-[11px] uppercase tracking-[0.2em] text-app-foreground/70 hover:border-app-foreground/40"
                    onClick={() => manifestState.onSetScenario(scenario)}
                  >
                    {scenario}
                  </RclButton>
                ))}
              </div>
            </label>
            <label className="flex flex-col gap-1 text-[11px] uppercase tracking-[0.2em] text-app-foreground/60">
              Tier
              <SelectControl
                value={manifestState.tier}
                onChange={(event) => manifestState.onSetTier(event.target.value)}
                className="rounded-2xl border border-app-foreground/10 bg-app-surface px-3 py-2 text-sm text-app-foreground [&_option]:bg-app-surface [&_option]:text-app-foreground"
              >
                {tierReadiness.map((tier) => (
                  <option key={tier.tier} value={tier.tier}>
                    {tier.label}
                  </option>
                ))}
              </SelectControl>
            </label>
            <label className="flex flex-col gap-1 text-[11px] uppercase tracking-[0.2em] text-app-foreground/60">
              Resources (optional)
              <RclTextarea
                value={manifestState.resourcesInput}
                onChange={(event) => manifestState.onSetResourcesInput(event.target.value)}
                placeholder="postgres, vault"
                rows={2}
                className="rounded-2xl border border-app-foreground/10 bg-app-foreground/5 px-3 py-2 text-sm text-app-foreground"
               />
            </label>
            <Button
              variant="secondary"
              size="sm"
              className="w-full"
              onClick={manifestState.onGenerateManifest}
              disabled={manifestState.manifestIsLoading || !manifestState.scenario}
            >
              {manifestState.manifestIsLoading ? "Generating..." : "Generate manifest"}
            </Button>
            {manifestState.manifestIsError ? (
              <div className="rounded-xl border border-app-danger/30 bg-app-danger/10 px-3 py-2 text-xs text-app-danger">
                {manifestState.manifestError?.message || "Manifest generation failed"}
              </div>
            ) : manifestState.manifestData && !manifestState.manifestIsLoading ? (
              <div className="rounded-xl border border-app-success/30 bg-app-success/10 px-3 py-2 text-xs text-app-success">
                <div className="flex items-center gap-2 font-medium">
                  <span>Manifest ready</span>
                </div>
                <p className="mt-1 text-app-success/70">
                  Contains {manifestState.manifestData.resources?.length ?? 0} resource(s).
                  Export from the status panel, then use with deployment-manager or scenario-to-desktop.
                </p>
              </div>
            ) : null}
          </div>
        </div>
        <div className="rounded-2xl border border-app-foreground/10 bg-app-background/30 p-4 min-h-[280px]">
          <p className="text-[11px] uppercase tracking-[0.2em] text-app-foreground/60">Manifest status</p>
          {manifestState.manifestData ? (
            <p className="mt-1 text-xs text-app-foreground/60">
              {manifestState.manifestData.scenario} · {manifestState.manifestData.tier}
            </p>
          ) : null}
          {manifestState.manifestIsLoading ? (
              <div className="mt-3 flex items-center gap-3 rounded-xl border border-app-info/30 bg-app-info/5 px-3 py-2">
                <div className="h-5 w-5 animate-spin rounded-full border-2 border-app-info border-t-transparent" />
                <p className="text-sm text-app-info">Analyzing dependencies and strategies...</p>
              </div>
            ) : manifestSummary ? (
            <div className="mt-3 space-y-3">
              <div className="grid grid-cols-3 gap-2 text-xs text-app-foreground/70">
                <div className="rounded-xl border border-app-success/30 bg-app-success/5 px-3 py-2">
                  <p className="text-[10px] uppercase tracking-[0.2em] text-app-success/80">Covered</p>
                  <p className="text-lg font-semibold text-app-foreground">
                    {manifestSummary.strategized_secrets}/{manifestSummary.total_secrets}
                  </p>
                </div>
                <div className="rounded-xl border border-app-warning/30 bg-app-warning/5 px-3 py-2">
                  <p className="text-[10px] uppercase tracking-[0.2em] text-app-warning/80">Requires action</p>
                  <p className="text-lg font-semibold text-app-foreground">{manifestSummary.requires_action}</p>
                </div>
                <div className="rounded-xl border border-app-foreground/20 bg-app-foreground/5 px-3 py-2">
                  <p className="text-[10px] uppercase tracking-[0.2em] text-app-foreground/60">Scope</p>
                  <p className="text-lg font-semibold text-app-foreground">{manifestState.manifestData?.resources.length ?? 0}</p>
                </div>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  variant="secondary"
                  size="sm"
                  className="gap-2"
                  onClick={() => setIsEditorOpen(true)}
                >
                  <FileEdit className="h-4 w-4" />
                  Edit manifest
                </Button>
                <Button
                  variant="secondary"
                  size="sm"
                  className="gap-2"
                  onClick={handleExportManifest}
                 style={({ background: "transparent" })}>
                  <Download className="h-4 w-4" />
                  Export (json)
                </Button>
                <p className="text-[11px] text-app-foreground/50">Hand off to deployment-manager or scenario-to-*</p>
              </div>
              <div className="rounded-xl border border-app-foreground/10 bg-app-foreground/5 px-3 py-2 text-[11px] text-app-foreground/70 space-y-1">
                <p className="font-semibold text-app-foreground">Next hops</p>
                <p>Import this manifest into deployment-manager to export bundle.json, then feed it to scenario-to-desktop.</p>
                <div className="flex flex-wrap gap-2 items-center">
                  <span className="inline-flex items-center rounded border border-app-foreground/20 px-2 py-1 text-[11px] font-medium text-app-foreground/80">
                    Run <code className="mx-1 rounded bg-app-background/30 px-1 py-0.5 text-[11px]">vrooli scenario port deployment-manager UI_PORT</code> and open that URL.
                  </span>
                  <a
                    href="https://github.com/vrooli/vrooli/blob/main/docs/deployment/scenarios/deployment-manager.md"
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center rounded border border-app-foreground/20 px-2 py-1 text-[11px] font-medium text-app-foreground hover:border-app-foreground/40"
                  >
                    Open deployment-manager guide
                  </a>
                  <a
                    href="https://github.com/vrooli/vrooli/blob/main/docs/deployment/scenarios/scenario-to-desktop.md"
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center rounded border border-app-foreground/20 px-2 py-1 text-[11px] font-medium text-app-foreground hover:border-app-foreground/40"
                  >
                    Open scenario-to-desktop guide
                  </a>
                </div>
              </div>
              {manifestSummary.blocking_secrets?.length ? (
                <div className="rounded-xl border border-app-warning/30 bg-app-warning/5 px-3 py-2 text-xs text-app-warning">
                  <p className="font-semibold">Blockers</p>
                  <p className="text-[11px] text-app-warning/80">
                    {manifestSummary.blocking_secrets.slice(0, 3).join(", ")}
                    {manifestSummary.blocking_secrets.length > 3 ? " ..." : ""}
                  </p>
                </div>
              ) : (
                <div className="rounded-xl border border-app-success/30 bg-app-success/5 px-3 py-2 text-xs text-app-success">
                  ✓ No blocking secrets detected
                </div>
              )}
              <div className="rounded-xl border border-app-foreground/10 bg-app-foreground/5 px-3 py-2 text-[11px] text-app-foreground/60">
                Generated {manifestState.manifestData?.generated_at ? new Date(manifestState.manifestData.generated_at).toLocaleString() : "just now"}
              </div>
            </div>
          ) : (
            <div className="mt-3 rounded-xl border border-app-foreground/10 bg-app-foreground/5 px-3 py-2 text-sm text-app-foreground/60">
              No manifest generated yet. Use the form to produce a bundle preview for deployment-manager or scenario-to-*.
            </div>
          )}
        </div>
      </div>

      {/* Manifest Editor Modal */}
      {isEditorOpen && manifestState.manifestData && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-app-background/80 backdrop-blur-sm">
          <div className="relative h-[85vh] w-[90vw] max-w-5xl">
            <RclButton
              onClick={() => setIsEditorOpen(false)}
              className="absolute -top-10 right-0 flex items-center gap-1 text-sm text-app-foreground/60 hover:text-app-foreground"
            >
              <X className="h-4 w-4"  />
              Close editor
            </RclButton>
            <ManifestEditor
              scenario={manifestState.scenario}
              tier={manifestState.tier}
              initialManifest={manifestState.manifestData}
              onClose={() => setIsEditorOpen(false)}
            />
          </div>
        </div>
      )}
    </section>
  );
};

export const TierReadiness = ({
  tierReadiness,
  isLoading,
  onOpenResource,
  resourceInsights,
  resourceStatuses
}: TierReadinessProps) => {
  const firstResourceNeedingAttention = getFirstResourceNeedingAttention(resourceInsights);
  const totalRequired = tierReadiness[0]?.total ?? 0;
  const missingCount = resourceStatuses.reduce((acc, status) => acc + status.secrets_missing, 0);

  return (
    <section id="anchor-tier">
      <div className="mb-4 flex items-center gap-3">
        <div className="flex-1">
          <div className="flex items-center gap-2">
            <h2 className="text-xl font-semibold text-app-foreground">Deployment Readiness by Tier</h2>
            <HelpDialog title="Deployment Tiers">
              <p>
                Vrooli supports 5 deployment tiers, each with different secret handling requirements:
              </p>
              <ul className="mt-2 space-y-2">
                <li>
                  <strong className="text-app-foreground">Tier 1 - Local/Developer:</strong> Full access to infrastructure secrets, runs on your development machine
                </li>
                <li>
                  <strong className="text-app-foreground">Tier 2 - Desktop:</strong> Bundled app for end users, infrastructure secrets stripped, service secrets generated
                </li>
                <li>
                  <strong className="text-app-foreground">Tier 3 - Mobile:</strong> iOS/Android apps, similar to desktop but with mobile-specific constraints
                </li>
                <li>
                  <strong className="text-app-foreground">Tier 4 - SaaS/Cloud:</strong> Remote server deployment, infrastructure secrets delegated to cloud providers
                </li>
                <li>
                  <strong className="text-app-foreground">Tier 5 - Enterprise/Appliance:</strong> Self-hosted hardware, customer manages infrastructure secrets
                </li>
              </ul>
              <p className="mt-3">
                The readiness percentage shows how many required secrets have deployment strategies defined for each tier.
              </p>
            </HelpDialog>
          </div>
          <p className="mt-1 text-sm text-app-foreground/60">
            Resource readiness = % of required secrets with strategies for each tier across all resources ({totalRequired} total required).
            Missing secrets across all resources: {missingCount}.
          </p>
        </div>
      </div>
      <div className="grid gap-4 md:grid-cols-3">
        {isLoading ? (
          <>
            <LoadingStatCard />
            <LoadingStatCard />
            <LoadingStatCard />
          </>
        ) : (
          tierReadiness.map((tier) => {
            const blockedCount = tier.total - tier.strategized;
            const isBlocked = blockedCount > 0;
            const hasBlockingSample = tier.blocking_secret_sample.length > 0;

            return (
              <div key={tier.tier} className="rounded-3xl border border-app-foreground/10 bg-app-foreground/5 p-4">
                <div className="flex items-center justify-between text-xs uppercase tracking-[0.2em] text-app-foreground/60">
                  <span>{tier.label}</span>
                  <Layers className="h-4 w-4 text-app-foreground/60" />
                </div>
                <p className="mt-2 text-3xl font-semibold text-app-foreground">{tier.ready_percent}%</p>
                <p className="text-sm text-app-foreground/60">
                  {tier.strategized}/{tier.total} required secrets covered
                </p>
                {isBlocked ? (
                  <div className="mt-3 space-y-2">
                    <div className="flex items-center gap-2 rounded-xl border border-app-warning/30 bg-app-warning/5 px-3 py-2">
                      <AlertCircle className="h-4 w-4 text-app-warning" />
                      <p className="text-xs text-app-warning">
                        {blockedCount} secret{blockedCount !== 1 ? "s" : ""} blocking deployment
                      </p>
                    </div>
                    {hasBlockingSample && firstResourceNeedingAttention && (
                      <Button
                        variant="secondary"
                        size="sm"
                        onClick={() => onOpenResource(firstResourceNeedingAttention, undefined, tier.tier)}
                        className="w-full text-xs"
                       style={({ background: "transparent" })}>
                        Configure for {tier.label} →
                      </Button>
                    )}
                  </div>
                ) : (
                  <div className="mt-3 rounded-xl border border-app-success/30 bg-app-success/5 px-3 py-2 text-xs text-app-success">
                    ✓ Ready for deployment
                  </div>
                )}
              </div>
            );
          })
        )}
      </div>
    </section>
  );
};
