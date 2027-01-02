import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router-dom";
import { vi, type Mock } from "vitest";
import { i18n } from "../../i18n";
import { browserZone } from "../model/clock";
import { civilNow } from "../model/today";
import { AppearanceProvider } from "../state/appearance";
import { OverlayProvider } from "../state/overlays";
import { PreferencesProvider, type Preferences, type PreferencesStore } from "../state/preferences";
import { ToastProvider } from "../state/toast";

/**
 * Test rig for Observatory pages and overlays: every provider the shell
 * gives them, plus empty replies for every read those pages make. Each test
 * file stubs `createClient` with its own `rpc` object (vi.mock is per file).
 */

/** The RPCs Today, Inbox and the task drawer read. */
export const READS = [
  "getProfile", "getCurrentSession", "listDayCapacity", "listCalendarFeed", "listWorkItems", "listGoals", "listCalendarSources",
  "listCommitments", "getCommitmentWorkLinks", "countInbox", "listInbox", "getWorkItem", "listWorkHistory", "getEstimatePadding",
  "listTodayAllocations", "getWorkPrerequisites", "getWorkSessionPolicy",
] as const;
/** The commands they send. */
export const COMMANDS = [
  "completeWork", "reopenWork", "undoWorkCommand", "snoozeWork", "dropWork", "updateWorkItem", "setWorkEstimate", "replaceWorkSteps", "setWorkStepDone",
  "triageInboxItem", "undoTriage", "suggestSlots", "changeAllocation", "createAllocation", "updateCalendarSource", "startFocus", "endFocus",
  "previewInboxMove",
] as const;

export type Rpc = Record<(typeof READS)[number] | (typeof COMMANDS)[number], Mock>;

export const makeRpc = (): Rpc => Object.fromEntries([...READS, ...COMMANDS].map((k) => [k, vi.fn()])) as Rpc;

export const ZONE = browserZone();
export const today = () => civilNow(new Date(), ZONE).date;

/** Empty, well-formed replies for every read. */
export function emptyReplies(rpc: Rpc) {
  for (const fn of Object.values(rpc)) fn.mockReset();
  rpc.getProfile.mockResolvedValue({ profile: { timezone: ZONE, weekStart: "monday", reserveMinutes: 60, focusSessionMinutes: 50, revision: 1n } });
  rpc.getCurrentSession.mockResolvedValue({ hasSession: false });
  rpc.listDayCapacity.mockResolvedValue({ days: [] });
  rpc.listCalendarFeed.mockResolvedValue({ items: [] });
  rpc.listWorkItems.mockResolvedValue({ workItems: [] });
  rpc.listGoals.mockResolvedValue({ goals: [] });
  rpc.listCalendarSources.mockResolvedValue({ sources: [] });
  rpc.listCommitments.mockResolvedValue({ commitments: [] });
  rpc.getCommitmentWorkLinks.mockResolvedValue({ links: { workItemIds: [] } });
  rpc.countInbox.mockResolvedValue({ count: 0 });
  rpc.listInbox.mockResolvedValue({ items: [] });
  rpc.listWorkHistory.mockResolvedValue({ entries: [] });
  rpc.getEstimatePadding.mockResolvedValue({ padding: { kinds: [] } });
  rpc.listTodayAllocations.mockResolvedValue({ allocations: [] });
  rpc.undoWorkCommand.mockResolvedValue({});
  rpc.undoTriage.mockResolvedValue({});
}

/** Renders inside the app's providers with the given saved preferences, at the given address. */
export function renderWithShell(ui: ReactNode, prefs: Partial<Preferences> = {}, at: string[] = ["/"]) {
  const store: PreferencesStore = { load: () => prefs, save: () => undefined };
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={at}>
        <PreferencesProvider store={store}>
          <AppearanceProvider>
            <OverlayProvider>
              <ToastProvider>{ui}</ToastProvider>
            </OverlayProvider>
          </AppearanceProvider>
        </PreferencesProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

/** A translated string with values filled in and `<b>` markup dropped, as rendered. */
export const tx = (key: string, values: Record<string, string | number> = {}) =>
  (i18n.t as (k: string, v: Record<string, string | number>) => string)(key, values).replace(/<\/?b>/g, "");
