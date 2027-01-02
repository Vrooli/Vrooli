import { cleanup, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { setLocale } from "../../i18n";
import { useWorkspaceProfile } from "../data/settings";
import { emptyReplies, makeRpc, renderWithShell, type Rpc } from "../testing/rig";
import { Rail } from "./Chrome";

const rpc: Rpc = vi.hoisted(() => Object.create(null) as Rpc);
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

const AT = new Date("2026-12-18T14:30:00Z"); // 09:30 US Eastern (UTC-5), 14:30 UTC
const originalTz = process.env.TZ;

function ProfileState() {
  const profile = useWorkspaceProfile();
  return <span data-testid="profile-state">{profile.isSuccess ? "ready" : profile.isError ? "error" : "pending"}</span>;
}

function setDeviceZone(zone: string) {
  process.env.TZ = zone;
}

beforeEach(async () => {
  await setLocale("en");
  Object.assign(rpc, makeRpc());
  emptyReplies(rpc);
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(AT);
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  if (originalTz === undefined) delete process.env.TZ;
  else process.env.TZ = originalTz;
});

function renderRail() {
  renderWithShell(<><ProfileState /><Rail inboxCount={0} /></>);
  return document.querySelector(".rail .foot .nl") as HTMLElement;
}

describe("rail clock follows the workspace time zone owner", () => {
  it("shows an explicitly chosen UTC time, not the US Eastern device clock", async () => {
    setDeviceZone("America/New_York");
    rpc.getProfile.mockResolvedValue({ profile: { timezone: "UTC", weekStart: "monday", reserveMinutes: 60, focusSessionMinutes: 45, revision: 2n } });
    const foot = renderRail();
    await waitFor(() => expect(screen.getByTestId("profile-state")).toHaveTextContent("ready"));
    expect(foot).toHaveTextContent("Fri, Dec 18 · 14:30");
    expect(foot).not.toHaveTextContent("09:30");
  });

  it("shows a different explicit zone even when neither the device nor UTC matches it", async () => {
    setDeviceZone("America/New_York");
    rpc.getProfile.mockResolvedValue({ profile: { timezone: "America/Los_Angeles", weekStart: "monday", reserveMinutes: 60, focusSessionMinutes: 45, revision: 2n } });
    const foot = renderRail();
    await waitFor(() => expect(screen.getByTestId("profile-state")).toHaveTextContent("ready"));
    expect(foot).toHaveTextContent("Fri, Dec 18 · 06:30");
  });

  it("uses the local device zone while the server still has its unset UTC placeholder", async () => {
    setDeviceZone("America/New_York");
    rpc.getProfile.mockResolvedValue({ profile: { timezone: "UTC", weekStart: "monday", reserveMinutes: 60, focusSessionMinutes: 45, revision: 1n } });
    const foot = renderRail();
    await waitFor(() => expect(screen.getByTestId("profile-state")).toHaveTextContent("ready"));
    expect(foot).toHaveTextContent("Fri, Dec 18 · 09:30");
  });

  it("falls back to the device zone when there is no profile setting", async () => {
    setDeviceZone("America/New_York");
    rpc.getProfile.mockRejectedValue(new Error("no profile"));
    const foot = renderRail();
    await waitFor(() => expect(screen.getByTestId("profile-state")).toHaveTextContent("error"));
    expect(foot).toHaveTextContent("Fri, Dec 18 · 09:30");
  });

  it("advances the date at midnight in the workspace zone, not the device zone", async () => {
    setDeviceZone("America/New_York");
    vi.setSystemTime(new Date("2026-12-19T02:30:00Z")); // 21:30 on the 18th in New York, 02:30 on the 19th in UTC
    rpc.getProfile.mockResolvedValue({ profile: { timezone: "UTC", weekStart: "monday", reserveMinutes: 60, focusSessionMinutes: 45, revision: 2n } });
    const foot = renderRail();
    await waitFor(() => expect(screen.getByTestId("profile-state")).toHaveTextContent("ready"));
    expect(foot).toHaveTextContent("Sat, Dec 19 · 02:30");
    expect(foot).not.toHaveTextContent("Fri, Dec 18");
  });

  it("follows daylight saving in the workspace zone, including across the device's date", async () => {
    setDeviceZone("America/Los_Angeles");
    vi.setSystemTime(new Date("2026-03-08T07:30:00Z")); // 03:30 EDT after the spring-forward in New York, 23:30 on Mar 7 in Los Angeles
    rpc.getProfile.mockResolvedValue({ profile: { timezone: "America/New_York", weekStart: "monday", reserveMinutes: 60, focusSessionMinutes: 45, revision: 2n } });
    const foot = renderRail();
    await waitFor(() => expect(screen.getByTestId("profile-state")).toHaveTextContent("ready"));
    expect(foot).toHaveTextContent("Sun, Mar 8 · 03:30");
  });
});
