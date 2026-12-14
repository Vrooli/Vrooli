import { distributionPolicy } from "../../lib/distribution";
/**
 * The settings panel for the selected harness. Rows appear only when that
 * harness supports them, and every value states what will really happen: an
 * unknown window is stated, a limit that cannot reach the command says so, and a
 * usage mode's lowering shows in the model row.
 */
import { BackupApproval } from "../CodingBackup";
import { useRef, useState, type ReactNode } from "react";
import { Card } from "@vrooli/react-component-library/Card/1";
import { Progress } from "@vrooli/react-component-library/Progress/1";
import { Switch } from "@vrooli/react-component-library/Switch/1";
import { Select } from "@vrooli/react-component-library/Select/2";
import { LimitKind, RouteKind, type RoleModelChoice } from "@vrooli/proto-types/web-console/v1/modelselection/model_selection_pb";
import { TriangleAlert } from "lucide-react";
import type { TFunction } from "i18next";
import { useTranslation } from "react-i18next";

import { contextLimitRecord, type UsageModeAgent, type UsageModeView } from "../../api/usageMode";
import { strings } from "../../consts/strings";
import { cn } from "../../lib/classnames";
import ErrorBanner from "../ErrorBanner";
import type { ErrorInfo } from "../../lib/errors";
import { formatClockTime, formatDate, formatLongDuration, formatTokens } from "../../lib/localeFormat";
import { slugify } from "../../lib/slugify";
import { LANDING_PAGE_URL } from "../../shared/upgradeDestination";
import type { AgentCard } from "./agentGrid";
import { FOCUS_RING } from "./controls";
import ModelPicker from "./ModelPicker";
import type { AgentActionRun } from "./useAgentUpdates";
import type { BillingAccountController } from "./useBillingAccount";
import type { Harness } from "./useHarnesses";
import { choiceBlocked, limitOptions, modelLabel, roleChoiceKey, type ModelPolicyController } from "./useModelPolicy";

const LOWERED_VALUE = "__launcher_lowered__";
const HINT = "text-xs leading-[18px] text-wc-text-muted";
const FIELD_GRID = "grid grid-cols-[4.75rem_minmax(0,1fr)] items-center gap-x-2";

function routeKindLabel(kind: RouteKind, t: TFunction): string {
  switch (kind) {
    case RouteKind.LOCAL: return t(strings.terminalLauncher.routeKindLocal);
    case RouteKind.OWN_KEY: return t(strings.terminalLauncher.routeKindOwnKey);
    case RouteKind.VROOLI_CREDITS: return t(strings.terminalLauncher.routeKindCredits);
    case RouteKind.HOSTED: return t(strings.terminalLauncher.routeKindHosted);
    default: return t(strings.terminalLauncher.routeKindUnknown);
  }
}

function routeLimitDisclosure(choice: RoleModelChoice, t: TFunction, locale?: string): string {
  const limit = choice.applicableLimit;
  if (limit?.kind === LimitKind.NO_MONETARY_SPEND) return t(strings.terminalLauncher.routeLimitNoSpend);
  if (limit?.kind === LimitKind.SELECTABLE_CREDITS_CAP) {
    const maximum = new Intl.NumberFormat(locale).format(limit.maxValue);
    return t(strings.terminalLauncher.routeLimitCreditsCap, { maximum });
  }
  if (limit?.kind === LimitKind.OWNER_ENFORCED_VALUE) {
    return t(strings.terminalLauncher.routeLimitOwnerValue, { maximum: new Intl.NumberFormat(locale).format(limit.maxValue), unit: limit.unit });
  }
  if (choice.routeKind === RouteKind.HOSTED) return t(strings.terminalLauncher.routeLimitQuotaUnknown);
  return t(strings.terminalLauncher.routeLimitNotReported);
}

