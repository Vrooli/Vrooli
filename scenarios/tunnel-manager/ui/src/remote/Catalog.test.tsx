import { renderWithProviders } from "../test-utils";
import ja from "../i18n/locales/ja.json";
import ar from "../i18n/locales/ar.json";
import en from "../i18n/locales/en.json";
import { beforeEach } from "vitest";
import { setLocale } from "../i18n";
import { create } from "@bufbuild/protobuf";
import { RouteSchema } from "@vrooli/proto-types/tunnel-manager/v1/routes/routes_pb";
import {
  act,
  screen,
  cleanup,
  fireEvent,
} from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { Catalog } from "./Catalog";
import { setActivityDays } from "./preferences";

beforeEach(() => setLocale("en"));
const apps = Array.from({ length: 8 }, (_, i) => ({
  id: "app-" + String(i),
  name: "App " + String(i),
  icon: "monitor",
  active: false,
  category: i === 7 ? "developer_tools" : "ai_tools",
}));
afterEach(() => {
  cleanup();
  localStorage.clear();
});
function select(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}
it("[REQ:DASH-003] pages, filters and selects an installed app", () => {
  const start = vi.fn();
  renderWithProviders(<Catalog mode="picker" apps={apps} start={start} />);
  expect(screen.getByRole("status")).toHaveTextContent("1–6 of 8");
  fireEvent.click(screen.getByText(en.remote.next));
  expect(screen.getByRole("status")).toHaveTextContent("7–8 of 8");
  select("Filter by category", "Developer Tools");
  expect(screen.getByRole("status")).toHaveTextContent("1–1 of 1");
  const last = apps[7];
  if (!last) throw new Error("Missing catalog fixture");
  fireEvent.click(screen.getByText(last.name));
  expect(start).toHaveBeenCalledWith("begin", apps[7]);
  select("Search apps", "app-2");
  expect(screen.getByRole("status")).toHaveTextContent("No matches");
  fireEvent.click(screen.getByText(en.remote.reset));
  select("Sort results", "Name Z–A");
  expect(screen.getByText(last.name)).toBeInTheDocument();
});
it("[REQ:DASH-003] distinguishes active and saved apps and targets their actions", () => {
  const start = vi.fn();
  const saved = {
    id: "saved",
    name: "Saved app",
    icon: "folder",
    active: false,
    route: create(RouteSchema),
  };
  const live = { ...saved, id: "live", name: "Live app", active: true };
  renderWithProviders(<Catalog mode="library" apps={[saved, live]} start={start} />);
  select("Filter by status", "Active");
  expect(screen.queryByText(saved.name)).toBeNull();
  fireEvent.click(screen.getByText(en.remote.openLink));
  expect(start).toHaveBeenCalledWith("handoff", live);
  fireEvent.click(screen.getByLabelText(en.remote.manage + live.name));
  expect(start).toHaveBeenCalledWith("manage", live);
  select("Filter by status", "Off");
  fireEvent.click(screen.getByText(en.remote.turnOn));
  expect(start).toHaveBeenCalledWith("begin", saved);
});
it("[REQ:DASH-003] respects the configured activity window and filters by event and device", () => {
  setActivityDays(7);
  const entries = [0, 2, 10].map((days) => ({
    title: "Event " + String(days),
    detail: "Phone",
    time: Date.now() - days * 86400000,
    kind: days ? "Blocked" : "Sign-ins",
  }));
  const [today, recent, old] = entries;
  if (!today || !recent || !old) throw new Error("Missing activity fixtures");
  renderWithProviders(<Catalog mode="history" entries={entries} start={vi.fn()} />);
  expect(screen.queryByText(old.title)).toBeNull();
  select("Search activity", "phone");
  select("Filter by event", "Blocked");
  expect(screen.getByText(recent.title)).toBeInTheDocument();
  expect(screen.queryByText(today.title)).toBeNull();
  select("Time range", "1");
  expect(screen.getByRole("status")).toHaveTextContent("No matches");
});

it("retains the status filter across Japanese and Arabic translations", async () => {
  const [first, offline] = apps;
  if (!first || !offline) throw new Error("Expected two apps");
  const active = { ...first, active: true };
  renderWithProviders(<Catalog mode="library" apps={[active, offline]} start={vi.fn()} />);
  select(en.remote.filterByStatus, "Active");
  for (const [locale, copy, dir] of [
    ["ja", ja, "ltr"],
    ["ar", ar, "rtl"],
  ] as const) {
    await act(() => setLocale(locale));
    expect(document.documentElement.dir).toBe(dir);
    expect(
      screen.getByLabelText(copy.remote.filterByStatus),
    ).toHaveDisplayValue(copy.remote.active);
    expect(screen.getByText(active.name)).toBeInTheDocument();
    expect(screen.queryByText(offline.name)).toBeNull();
  }
});
