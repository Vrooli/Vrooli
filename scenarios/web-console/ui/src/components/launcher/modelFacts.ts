import type { TFunction } from "i18next";
import { LimitKind, RouteKind, type RoleModelChoice } from "@vrooli/proto-types/web-console/v1/modelselection/model_selection_pb";
import { strings } from "../../consts/strings";

export function routeKindLabel(kind: RouteKind, t: TFunction): string {
  switch (kind) {
    case RouteKind.LOCAL: return t(strings.terminalLauncher.routeKindLocal);
    case RouteKind.OWN_KEY: return t(strings.terminalLauncher.routeKindOwnKey);
    case RouteKind.VROOLI_CREDITS: return t(strings.terminalLauncher.routeKindCredits);
    case RouteKind.HOSTED: return t(strings.terminalLauncher.routeKindHosted);
    default: return t(strings.terminalLauncher.routeKindUnknown);
  }
}

export function routeLimitDisclosure(choice: RoleModelChoice, t: TFunction, locale?: string): string {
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

export function money(value: number, locale?: string): string {
  return new Intl.NumberFormat(locale, {
    style: "currency",
    currency: "USD",
    minimumFractionDigits: value < 0.1 ? 3 : 2,
    maximumFractionDigits: 8,
  }).format(value);
}

export function priceSummary(choice: RoleModelChoice, locale?: string): string | undefined {
  const economics = choice.economics;
  if (!economics || (economics.inputPricePerMillionUsd <= 0 && economics.outputPricePerMillionUsd <= 0)) return undefined;
  const input = economics.inputPricePerMillionUsd > 0 ? money(economics.inputPricePerMillionUsd, locale) : "—";
  const output = economics.outputPricePerMillionUsd > 0 ? money(economics.outputPricePerMillionUsd, locale) : "—";
  return `${input} in · ${output} out / 1M`;
}
