import { useQuery } from "@tanstack/react-query";
import { ExternalLink, Info } from "lucide-react";
import { fetchReadiness } from "../../api/readiness";
import { i18n } from "../../i18n";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";

export function StepIntegrationsDeferred({ target = "local" }: { target?: string }) {
  const { data, isError, isLoading, refetch } = useQuery({
    queryKey: ["readiness", target],
    queryFn: () => fetchReadiness(target),
    retry: false,
  });

  const integrations = data?.integrations.filter((item) => item.category === "integration") ?? [];
  return <div data-testid="step-integrations-deferred">
    <h1 className="text-xl font-semibold sm:text-2xl">{i18n.t("onboarding.integrations.heading")}</h1>
    <div data-testid="integrations-deferred-notice" className="mt-6 rounded-xl border border-warning/30 bg-warning-surface p-5" role="status">
      <Info className="h-5 w-5 text-warning" aria-hidden="true" />
      <h2 className="mt-3 font-medium text-warning">{i18n.t("onboarding.integrations.deferred")}</h2>
      <p className="mt-2 text-sm text-foreground">{i18n.t("onboarding.integrations.intro")}</p>
      {isLoading && <p className="mt-3 text-sm text-muted" aria-live="polite" data-testid="integrations-loading">{i18n.t("onboarding.readiness.loading")}</p>}
      {(isError || !data) && <div className="mt-3" role="alert" data-testid="integrations-load-error">
        <p>{i18n.t("onboarding.readiness.error")}</p>
        <RclButton type="button" className="mt-3 min-h-11 rounded border px-3" onClick={() => { void refetch(); }}>
          {i18n.t("onboarding.readiness.retryProvisioning")}
        </RclButton>
      </div>}
      {data && !isError && integrations.length > 0 && <ul data-testid="declared-integrations" className="mt-4 space-y-2">{integrations.map((integration) => <li key={integration.name} className="rounded-lg border border-warning/20 p-3 text-sm"><span className="font-medium">{integration.name}</span>{integration.required && <span className="ml-2 text-muted">{i18n.t("onboarding.integrations.required")}</span>}{integration.detail && <p className="mt-1 text-xs text-muted">{integration.detail}</p>}</li>)}</ul>}
      {data && !isError && integrations.length === 0 && <p className="mt-3 text-sm text-muted">{i18n.t("onboarding.integrations.none")}</p>}
      <a data-testid="integrations-contract-link" className="mt-3 inline-flex min-h-11 items-center gap-1 rounded px-2 text-sm text-warning underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-focus" href="/docs/configuration/integrations/connectors.md" target="_blank" rel="noreferrer">{i18n.t("onboarding.integrations.readContract")} <ExternalLink className="h-3.5 w-3.5" /></a>
    </div>
  </div>;
}
