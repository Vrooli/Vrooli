import { useState } from "react";
import { Check, Copy, Play, RefreshCw, Sparkles } from "lucide-react";
import { CommandButton } from "@vrooli/react-component-library/CommandButton/1";
import { ErrorState } from "@vrooli/react-component-library/ErrorState/1";
import { HealthIndicator } from "@vrooli/react-component-library/HealthIndicator/1";
import { StatusIndicator } from "@vrooli/react-component-library/StatusIndicator/1";
import { Tooltip, TooltipParts } from "@vrooli/react-component-library/Tooltip/1";

import { useTranslation } from "../../i18n";
import { formatRelative, useCapabilities } from "../data";
import { Chip, Empty, Kpi, Panel, PanelBody, PanelHead, Skeleton, WbButton } from "../primitives";


export function CapabilitiesPage({ embedded = false }: { embedded?: boolean } = {}) {
  const { t } = useTranslation();
  const capabilities = useCapabilities();
  const [copied, setCopied] = useState<string | null>(null);

  const states = capabilities.data?.states ?? [];
  const available = states.filter((state) => state.status === "available").length;
  const degraded = states.filter((state) => state.status === "degraded").length;
  const unavailable = states.filter((state) => state.status === "unavailable").length;
  const checked = states[0]?.checkedAt ? new Date(states[0].checkedAt) : undefined;
  const overallHealth =
    unavailable > 0 ? "blocked" : degraded > 0 ? "degraded" : states.length ? "healthy" : "unknown";

  const copy = async (command: string) => {
    try {
      await navigator.clipboard.writeText(command);
      setCopied(command);
      window.setTimeout(() => setCopied(null), 1600);
    } catch {
      setCopied(null);
    }
  };

  return (
    <div className={embedded ? "wb-page is-embedded" : "wb-page"} data-testid="capabilities-page">
      <div className="wb-pagehead">
        <div className="wb-pagehead-copy">
          <p className="wb-kicker">
            {t("workbench.capabilities.kicker", { defaultValue: "Library · Capabilities" })}
          </p>
          <h1 className="wb-h1">
            {t("workbench.capabilities.title", { defaultValue: "What the library can rely on" })}
          </h1>
          <p className="wb-lede">
            {t("workbench.capabilities.lede", {
              defaultValue:
                "Integrations that unlock assisted extraction, shared experience contracts and provenance. A missing service is a visible finding, not a skipped check.",
            })}
          </p>
        </div>
        <div className="wb-actions">
          <HealthIndicator state={overallHealth} />
          <Chip tone={unavailable > 0 ? "amber" : "green"}>
            {t("workbench.capabilities.checked", {
              defaultValue: "Checked {{age}}",
              age: formatRelative(checked),
            })}
          </Chip>
          <CommandButton
            variant="ghost"
            size="md"
            action={async () => {
              await capabilities.refetch({ throwOnError: true });
            }}
            disabled={capabilities.isFetching}
            pendingLabel={t("workbench.capabilities.checking", { defaultValue: "Checking…" })}
            successLabel={t("workbench.capabilities.checkedNow", { defaultValue: "Up to date" })}
            errorLabel={t("workbench.capabilities.checkFailed", { defaultValue: "Check failed" })}
          >
            <RefreshCw aria-hidden size={14} />
            {t("workbench.capabilities.refresh", { defaultValue: "Re-check" })}
          </CommandButton>
        </div>
      </div>

      {capabilities.isError ? (
        <ErrorState
          title={t("workbench.capabilities.errorTitle", {
            defaultValue: "The capability registry did not answer.",
          })}
          message={t("workbench.capabilities.errorBody", {
            defaultValue:
              "Recovery commands cannot be shown without the registry; nothing is assumed available.",
          })}
          onRetry={async () => {
            await capabilities.refetch();
          }}
        />
      ) : null}

      <div className="wb-kpis">
        <Kpi
          label={t("workbench.capabilities.kpiAvailable", { defaultValue: "Available" })}
          value={available}
          tone="green"
          detail={t("workbench.capabilities.kpiAvailableDetail", { defaultValue: "Ready to use" })}
        />
        <Kpi
          label={t("workbench.capabilities.kpiDegraded", { defaultValue: "Degraded" })}
          value={degraded}
          tone="amber"
          detail={t("workbench.capabilities.kpiDegradedDetail", {
            defaultValue: "Partial capability",
          })}
        />
        <Kpi
          label={t("workbench.capabilities.kpiUnavailable", { defaultValue: "Unavailable" })}
          value={unavailable}
          tone="red"
          detail={t("workbench.capabilities.kpiUnavailableDetail", {
            defaultValue: "Recovery required",
          })}
        />
        <Kpi
          label={t("workbench.capabilities.kpiTotal", { defaultValue: "Declared" })}
          value={states.length}
          detail={t("workbench.capabilities.kpiTotalDetail", {
            defaultValue: "Optional integrations",
          })}
        />
      </div>

      {capabilities.isLoading ? (
        <div className="wb-grid-2">
          <Skeleton height={180} />
          <Skeleton height={180} />
          <Skeleton height={180} />
          <Skeleton height={180} />
        </div>
      ) : states.length === 0 ? (
        <Empty
          title={t("workbench.capabilities.emptyTitle", {
            defaultValue: "No capabilities declared",
          })}
        >
          {t("workbench.capabilities.emptyBody", {
            defaultValue:
              "The registry returned no integrations. This is an empty registry, not a healthy one.",
          })}
        </Empty>
      ) : (
        <div className="wb-grid-2">
          {states.map((state) => (
            <Panel key={state.id}>
              <PanelHead
                title={
                  <>
                    <Sparkles aria-hidden size={14} className="[color:var(--wb-signal)]" />
                    {state.name}
                  </>
                }
                meta={state.dependencyKind}
              />
              <PanelBody>
                <div className="wb-row [flex-wrap:wrap] [margin-bottom:10px]" >
                  <Tooltip>
                    <TooltipParts.Trigger asChild>
                      <button type="button" className="border-0 bg-transparent p-0 [color:inherit] [cursor:help]">
                        <StatusIndicator
                          status={
                            state.status === "available"
                              ? "success"
                              : state.status === "degraded"
                                ? "pending"
                                : "offline"
                          }
                          label={state.status}
                          urgency={state.status === "unavailable" ? "actionable" : "informational"}
                        />
                      </button>
                    </TooltipParts.Trigger>
                    <TooltipParts.Content>{state.message}</TooltipParts.Content>
                  </Tooltip>
                  {state.required ? (
                    <Chip tone="ice">
                      {t("workbench.capabilities.required", { defaultValue: "required" })}
                    </Chip>
                  ) : null}
                  <span className="wb-small wb-muted-2">{state.message}</span>
                </div>
                <p className="wb-small wb-muted [line-height:1.6]" >
                  {state.description}
                </p>
                <div className="[margin-top:10px]">
                  <span className="wb-caption">
                    {t("workbench.capabilities.enables", { defaultValue: "What it enables" })}
                  </span>
                  <p className="wb-small wb-muted [margin-top:3px]" >
                    {state.features?.length ? state.features.join(" · ") : state.description}
                  </p>
                </div>
                {state.operatorCommand ? (
                  <div className="[margin-top:10px]">
                    <span className="wb-caption">
                      {t("workbench.capabilities.recovery", { defaultValue: "Recovery" })}
                    </span>
                    <div className="wb-row [margin-top:4px]" >
                      <code
                        className="wb-mono wb-small wb-capabilities-command"
                        // A long recovery command scrolls; keyboard users need
                        // to reach it (axe scrollable-region-focusable).
                        // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
                        tabIndex={0}
                        aria-label={t("workbench.capabilities.recoveryCommand", {
                          defaultValue: "Recovery command",
                        })}
                      >
                        {state.operatorCommand}
                      </code>
                      <button
                        type="button"
                        className="wb-iconbtn"
                        aria-label={t("workbench.capabilities.copyCommand", {
                          defaultValue: "Copy recovery command",
                        })}
                        onClick={() => void copy(state.operatorCommand ?? "")}
                      >
                        {copied === state.operatorCommand ? (
                          <Check aria-hidden size={14} />
                        ) : (
                          <Copy aria-hidden size={14} />
                        )}
                      </button>
                    </div>
                  </div>
                ) : null}
                {state.status !== "available" ? (
                  <div className="[margin-top:10px]">
                    <WbButton variant="ghost" size="sm" disabled>
                      <Play aria-hidden size={12} />
                      {t("workbench.capabilities.start", { defaultValue: "Start service" })}
                    </WbButton>
                    <p className="wb-muted-2 wb-small [margin-top:6px]" >
                      {t("workbench.capabilities.startNote", {
                        defaultValue:
                          "Starting a scenario is an operator action. Copy the command above; the workbench does not run it for you.",
                      })}
                    </p>
                  </div>
                ) : null}
              </PanelBody>
            </Panel>
          ))}
        </div>
      )}
    </div>
  );
}
