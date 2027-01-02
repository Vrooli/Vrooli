import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, render, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  CalendarDensity, CalendarHours, CalendarLens, CalendarViewMode, FyiDisplay, InboxTab, ReviewMode, Scenery, SettingsPane, SkyMode, WorkspacePreferencesSchema, type WorkspacePreferences,
} from "@vrooli/proto-types/personal-planner/v1/workspace/workspace_pb";
import { DEFAULT_PREFERENCES, PreferencesProvider, usePreferences, type Preferences, type PreferencesStore } from "../state/preferences";
import { WorkspacePreferencesSync, changedSections, documentOf, preferencesOf, withSections } from "./preferences";

const rpc = vi.hoisted(() => ({ getPreferences: vi.fn(), updatePreferences: vi.fn() }));

vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

function serverDoc(): WorkspacePreferences {
  return create(WorkspacePreferencesSchema, {
    appearance: { skyMode: SkyMode.NIGHT, scenery: Scenery.REDUCED, ambientLife: false, calm: true, skyPlace: { name: "Lisbon", latitude: 38.7, longitude: -9.1, fromDevice: true } },
    navigation: { inboxTab: InboxTab.MINE, inboxOneAtATime: true, reviewMode: ReviewMode.WEEK, settingsPane: SettingsPane.HOURS },
    calendar: {
      view: CalendarViewMode.DAY, lens: CalendarLens.NEEDS_ME, density: CalendarDensity.COMPACT, hours: CalendarHours.FULL_DAY, showWeekends: false, showFullness: true, fyiDisplay: FyiDisplay.BLOCKS,
      hiddenSourceIds: ["app.nooch"], activeViewId: "my_time",
      savedViews: [
        { id: "everything", lens: CalendarLens.EVERYTHING, fyiDisplay: FyiDisplay.LANE, builtIn: true },
        { id: "v1", name: "Work only", lens: CalendarLens.NEEDS_ME, hiddenSourceIds: ["family"], fyiDisplay: FyiDisplay.HIDDEN },
      ],
    },
    planning: { focusCountsDown: false, askActualOnFinish: true },
    revision: 4n,
  });
}

describe("preferences ↔ workspace document", () => {
  it("reads every section, spelling built-in view ids the app's way", () => {
    const p = preferencesOf(serverDoc());
    expect(p).toMatchObject({
      sky: "night", scenery: "reduced", ambient: false, calm: true, skyPlace: { name: "Lisbon", lat: 38.7, lon: -9.1, source: "device" },
      railMini: null, inboxTab: "mine", inboxOneAtATime: true, settingsPane: "hours",
      planning: { focusCountsDown: false, askActualOnFinish: true },
    });
    expect(p.calendar).toEqual({
      view: "day", lens: "me", hidden: ["app.nooch"], density: "compact", hours: "full", weekends: false, fullness: true, fyi: "blocks",
      savedView: "mytime", views: [{ id: "v1", name: "Work only", lens: "me", hidden: ["family"], fyi: "hidden" }],
    });
  });

  it("writes back what it read, keeping fields the app does not show", () => {
    const doc = serverDoc();
    const back = documentOf(preferencesOf(doc), doc);
    expect(preferencesOf(back)).toEqual(preferencesOf(doc));
    expect(back.navigation).toMatchObject({ inboxOneAtATime: true, reviewMode: ReviewMode.WEEK });
    expect(back.calendar?.savedViews.map((v) => [v.id, v.builtIn])).toEqual([["everything", true], ["v1", false]]);
    expect(back.calendar?.activeViewId).toBe("my_time");
  });

  it("names the sections that changed and copies only those", () => {
    const a = DEFAULT_PREFERENCES;
    const b: Preferences = { ...a, scenery: "off", planning: { ...a.planning, askActualOnFinish: false } };
    expect(changedSections(a, b)).toEqual(["appearance", "planning"]);
    expect(withSections(a, b, ["planning"])).toEqual({ ...a, planning: b.planning });
  });
});

describe("WorkspacePreferencesSync", () => {
  let saved: Preferences[] = [];
  const store: PreferencesStore = { load: () => ({ scenery: "off", inboxTab: "apps" }), save: (p) => { saved.push(p); } };
  let api: ReturnType<typeof usePreferences> | null = null;
  function Probe() { api = usePreferences(); return null; }

  function mount() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
      <QueryClientProvider client={client}>
        <PreferencesProvider store={store}><WorkspacePreferencesSync /><Probe /></PreferencesProvider>
      </QueryClientProvider>,
    );
  }

  beforeEach(() => { saved = []; api = null; rpc.getPreferences.mockReset(); rpc.updatePreferences.mockReset(); });
  afterEach(() => { cleanup(); vi.useRealTimers(); });

  it("replaces the device copy with the workspace's and never writes the device copy over it", async () => {
    rpc.getPreferences.mockResolvedValue({ preferences: serverDoc() });
    mount();
    expect(api!.prefs.scenery).toBe("off");
    await waitFor(() => expect(api!.prefs.scenery).toBe("reduced"));
    expect(api!.prefs.inboxTab).toBe("mine");
    expect(saved.at(-1)?.scenery).toBe("reduced");
    await new Promise((r) => setTimeout(r, 800));
    expect(rpc.updatePreferences).not.toHaveBeenCalled();
  });

  it("writes one changed section with the saved revision", async () => {
    rpc.getPreferences.mockResolvedValue({ preferences: serverDoc() });
    rpc.updatePreferences.mockImplementation(({ preferences }: { preferences: WorkspacePreferences }) => Promise.resolve({ preferences: { ...preferences, revision: 5n } }));
    mount();
    await waitFor(() => expect(api!.prefs.scenery).toBe("reduced"));
    act(() => api!.update({ ambient: true }));
    await waitFor(() => expect(rpc.updatePreferences).toHaveBeenCalledTimes(1));
    const [request] = rpc.updatePreferences.mock.calls[0] as [{ sections: string[]; expectedRevision: bigint; preferences: WorkspacePreferences }];
    expect(request.sections).toEqual(["appearance"]);
    expect(request.expectedRevision).toBe(4n);
    expect(request.preferences.appearance?.ambientLife).toBe(true);
    await new Promise((r) => setTimeout(r, 800));
    expect(rpc.updatePreferences).toHaveBeenCalledTimes(1);
  });

  it("keeps the device copy quietly when the server has no preferences service", async () => {
    rpc.getPreferences.mockRejectedValue(new ConnectError("not here", Code.Unimplemented));
    mount();
    await waitFor(() => expect(rpc.getPreferences).toHaveBeenCalled());
    act(() => api!.update({ calm: true }));
    await new Promise((r) => setTimeout(r, 800));
    expect(api!.prefs).toMatchObject({ scenery: "off", calm: true });
    expect(rpc.updatePreferences).not.toHaveBeenCalled();
  });
});
