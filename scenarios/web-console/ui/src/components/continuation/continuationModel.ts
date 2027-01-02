/**
 * Pure presentation decisions for the plan-limit sheet: titles, the "other
 * options" set and the amount composer's catalog model. Kept free of React so
 * they are tested directly.
 */
import { formatCredits, type ContinuationOffer, type ContinuationRoute, type CreditTerms, type TopUpOption } from "../../api/codingContinuation";

export function isCreditRoute(route: ContinuationRoute | undefined): boolean {
  return route?.kind === "credits" || route?.kind === "handoff";
}

/** The routes behind "Other options": everything eligible except the selection and waiting. */
export function otherRoutes(offer: ContinuationOffer, selected: string): ContinuationRoute[] {
  return offer.routes.filter((route) => route.id !== selected && route.kind !== "wait" && route.kind !== "subscription");
}

export function routeTitle(route: ContinuationRoute): string {
  switch (route.kind) {
    case "local": return `Use ${route.model_label ?? route.model ?? "a local model"} on this machine`;
    case "credits": return "Continue on Vrooli credits";
    case "handoff": return `Continue in ${route.harness_name} on credits`;
    case "own_key": return `Use your ${route.source_label ?? route.source ?? "API"} key`;
    case "hosted": return `Use your ${route.source_label ?? route.source ?? "other"} plan`;
    case "subscription": return `Switch back to your ${route.harness_name} plan`;
    default: return "Wait for reset";
  }
}

export function routeSubtitle(route: ContinuationRoute, credits?: CreditTerms): string {
  switch (route.kind) {
    case "local": return `${route.source_label ?? "Local runtime"} is ready · no charge`;
    case "credits":
    case "handoff":
      if (route.funding === "signed_out") return "Sign in to Vrooli first";
      if (route.funding === "low") return "Add credits, then continue automatically";
      if (credits?.balance.known && !credits.balance.unlimited) return `${formatCredits(credits.balance.display)} ${credits.credit_label} available`;
      return route.kind === "handoff" ? `New ${route.harness_name} session with a summary` : "Only what you use is deducted";
    case "own_key": return `${route.model_label ?? route.model ?? ""} · billed by ${route.source_label ?? "that provider"}`.replace(/^ · /, "");
    case "hosted": return `${route.model_label ?? route.model ?? ""} · uses that plan's limits`.replace(/^ · /, "");
    default: return "";
  }
}

/** The fixed packs and/or variable range for one currency, as one composer model. */
export interface AmountModel {
  currency: string;
  min: number;
  max: number;
  step: number;
  stops: number[] | null; // fixed amounts when no variable range exists
  initial: number;
}

export function amountModel(topUps: TopUpOption[], currency: string): AmountModel | null {
  const options = topUps.filter((o) => o.currency === currency);
  const variable = options.find((o) => o.variable);
  if (variable?.variable) {
    const v = variable.variable;
    return { currency, min: v.min_cents, max: v.max_cents, step: Math.max(1, v.step_cents), stops: null, initial: v.default_cents };
  }
  const stops = options.map((o) => o.cents).sort((a, b) => a - b);
  const first = stops[0];
  const last = stops[stops.length - 1];
  if (first === undefined || last === undefined) return null;
  return { currency, min: first, max: last, step: 1, stops, initial: first };
}

/** Clamps a typed amount to what the catalog offers: the range and step, or the nearest pack. */
export function settleAmount(model: AmountModel, cents: number): number {
  if (!Number.isFinite(cents)) return model.initial;
  if (model.stops) return model.stops.reduce((best, stop) => Math.abs(stop - cents) < Math.abs(best - cents) ? stop : best, model.initial);
  const clamped = Math.min(model.max, Math.max(model.min, cents));
  return model.min + Math.round((clamped - model.min) / model.step) * model.step;
}

/** Slider resolution for a variable range. */
export const SLIDER_STEPS = 1000;

/**
 * Amounts follow a square curve on the slider so small, common top-ups get
 * most of the travel while large ones stay reachable. Fixed packs use one
 * stop each.
 */
export function sliderToCents(model: AmountModel, position: number): number {
  if (model.stops) return model.stops[Math.round(position)] ?? model.initial;
  const share = Math.min(1, Math.max(0, position / SLIDER_STEPS));
  return settleAmount(model, model.min + (model.max - model.min) * share * share);
}

export function centsToSlider(model: AmountModel, cents: number): number {
  if (model.stops) return Math.max(0, model.stops.indexOf(cents));
  const span = Math.max(1, model.max - model.min);
  return Math.round(Math.sqrt(Math.min(1, Math.max(0, (cents - model.min) / span))) * SLIDER_STEPS);
}

export function priceFor(topUps: TopUpOption[], currency: string, cents: number): TopUpOption | undefined {
  const options = topUps.filter((o) => o.currency === currency);
  return options.find((o) => o.variable) ?? options.find((o) => o.cents === cents);
}

export function relativeTime(date: Date, now = Date.now()): string {
  const minutes = Math.round((date.getTime() - now) / 60_000);
  const rtf = new Intl.RelativeTimeFormat(undefined, { numeric: "auto" });
  if (Math.abs(minutes) < 60) return rtf.format(minutes, "minute");
  const hours = Math.round(minutes / 60);
  if (Math.abs(hours) < 48) return rtf.format(hours, "hour");
  return rtf.format(Math.round(hours / 24), "day");
}

export function hoursLabel(hours: number): string {
  return hours === 1 ? "1 hour" : `${String(hours)}h`;
}

export function elapsedShare(ends: Date, hours: number): number {
  const total = hours * 3_600_000;
  return Math.min(1, Math.max(0, 1 - (ends.getTime() - Date.now()) / total));
}

/**
 * A spending cap in display credits. Raw LPBS credits are converted with the
 * catalog's own ratio; without a catalog the number cannot be shown honestly.
 */
export function capLabel(credits: number, terms?: CreditTerms): string {
  const label = terms?.credit_label ?? "credits";
  const exact = terms?.caps.find((c) => c.credits === credits);
  if (exact) return `${formatCredits(exact.display)} ${label}`;
  const reference = terms?.caps.find((c) => c.credits > 0);
  if (reference) return `${formatCredits(credits * reference.display / reference.credits)} ${label}`;
  return "Your saved cap";
}
