/**
 * Test-only providers and fixtures for the calendar's component tests. The
 * Connect clients are stubbed by each test file (`vi.mock`); this kit builds
 * wire-shaped replies and the provider tree around a component.
 */
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import { useEffect, type ReactNode } from "react";
import { MemoryRouter, useLocation } from "react-router-dom";
import {
  CalendarFeedItemKind, CalendarFeedItemSchema, CapacityTotalsSchema, CalendarSourceGroup, CalendarSourceKind, CalendarSourceSchema, DayCapacitySchema,
  type CalendarFeedItem, type CalendarSource, type DayCapacity,
} from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { i18n } from "../../../i18n";
import { AppearanceProvider } from "../../state/appearance";
import { OverlayProvider, useOverlays, type DrawerState, type OverlayState } from "../../state/overlays";
import { DEFAULT_PREFERENCES, PreferencesProvider, usePreferences, type Preferences } from "../../state/preferences";
import { ToastProvider } from "../../state/toast";

/** Plain key lookup with values; keys come from the typed registry. */
export const tx = (key: string, values: Record<string, string | number> = {}) => (i18n.t as (k: string, v: Record<string, string | number>) => string)(key, values);

/** Owner-written names in the fixtures (data, not copy). */
export const NAMES = { work: "Work", family: "Family (shared)", machine: "Image Tools", provider: "Google Calendar" } as const;

export const source = (over: MessageInitShape<typeof CalendarSourceSchema>): CalendarSource => create(CalendarSourceSchema, {
  id: "calendar:c1:work", group: CalendarSourceGroup.CONNECTED_CALENDAR, groupLabel: NAMES.provider, name: NAMES.work,
  kind: CalendarSourceKind.ME, colorToken: "work", readOnly: true, connectionId: "c1", ...over,
});

export const SOURCES: CalendarSource[] = [
  source({ id: "planner.tasks", group: CalendarSourceGroup.PLANNER, groupLabel: "", name: "", colorToken: "tasks", locked: true, readOnly: false, connectionId: "" }),
  source({ id: "planner.routines", group: CalendarSourceGroup.PLANNER, groupLabel: "", name: "", colorToken: "routine", readOnly: false, connectionId: "" }),
  source({}),
  source({ id: "calendar:c1:family", name: NAMES.family, kind: CalendarSourceKind.FYI, colorToken: "family", shared: true }),
  source({ id: "machine:image-tools", group: CalendarSourceGroup.MACHINE, groupLabel: "", name: NAMES.machine, kind: CalendarSourceKind.FYI, colorToken: "train", locked: true, connectionId: "" }),
];

export const feedItem = (over: MessageInitShape<typeof CalendarFeedItemSchema>): CalendarFeedItem => create(CalendarFeedItemSchema, {
  id: "imported:c1:a", kind: CalendarFeedItemKind.IMPORTED_EVENT, sourceId: "calendar:c1:work", title: "Call with Dana",
  startLocalDate: "2026-12-18", startMinute: 660, endLocalDate: "2026-12-18", endMinute: 720, counts: true, readOnly: true, ...over,
});

type DayOverrides = { wholeDay?: MessageInitShape<typeof CapacityTotalsSchema>; overByMinutes?: number; dayOff?: boolean; freeIntervals?: Array<{ startMinute: number; endMinute: number }> };

export const capacityDay = (date: string, over: DayOverrides = {}): DayCapacity => create(DayCapacitySchema, {
  localDate: date,
  wholeDay: { availabilityMinutes: 540, protectedMinutes: 45, plannedOccupancyMinutes: 90, reserveMinutes: 60, safeSpareMinutes: 330 },
  countedBusyMinutes: 60, workingWindows: [{ startMinute: 540, endMinute: 1080 }], freeIntervals: [{ startMinute: 780, endMinute: 900 }], ...over,
});

/** The current path + query, for asserting navigation. */
export function Where({ onChange }: { onChange: (where: string) => void }) {
  const l = useLocation();
  useEffect(() => onChange(`${l.pathname}${l.search}`), [l, onChange]);
  return null;
}

/** Opens a drawer once mounted and reports overlay state. */
export function OpenDrawer({ drawer, onState }: { drawer?: DrawerState; onState?: (s: OverlayState) => void }) {
  const overlays = useOverlays();
  const { openDrawer } = overlays;
  useEffect(() => { if (drawer) openDrawer(drawer); }, [drawer, openDrawer]);
  useEffect(() => { onState?.(overlays); });
  return null;
}

/** Reports the preferences after each change. */
export function PrefsProbe({ onPrefs }: { onPrefs: (p: Preferences) => void }) {
  const { prefs } = usePreferences();
  useEffect(() => onPrefs(prefs), [prefs, onPrefs]);
  return null;
}

type RenderOptions = { path?: string; prefs?: Partial<Preferences>; client?: QueryClient };

export function renderCalendar(ui: ReactNode, { path = "/calendar?day=2026-12-18", prefs = {}, client = new QueryClient({ defaultOptions: { queries: { retry: false } } }) }: RenderOptions = {}) {
  const store = { load: () => ({ ...DEFAULT_PREFERENCES, ...prefs }), save: () => undefined };
  const view = render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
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
  return { ...view, client };
}
