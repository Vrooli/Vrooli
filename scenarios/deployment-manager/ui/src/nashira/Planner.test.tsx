import { cleanup, fireEvent, screen } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { useLocation } from "react-router-dom";
import { Planner } from "./Planner";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});
const app = { id: "clock", name: "Clock", description: "" };
function Route() {
  return <output>{useLocation().search}</output>;
}
function mount(from = "") {
  const builds: unknown[] = [];
  const devices = [
    {
      id: "local",
      name: "This computer",
      kind: "desktop",
      status: "available",
      platform: "linux",
    },
    {
      id: "phone",
      name: "Pixel",
      kind: "physical",
      status: "unreachable",
      platform: "android",
    },
    {
      id: "virtual",
      name: "Android 15",
      kind: "emulator",
      status: "available",
      platform: "android",
    },
  ];
  vi.stubGlobal("fetch", async (path: string, init: RequestInit) => {
    if (path.endsWith("/builds/retry"))
      return Response.json({
        scenario: "clock",
        version: "2.0.5",
        platforms: ["linux", "windows"],
        devices: {},
      });
    if (path.endsWith("/planner/clock"))
      return Response.json({ version: "1.2.0", previous: "1.3.0", devices });
    if (path.endsWith("/build-pauses/clock"))
      return Response.json({ phases: ["integration"], active: {} });
    if (path.endsWith("/builds")) {
      if (typeof init.body !== "string")
        throw new Error("Expected a JSON plan");
      builds.push(JSON.parse(init.body));
      return Response.json({ id: "r1" });
    }
    throw new Error("Unexpected " + path);
  });
  renderWithProviders(
    <>
      <Planner app={app} profiles={[]} back={vi.fn()} />
      <Route />
    </>,
    { route: "/?page=prepare&app=clock" + from },
  );
  return { builds, devices };
}

it("plans the edited version and sends only selected, available devices", async () => {
  const { builds } = mount();
  const version = await screen.findByLabelText("Release version");
  expect(version).toHaveValue("1.3.1");
  expect(screen.getByLabelText("Test on Android 15")).toBeChecked();
  fireEvent.click(screen.getByText("+ 1 more"));
  expect(screen.getByLabelText("Test on Pixel")).toBeDisabled();
  fireEvent.change(version, { target: { value: "1.3.0" } });
  expect(screen.getByText("Build 2 targets")).toBeDisabled();
  fireEvent.change(version, { target: { value: "1.4.0" } });
  fireEvent.click(screen.getByLabelText("Test on This computer"));
  fireEvent.click(screen.getByLabelText("Windows"));
  expect(screen.getByText(/No device test for Linux, Windows/)).toBeVisible();
  fireEvent.click(screen.getByText("Build 3 targets"));
  expect(await screen.findByText("?page=building&id=r1")).toBeVisible();
  expect(builds).toEqual([
    {
      scenario: "clock",
      version: "1.4.0",
      platforms: ["linux", "android", "windows"],
      devices: { android: ["virtual"] },
    },
  ]);
});

it("refreshes device availability without losing edits or hiding coverage gaps", async () => {
  const { devices } = mount();
  const version = await screen.findByLabelText("Release version");
  fireEvent.change(version, { target: { value: "2.0.0" } });

  devices.forEach((d) => {
    if (d.id === "virtual") d.status = "busy";
  });
  fireEvent.click(screen.getByLabelText("Refresh devices"));
  expect(await screen.findByText(/No device test for Android/)).toBeVisible();
  expect(screen.getByLabelText("Test on Android 15")).toBeDisabled();
  expect(version).toHaveValue("2.0.0");
});

it("reopens the exact build version, platforms and device exclusions for editing", async () => {
  mount("&from=retry");
  expect(await screen.findByLabelText("Release version")).toHaveValue("2.0.5");
  expect(screen.getByLabelText("Windows")).toBeChecked();
  expect(screen.getByLabelText("Android")).not.toBeChecked();
  const local = screen.getByLabelText("Test on This computer");
  expect(local).not.toBeChecked();
  fireEvent.click(local);
  expect(local).toBeChecked();
});