function economicsDisclosure(choice: RoleModelChoice, t: TFunction, locale?: string): ReactNode {
  const economics = choice.economics;
  if (!economics) return <p className="m-0">{t(strings.terminalLauncher.modelEconomicsUnknown)}</p>;
  const number = (value: number) => new Intl.NumberFormat(locale, { minimumFractionDigits: value < 0.1 ? 3 : 2, maximumFractionDigits: 4 }).format(value);
  const lines: string[] = [];
  if (economics.inputPricePerMillionUsd > 0 || economics.outputPricePerMillionUsd > 0) {
    lines.push(t(strings.terminalLauncher.modelPrice, { input: number(economics.inputPricePerMillionUsd), output: number(economics.outputPricePerMillionUsd) }));
  }
  if (economics.subscriptionAllowanceFactor > 0) {
    lines.push(t(strings.terminalLauncher.modelAllowance, { factor: number(economics.subscriptionAllowanceFactor), unit: economics.subscriptionAllowanceUnit || "plan usage" }));
  }
  if (economics.qualityStatus) lines.push(t(strings.terminalLauncher.modelQuality, { status: economics.qualityStatus }));
  if (lines.length === 0) lines.push(t(strings.terminalLauncher.modelEconomicsUnknown));
  const observedAt = economics.priceObservedAt || economics.subscriptionAllowanceObservedAt || economics.qualityObservedAt;
  const observed = observedAt ? formatDate(observedAt, locale) : undefined;
  return <div className="space-y-1.5">
    <div className="grid gap-1.5 sm:grid-cols-2">
      {lines.map((line) => <p key={line} className="m-0 rounded border border-wc-default/70 bg-wc-surface-sunken px-2 py-1.5">{line}</p>)}
    </div>
    {economics.qualitySummary && <p className="m-0 text-wc-text-secondary">{economics.qualitySummary}</p>}
    <div className="flex flex-wrap gap-x-3 gap-y-1 text-[11px]">
      {observed && <span className="text-wc-text-faint">{t(strings.terminalLauncher.modelObserved, { date: observed })}</span>}
      {(economics.priceSource || economics.subscriptionAllowanceSource) && <span>Source: {economics.priceSourceUrl || economics.subscriptionAllowanceSourceUrl
        ? <a href={economics.priceSourceUrl || economics.subscriptionAllowanceSourceUrl} target="_blank" rel="noopener noreferrer" className="underline underline-offset-2">{economics.priceSource || economics.subscriptionAllowanceSource}</a>
        : economics.priceSource || economics.subscriptionAllowanceSource}</span>}
    </div>
  </div>;
}

function choiceEconomicsSummary(choice: RoleModelChoice, t: TFunction, locale?: string): string {
  const economics = choice.economics;
  const number = (value: number) => new Intl.NumberFormat(locale, { minimumFractionDigits: value < 0.1 ? 3 : 2, maximumFractionDigits: 4 }).format(value);
  const facts: string[] = [];
  if (economics && (economics.inputPricePerMillionUsd > 0 || economics.outputPricePerMillionUsd > 0)) {
    facts.push(t(strings.terminalLauncher.modelPrice, { input: number(economics.inputPricePerMillionUsd), output: number(economics.outputPricePerMillionUsd) }));
  }
  if (economics?.subscriptionAllowanceFactor && economics.subscriptionAllowanceFactor > 0) {
    facts.push(t(strings.terminalLauncher.modelAllowance, { factor: number(economics.subscriptionAllowanceFactor), unit: economics.subscriptionAllowanceUnit || "plan usage" }));
  }
  return facts.join(" · ") || t(strings.terminalLauncher.modelEconomicsUnknown);
}

function Row({ children, testId }: { children: ReactNode; testId?: string }) {
  return <div data-testid={testId} className="grid gap-2 border-b border-wc-default px-3 py-2.5 last:border-b-0">{children}</div>;
}

/** Label and control on one line. The control fills the rest, so its list never covers the label. */
function Field({ label, labelId, children }: { label: string; labelId?: string; children: ReactNode }) {
  return (
    <div className={FIELD_GRID}>
      <span id={labelId} className="text-sm font-medium text-wc-text-primary">{label}</span>
      <div className="min-w-0">{children}</div>
    </div>
  );
}

const Value = ({ children, testId }: { children: ReactNode; testId?: string }) => (
  <span data-testid={testId} className="block min-h-11 truncate text-end text-[13px] leading-[44px] text-wc-text-muted">{children}</span>
);

