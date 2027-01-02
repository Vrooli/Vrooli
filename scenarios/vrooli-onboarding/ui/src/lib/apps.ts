import { type App, AppState, Availability, Mode, Origin, Shelf, UpdateState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { t } from "../i18n";
import { ageInDays, and, dayOf, size } from "./words";

/** More rooms than this and lists fold by kind, and the picture gets a closer look. */
export const MANY = 24;
/** Never more than a dozen at once. */
export const DOZEN = 12;
/** An app nobody opened for this long may move to the attic. */
const STALE_DAYS = 60;

export const HERE_SHELVES = [Shelf.YOURS, Shelf.HELPER, Shelf.PUT_AWAY, Shelf.CORE];

export type Light = "on" | "starting" | "asleep" | "stopped";

export function lightOf(state: AppState): Light {
  switch (state) {
    case AppState.ON: return "on";
    case AppState.STARTING: return "starting";
    case AppState.STOPPED:
    case AppState.TROUBLE: return "stopped";
    default: return "asleep";
  }
}

/** How an app is, in words. A fact we do not have is left out. */
export function statusOf(app: App): string {
  switch (app.state) {
    case AppState.ON:
      if (app.eligibility) return t("state.desktopRunning");
      return app.memoryBytes === undefined ? t("state.on") : t("state.onWith", { size: size(app.memoryBytes) });
    case AppState.STARTING: return t("state.starting");
    case AppState.STOPPED: return t(app.eligibility ? "state.desktopStopped" : "state.stopped");
    case AppState.TROUBLE: return t("state.trouble");
    case AppState.ASLEEP:
      if (app.eligibility) return t("state.desktopStopped");
      return app.lastOpenedAt ? t("state.asleepSince", { day: dayOf(app.lastOpenedAt) }) : t("state.asleep");
    default: return t("state.unknown");
  }
}

/** A helper says who brought it along. */
export const broughtBy = (app: App): string => (app.cameWith.length ? t("apps.cameWith", { names: and(app.cameWith) }) : statusOf(app));

export const modeWord = (mode: Mode): string => {
  switch (mode) {
    case Mode.ALWAYS_ON: return t("mode.alwaysOn");
    case Mode.WHEN_NEEDED: return t("mode.whenNeeded");
    case Mode.PUT_AWAY: return t("mode.putAway");
    default: return t("mode.none");
  }
};

/** The one control for an app. */
export const MODES = [
  { mode: Mode.ALWAYS_ON, hint: "mode.alwaysOnHint" },
  { mode: Mode.WHEN_NEEDED, hint: "mode.whenNeededHint" },
  { mode: Mode.PUT_AWAY, hint: "mode.putAwayHint" },
] as const;

export const modesFor = (app: App) => MODES.filter(({ mode }) => !app.eligibility || app.eligibility.supportedModes.includes(mode));

export const canOpen = (app: App): boolean => app.hasScreen && (!app.eligibility || app.eligibility.state === Availability.READY);

export const isHere = (app: App): boolean => HERE_SHELVES.includes(app.shelf);

export const isForgotten = (app: App): boolean =>
  app.shelf === Shelf.YOURS && app.mode !== Mode.ALWAYS_ON && app.state !== AppState.ON && (ageInDays(app.lastOpenedAt) ?? 0) >= STALE_DAYS;

/** An included archive did not need a network visit. */
export function cameFrom(app: App): string {
  switch (app.origin) {
    case Origin.OWN: return t("origin.own");
    case Origin.SITE:
    case Origin.PACKAGE: return t(app.eligibility?.included ? "origin.included" : app.eligibility ? "origin.list" : "origin.site");
    case Origin.BUNDLED: return app.shelf === Shelf.UNFINISHED ? t("origin.unfinished") : t("origin.bundled");
    default: return "";
  }
}

export const hasNews = (app: App): boolean =>
  [UpdateState.AVAILABLE, UpdateState.CHANGED_HERE, UpdateState.WITHDRAWN, UpdateState.OTHER_PUBLISHER].includes(app.update);

export const words = (app: App, kindLabel = ""): string => `${app.name} ${app.id} ${app.line} ${kindLabel}`.toLowerCase();

export const pathOf = (appId: string): string => `/app/${encodeURIComponent(appId)}`;
