import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { fetchFederationStatus } from "../../api/search";

/**
 * FederationStatusBar surfaces the active routing strategy, reranker
 * availability, and per-provider reachability with each leaf's index-age
 * evidence. The retired classifier compatibility field is intentionally not
 * presented as an outage. A failed status probe never blocks searching.
 */
export function FederationStatusBar() {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <details data-testid={selectors.search.statusBar} onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary className="cursor-pointer text-sm font-medium">{t(strings.search.statusHeading)}</summary>
      {open && <FederationSnapshot />}
    </details>
  );
}

// Status fans out across the fleet. Keep it off the form's request path.
function FederationSnapshot() {
  const { t } = useTranslation();
  const { data, isFetching, error } = useQuery({
    queryKey: ["federation-status"],
    queryFn: ({ signal }) => fetchFederationStatus(signal),
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    staleTime: 0,
    gcTime: 0,
  });

  if (isFetching) {
    return (
      <p className="text-xs text-app-muted-foreground" role="status">
        {t(strings.search.statusHeading)}…
      </p>
    );
  }

  if (error || !data) {
    return (
      <p className="text-xs text-app-muted-foreground" role="status">
        {t(strings.search.statusError)}
      </p>
    );
  }

  const reachable = data.providers.filter((p) => p.reachable).length;

  return (
    <div
      className="flex flex-wrap items-center gap-2 text-xs"
    >
      <span className="rounded-full border border-app-border px-2 py-0.5 text-app-foreground">
        {t(strings.search.routingStrategy)}: {data.activeStrategy || t(strings.search.notReported)}
      </span>
      <ModelChip label={t(strings.search.reranker)} ok={data.rerankerAvailable} okLabel={t(strings.search.available)} offLabel={t(strings.search.unavailable)} />
      <span className="text-app-muted-foreground">
        {t(strings.search.providersReachable, { reachable, total: data.providers.length })}
      </span>
      <div className="flex flex-wrap gap-1.5">
        {data.providers.map((p) => (
          <span
            key={p.providerId}
            data-testid={selectors.search.providerChip({ providerId: p.providerId })}
            title={`reachability: ${p.reachability}; index age: ${p.indexAge}`}
            className={
              "rounded-full border px-2 py-0.5 " +
              (p.reachable
                ? "border-app-border text-app-foreground"
                : "border-app-destructive/40 text-app-destructive")
            }
          >
            {p.reachable ? "✓" : "✗"} {p.providerId}
          </span>
        ))}
      </div>
    </div>
  );
}

function ModelChip({
  label,
  ok,
  okLabel,
  offLabel,
}: {
  label: string;
  ok: boolean;
  okLabel: string;
  offLabel: string;
}) {
  return (
    <span
      className={
        "rounded-full border px-2 py-0.5 " +
        (ok ? "border-app-border text-app-foreground" : "border-app-destructive/40 text-app-destructive")
      }
    >
      {label}: {ok ? okLabel : offLabel}
    </span>
  );
}