function ModelRows({ card, model, effectiveChoice, canChoose, saveAgent, fullPower, onFullPower, onOpenDetail, refresh }: {
  refresh: CatalogRefresh;
  card: AgentCard;
  model: ModelPolicyController;
  effectiveChoice?: RoleModelChoice;
  canChoose: boolean;
  saveAgent?: UsageModeAgent;
  fullPower: boolean;
  onFullPower: (on: boolean) => void;
  onOpenDetail: () => void;
}) {
  const { t, i18n } = useTranslation();
  const { policy, choices, sources, explicitChoice, declaredDefault, fallbackChoice, defaultChoice, stale } = model;
  const selectable = model.selectable && canChoose && !model.literal;
  const lowered = !model.literal && saveAgent?.model && !explicitChoice && !fullPower ? saveAgent.model : null;
  const usualName = modelLabel(model, saveAgent?.usualModel);
  const loweredName = modelLabel(model, lowered ?? undefined);
  const defaultName = loweredName ?? (fullPower ? usualName : undefined) ?? defaultChoice?.displayName;

  // Each model once. The default is marked, never listed a second time beside itself.
  const choiceLabel = (choice: RoleModelChoice) => choice.isDefault ? t(strings.terminalLauncher.modelIsDefault, { model: choice.displayName }) : choice.displayName;
  const selected = effectiveChoice ?? defaultChoice;
  const sourceChoices = choices.filter(choice => choice.source === selected?.source);
  const currentValue = lowered && !effectiveChoice ? LOWERED_VALUE : selected ? roleChoiceKey(selected) : "";
  const modelOptions = [
    ...(lowered && !effectiveChoice ? [{ value: LOWERED_VALUE, label: lowered }] : []),
    ...sourceChoices.map((choice) => ({ value: roleChoiceKey(choice), label: choiceLabel(choice), disabled: choiceBlocked(choice, stale) })),
  ];
  const useModelComparison = selectable && !fullPower && choices.length > 1;
  const providerChoice = effectiveChoice;
  const providerSource = providerChoice?.source ?? "";

  const sourceControl = providerChoice && (selectable && !fullPower && sources.length > 1
    ? (
      <Select aria-label={t(strings.terminalLauncher.modelSource)} data-testid="launcher-model-source" value={providerSource} options={sources.map((source) => {
        const inSource = choices.filter((choice) => choice.source === source);
        return { value: source, label: inSource[0]?.sourceLabel || source, disabled: inSource.every((choice) => choiceBlocked(choice, stale)) };
      })}
        onValueChange={(value) => {
          if (defaultChoice && value === defaultChoice.source) {
            model.choose(saveAgent?.model ? roleChoiceKey(defaultChoice) : null);
            return;
          }
          const next = choices.find((choice) => choice.source === value && !choiceBlocked(choice, stale));
          if (next) model.choose(roleChoiceKey(next));
        }} />
    )
    : <Value testId="launcher-model-source">{providerChoice.sourceLabel || providerChoice.source}</Value>);

  let control: ReactNode;
  let hint: string | undefined;
  if (model.loading) control = <Value testId="launcher-model-loading">{t(strings.terminalLauncher.modelChoicesLoading)}</Value>;
  else if (selectable && !fullPower) {
    control = (
      <Select aria-label={t(strings.terminalLauncher.modelChoice)} data-testid="launcher-model-choice" value={currentValue} options={modelOptions}
        onValueChange={(value) => {
          if (value === LOWERED_VALUE || value === currentValue) return;
          // Choosing the default with no mode lowering it needs no override. Under
          // a mode it does: an explicit model is what beats the mode.
          model.choose(defaultChoice && value === roleChoiceKey(defaultChoice) && !saveAgent?.model ? null : value);
        }} />
    );
  } else {
    control = <Value testId="launcher-model-value">{model.literal ? t(strings.terminalLauncher.modelSetByCommand) : defaultName ?? t(strings.terminalLauncher.modelDefault)}</Value>;
    if (model.literal) hint = t(strings.launcher.settingsDontApply, { name: card.label });
    else if (model.failed || !policy || policy.policyStatus === "unknown") hint = t(strings.terminalLauncher.modelChoicesUnknown);
    else if (policy.policyStatus === "unsupported" || choices.length === 0) hint = policy.detail || undefined;
  }

  if (!hint && !model.loading && policy?.detail && !stale) hint = policy.detail;

  const age = policy?.observedAt ? Date.now() - Date.parse(policy.observedAt) : NaN;
  const hasMetered = choices.some((choice) => choice.metered);
  const offerFullPower = !explicitChoice && !model.literal && saveAgent?.model && saveAgent.fullPowerArgs;
  const refreshRun = refresh.run;
  const refreshing = refreshRun?.phase === "running";
  const [pickerOpen, setPickerOpen] = useState(false);
  const pickerTriggerRef = useRef<HTMLButtonElement>(null);
  const chooseFromPicker = (choice: RoleModelChoice) => {
    model.choose(defaultChoice && roleChoiceKey(defaultChoice) === roleChoiceKey(choice) && !saveAgent?.model ? null : roleChoiceKey(choice));
    setPickerOpen(false);
  };

  return (
    <>
      {stale && !model.loading && (
        <div data-testid="launcher-catalog-stale" className="flex items-center gap-2 border-b border-wc-default bg-wc-warning/10 px-3 py-1 text-xs leading-[18px] text-wc-warning">
          <TriangleAlert className="h-3.5 w-3.5 flex-none" aria-hidden />
          <span className="min-w-0 flex-1 py-1.5">
            {Number.isFinite(age) ? t(strings.terminalLauncher.modelListAge, { age: formatLongDuration(age, i18n.resolvedLanguage) }) : t(strings.terminalLauncher.modelListOld)}
            {hasMetered && ` ${t(strings.terminalLauncher.modelListMeteredOff)}`}
          </span>
          {policy?.operatorCommand
            ? <button type="button" data-testid="launcher-catalog-fix" onClick={onOpenDetail} className={cn("min-h-11 flex-none rounded-[var(--radius-control)] px-1 font-semibold underline underline-offset-2", FOCUS_RING)}>{t(strings.terminalLauncher.modelListDetails)}</button>
            : <button type="button" data-testid="launcher-catalog-refresh" disabled={refreshing} onClick={refresh.start} className={cn("min-h-11 flex-none rounded-[var(--radius-control)] px-1 font-semibold underline underline-offset-2 disabled:no-underline disabled:opacity-70", FOCUS_RING)}>{refreshing ? t(strings.terminalLauncher.modelListRefreshing) : t(strings.terminalLauncher.modelListRefresh)}</button>}
        </div>
      )}
      {refreshRun?.phase === "failed" && <p role="alert" data-testid="launcher-catalog-refresh-error" className="break-words border-b border-wc-default px-3 py-2 text-xs leading-[18px] text-wc-error-text">{refreshRun.message || t(strings.launcher.actionFailed)}</p>}
      {providerChoice && !useModelComparison && (
        <Row>
          <Field label={t(strings.terminalLauncher.modelSource)}>{sourceControl}</Field>
        </Row>
      )}
      {providerChoice && (
        <div className="border-b border-wc-default px-3 py-2 text-xs leading-[18px] text-wc-text-muted">
          <p data-testid="launcher-route-kind" className="m-0 font-medium text-wc-text-secondary">{routeKindLabel(providerChoice.routeKind, t)}</p>
          <p data-testid="launcher-applicable-limit" className="m-0">{routeLimitDisclosure(providerChoice, t, i18n.resolvedLanguage)}</p>
          <div data-testid="launcher-model-economics" data-model-input-price={providerChoice.economics?.inputPricePerMillionUsd || ""} data-model-output-price={providerChoice.economics?.outputPricePerMillionUsd || ""} data-model-allowance-factor={providerChoice.economics?.subscriptionAllowanceFactor || ""} data-model-quality-status={providerChoice.economics?.qualityStatus || ""} className="mt-1 border-t border-wc-default/60 pt-1" aria-label={t(strings.terminalLauncher.modelEconomics)}>{economicsDisclosure(providerChoice, t, i18n.resolvedLanguage)}</div>
          {(providerChoice.routeKind === RouteKind.UNSPECIFIED || (providerChoice.metered && choiceBlocked(providerChoice, stale))) && <p className="m-0 text-wc-warning">{t(strings.terminalLauncher.routeLimitMissingBlocksMetered)}</p>}
        </div>
      )}
      <Row testId="launcher-model-selection">
        {useModelComparison ? (
          <>
            <div className="flex flex-wrap items-center justify-between gap-3 rounded border border-wc-accent/40 bg-wc-accent/5 px-3 py-3">
              <div className="min-w-0">
                <p className="m-0 text-[11px] font-semibold uppercase tracking-wide text-wc-text-muted">{t(strings.terminalLauncher.modelChoice)}</p>
                <p className="m-0 truncate text-sm font-semibold text-wc-text-primary">{selected?.displayName ?? t(strings.terminalLauncher.modelDefault)}</p>
                <p className="m-0 truncate text-xs text-wc-text-muted">{selected ? `${selected.sourceLabel || selected.source} · ${choiceEconomicsSummary(selected, t, i18n.resolvedLanguage)}` : t(strings.terminalLauncher.modelEconomicsUnknown)}</p>
              </div>
              <button ref={pickerTriggerRef} type="button" data-testid="launcher-model-browse" aria-haspopup="dialog" onClick={() => { setPickerOpen(true); }}
                className={cn("min-h-10 shrink-0 rounded-[var(--radius-control)] bg-wc-accent px-3 text-xs font-semibold text-wc-on-accent shadow-sm", FOCUS_RING)}>
                {t(strings.terminalLauncher.modelPickerBrowse)}
              </button>
            </div>
            <details data-testid="launcher-model-advanced" className="rounded border border-wc-default">
              <summary className={cn("cursor-pointer list-none px-3 py-2 text-xs font-semibold text-wc-text-muted", FOCUS_RING)}>{t(strings.terminalLauncher.modelPickerAdvanced)}</summary>
              <div className="grid gap-2 border-t border-wc-default p-3">
                <Field label={t(strings.terminalLauncher.modelSource)}>{sourceControl}</Field>
                <Field label={t(strings.terminalLauncher.modelChoice)}>{control}</Field>
              </div>
            </details>
          </>
        ) : <Field label={t(strings.terminalLauncher.modelChoice)}>{control}</Field>}
        {model.savedRouteUnavailable && <span className={HINT} role="status">{t(strings.terminalLauncher.savedRouteUnavailable)}</span>}
        {hint && <span className={HINT} role="status">{hint}</span>}
        {fallbackChoice && !explicitChoice && !lowered && !fullPower && !model.loading && (
          <span className={HINT} data-testid="launcher-model-fallback">
            {t(strings.terminalLauncher.modelDefaultPaused, { model: declaredDefault?.displayName ?? "", fallback: fallbackChoice.displayName })}
          </span>
        )}
        {saveAgent?.learnModeId && !saveAgent.model && <span className={HINT} data-testid={`launcher-mode-note-${slugify(card.key)}`}>{t(strings.launcher.usageModeLearnArm)}</span>}
        {lowered && saveAgent && (
          <span className={HINT} data-testid={`launcher-mode-note-${slugify(card.key)}`}>{t(strings.launcher.usageModeLowers, { usual: usualName ?? saveAgent.usualModel, lower: loweredName ?? lowered })}</span>
        )}
        {fullPower && saveAgent && <span className={HINT}>{t(strings.launcher.usageModeFullPowerHint, { model: usualName ?? saveAgent.usualModel })}</span>}
        {offerFullPower && (
          <button type="button" data-testid={`launcher-full-power-${slugify(card.key)}`} aria-pressed={fullPower} onClick={() => { onFullPower(!fullPower); }}
            className={cn("min-h-11 justify-self-start rounded text-[13px] font-semibold text-wc-accent", FOCUS_RING)}>
            {fullPower ? t(strings.launcher.usageModeFullPowerOff) : t(strings.launcher.usageModeFullPower, { model: usualName ?? saveAgent.usualModel })}
          </button>
        )}
      </Row>
      <ModelPicker open={pickerOpen} onClose={() => { setPickerOpen(false); }} choices={choices} selected={selected} stale={stale} onSelect={chooseFromPicker} returnFocusRef={pickerTriggerRef} />
    </>
  );
}

