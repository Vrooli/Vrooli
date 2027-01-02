import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import { AccountSyncPanel } from "./AccountSyncPanel";

const mocks = vi.hoisted(() => ({ status: vi.fn(), start: vi.fn(), advance: vi.fn() }));
vi.mock("../api/drafts", () => ({ accountsClient: { getSyncStatus: mocks.status, startSync: mocks.start, advanceSync: mocks.advance } }));
beforeEach(async () => { await setLocale("en"); });
afterEach(() => { cleanup(); vi.resetAllMocks(); });
const sync = (phase: string, count = 0n) => ({ phase, capturedCount: count, updatedUnixMs: 0n, reconcilingFullScan: phase === "full" });

it("runs only explicitly requested bounded steps and refreshes the mailbox", async () => {
  mocks.status.mockResolvedValue(sync("not_started")); mocks.start.mockResolvedValue(sync("full")); mocks.advance.mockResolvedValue(sync("catchup", 3n));
  const updated = vi.fn(); const user = userEvent.setup(); render(<AccountSyncPanel accountId="a" label="Work" onUpdated={updated} />);
  await user.click(await screen.findByRole("button", { name: en.mailSync.startFull }));
  expect(mocks.start).toHaveBeenCalledWith({ accountId: "a", mode: "full" });
  await user.click(await screen.findByRole("button", { name: en.mailSync.advance }));
  expect(mocks.advance).toHaveBeenCalledTimes(1); expect(updated).toHaveBeenCalledTimes(2);
  expect(await screen.findByText(en.mailSync.catchup)).toBeInTheDocument();
});
it("requires checking status after an uncertain mutation before another action", async () => {
  mocks.status.mockResolvedValueOnce(sync("idle")).mockResolvedValueOnce(sync("full")); mocks.start.mockRejectedValue(new Error("timeout"));
  const user = userEvent.setup(); render(<AccountSyncPanel accountId="a" label="Work" onUpdated={vi.fn()} />);
  await user.click(await screen.findByRole("button", { name: en.mailSync.startIncremental }));
  expect(await screen.findByRole("alert")).toHaveTextContent(en.mailSync.uncertain);
  expect(screen.queryByRole("button", { name: en.mailSync.startIncremental })).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: en.mailSync.refresh }));
  await waitFor(() => expect(mocks.status).toHaveBeenCalledTimes(2));
  expect(await screen.findByRole("button", { name: en.mailSync.advance })).toBeEnabled();
  expect(mocks.start).toHaveBeenCalledTimes(1); expect(mocks.advance).not.toHaveBeenCalled();
});
