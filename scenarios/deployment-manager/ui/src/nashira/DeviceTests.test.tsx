import { cleanup, fireEvent, screen } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { useQuery } from "@tanstack/react-query";
import { request } from "./shops";
import { DeviceTests } from "./DeviceTests";
import type { Build } from "./builds";
vi.mock("./shops", () => ({ request: vi.fn() }));
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

const device = "emulator-avd-" + "a".repeat(32);
const hash = "b".repeat(64);
const run: Build = {
  id: "private",
  scenario: "example",
  commit: "abc",
  version: "1.0",
  platforms: ["android"],
  devices: { android: [device] },
  gaps: ["android"],
  started_at: "now",
  finished_at: "now",
  tracks: [
    {
      id: "android",
      name: "Android",
      owner: "Android",
      state: "completed",
      steps: [],
    },
  ],
};
const [track] = run.tracks;
if (!track) throw new Error("Missing Android fixture");
const inventory = {
  devices: [{ id: device, name: "Test Pixel", automatic: true }],
};
function Results({ initial = run }: { initial?: Build }) {
  const { data } = useQuery({
    queryKey: ["build", run.id],
    initialData: initial,
    enabled: false,
  });
  const [current] = data.tracks;
  return current ? (
    <DeviceTests run={data} track={current} hash={hash} />
  ) : null;
}

it("starts only the confirmed package test and displays its receipt", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce(inventory)
    .mockResolvedValueOnce({
      ...run,
      tracks: [
        {
          ...track,
          reports: [{ device, passed: true, run_id: "matrix-1" }],
        },
      ],
    });
  renderWithProviders(<Results />);
  fireEvent.click(await screen.findByText("Test on emulator"));
  expect(screen.getByText(/dedicated test emulator/)).toBeVisible();
  fireEvent.click(screen.getByText("Cancel"));
  expect(request).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByText("Test on emulator"));
  fireEvent.click(screen.getByText("Install and test"));
  expect(await screen.findByText("Emulator checks passed")).toBeVisible();
  expect(request).toHaveBeenLastCalledWith("builds/private/emulator", {
    device,
    sha256: hash,
    action: "confirm-temporary-test",
  });
  expect(screen.queryByText("Yes")).toBeNull();
});

it("offers manual checks after a rejected test", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce(inventory)
    .mockRejectedValueOnce(new Error("Emulator is busy"));
  renderWithProviders(<Results />);
  fireEvent.click(await screen.findByText("Test on emulator"));
  fireEvent.click(screen.getByText("Install and test"));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Emulator is busy",
  );
  expect(screen.getByText("Yes")).toBeVisible();
});

it("refreshes saved runs without authorizing a second installation", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce(inventory)
    .mockResolvedValueOnce({
      ...run,
      tracks: [
        {
          ...track,
          reports: [{ device, passed: false, run_id: "matrix-2" }],
        },
      ],
    });
  renderWithProviders(
    <Results
      initial={{
        ...run,
        tracks: [{ ...track, emulator_runs: { [device]: "matrix-2" } }],
      }}
    />,
  );
  expect(await screen.findByText("Test Pixel")).toBeVisible();
  expect(screen.queryByText("Yes")).toBeNull();
  expect(
    await screen.findByText(
      "Emulator checks did not pass",
      {},
      { timeout: 4500 },
    ),
  ).toBeVisible();
  expect(request).toHaveBeenLastCalledWith("builds/private/emulator", {
    device,
    sha256: hash,
    action: "refresh",
  });
});

it("runs an isolated Linux startup only after confirmation and identifies its scope", async () => {
  const linux = { ...track, id: "linux", target: "linux-amd64" };
  const initial = {
    ...run,
    scenario: "web-console",
    platforms: ["linux"],
    devices: { linux: ["local"] },
    tracks: [linux],
  };
  vi.mocked(request).mockResolvedValueOnce({
    ...initial,
    tracks: [
      {
        ...linux,
        reports: [{ device: "local", passed: true, method: "offline-launch" }],
      },
    ],
  });
  renderWithProviders(<Results initial={initial} />);
  fireEvent.click(screen.getByText("Check offline launch"));
  expect(screen.getByText(/without network access/)).toBeVisible();
  expect(request).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("Run offline check"));
  expect(await screen.findByText("Offline startup passed")).toBeVisible();
  expect(screen.queryByText("Installed and opened")).toBeNull();
  expect(request).toHaveBeenCalledWith("builds/private/linux-launch", {
    device: "local",
    sha256: hash,
    action: "confirm-offline-launch",
  });
});