function CompactRow({ card, choice, modelName, limit, onLimit, saveAgent }: {
  card: AgentCard;
  choice: RoleModelChoice | undefined;
  modelName: string | undefined;
  limit: number | null;
  onLimit: (tokens: number | null) => void;
  saveAgent?: UsageModeAgent;
}) {
  const { t, i18n } = useTranslation();
  const locale = i18n.resolvedLanguage;
  // Older installed UI proto copies can omit this additive field. In that case
  // keep the provenance unknown rather than substituting the billing source.
  const windowSource = (choice as (typeof choice & { contextWindowSource?: string }) | undefined)?.contextWindowSource;
  const fmt = (tokens: number) => formatTokens(tokens, locale);
  const modeLimit = saveAgent?.model ? saveAgent.contextLimitTokens : undefined;
  const limitRecord = contextLimitRecord({
    model: choice?.model,
    contextWindowTokens: choice?.contextWindowTokens,
    contextWindowSource: windowSource,
    contextLimitTokens: limit ?? modeLimit,
    contextLimitSource: limit !== null ? "Web Console launch selection" : modeLimit ? "Save usage mode" : undefined,
    contextLimitOptions: choice?.contextLimitTokens,
  });
  const options = limitRecord.offeredCompactionPoints ?? [];
  const window = limitRecord.modelWindowTokens ?? 0;
  const selectedLimit = limitRecord.compactionPointTokens;
  const windowText = window > 0 ? t(strings.launcher.contextWindow, { window: fmt(window) }) : t(strings.launcher.contextWindowUnknown);
  let hint: string;
  if (limit !== null && selectedLimit !== null) {
    hint = window > 0 && selectedLimit >= window
      ? t(strings.launcher.contextLimitFull, { window: fmt(window) })
      : t(strings.launcher.contextLimitNear, { limit: fmt(selectedLimit) });
    if (saveAgent?.model) hint = `${hint} ${t(strings.launcher.contextLimitBeatsMode)}`;
  } else if (modeLimit && selectedLimit !== null) hint = t(strings.launcher.contextLimitFromMode, { limit: fmt(selectedLimit) });
  else if (saveAgent?.model) hint = t(strings.launcher.contextLimitMaybeMode);
  else if (modelName) hint = t(strings.launcher.contextLimitDefault, { name: card.label });
  else hint = t(strings.launcher.contextLimitDefaultNoModel, { name: card.label });

  return (
    <Row testId="launcher-context-limit">
      <Field label={t(strings.launcher.contextLimitLabel)}>
        {options.length > 0 ? (
          <Select aria-label={t(strings.launcher.contextLimitLabel)} data-testid="launcher-context-limit-select" value={limit === null ? "default" : String(limit)}
            onValueChange={(value) => { onLimit(value === "default" ? null : Number(value)); }}
            options={[{ value: "default", label: t(strings.launcher.contextLimitDefaultOption) }, ...options.map((tokens) => ({ value: String(tokens), label: fmt(tokens) }))]} />
        ) : <Value>{t(strings.launcher.contextLimitDefaultOption)}</Value>}
      </Field>
      {/* Only a chosen limit has something to show. At Default a full bar says nothing. */}
      {selectedLimit !== null && window > 0 && (
        <span data-wc-rcl-theme data-testid="launcher-context-gauge" data-gauge-percent={Math.round(Math.min(100, (selectedLimit / window) * 100))} className="flex">
          <Progress value={Math.min(selectedLimit, window)} max={window} size="sm" showValue={false} label={windowText} className="!min-w-0 w-full" />
        </span>
      )}
      <span className={HINT}><span data-testid="launcher-context-hint">{hint}</span> <span data-testid="launcher-context-window" className="text-wc-text-faint">{windowText}</span></span>
      <span className="break-words text-[11px] text-wc-text-faint" data-testid="launcher-context-limit-record"
        data-window-tokens={limitRecord.modelWindowTokens ?? "unknown"} data-window-source={limitRecord.modelWindowSource}
        data-compaction-tokens={limitRecord.compactionPointTokens ?? "unknown"} data-compaction-source={limitRecord.compactionPointSource}>
        {limitRecord.modelWindowTokens ? `${fmt(limitRecord.modelWindowTokens)} · ${limitRecord.modelWindowSource}` : t(strings.launcher.contextWindowUnknown)}
        {limitRecord.compactionPointTokens ? ` · ${t(strings.launcher.contextBudgetCompactsAt, { count: limitRecord.compactionPointTokens })}` : ` · ${t(strings.launcher.contextBudgetCompactionUnknown)}`}
      </span>
    </Row>
  );
}

