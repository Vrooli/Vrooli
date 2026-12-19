/**
 * Reminders pane: one "Send to my phone" switch over Notification Hub's
 * per-kind delivery list, plus opt-in kinds that have their own row.
 */

/** Notices that "Send to my phone" turns on together. */
export const PHONE_KINDS = ["upcoming", "fixed", "overdue", "goal", "risk", "focus", "stop", "review", "portfolio", "connection"] as const;
/** Kinds with their own switch; they stay as chosen when the phone switch flips. */
export const OPT_IN_KINDS = ["weekly_review", "activity_finished"] as const;

export type DeliveryKind = (typeof PHONE_KINDS)[number] | (typeof OPT_IN_KINDS)[number];
export const DELIVERY_KINDS: readonly DeliveryKind[] = [...PHONE_KINDS, ...OPT_IN_KINDS];

const isOptIn = (k: DeliveryKind) => (OPT_IN_KINDS as readonly string[]).includes(k);

export function isDeliveryKind(value: unknown): value is DeliveryKind {
  return typeof value === "string" && (DELIVERY_KINDS as readonly string[]).includes(value);
}

/** The phone switch is on while any everyday notice is delivered. */
export const phoneOn = (kinds: readonly DeliveryKind[]) => kinds.some((k) => !isOptIn(k));

export function setPhone(kinds: readonly DeliveryKind[], on: boolean): DeliveryKind[] {
  const kept = kinds.filter(isOptIn);
  return on ? [...PHONE_KINDS, ...kept] : kept;
}

export function setKind(kinds: readonly DeliveryKind[], kind: DeliveryKind, on: boolean): DeliveryKind[] {
  const without = kinds.filter((k) => k !== kind);
  return on ? [...without, kind] : without;
}

/** Lead times offered for "Before a planned block starts", in minutes. */
export const LEAD_CHOICES = [0, 5, 10, 15, 30, 60] as const;
