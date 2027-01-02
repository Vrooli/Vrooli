import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CircleAlert, CircleCheck, Download, RefreshCw } from "lucide-react";
import type { ActionSpec, ComponentReadiness } from "../api/deviceControl";
import { listComponents, runComponentAction } from "../api/deviceControl";
import { Failure, Loading } from "../components/Feedback";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

function installActionFor(component: ComponentReadiness, actions: Map<string, ActionSpec>) {
  if (component.available) return undefined;
  return actions.get(component.action_ids?.install ?? component.action_id ?? "");
}

function repairActionFor(component: ComponentReadiness, actions: Map<string, ActionSpec>) {
  if (!component.available || !component.health || component.health.status === "ready") return undefined;
  return actions.get(component.action_ids?.repair ?? component.action_ids?.install ?? "");
}

function ComponentRow({
  component,
  actions,
}: {
  component: ComponentReadiness;
  actions: Map<string, ActionSpec>;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const healthy = component.available && (!component.health || component.health.status === "ready");
  const action = installActionFor(component, actions) ?? repairActionFor(component, actions);
  const consumers = (component.required_by ?? []).map((item) => item.strategy_id);
  const run = useMutation({
    mutationFn: () => runComponentAction(component.name, action!.id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["host-components"] });
    },
  });
  return (
    <div className="item stack tight host-component">
      <div className="row">
        {healthy ? (
          <CircleCheck color="var(--accent)" size={18} aria-hidden />
        ) : (
          <CircleAlert color="var(--danger)" size={18} aria-hidden />
        )}
        <div className="grow">
          <strong>{component.title || component.name}</strong>
          <small>
            {healthy
              ? t(strings.checks.ready)
              : component.available
                ? t(strings.checks.degraded)
                : t(strings.checks.missing)}
            {component.health?.detail ? ` · ${component.health.detail}` : ""}
          </small>
        </div>
        {component.installable && action && (
          <button
            disabled={run.isPending}
            onClick={() => run.mutate()}
            title={component.install_reason}
          >
            <Download size={16} aria-hidden />
            {action.title}
          </button>
        )}
      </div>
      <p>{component.reason}</p>
      {component.path && (
        <small>
          {t(strings.checks.source, { source: component.source })} <code>{component.path}</code>
        </small>
      )}
      {!!consumers.length && (
        <small>{t(strings.checks.requiredBy, { strategies: consumers.join(", ") })}</small>
      )}
      {run.data?.message && <small role="status">{run.data.message}</small>}
      {run.data?.next_action && <p>{run.data.next_action}</p>}
      <Failure error={run.error} retry={() => run.reset()} />
      {action && (
        <details className="host-component-guide">
          <summary>{action.title}</summary>
          <p>{action.instructions}</p>
          <small>{action.verification}</small>
          {action.command && <code>{action.command}</code>}
          {action.verify_command && <code>{action.verify_command}</code>}
        </details>
      )}
    </div>
  );
}

// HostComponents shows the server's declared host tools, what they support,
// and whether this machine can run them. The action guide is the server's
// ActionSpec, so a missing tool points at the same install/repair procedure the
// CLI, API and docs use instead of a second copy in Studio.
export function HostComponents({ compact = false }: { compact?: boolean }) {
  const { t } = useTranslation();
  const [verified, setVerified] = useState(false);
  const query = useQuery({
    queryKey: ["host-components", verified],
    queryFn: () => listComponents(verified),
    retry: false,
    gcTime: 0,
  });
  const components = query.data?.components ?? [];
  const actions = new Map((query.data?.actions ?? []).map((item) => [item.id, item]));
  return (
    <section className="panel stack host-components" data-testid="host-components">
      <div className="row wrap">
        <h2 className="grow">{t(strings.checks.components)}</h2>
        <button
          disabled={query.isFetching}
          onClick={() => {
            if (verified) void query.refetch();
            else setVerified(true);
          }}
        >
          <RefreshCw size={16} aria-hidden />
          {t(strings.checks.checkTools)}
        </button>
      </div>
      {!compact && <p className="muted">{t(strings.checks.componentsHint)}</p>}
      {query.isLoading && <Loading />}
      {query.isError && <Failure error={query.error} retry={() => void query.refetch()} />}
      {query.isSuccess && !components.length && <p>{t(strings.settings.empty)}</p>}
      {components.map((component) => (
        <ComponentRow key={component.name} component={component} actions={actions} />
      ))}
    </section>
  );
}
