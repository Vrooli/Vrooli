import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { WeeklyDraftControls } from "./WeeklyDraftControls";

const api = vi.hoisted(() => ({
  getWeeklyDraft: vi.fn(),
  scheduleWeeklyDraft: vi.fn(),
  dismissWeeklyDraft: vi.fn(),
  weeklyDraftQueryKey: (workspaceId: string) => ["weekly-draft", workspaceId],
}));
vi.mock("../../api/weeklyDrafts", () => api);

const disabledSchedule = { enabled: false, weekday: 0, localTime: "09:00", timezone: "America/New_York" };
const proposal = { period: "2026-10-26", fromDate: "2026-11-02", toDate: "2026-11-08", baseRevision: 3n, draftJson: "{}" };
beforeEach(() => vi.resetAllMocks());

it("only enables future weekly drafts after explicit schedule submission", async () => {
  api.getWeeklyDraft.mockResolvedValue({ schedule: disabledSchedule });
  api.scheduleWeeklyDraft.mockResolvedValue({ schedule: { ...disabledSchedule, enabled: true, localTime: "10:00" } });
  const user = userEvent.setup();
  renderWithProviders(<WeeklyDraftControls workspaceId="test" preventReview={false} onReview={vi.fn()} />);
  await user.click(screen.getByText("Weekly drafts"));
  const enabled = await screen.findByRole("checkbox", { name: "Prepare a weekly draft" });
  expect(enabled).not.toBeChecked();
  expect(api.scheduleWeeklyDraft).not.toHaveBeenCalled();
  await user.click(enabled);
  fireEvent.change(screen.getByLabelText("Local time"), { target: { value: "10:00" } });
  await user.click(screen.getByRole("button", { name: "Save schedule" }));
  await waitFor(() => expect(api.scheduleWeeklyDraft).toHaveBeenCalledWith("test", { enabled: true, weekday: 0, localTime: "10:00", timezone: "America/New_York" }));
});

it("reviews or dismisses one quiet badge without a plan write from the controls", async () => {
  api.getWeeklyDraft.mockResolvedValue({ schedule: disabledSchedule, latestDraft: proposal });
  api.dismissWeeklyDraft.mockResolvedValue({ schedule: disabledSchedule });
  const review = vi.fn();
  const user = userEvent.setup();
  renderWithProviders(<WeeklyDraftControls workspaceId="test" preventReview={false} onReview={review} />);
  expect(await screen.findByText("Ready for review")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Review scheduled draft" }));
  expect(review).toHaveBeenCalledWith(proposal);
  expect(api.dismissWeeklyDraft).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Dismiss reminder" }));
  await waitFor(() => expect(screen.queryByText("Ready for review")).not.toBeInTheDocument());
  expect(api.dismissWeeklyDraft).toHaveBeenCalledWith("test", proposal.period);
});
