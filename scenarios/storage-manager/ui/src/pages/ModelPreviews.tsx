import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";

import type { ImageModel, ModelPolicyVerdict, ModelStorageInventory, RuntimeModel, RuntimeModelStore, RuntimePolicy } from "../api/models";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { formatNumber } from "../i18n/format";
import { Fact, ModelBadge, ReacquireFact } from "./ModelFacts";
import { displayBytes, displayDuration, displayPercent, displayTime, modelBandKeys, modelPolicyKeys, modelStatusKeys } from "./modelDisplay";

type RuntimePreview = ModelStorageInventory["runtime"];
type ImagePreview = ModelStorageInventory["image_tools"];

const approvalOptions = {
  operator: strings.models.policy.approval_required,
  automatic: strings.models.policy.automatic,
  report_only: strings.models.reportOnly,
};

export function ModelPreviews({ runtime, imageTools }: { runtime: RuntimePreview; imageTools: ImagePreview }) {
  const { t } = useTranslation();

  return (
    <section aria-labelledby="model-preview" className="space-y-4">
      <div>
        <h3 id="model-preview" className="text-xl font-semibold">{t(strings.models.preview)}</h3>
        <p className="mt-1 text-sm text-app-muted-foreground">{t(strings.models.previewDescription)}</p>
      </div>
      <RuntimeModelPreview runtime={runtime} />
      <ImageModelPreview imageTools={imageTools} />
    </section>
  );
}

function SourceHeader({ title, status, evidence, observedAt }: { title: string; status: "observed" | "partial" | "unknown"; evidence?: string; observedAt?: string }) {
  const { t } = useTranslation();
  return (
    <CardHeader>
      <div className="flex flex-wrap items-start justify-between gap-2">
        <CardTitle className="text-base">{title}</CardTitle>
        <ModelBadge tone={status === "observed" ? "success" : "warning"}>{t(modelStatusKeys[status])}</ModelBadge>
      </div>
      {observedAt && <p className="text-sm text-app-muted-foreground">{t(strings.models.observedAt, { time: displayTime(observedAt) ?? t(strings.models.unknown) })}</p>}
      {evidence && <p className="break-words text-sm text-app-muted-foreground">{evidence}</p>}
    </CardHeader>
  );
}

function RuntimeModelPreview({ runtime }: { runtime: RuntimePreview }) {
  const { t } = useTranslation();
  const { decision } = runtime;
  const candidates = decision?.candidates ?? [];
  const verdicts = new Map(runtime.model_verdicts?.map((entry) => [JSON.stringify([entry.owner, entry.model]), entry]));
  return (
    <Card>
      <SourceHeader title={t(strings.models.runtime)} status={runtime.status} evidence={runtime.evidence} observedAt={decision?.observed_at} />
      {(runtime.approval || runtime.policy) && (
        <CardContent className="space-y-3 text-sm">
          {runtime.approval && <dl><Fact label={t(strings.models.approval)} value={t(approvalOptions[runtime.approval])} /></dl>}
          {runtime.policy && <RuntimePolicyDetails policy={runtime.policy} />}
        </CardContent>
      )}
      {decision && (
        <CardContent className="space-y-4">
          <dl className="grid grid-cols-2 gap-3 text-sm">
            <Fact label={t(strings.models.pressure)} value={t(modelBandKeys[decision.band])} />
            <Fact label={t(strings.models.selectedEstimate)} value={displayBytes(decision.selected_bytes)} />
          </dl>
          {decision.stores?.map((store) => <RuntimeStore key={store.resource} store={store} />)}
          {decision.filesystems?.map((filesystem) => (
            <div key={filesystem.id} className="space-y-2 border-t border-app-border pt-3 text-sm">
              <p className="break-all font-mono text-xs">{filesystem.path}</p>
              <dl className="grid grid-cols-2 gap-3 md:grid-cols-3">
                <Fact label={t(strings.models.pressure)} value={t(modelBandKeys[filesystem.band])} />
                <Fact label={t(strings.models.freeSpace)} value={displayPercent(filesystem.free_percent)} />
                <Fact label={t(strings.models.projectedFree)} value={displayPercent(filesystem.projected_free_percent)} />
                {filesystem.pressure_idle_window_seconds !== undefined && (
                  <Fact label={t(strings.models.currentPressureIdleWindow)} value={displayDuration(filesystem.pressure_idle_window_seconds)} />
                )}
              </dl>
              {filesystem.shortfall && <p className="break-words border-s-2 border-app-warning ps-2">{filesystem.shortfall}</p>}
            </div>
          ))}
          {candidates.length > 0 ? (
            <ul aria-label={t(strings.models.runtimeModels)} className="divide-y divide-app-border border-y border-app-border">
              {candidates.map((model) => (
                <RuntimeModelRow key={JSON.stringify([model.resource, model.name, model.digest])} model={model}
                  verdict={verdicts.get(JSON.stringify([model.resource, model.name]))} />
              ))}
            </ul>
          ) : <p className="text-sm text-app-muted-foreground">{t(strings.models.noObservedModels)}</p>}
        </CardContent>
      )}
    </Card>
  );
}

