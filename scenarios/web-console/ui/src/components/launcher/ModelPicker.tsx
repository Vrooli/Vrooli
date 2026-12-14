import { useEffect, useMemo, useRef, useState, type RefObject } from "react";
import { useTranslation } from "react-i18next";
import { CollectionList } from "@vrooli/react-component-library/CollectionList/1";
import { FullPageDrawer } from "@vrooli/react-component-library/FullPageDrawer/1";
import { SearchInput } from "@vrooli/react-component-library/SearchInput/1";
import { RouteKind, type RoleModelChoice } from "@vrooli/proto-types/web-console/v1/modelselection/model_selection_pb";
import type { TFunction } from "i18next";
import { strings } from "../../consts/strings";
import { formatDate, formatTokens } from "../../lib/localeFormat";
import { cn } from "../../lib/classnames";
import { FOCUS_RING } from "./controls";
import { choiceBlocked, roleChoiceKey } from "./useModelPolicy";

const ALL_SOURCES = "__all__";
type SourceFilter = string;

interface ModelPickerProps {
  open: boolean;
  onClose: () => void;
  choices: readonly RoleModelChoice[];
  selected?: RoleModelChoice;
  stale: boolean;
  onSelect: (choice: RoleModelChoice) => void;
  returnFocusRef?: RefObject<HTMLElement | null>;
}

function routeLabel(choice: RoleModelChoice, t: TFunction): string {
  switch (choice.routeKind) {
    case RouteKind.LOCAL: return t(strings.terminalLauncher.routeKindLocal);
    case RouteKind.OWN_KEY: return t(strings.terminalLauncher.routeKindOwnKey);
    case RouteKind.VROOLI_CREDITS: return t(strings.terminalLauncher.routeKindCredits);
    case RouteKind.HOSTED: return t(strings.terminalLauncher.routeKindHosted);
    default: return t(strings.terminalLauncher.routeKindUnknown);
  }
}

function money(value: number, locale?: string): string {
  return new Intl.NumberFormat(locale, {
    style: "currency",
    currency: "USD",
    minimumFractionDigits: value < 0.1 ? 3 : 2,
    maximumFractionDigits: 4,
  }).format(value);
}

function priceSummary(choice: RoleModelChoice, locale?: string): string | undefined {
  const economics = choice.economics;
  if (!economics || (economics.inputPricePerMillionUsd <= 0 && economics.outputPricePerMillionUsd <= 0)) return undefined;
  const input = economics.inputPricePerMillionUsd > 0 ? money(economics.inputPricePerMillionUsd, locale) : "—";
  const output = economics.outputPricePerMillionUsd > 0 ? money(economics.outputPricePerMillionUsd, locale) : "—";
  return `${input} in · ${output} out / 1M`;
}