function SaveUsageRow({ card, agent, model, mode, canControl, busy, error, onStart, onEnd }: {
  card: AgentCard;
  agent: UsageModeAgent;
  model: ModelPolicyController;
  mode?: UsageModeView;
  canControl: boolean;
  busy: boolean;
  error: ErrorInfo | null;
  onStart: () => void;
  onEnd: (modeId: string) => void;
}) {
  const { t, i18n } = useTranslation();
  const labelId = `launcher-save-usage-${slugify(card.key)}`;
  const on = Boolean(mode);
  const lower = modelLabel(model, agent.lowerModel) ?? agent.lowerModel;
  const usual = modelLabel(model, agent.usualModel) ?? agent.usualModel;
  // When the default already is the lower model, this launch runs the same either
  // way, so the row says what the mode does change rather than implying a saving.
  const defaultStays = model.defaultChoice?.model === agent.lowerModel;
  const until = !mode || mode.untilKind === "off" || !mode.expiresAt
    ? t(strings.launcher.usageModeUntilOffShort)
    : t(strings.launcher.usageModeUntil, { time: formatClockTime(mode.expiresAt, i18n.resolvedLanguage) });
  return (
    <Row testId="launcher-save-usage">
      <div className="flex min-h-11 items-center justify-between gap-3">
        <span id={labelId} className="text-sm font-medium text-wc-text-primary">{t(strings.launcher.usageModeStartButton)}</span>
        <Switch aria-labelledby={labelId} data-testid="launcher-save-usage-switch" checked={on} disabled={busy || !canControl}
          onCheckedChange={(next) => { if (next) onStart(); else if (mode) onEnd(mode.id); }} />
      </div>
      <span className={HINT}>
        {on
          ? t(defaultStays ? strings.launcher.usageModeOnHintDefaultStays : strings.launcher.usageModeOnHint, { until, name: card.label, lower, usual })
          : t(defaultStays ? strings.launcher.usageModeOffHintDefaultStays : strings.launcher.usageModeOffHint, { lower, usual })}
      </span>
      {!canControl && <span className={HINT}>{t(strings.launcher.usageModeOperatorOnly)}</span>}
      {error && <ErrorBanner
        error={error}
        onRetry={error.retry ? () => { if (mode) onEnd(mode.id); else onStart(); } : undefined}
        className="text-xs"
      />}
    </Row>
  );
}

