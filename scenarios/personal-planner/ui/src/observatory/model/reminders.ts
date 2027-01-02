/**
 * Reminders pane model. The server owns the category table (what can remind,
 * its timing, its defaults); this module only groups it for display and edits
 * one owner choice at a time. Weekdays are Monday = 0 here (the data adapter
 * converts ISO weekdays), as everywhere in the UI model.
 */

export const REMINDER_GROUPS = ["calendar", "work", "apps", "goals", "reviews", "focus", "machine"] as const;
export type ReminderGroup = (typeof REMINDER_GROUPS)[number];

export const REMINDER_TIMINGS = ["event", "lead", "day", "daily", "weekly"] as const;
export type ReminderTiming = (typeof REMINDER_TIMINGS)[number];

export const DELIVERY_STATES = ["ready", "failing", "senderNotAuthorized", "notConfigured", "notLinked", "authorityUnavailable"] as const;
export type DeliveryState = (typeof DELIVERY_STATES)[number];

export type ReminderCategory = {
  key: string;
  group: ReminderGroup;
  timing: ReminderTiming;
  /** The server's English name and summary, used when no translation exists. */
  name: string;
  summary: string;
  workingHours: boolean;
  leadChoices: number[];
};

export type ReminderChoice = { on: boolean; phone: boolean; leadMinutes: number; minute: number; weekday: number };

export type ReminderApp = { id: string; name: string; on: boolean };

export type ReminderDelivery = { state: DeliveryState; lastAcceptedAt?: Date; phoneAllowed: boolean };

export type ReminderSettings = {
  enabled: boolean;
  quietStartMinute: number;
  quietEndMinute: number;
  choices: Record<string, ReminderChoice>;
  mutedApps: string[];
};

export type RemindersView = {
  settings: ReminderSettings;
  categories: ReminderCategory[];
  apps: ReminderApp[];
  delivery: ReminderDelivery;
  revision: bigint;
};

/** The server's close-the-day category key; Today shows its time. */
export const CLOSE_THE_DAY = "daily-review";

/** Where a category's reminders go: nowhere, the open app, or also the phone. */
export type ReminderMode = "off" | "app" | "phone";

export const modeOf = (choice: ReminderChoice): ReminderMode => (!choice.on ? "off" : choice.phone ? "phone" : "app");

export function withMode(choice: ReminderChoice, mode: ReminderMode): ReminderChoice {
  return { ...choice, on: mode !== "off", phone: mode === "phone" };
}

/** Categories in table order, under their group, skipping empty groups. */
export function groupCategories(categories: readonly ReminderCategory[]): { group: ReminderGroup; categories: ReminderCategory[] }[] {
  return REMINDER_GROUPS
    .map((group) => ({ group, categories: categories.filter((c) => c.group === group) }))
    .filter((g) => g.categories.length > 0);
}

/** A category has a details disclosure only when it has a lead time to choose. */
export const hasLead = (category: ReminderCategory) => category.timing === "lead" && category.leadChoices.length > 0;

/** Lead choices offered, keeping a saved value that is off the list. */
export function leadOptions(category: ReminderCategory, current: number): number[] {
  return [...new Set([...category.leadChoices, current])].sort((a, b) => a - b);
}

/** The daily close-the-day reminder's time, while it is on. */
export function closeDayMinute(settings: ReminderSettings): number | undefined {
  const choice = settings.choices[CLOSE_THE_DAY];
  return settings.enabled && choice?.on ? choice.minute : undefined;
}

export function setChoice(settings: ReminderSettings, key: string, choice: ReminderChoice): ReminderSettings {
  return { ...settings, choices: { ...settings.choices, [key]: choice } };
}

export function setAppOn(settings: ReminderSettings, appId: string, on: boolean): ReminderSettings {
  const others = settings.mutedApps.filter((id) => id !== appId);
  return { ...settings, mutedApps: on ? others : [...others, appId] };
}

/** A reminder due now, shown in the open app. */
export type DueReminder = { id: string; category: string; title: string; body: string; openPath: string; expiresAt: number };

/** Reminder ids already shown, with when each stops mattering (ms since epoch). */
export type SeenReminders = Record<string, number>;

/**
 * The due reminders not yet shown, and the seen set after showing them:
 * entries past their expiry are dropped so the set stays small.
 */
export function unseenReminders(due: readonly DueReminder[], seen: SeenReminders, now: number): { fresh: DueReminder[]; seen: SeenReminders } {
  const kept: SeenReminders = {};
  for (const [id, until] of Object.entries(seen)) if (until > now) kept[id] = until;
  const fresh = due.filter((r) => r.expiresAt > now && !(r.id in kept));
  for (const r of fresh) kept[r.id] = r.expiresAt;
  return { fresh, seen: kept };
}