function RuntimePolicyDetails({ policy }: { policy: RuntimePolicy }) {
  const { t } = useTranslation();
  const {
    pressure_idle_window_seconds: pressureIdleWindow,
    pressure_idle_minimum_seconds: pressureIdleMinimum,
    pressure_idle_minimum_at_free_percent: pressureIdleMinimumAt,
    evict_below_free_percent: evictThreshold,
  } = policy;
  const pressureIdle = pressureIdleWindow === undefined ? undefined : displayDuration(pressureIdleWindow);
  const pressureIdleRamp = pressureIdle !== undefined && pressureIdleMinimum !== undefined && pressureIdleMinimumAt !== undefined
    ? t(strings.models.pressureIdleRamp, {
      start: pressureIdle,
      startAt: displayPercent(evictThreshold),
      minimum: displayDuration(pressureIdleMinimum),
      minimumAt: displayPercent(pressureIdleMinimumAt),
    })
    : undefined;
  const budgetEviction = policy.budget_eviction;
  return (
    <details className="space-y-2">
      <summary className="cursor-pointer text-app-muted-foreground">{t(strings.models.configuredThresholds)}</summary>
      <dl className="grid grid-cols-2 gap-3 md:grid-cols-3">
        <Fact label={t(strings.models.interval)} value={displayDuration(policy.check_interval_seconds)} />
        <Fact label={t(strings.models.idleWindow)} value={displayDuration(policy.idle_window_seconds)} />
        <Fact label={t(strings.models.pressureIdleWindow)} value={pressureIdleRamp ?? pressureIdle} />
        <Fact label={t(strings.models.alertThreshold)} value={displayPercent(policy.notify_below_free_percent)} />
        <Fact label={t(strings.models.evictThreshold)} value={displayPercent(evictThreshold)} />
        <Fact label={t(strings.models.evictTarget)} value={displayPercent(policy.evict_until_free_percent)} />
        <Fact label={t(strings.models.budgetEviction)} value={budgetEviction === undefined ? undefined : t(budgetEviction ? strings.models.budgetEvictionEnabled : strings.models.budgetEvictionDisabled)} />
        <Fact label={t(strings.models.tagPenalty)} value={formatNumber(policy.registry_tag_refetch_penalty)} />
      </dl>
    </details>
  );
}

function RuntimeStore({ store }: { store: RuntimeModelStore }) {
  const { t } = useTranslation();
  return (
    <div className="space-y-2 border-t border-app-border pt-3 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <p className="break-all font-medium">{store.resource}</p>
        <ModelBadge tone={!store.error && store.usage_tracked ? "neutral" : "warning"}>
          {t(store.error ? strings.models.status.unknown : store.usage_tracked ? strings.models.usageTracked : strings.models.usageUnknown)}
        </ModelBadge>
      </div>
      {store.model_root && <p className="break-all font-mono text-xs text-app-muted-foreground">{store.model_root}</p>}
      {store.error && <p className="break-words text-app-muted-foreground">{store.error}</p>}
      <dl className="grid grid-cols-2 gap-3 md:grid-cols-3">
        <Fact label={t(strings.models.storeSize)} value={store.error ? undefined : displayBytes(store.store_bytes)} />
        <Fact label={t(strings.models.budget)} value={store.budget_bytes > 0 ? displayBytes(store.budget_bytes) : t(store.error ? strings.models.unknown : strings.models.noBudget)} />
        {store.over_budget_bytes > 0 && <Fact label={t(strings.models.overBudget)} value={displayBytes(store.over_budget_bytes)} />}
      </dl>
    </div>
  );
}

function RuntimeModelRow({ model, verdict }: { model: RuntimeModel; verdict?: ModelPolicyVerdict }) {
  const { t } = useTranslation();
  const status = model.selected_for ? strings.models.status.selected : model.held ? strings.models.status.held : model.eligible ? strings.models.status.eligible : strings.models.unknown;
  const hasDetails = model.digest || model.reacquire?.length || model.selected_for;
  const eligibility = displayTime(model.idle_eligible_after);
  return (
    <li className="space-y-2 py-3 text-sm">
      <ModelHeading name={model.name} selected={Boolean(model.selected_for)} held={Boolean(model.held)} label={t(status)} />
      <p className="break-words text-app-muted-foreground">{model.resource}</p>
      <dl className="grid grid-cols-2 gap-3 md:grid-cols-3">
        <Fact label={t(strings.models.storeSize)} value={displayBytes(model.bytes)} />
        <Fact label={t(strings.models.uniqueEstimate)} value={displayBytes(model.unique_bytes)} />
        <Fact label={t(strings.models.lastActivity)} value={displayTime(model.last_activity)} />
        {eligibility && (
          <Fact label={t(strings.models.earliestIdle)} value={t(strings.models.earliestIdleAt, { time: eligibility })} />
        )}
      </dl>
      {model.held && <p className="break-words text-app-muted-foreground">{model.held}</p>}
      {verdict && <dl><PolicyFact verdict={verdict} reportedReason={model.held} /></dl>}
      {Boolean(hasDetails) && (
        <details className="space-y-2">
          <summary className="cursor-pointer text-app-muted-foreground">{t(strings.models.modelDetails)}</summary>
          <dl className="space-y-2">
            {model.selected_for && <Fact label={t(strings.models.selectionReason)} value={model.selected_for} />}
            {model.digest && <Fact label={t(strings.models.digest)} value={<code>{model.digest}</code>} />}
            <ReacquireFact command={model.reacquire} exact={model.reacquire_exact} />
          </dl>
        </details>
      )}
    </li>
  );
}

