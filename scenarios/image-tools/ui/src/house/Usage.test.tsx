import { screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { page } from "../test-utils/house";
import en from "../i18n/locales/en.json";
import { Usage } from "./Usage";

const summary = {
  recorded_usd: 0.005, pending_usd: 0.15, resets_at: "2027-01-01T00:00:00Z",
  daily_limit_usd: 3, default_job_limit_usd: 0.25,
};
afterEach(() => vi.unstubAllGlobals());

it("separates estimates, sub-cent receipts and the owner's actual headroom", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValueOnce(Response.json(summary)));
  page(<Usage limit={1} />);
  expect(await screen.findByText("$0.845")).toBeVisible();
  expect(screen.getByText("$0.005")).toBeVisible();
  expect(screen.getByText("$0.15")).toBeVisible();
  expect(screen.getByText("$3.00")).toBeInTheDocument();
  expect(screen.getByText("$0.25")).toBeInTheDocument();
});
it("shows neither false zeroes nor negative room during recovery", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValueOnce(Response.json({ ...summary, pending_usd: -5 }))
    .mockResolvedValueOnce(Response.json(summary)));
  const { click } = page(<Usage limit={0.10} />);
  await screen.findByText(en.ui.couldNotVerifyOnlineSpending);
  expect(screen.queryByText(en.ui.recorded)).toBeNull();
  await click(/Check again/);
  expect(await screen.findByText(en.ui.monthlyLimitReached)).toBeVisible();
});
