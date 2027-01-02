import { routeKindLabel, routeLimitDisclosure, money, priceSummary } from "./modelFacts";
import { ChevronRight, Layers, Check, CircleUserRound } from "lucide-react";
import { Slider } from "@vrooli/react-component-library/Slider/1";
import { useMemo, useState, type RefObject } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FullPageDrawer } from "@vrooli/react-component-library/FullPageDrawer/1";
import { SearchInput } from "@vrooli/react-component-library/SearchInput/1";
import type { RoleModelChoice } from "@vrooli/proto-types/web-console/v1/modelselection/model_selection_pb";
import type { TFunction } from "i18next";
import { strings } from "../../consts/strings";
import { formatDate, formatTokens } from "../../lib/localeFormat";
import { cn } from "../../lib/classnames";
import { FOCUS_RING } from "./controls";
import { type Tuning, limitOptions, validTuning, choiceBlocked, roleChoiceKey } from "./useModelPolicy";

import type { ModelDraft } from "./modelReturn";

const ALL_SOURCES = "__all__";
type SourceFilter = string;

interface ModelPickerProps {
  startWithSources?: boolean;
  onOpenAccount?: (draft?: ModelDraft) => void;
  restored?: ModelDraft;
  tuning: (choice: RoleModelChoice) => Tuning;
  setTuning: (choice: RoleModelChoice, draft: Tuning) => void;
  open: boolean;
  onClose: () => void;
  choices: readonly RoleModelChoice[];
  selected?: RoleModelChoice;
  loading: boolean;
  onRetry: () => void;
  unavailable: boolean;
  onSelect: (choice: RoleModelChoice) => void;
  returnFocusRef?: RefObject<HTMLElement | null>;
}

function choiceDescription(choice: RoleModelChoice, t: TFunction, locale?: string): string {
  const economics = choice.economics;
  const facts: string[] = [];
  const price = priceSummary(choice, locale);
  if (price) facts.push(`${t(strings.terminalLauncher.modelPickerApiPrice)} ${price}`);
  if (economics?.subscriptionAllowanceBasis) facts.push(economics.subscriptionAllowanceBasis);
  if (economics?.qualityStatus) facts.push(t(strings.terminalLauncher.modelPickerEvidence, { status: economics.qualityStatus }));
  const observedAt = economics?.priceObservedAt || economics?.subscriptionAllowanceObservedAt || economics?.qualityObservedAt;
  if (observedAt) facts.push(t(strings.terminalLauncher.modelObserved, { date: formatDate(observedAt, locale) }));
  return facts.join(" · ");
}

function choiceMeta(choice: RoleModelChoice, t: TFunction): string {
  return [
    choice.effort && t(strings.terminalLauncher.modelPickerEffort, { effort: choice.effort }),
    choice.isDefault ? t(strings.terminalLauncher.modelPickerDefault) : undefined,
  ].filter(Boolean).join(" · ");
}