function BillingRow({ billing, harness, model, creditLimit, onBackup }: { billing: BillingAccountController; harness: string; model: string; creditLimit?: RoleModelChoice["applicableLimit"]; onBackup: () => void }) {
  const { t, i18n } = useTranslation();
  const label = t(strings.terminalLauncher.billingAccount);
  const credits = (value: number | bigint | undefined) => {
    if (value === undefined) return t(strings.terminalLauncher.creditsUnknown);
    if (value < 0) return t(strings.terminalLauncher.creditsUnlimited);
    return new Intl.NumberFormat(i18n.resolvedLanguage).format(value);
  };
  const usable = !billing.accountsLoading && !billing.accountsFailed && billing.accounts.length > 0;
  return (
    <Row>
      <Field label={label}>
        {billing.accountsLoading ? <Value testId="launcher-business-account-loading">{t(strings.terminalLauncher.billingLoading)}</Value>
          : usable ? (
            <Select aria-label={label} data-testid="launcher-business-account" value={billing.accountId}
              options={billing.accounts.map((account) => ({ value: account.id, label: account.display_name }))} onValueChange={billing.setAccountId} />
          ) : null}
      </Field>
      <Field label="Session spending cap">
        {creditLimit?.kind === LimitKind.SELECTABLE_CREDITS_CAP && creditLimit.options.length > 0 ? (
          <Select aria-label="Session spending cap" value={String(billing.maxCredits)}
            options={creditLimit.options.map((value) => ({ value: String(value), label: `${credits(value)} credits` }))}
            onValueChange={(value) => { billing.setMaxCredits(Number(value)); }} />
        ) : <Value testId="launcher-credit-limit-unknown">{t(strings.terminalLauncher.routeLimitNotReported)}</Value>}
      </Field>
      {!billing.blocked && <BackupApproval harness={harness} account={billing.accountId} model={model} cap={billing.maxCredits} onApproved={onBackup} />}
      {billing.accountsFailed && <span role="alert" data-testid="launcher-business-account-error" className="text-xs text-wc-error-text">{t(strings.terminalLauncher.billingUnavailable)}</span>}
      {!billing.accountsLoading && !billing.accountsFailed && billing.accounts.length === 0 && (
        <span role="status" data-testid="launcher-business-account-empty" className={HINT}>
          {t(strings.terminalLauncher.billingEmpty)}{" "}
          {distributionPolicy.billing === "web" && <a data-testid="launcher-business-account-upgrade" href={new URL("/pricing", LANDING_PAGE_URL).toString()} target="_blank" rel="noopener noreferrer" className="font-semibold text-wc-accent underline underline-offset-2">
            {t(strings.terminalLauncher.billingUpgrade)}
          </a>}
        </span>
      )}
      {usable && (billing.usageLoading
        ? <span role="status" data-testid="launcher-business-account-usage-loading" className={HINT}>{t(strings.terminalLauncher.billingUsageLoading)}</span>
        : billing.usageFailed || !billing.usage
          ? <span role="alert" data-testid="launcher-business-account-usage-error" className="text-xs text-wc-error-text">{t(strings.terminalLauncher.billingUsageUnavailable)}</span>
          : <span data-testid="launcher-business-account-usage" className={HINT}>{t(strings.terminalLauncher.billingCredits, { remaining: credits(billing.usage.remaining.ai_credits), reserved: credits(billing.usage.reserved.ai_credits) })}</span>)}
    </Row>
  );
}

