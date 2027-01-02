import { useQuery } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";

import { fetchModelStorage, type ModelRoot, type ModelRootComparison, type ModelStorageFinding, type ModelStorageInventory } from "../api/models";
import { Metric } from "../components/Metric";
import { QueryError } from "../components/QueryError";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { formatNumber } from "../i18n/format";
import { errorMessage } from "../lib/errorMessage";
import { Fact, ModelBadge } from "./ModelFacts";
import { ModelPreviews } from "./ModelPreviews";
import { ModelReceipts } from "./ModelReceipts";
import { displayBytes, displayTime, modelPolicyKeys, modelRootKindKeys, modelStatusKeys } from "./modelDisplay";


export function ModelsPage() {
  const { t } = useTranslation();
  const inventory = useQuery({
    queryKey: ["storage", "models"],
    queryFn: fetchModelStorage,
  });

  return (
    <section data-testid={selectors.pages.models} aria-labelledby="models-heading" className="mx-auto flex w-full max-w-7xl flex-col gap-6">
      <header className="flex flex-col items-start gap-4 border-b border-app-border pb-5 sm:flex-row sm:items-end sm:justify-between">
        <div>
          <p className="text-xs font-semibold uppercase tracking-wide text-app-primary">{t(strings.app.eyebrow)}</p>
          <h2 id="models-heading" className="mt-2 text-3xl font-semibold tracking-tight">{t(strings.models.title)}</h2>
          <p className="mt-2 max-w-2xl text-sm text-app-muted-foreground">{t(strings.models.description)}</p>
        </div>
        <Button type="button" variant="secondary" className="gap-2" onClick={() => void inventory.refetch()} disabled={inventory.isFetching}>
          <RefreshCw aria-hidden className="h-4 w-4" />
          {t(inventory.isFetching ? strings.models.refreshing : strings.models.refresh)}
        </Button>
      </header>

      {inventory.isPending && <p role="status" className="text-sm text-app-muted-foreground">{t(strings.models.loading)}</p>}
      {inventory.error && (
        <div role="alert">
          <QueryError testId={selectors.console.error} message={inventory.data ? t(strings.models.refreshFailed) : errorMessage(inventory.error, t)} />
        </div>
      )}
      {inventory.data && (
        <>
          <nav aria-label={t(strings.models.sectionNav)} className="flex flex-wrap gap-x-5 gap-y-1 text-sm text-app-primary">
            <a className="py-2 underline underline-offset-4" href="#model-footprint">{t(strings.models.footprint)}</a>
            <a className="py-2 underline underline-offset-4" href="#model-preview">{t(strings.models.preview)}</a>
            <a className="py-2 underline underline-offset-4" href="#model-receipts">{t(strings.models.receipts)}</a>
          </nav>
          <ModelFootprint inventory={inventory.data} />
          <ModelPreviews runtime={inventory.data.runtime} imageTools={inventory.data.image_tools} />
          <ModelReceipts receipts={inventory.data.receipts ?? []} sources={inventory.data.receipt_sources ?? []} />
        </>
      )}
    </section>
  );
}

function ModelFootprint({ inventory }: { inventory: ModelStorageInventory }) {
  const { t } = useTranslation();
  const { coverage, comparison } = inventory;
  const roots = inventory.roots ?? [];
  const findings = inventory.findings ?? [];
  const rootComparisons = new Map(comparison?.status === "observed" ? comparison.roots?.map((root) => [root.root_id, root]) : undefined);
  const priorObservation = displayTime(comparison?.prior_observed_at);
  const partial = coverage.status !== "complete";
  const unknown = t(strings.models.unknown);

  return (
    <section aria-labelledby="model-footprint" className="space-y-4">
      <div>
        <h3 id="model-footprint" className="text-xl font-semibold">{t(strings.models.footprint)}</h3>
        <p className="mt-1 text-sm text-app-muted-foreground">
          {t(strings.models.observedAt, { time: displayTime(inventory.observed_at) ?? unknown })}
        </p>
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <Metric
          label={t(strings.models.allocated)}
          value={displayBytes(inventory.allocated_bytes) ?? unknown}
          detail={t(partial ? strings.models.partialAllocation : strings.models.scopeAllocation)}
          tone={partial ? "warning" : "neutral"}
        />
        <Metric
          label={t(strings.models.coverage)}
          value={t(partial ? strings.models.status.partial : strings.models.status.complete)}
          detail={t(strings.models.scanCount, { scanned: formatNumber(coverage.entries_scanned), max: formatNumber(coverage.max_entries) })}
          tone={partial ? "warning" : "success"}
        />
      </div>
      <p className="break-words text-sm text-app-muted-foreground">{coverage.scope}</p>
      {comparison && (
        <div className="border-s-2 border-app-border ps-3 text-sm">
          <p className="font-medium">{t(strings.models.growth)}</p>
          {priorObservation && <p>{t(strings.models.priorScan, { time: priorObservation })}</p>}
          {(comparison.evidence || comparison.status === "unknown") && (
            <p className="break-words text-app-muted-foreground">{comparison.evidence || t(strings.models.noComparison)}</p>
          )}
        </div>
      )}
      {Boolean(coverage.evidence?.length || coverage.excluded?.length) && (
        <details open={partial} className="space-y-2 rounded-panel border border-app-border p-3 text-sm">
          <summary className="cursor-pointer font-medium">{t(strings.models.coverageDetails)}</summary>
          {Boolean(coverage.evidence?.length) && (
            <ul className="list-inside list-disc space-y-1 text-app-muted-foreground">
              {coverage.evidence?.map((item) => <li key={item} className="break-words">{item}</li>)}
            </ul>
          )}
          {Boolean(coverage.excluded?.length) && (
            <div>
              <p className="font-medium">{t(strings.models.excluded)}</p>
              <ul className="list-inside list-disc space-y-1 text-app-muted-foreground">
                {coverage.excluded?.map((item) => <li key={item} className="break-words">{item}</li>)}
              </ul>
            </div>
          )}
        </details>
      )}

      {findings.length > 0 && <ModelStorageFindings findings={findings} />}

      {roots.length > 0 ? (
        <ul className="grid gap-3 lg:grid-cols-2">
          {roots.map((root) => <ModelRootCard key={root.id} root={root} comparison={rootComparisons.get(root.id)} />)}
        </ul>
      ) : <EmptyState title={t(strings.models.noRoots)} />}
    </section>
  );
}