export default function ModelPicker({ restored, startWithSources = false, onOpenAccount, tuning, setTuning, open, onClose, choices, selected, loading, unavailable, onRetry, onSelect, returnFocusRef }: ModelPickerProps) {
  const { t, i18n } = useTranslation();
  const [drafts, setDrafts] = useState<Record<string, Tuning>>(() =>
    restored?.tuning ? { [restored.choice]: restored.tuning } : {});
  const [pending, setPending] = useState(() => restored?.choice ?? (selected && roleChoiceKey(selected)));
  const visitAccount = () => onOpenAccount?.(pending ? { choice: pending, tuning: drafts[pending] } : undefined);
  const [query, setQuery] = useState("");
  const [showSources, setShowSources] = useState(startWithSources);
  const [sourceFilter, setSourceFilter] = useState<SourceFilter>(ALL_SOURCES);

  const sources = useMemo(() => {
    const seen = new Set<string>();
    return choices.flatMap((choice) => {
      if (seen.has(choice.source)) return [];
      seen.add(choice.source);
      return [{ id: choice.source, label: choice.sourceLabel || choice.source }];
    });
  }, [choices]);

  const rows = useMemo(() => {
    const term = query.trim().toLocaleLowerCase();
    return sources.flatMap(source => choices.filter(choice => choice.source === source.id))
      .filter((choice) => sourceFilter === ALL_SOURCES || choice.source === sourceFilter)
      .filter((choice) => {
        if (!term) return true;
        return [
          choice.displayName,
          choice.model,
          choice.source,
          choice.sourceLabel,
          choice.economics?.qualitySummary,
          choiceDescription(choice, t, i18n.resolvedLanguage),
        ].filter((value): value is string => Boolean(value)).some((value) => value.toLocaleLowerCase().includes(term));
      })
      .map((choice) => {
        const blocked = choiceBlocked(choice);
        return {
          id: roleChoiceKey(choice),
          title: choice.displayName,
          description: choiceDescription(choice, t, i18n.resolvedLanguage),
          meta: choiceMeta(choice, t),
          source: choice.source,
          sourceLabel: choice.sourceLabel || choice.source,
          choice,
          blocked,
        };
      });
  }, [choices, sources, i18n.resolvedLanguage, query, sourceFilter, t]);

  if (!open) return null;

  // A tap on a model is the choice. There is nothing else to set on this
  // screen: tuning for the current model lives on its own row and is applied
  // when it is confirmed. The picker closes on the same tap.
  const commit = (choice: RoleModelChoice) => {
    if (loading || unavailable || choiceBlocked(choice)) return;
    const draft = drafts[roleChoiceKey(choice)];
    if (draft) setTuning(choice, validTuning(choice, draft));
    onSelect(choice);
  };
  const chosen = rows.find(row => row.id === pending);
  const missing = (pending && !choices.some(choice => roleChoiceKey(choice) === pending))
    || (sourceFilter !== ALL_SOURCES && !sources.some(source => source.id === sourceFilter));
  const maxContext = Math.max(1, ...choices.map(c => Number(c.contextWindowTokens)));
  const maxRate = Math.max(0.001, ...choices.map(c => c.economics?.outputPricePerMillionUsd ?? 0));
  const maxAllowance = Math.max(1, ...choices.map(c => c.economics?.subscriptionAllowanceFactor ?? 0));
  const metric = (name: string, label: string, fraction: number) => (
    <span className="grid min-w-0 gap-1 text-xs text-wc-text-muted">
      {name}
      <span className="h-1.5 rounded-full bg-wc-surface-input"><span className="block h-full rounded-full bg-wc-accent" style={{width: `${String(fraction * 100)}%`}} /></span>
      <span className="break-words text-wc-text-primary">{label}</span>
    </span>
  );
  return (
    <FullPageDrawer
      avoidKeyboard
      open
      onClose={onClose}
      title={showSources ? t("launcher.sources", "Model sources") : t(strings.terminalLauncher.modelPickerTitle)}
      closeLabel={t(strings.terminalLauncher.modelPickerClose)}
      returnFocusRef={returnFocusRef}
      testId="launcher-model-picker"
      contentPadding="none"
      panelClassName="wc-rcl-theme"
      subheader={!showSources && (
        <div className="space-y-3 p-3">
          <SearchInput value={query} onValueChange={setQuery} label={t(strings.terminalLauncher.modelPickerSearch)} labelVisibility="hidden"
            placeholder={t(strings.terminalLauncher.modelPickerSearch)} testId="launcher-model-picker-search" />
          <div className="flex flex-wrap items-center justify-between gap-x-3">
          <button type="button" className="flex min-h-11 items-center gap-2 px-1 text-sm font-medium text-wc-accent"
            data-testid="model-sources" onClick={() => { setShowSources(true); }}>
            <Layers className="size-4" aria-hidden />
            {sources.find(source => source.id === sourceFilter)?.label ?? t("launcher.allSources", "All sources")}
            <ChevronRight className="ms-auto size-4" aria-hidden />
          </button>
          {onOpenAccount && <button type="button" className="min-h-11 px-1 text-sm font-medium text-wc-accent" onClick={visitAccount}>{t("launcher.plans", "Vrooli plans")}</button>}
          </div>
        </div>
      )}
    >
      {loading ? <p role="status" className="p-4">{t(strings.terminalLauncher.modelChoicesLoading)}</p>
        : unavailable ? <div className="space-y-3 p-4">
          <p role="alert">{t("launcher.modelCheckFailed", "We couldn’t verify the available models. Try again or choose another agent.")}</p>
          <Button onClick={onRetry}>{t("launcher.retryModels", "Check again")}</Button>
        </div>
        : showSources ? <div className="space-y-6 p-4">
        <p className="text-sm leading-relaxed text-wc-text-muted">{t("launcher.sourceHint", "Choose where to run your model. Availability depends on the agent and machine.")}</p>
        <div className="space-y-2">
          {[...(sources.length > 1 ? [{id: ALL_SOURCES, label: t("launcher.allSources", "All sources")}] : []), ...sources].map(source => {
            const offers = choices.filter(item => source.id === ALL_SOURCES || item.source === source.id);
            const current = source.id === selected?.source;
            return <button type="button" key={source.id} aria-current={current || undefined}
              className={cn("flex w-full items-center gap-3 rounded-2xl border p-4 text-start", FOCUS_RING, current ? "border-wc-accent bg-wc-accent/5" : "border-wc-default")}
              onClick={() => { setQuery(""); setSourceFilter(source.id); setShowSources(false); }}>
              <span className="min-w-0 flex-1 break-words font-semibold">{source.label}
                <span className="mt-1 block text-sm font-normal text-wc-text-muted">{source.id !== ALL_SOURCES && offers[0] && routeKindLabel(offers[0].routeKind, t) + " · "}{t(strings.terminalLauncher.modelPickerCount, {count: offers.length})}</span>
              </span>
              {current && <Check className="size-4 text-wc-accent" aria-hidden />}
              <ChevronRight className="size-4" aria-hidden />
            </button>;
          })}
        </div>
        {onOpenAccount && <button type="button" onClick={visitAccount} data-testid="model-account"
          className="flex w-full items-center gap-3 rounded-2xl bg-wc-surface-input p-4 text-start">
          <CircleUserRound className="size-5 shrink-0 text-wc-accent" aria-hidden />
          <span className="flex-1 font-semibold">{t("launcher.accountPlans", "Vrooli plans & access")}
            <span className="mt-1 block text-sm font-normal text-wc-text-muted">{t("launcher.accountHelp", "Sign in, explore plans or manage your OpenRouter key. Only compatible sources appear here.")}</span>
          </span><ChevronRight className="size-4 shrink-0" aria-hidden />
        </button>}
      </div> : <div className="space-y-3 p-3">
        <div className="flex items-baseline justify-between gap-3 px-1">
          <p className="m-0 text-sm font-semibold text-wc-text-primary">{t(strings.terminalLauncher.modelPickerModels)}</p>
          <p className="m-0 text-xs text-wc-text-muted" aria-live="polite">{t(strings.terminalLauncher.modelPickerCount, { count: rows.length })}</p>
        </div>
        <details className="text-xs leading-5 text-wc-text-muted"><summary className="cursor-pointer">{t("launcher.comparisonHelp", "How to read these figures")}</summary>{t(strings.terminalLauncher.modelPickerDescription)}</details>
        {missing && <div className="space-y-2">
          <p role="status">{t("launcher.modelLost", "Your previous model or source is unavailable. Choose another to continue.")}</p>
          <Button variant="secondary" onClick={() => { setSourceFilter(ALL_SOURCES); setQuery(""); setPending(undefined); }}>
            {t("launcher.showModels", "Show all models")}
          </Button>
        </div>}
        {!missing && !rows.length && <p>{t(strings.terminalLauncher.modelPickerNoMatches)}</p>}
        {rows.map((row, index) => {
          const choice = row.choice;
          const pricing = choice.economics;
          const allowance = pricing?.subscriptionAllowanceFactor ?? 0;
          const output = pricing?.outputPricePerMillionUsd ?? 0;
          const context = Number(choice.contextWindowTokens);
          const active = chosen?.id === row.id;
          const levels = Array.isArray(choice.reasoningEfforts) ? choice.reasoningEfforts : [];
          const points = [...limitOptions(choice)].reverse();
          const draft = validTuning(choice, drafts[row.id] ?? (active ? tuning(choice) : undefined));
          const update = (change: Partial<Tuning>) => { setDrafts(prev => ({ ...prev, [row.id]: {...draft, ...change} })); };
          const limitLabel = draft.contextLimit ? formatTokens(draft.contextLimit, i18n.resolvedLanguage) : t(strings.launcher.contextLimitDefaultOption);
          return <div key={row.id}>
          {sources.length > 1 && rows[index-1]?.source !== row.source && <h3 className="mb-3 pt-2 text-sm font-semibold">{row.sourceLabel}</h3>}
          <div className={cn("rounded-2xl border", active ? "border-wc-accent bg-wc-accent/5" : "border-wc-default")}>
          <button type="button" aria-pressed={active} disabled={row.blocked}
            data-testid={`model-option-${choice.source}-${choice.model}`}
            onClick={() => { commit(choice); }}
            className={cn("grid w-full gap-3 rounded-2xl p-4 text-start disabled:opacity-60", FOCUS_RING,
              !active && "hover:bg-wc-surface-input")}>
            <span className="flex flex-wrap items-baseline justify-between gap-2">
              <strong className="break-all">{row.title || choice.model}</strong>
              <span className="text-xs text-wc-accent">{row.blocked ? t(strings.terminalLauncher.modelPickerUnavailable) : active ? t(strings.terminalLauncher.modelPickerSelected) : row.meta}</span>
            </span>
            <span className="text-sm text-wc-text-secondary">{row.sourceLabel} · {routeKindLabel(choice.routeKind, t)}</span>
            <span className="text-sm text-wc-text-secondary">{routeLimitDisclosure(choice, t, i18n.resolvedLanguage)}</span>
            {(context > 0 || allowance > 0 || output > 0) && <span className="grid grid-cols-2 gap-5">
              {allowance > 0 ? metric(t("launcher.allowance", "Plan usage"), t(strings.terminalLauncher.modelAllowance, {factor: allowance, unit: pricing?.subscriptionAllowanceUnit || t(strings.terminalLauncher.modelPickerPlanUsage)}), allowance/maxAllowance)
                : output > 0 && metric(t("launcher.outputRate", "API output / 1M"), money(output, i18n.resolvedLanguage), output/maxRate)}
              {context > 0 && metric(t("launcher.context", "Context"), formatTokens(context, i18n.resolvedLanguage), context/maxContext)}
            </span>}
            {pricing?.qualitySummary && <span className="text-sm">{pricing.qualitySummary}</span>}
            {row.description && <span className="text-xs leading-5 text-wc-text-muted">{row.description}</span>}
          </button>
          {active && !row.blocked && (levels.length > 0 || points.length > 0) && (
            <div className="grid gap-4 px-4 pb-4 text-sm">
              {levels.length > 0 && <label className="flex flex-wrap items-center justify-between gap-2">
                {t("launcher.reasoningEffort", "Reasoning effort")}
                <select data-testid="model-effort" className="min-h-11 rounded-lg border border-wc-default bg-wc-surface-input px-3" value={draft.effort} onChange={event => { update({effort: event.target.value}); }}>
                  <option value="">{t(strings.launcher.contextLimitDefaultOption)}</option>
                  {levels.map(level => <option key={level} value={level}>{level === "xhigh" ? "Extra high" : level.charAt(0).toUpperCase()+level.slice(1)}</option>)}
                </select>
              </label>}
              {points.length > 0 && points.length <= 3 && <fieldset className="min-w-0">
                <legend className="mb-2">{t("launcher.compactAt", "Compact history at")}</legend>
                <div data-testid="model-context" className="flex rounded-xl bg-wc-surface-input p-1">
                  {[null,...points].map(point => <button type="button" key={point ?? "default"}
                    aria-pressed={(draft.contextLimit ?? null) === point}
                    className="min-h-11 flex-1 rounded-lg px-1 text-xs font-semibold aria-pressed:bg-wc-accent aria-pressed:text-wc-accent-fg"
                    onClick={() => { update({contextLimit:point}); }}>
                    {point ? formatTokens(point, i18n.resolvedLanguage) : t(strings.launcher.contextLimitDefaultOption)}
                  </button>)}
                </div>
              </fieldset>}
              {points.length > 3 && <Slider data-testid="model-context" min={0} max={points.length}
                label={t("launcher.compactAt", "Compact history at")}
                formatValue={() => limitLabel} value={points.indexOf(draft.contextLimit ?? -1)+1}
                onChange={index => { update({contextLimit: points[index-1] ?? null}); }} />}
            </div>
          )}
          </div></div>;
        })}
      </div>}
    </FullPageDrawer>
  );
}