function choiceDescription(choice: RoleModelChoice, t: TFunction, locale?: string): string {
  const economics = choice.economics;
  const facts = [routeLabel(choice, t)];
  const price = priceSummary(choice, locale);
  if (price) facts.push(`${t(strings.terminalLauncher.modelPickerApiPrice)} ${price}`);
  if (economics && economics.subscriptionAllowanceFactor > 0) {
    facts.push(t(strings.terminalLauncher.modelAllowance, {
      factor: economics.subscriptionAllowanceFactor.toLocaleString(locale, { maximumFractionDigits: 3 }),
      unit: economics.subscriptionAllowanceUnit || t(strings.terminalLauncher.modelPickerPlanUsage),
    }));
  }
  if (choice.contextWindowTokens > 0n) facts.push(t(strings.terminalLauncher.modelPickerContext, { window: formatTokens(Number(choice.contextWindowTokens), locale) }));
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

export default function ModelPicker({ open, onClose, choices, selected, stale, onSelect, returnFocusRef }: ModelPickerProps) {
  const { t, i18n } = useTranslation();
  const searchRef = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState("");
  const [sourceFilter, setSourceFilter] = useState<SourceFilter>(ALL_SOURCES);

  useEffect(() => {
    if (!open) return;
    setQuery("");
    setSourceFilter(ALL_SOURCES);
  }, [open]);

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
    return choices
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
        const blocked = choiceBlocked(choice, stale);
        const selectedRow = selected ? roleChoiceKey(choice) === roleChoiceKey(selected) : false;
        return {
          id: roleChoiceKey(choice),
          title: choice.displayName,
          description: choiceDescription(choice, t, i18n.resolvedLanguage),
          meta: choiceMeta(choice, t),
          status: blocked ? t(strings.terminalLauncher.modelPickerUnavailable) : selectedRow ? t(strings.terminalLauncher.modelPickerSelected) : undefined,
          statusTone: blocked ? "warning" : selectedRow ? "success" : undefined,
          source: choice.source,
          sourceLabel: choice.sourceLabel || choice.source,
          choice,
          blocked,
        };
      });
  }, [choices, i18n.resolvedLanguage, query, selected, sourceFilter, stale, t]);

  return (
    <FullPageDrawer
      open={open}
      onClose={onClose}
      title={t(strings.terminalLauncher.modelPickerTitle)}
      closeLabel={t(strings.terminalLauncher.modelPickerClose)}
      initialFocusRef={searchRef}
      returnFocusRef={returnFocusRef}
      testId="launcher-model-picker"
      contentPadding="none"
      panelClassName="wc-rcl-theme"
      subheader={(
        <div className="space-y-3 p-3">
          <SearchInput ref={searchRef} value={query} onValueChange={setQuery} label={t(strings.terminalLauncher.modelPickerSearch)} labelVisibility="hidden"
            placeholder={t(strings.terminalLauncher.modelPickerSearch)} testId="launcher-model-picker-search" />
          <div className="flex gap-1.5 overflow-x-auto pb-0.5" role="group" aria-label={t(strings.terminalLauncher.modelPickerFilter)}>
            {[{ id: ALL_SOURCES, label: t(strings.terminalLauncher.modelPickerAll) }, ...sources.map((source) => ({ id: source.id, label: source.label }))].map((filter) => (
              <button key={filter.id} type="button" aria-pressed={sourceFilter === filter.id} onClick={() => { setSourceFilter(filter.id); }}
                className={cn("min-h-10 shrink-0 rounded-full border px-3 text-xs font-semibold transition-colors", FOCUS_RING,
                  sourceFilter === filter.id ? "border-wc-accent bg-wc-accent/10 text-wc-accent" : "border-wc-default text-wc-text-muted hover:bg-wc-surface-hover")}>
                {filter.label}
              </button>
            ))}
          </div>
        </div>
      )}
      footer={<p className="m-0 text-xs leading-5 text-wc-text-muted">{t(strings.terminalLauncher.modelPickerDescription)}</p>}
    >
      <div className="space-y-3 p-3">
        <div className="flex items-baseline justify-between gap-3 px-1">
          <p className="m-0 text-sm font-semibold text-wc-text-primary">{t(strings.terminalLauncher.modelPickerModels)}</p>
          <p className="m-0 text-xs text-wc-text-muted" aria-live="polite">{t(strings.terminalLauncher.modelPickerCount, { count: rows.length })}</p>
        </div>
        <CollectionList
          items={rows}
          fields={{ key: "id", title: "title", description: "description", meta: "meta", status: "status", statusTone: "statusTone" }}
          groupBy={(row) => ({ key: row.source, label: row.sourceLabel })}
          appearance="rows"
          descriptionDisplay="full"
          label={t(strings.terminalLauncher.modelPickerModels)}
          onOpen={(row) => { if (!row.blocked) onSelect(row.choice); }}
          empty={t(strings.terminalLauncher.modelPickerNoMatches)}
          height="auto"
        />
      </div>
    </FullPageDrawer>
  );
}