function ModelStorageFindings({ findings }: { findings: ModelStorageFinding[] }) {
  const { t } = useTranslation();
  return (
    <div className="space-y-2 rounded-panel border border-app-border p-4">
      <h4 className="font-semibold">{t(strings.models.findings)}</h4>
      <ul className="divide-y divide-app-border text-sm">
        {findings.map((finding) => (
          <li key={JSON.stringify([finding.code, finding.root_id])} className="space-y-1 py-2">
            <div className="flex flex-wrap items-center gap-2">
              <span className="break-all font-medium">{finding.owner}</span>
              <ModelBadge tone={finding.severity === "error" ? "danger" : "warning"}>
                {t(finding.severity === "error" ? strings.models.findingError : strings.models.findingWarning)}
              </ModelBadge>
              {finding.allocated_bytes !== undefined && <span className="tabular-nums">{displayBytes(finding.allocated_bytes)}</span>}
            </div>
            <p className="break-words">{finding.message}</p>
            {finding.path && <p className="break-all font-mono text-xs text-app-muted-foreground">{finding.path}</p>}
          </li>
        ))}
      </ul>
    </div>
  );
}

function ModelRootCard({ root, comparison }: { root: ModelRoot; comparison?: ModelRootComparison }) {
  const { t } = useTranslation();
  return (
    <li className="min-w-0">
      <Card className="h-full">
        <CardHeader>
          <div className="flex flex-wrap items-start justify-between gap-2">
            <CardTitle className="min-w-0 break-words text-base">{root.owner} / {root.entry}</CardTitle>
            <ModelBadge tone={root.status === "measured" ? "success" : root.status === "absent" ? "neutral" : "warning"}>
              {t(modelStatusKeys[root.status])}
            </ModelBadge>
          </div>
          <p className="text-sm text-app-muted-foreground">{t(modelRootKindKeys[root.kind])}</p>
        </CardHeader>
        <CardContent className="space-y-3 text-sm">
          {root.path && <p className="break-all font-mono text-xs text-app-muted-foreground">{root.path}</p>}
          <dl className="grid grid-cols-2 gap-3">
            <div>
              <dt className="text-app-muted-foreground">{t(strings.models.allocated)}</dt>
              <dd className="mt-1 font-medium tabular-nums">{displayBytes(root.allocated_bytes) ?? t(root.status === "absent" ? strings.models.status.absent : strings.models.unknown)}</dd>
            </div>
            <div>
              <dt className="text-app-muted-foreground">{t(strings.models.budget)}</dt>
              <dd className="mt-1 font-medium tabular-nums">{displayBytes(root.budget_bytes) ?? t(strings.models.noBudget)}</dd>
            </div>
            {comparison?.allocated_delta_bytes !== undefined && (
              <Fact label={t(strings.models.allocatedChange)} value={displayBytes(comparison.allocated_delta_bytes, { signed: true })} />
            )}
            {comparison?.previous_allocated_bytes !== undefined && (
              <Fact label={t(strings.models.previousAllocated)} value={displayBytes(comparison.previous_allocated_bytes)} />
            )}
          </dl>
          {comparison?.evidence && <p className="break-words text-app-muted-foreground">{comparison.evidence}</p>}
          <ModelBadge tone={root.policy === "unknown" || root.policy === "uncovered" ? "warning" : "neutral"}>
            {t(modelPolicyKeys[root.policy])}
          </ModelBadge>
          {root.policy_reason && <p className="break-words">{root.policy_reason}</p>}
          {root.evidence && <p className="break-words text-app-muted-foreground">{root.evidence}</p>}
          {Boolean(root.shared_with?.length) && (
            <div className="text-app-muted-foreground">
              <p>{t(strings.models.sharedWith)}</p>
              <ul className="mt-1 space-y-1 font-mono text-xs">
                {root.shared_with?.map((alias) => <li className="break-all" key={alias}>{alias}</li>)}
              </ul>
            </div>
          )}
          {root.canonical_path && root.canonical_path !== root.path && (
            <p className="break-all text-app-muted-foreground">
              {t(strings.models.resolvedPath)} <span className="font-mono text-xs">{root.canonical_path}</span>
            </p>
          )}
        </CardContent>
      </Card>
    </li>
  );
}