/** The model list's refresh, and how the last one went. */
export interface CatalogRefresh {
  run?: AgentActionRun;
  start: () => void;
}

export interface HarnessSettingsProps {
  onShortcut: (command: string) => void;
  refresh: CatalogRefresh;
  card: AgentCard;
  harness?: Harness;
  /** Whether descriptors answered. Unknown features stay honest instead of guessed. */
  harnessKnown: boolean;
  model: ModelPolicyController;
  /** The choice the launch will really use, for the window and options. */
  effectiveChoice: RoleModelChoice | undefined;
  effectiveModelName: string | undefined;
  limit: number | null;
  onLimit: (tokens: number | null) => void;
  saveAgent?: UsageModeAgent;
  saveMode?: UsageModeView;
  canControlUsage: boolean;
  usageBusy: boolean;
  usageError: ErrorInfo | null;
  onStartSave: () => void;
  onEndSave: (modeId: string) => void;
  fullPower: boolean;
  onFullPower: (on: boolean) => void;
  billing: BillingAccountController;
  onOpenDetail: () => void;
}

export function HarnessSettings({ onShortcut, card, harness, harnessKnown, model, effectiveChoice, effectiveModelName, limit, onLimit, saveAgent, saveMode, canControlUsage, usageBusy, usageError, onStartSave, onEndSave, fullPower, onFullPower, billing, onOpenDetail, refresh }: HarnessSettingsProps) {
  const { t } = useTranslation();
  const entries = card.shortcuts ?? [];
  // With no descriptor to ask, the model's own offered limits are the evidence
  // that the harness takes one. They are only offered for harnesses that do.
  const showLimit = !model.literal && (harnessKnown ? Boolean(harness?.supportsContextLimit) : limitOptions(effectiveChoice).length > 0);
  const showSave = Boolean(saveAgent) && (!harnessKnown || Boolean(harness?.supportsUsageMode));
  return (
    <Card aria-label={card.label} role="group" data-testid="launcher-settings" className="overflow-hidden">
      {entries.length > 1 && (
        <Row>
          <Field label={t(strings.terminalLauncher.shortcuts)}>
            <Select aria-label={t(strings.terminalLauncher.shortcuts)} data-testid="launcher-agent-shortcut"
              value={String(entries.findIndex((entry) => entry.command === card.command))}
              options={entries.map((entry, index) => ({ value: String(index), label: entry.label }))}
              onValueChange={(value) => {
                const entry = entries[Number(value)];
                if (entry) onShortcut(entry.command);
              }} />
          </Field>
        </Row>
      )}
      <ModelRows card={card} model={model} effectiveChoice={effectiveChoice} canChoose={!harnessKnown || Boolean(harness?.supportsModelSelection)} saveAgent={saveAgent} fullPower={fullPower} onFullPower={onFullPower} onOpenDetail={onOpenDetail} refresh={refresh} />
      {model.usesVrooliCredits && <BillingRow billing={billing} harness={card.agentID} model={effectiveChoice?.model ?? ""} creditLimit={effectiveChoice?.applicableLimit} onBackup={() => { model.choose(null); }} />}
      {showLimit && <CompactRow card={card} choice={effectiveChoice} modelName={effectiveModelName} limit={limit} onLimit={onLimit} saveAgent={fullPower || model.explicitChoice ? undefined : saveAgent} />}
      {showSave && saveAgent && <SaveUsageRow card={card} agent={saveAgent} model={model} mode={saveMode} canControl={canControlUsage} busy={usageBusy} error={usageError} onStart={onStartSave} onEnd={onEndSave} />}
    </Card>
  );
}