function ImageModelPreview({ imageTools }: { imageTools: ImagePreview }) {
  const { t } = useTranslation();
  const { report } = imageTools;
  const candidates = report?.candidates ?? [];
  const verdicts = new Map(imageTools.model_verdicts?.map((entry) => [entry.model, entry]));
  return (
    <Card>
      <SourceHeader title={t(strings.models.imageTools)} status={imageTools.status} evidence={imageTools.evidence} observedAt={report?.observed_at} />
      {report && (
        <CardContent className="space-y-4">
          {report.policy && (
            <dl className="grid grid-cols-2 gap-3 text-sm md:grid-cols-4">
              <Fact label={t(strings.models.approval)} value={t(report.policy.auto_offload ? strings.models.policy.automatic : strings.models.policy.approval_required)} />
              <Fact label={t(strings.models.floor)} value={displayBytes(report.policy.floor_bytes)} />
              <Fact label={t(strings.models.reserve)} value={displayBytes(report.policy.reserve_bytes)} />
              <Fact label={t(strings.models.ample)} value={displayBytes(report.policy.ample_bytes)} />
            </dl>
          )}
          <dl className="grid grid-cols-2 gap-3 text-sm md:grid-cols-4">
            <Fact label={t(strings.models.pressure)} value={report.mode} />
            <Fact label={t(strings.models.freeSpace)} value={displayBytes(report.free_bytes)} />
            <Fact label={t(strings.models.headroom)} value={displayBytes(report.headroom_bytes)} />
            <Fact label={t(strings.models.projectedHeadroom)} value={displayBytes(report.projected_headroom_bytes)} />
            <Fact label={t(strings.models.storeSize)} value={displayBytes(report.installed_bytes)} />
            <Fact label={t(strings.models.selectedEstimate)} value={displayBytes(report.selected_bytes)} />
            <Fact label={t(strings.models.staging)} value={displayBytes(report.staging_bytes)} />
            <Fact label={t(strings.models.abandonedStaging)} value={displayBytes(report.abandoned_staging_bytes)} />
            {Number(report.shortfall_bytes) > 0 && <Fact label={t(strings.models.shortfall)} value={displayBytes(report.shortfall_bytes)} />}
          </dl>
          {candidates.length > 0 ? (
            <ul aria-label={t(strings.models.imageModels)} className="divide-y divide-app-border border-y border-app-border">
              {candidates.map((model) => <ImageModelRow key={model.model_id} model={model} verdict={verdicts.get(model.model_id)} />)}
            </ul>
          ) : <p className="text-sm text-app-muted-foreground">{t(strings.models.noObservedModels)}</p>}
        </CardContent>
      )}
    </Card>
  );
}

function ImageModelRow({ model, verdict }: { model: ImageModel; verdict?: ModelPolicyVerdict }) {
  const { t } = useTranslation();
  const protections = model.protected ?? [];
  const holdReasons = protections.join(", ");
  const status = model.selected ? strings.models.status.selected : protections.length > 0 ? strings.models.status.held : strings.models.status.eligible;
  return (
    <li className="space-y-2 py-3 text-sm">
      <ModelHeading name={model.model_id} selected={Boolean(model.selected)} held={protections.length > 0} label={t(status)} />
      <dl className="grid grid-cols-2 gap-3 md:grid-cols-3">
        <Fact label={t(strings.models.storeSize)} value={displayBytes(model.bytes)} />
        <Fact label={t(strings.models.bytesBasis)} value={model.bytes_basis} />
        <Fact label={t(strings.models.lastActivity)} value={displayTime(model.last_use)} />
        {model.selection_reason && <Fact label={t(strings.models.selectionReason)} value={model.selection_reason} />}
        {holdReasons && <Fact label={t(strings.models.protections)} value={holdReasons} />}
        {verdict && <PolicyFact verdict={verdict} reportedReason={holdReasons} />}
      </dl>
    </li>
  );
}

function ModelHeading({ name, selected, held, label }: { name: string; selected: boolean; held: boolean; label: string }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-2">
      <p className="min-w-0 break-words font-medium">{name}</p>
      <ModelBadge tone={selected ? "info" : held ? "warning" : "neutral"}>{label}</ModelBadge>
    </div>
  );
}

function PolicyFact({ verdict, reportedReason }: { verdict: ModelPolicyVerdict; reportedReason?: string }) {
  const { t } = useTranslation();
  const reason = verdict.policy_reason === reportedReason ? undefined : verdict.policy_reason;
  return <Fact label={t(strings.models.policyLabel)} value={<>{t(modelPolicyKeys[verdict.policy])}{reason && <p>{reason}</p>}</>} />;
}
