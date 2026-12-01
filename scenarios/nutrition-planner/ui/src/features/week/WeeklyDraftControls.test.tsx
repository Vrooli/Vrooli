import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { WeeklyDraftControls } from "./WeeklyDraftControls";

const api = vi.hoisted(() => ({
  getWeeklyDraft: vi.fn(),
  scheduleWeeklyDraft: vi.fn(),
  dismissWeeklyDraft: vi.fn(),
  weeklyDraftQueryKey: (workspaceId: string) => ["weekly-draft", workspaceId],
}));
vi.mock("../../api/weeklyDrafts", () => api);

const copy = strings.weeklyDraft;
const disabledSchedule = { enabled: false, weekday: 0, localTime: "09:00", timezone: "America/New_York" };
const proposal = { period: "2026-10-26", fromDate: "2026-11-02", toDate: "2026-11-08", baseRevision: 3n, draftJson: "{}" };
beforeEach(() => vi.resetAllMocks());

it("only enables future weekly drafts after explicit schedule submission", async () => {
  api.getWeeklyDraft.mockResolvedValue({ schedule: disabledSchedule });
  api.scheduleWeeklyDraft.mockResolvedValue({ schedule: { ...disabledSchedule, enabled: true, localTime: "10:00" } });
  const user = userEvent.setup();
  renderWithProviders(<WeeklyDraftControls workspaceId="test" preventReview={false} onReview={vi.fn()} />);
  await user.click(screen.getByText(copy.title));
  const enabled = await screen.findByRole("checkbox", { name: copy.enable });
  expect(enabled).not.toBeChecked();
  expect(api.scheduleWeeklyDraft).not.toHaveBeenCalled();
  await user.click(enabled);
  fireEvent.change(screen.getByLabelText(copy.localTime), { target: { value: "10:00" } });
  await user.click(screen.getByRole("button", { name: copy.saveSchedule }));
  await waitFor(() => expect(api.scheduleWeeklyDraft).toHaveBeenCalledWith("test", { enabled: true, weekday: 0, localTime: "10:00", timezone: "America/New_York" }));
});

it("reviews or dismisses one quiet badge without a plan write from the controls", async () => {
  api.getWeeklyDraft.mockResolvedValue({ schedule: disabledSchedule, latestDraft: proposal });
  api.dismissWeeklyDraft.mockResolvedValue({ schedule: disabledSchedule });
  const review = vi.fn();
  const user = userEvent.setup();
  renderWithProviders(<WeeklyDraftControls workspaceId="test" preventReview={false} onReview={review} />);
  expect(await screen.findByText(copy.ready)).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: copy.review }));
  expect(review).toHaveBeenCalledWith(proposal);
  expect(api.dismissWeeklyDraft).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: copy.dismiss }));
  await waitFor(() => expect(screen.queryByText(copy.ready)).not.toBeInTheDocument());
  expect(api.dismissWeeklyDraft).toHaveBeenCalledWith("test", proposal.period);
});

it.each(["ja", "ar"] as const)("shows the proposal dates and weekday labels in %s", async (locale) => {
  await setLocale(locale);
  api.getWeeklyDraft.mockResolvedValue({ schedule: disabledSchedule, latestDraft: proposal });
  renderWithProviders(<WeeklyDraftControls workspaceId="test" preventReview={false} onReview={vi.fn()} />);
  const day = await screen.findByRole("combobox", { name: i18n.t(copy.day) });
  const weekday = new Intl.DateTimeFormat(locale, { weekday: "long", timeZone: "UTC" }).format(Date.UTC(2024, 0, 7));
  expect(day).toHaveDisplayValue(weekday);
  const dates = screen.getAllByRole("time");
  expect(dates.map((date) => date.getAttribute("datetime"))).toEqual([proposal.fromDate, proposal.toDate]);
  expect(dates[0]).toHaveTextContent(new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeZone: "UTC" })
    .format(new Date(proposal.fromDate + "T12:00:00Z")));
});
