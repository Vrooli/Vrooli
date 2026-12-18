import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { CommitmentSchema } from "@vrooli/proto-types/personal-planner/v1/commitments/commitments_pb";
import userEvent from "@testing-library/user-event";
import { screen, within } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { i18n, setLocale } from "../../i18n";
import { strings } from "../../consts/strings";
import { commitmentClockUnresolved, commitmentDueDate } from "../../lib/commitmentCalendar";
import { CommitmentDeadlineList } from "./CommitmentCalendarMarkers";

const mocks = vi.hoisted(() => ({ links: vi.fn(), work: vi.fn() }));
vi.mock("../../api/commitments", async (importOriginal) => ({ ...await importOriginal<typeof import("../../api/commitments")>(), fetchCommitmentWorkLinks: mocks.links }));
vi.mock("../../api/work", async (importOriginal) => ({ ...await importOriginal<typeof import("../../api/work")>(), fetchWorkItemsForLinking: mocks.work }));

const makeCommitment = (overrides: MessageInitShape<typeof CommitmentSchema> = {}) => create(CommitmentSchema, {
  id: "commitment-7",
  result: "Send the portfolio review",
  promisedBoundary: "2026-10-08",
  timezone: "America/New_York",
  state: "active",
  revision: 2n,
  acknowledgmentStatus: "unknown",
  definitionOfDone: "Send the approved review to the portfolio steward.",
  beneficiary: "Portfolio steward",
  ...overrides,
});

describe("commitment calendar markers", () => {
  beforeEach(() => {
    mocks.links.mockReset();
    mocks.work.mockReset();
    mocks.links.mockResolvedValue({ revision: 1n, workItemIds: [] });
    mocks.work.mockResolvedValue([{ id: "work-a", title: "Write review" }, { id: "work-b", title: "Send review" }]);
  });
  it("places only actionable promises and exposes existing revision and fulfillment controls in the calendar", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    renderWithProviders(<><CommitmentDeadlineList
      commitments={[makeCommitment(), makeCommitment({ id: "done", result: "Already done", state: "fulfilled" })]}
      workspaceDate="2026-10-10"
      calendarTimezone="America/New_York"
    /></>);

    const marker = await screen.findByTestId("calendar-commitment-deadline");
    expect(screen.getAllByTestId("calendar-commitment-deadline")).toHaveLength(1);
    expect(marker).toHaveAttribute("data-overdue", "true");
    expect(marker).toHaveTextContent("Send the portfolio review");
    expect(marker).toHaveTextContent("Promised boundary · does not reserve calendar time");
    await user.click(within(marker).getByTestId("calendar-commitment-details"));
    expect(marker).toHaveTextContent("Linked Work details");
    expect(marker).not.toHaveTextContent("Effort and dependencies are not recorded for this commitment.");
    expect(within(marker).getByRole("button", { name: "Mark fulfilled" })).toBeInTheDocument();
    expect(within(marker).getByRole("button", { name: "Revise promise" })).toBeInTheDocument();
  });

  it("maps date-only and timed promises into the calendar timezone and excludes invalid local clock times", () => {
    expect(commitmentDueDate(makeCommitment(), "America/New_York")).toBe("2026-10-08");
    expect(commitmentDueDate(makeCommitment({ promisedBoundary: "2026-10-05T00:30:00+02:00" }), "America/New_York")).toBe("2026-10-04");
    expect(commitmentDueDate(makeCommitment({ promisedBoundary: "2026-10-05T00:30", timezone: "Europe/Paris" }), "America/New_York")).toBe("2026-10-04");
    const daylightSavingGap = makeCommitment({ promisedBoundary: "2026-03-08T02:30", timezone: "America/New_York" });
    expect(commitmentDueDate(daylightSavingGap, "America/New_York")).toBe("2026-03-08");
    expect(commitmentClockUnresolved(daylightSavingGap)).toBe(true);
  });

  it("previews deduplicated linked Work in due order while keeping unlinked promises visible", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const onPreviewWork = vi.fn();
    mocks.links.mockImplementation((id: string) => Promise.resolve({ revision: 3n, workItemIds: id === "first" ? ["work-a", "work-b"] : ["work-a"] }));
    renderWithProviders(<CommitmentDeadlineList
      commitments={[makeCommitment({ id: "second", result: "Second promise", promisedBoundary: "2026-10-09" }), makeCommitment({ id: "first", result: "First promise", promisedBoundary: "2026-10-08" })]}
      workspaceDate="2026-10-10" calendarTimezone="America/New_York" onPreviewWork={onPreviewWork}
    />);
    const button = await screen.findByRole("button", { name: i18n.t(strings.commitmentEditor.previewDueWork, { count: 2 }) });
    await user.click(button);
    expect(onPreviewWork).toHaveBeenCalledWith(["work-a", "work-b"]);

    mocks.links.mockImplementation((id: string) => Promise.resolve({ revision: 1n, workItemIds: id === "first" ? ["work-a"] : [] }));
    const { unmount } = renderWithProviders(<CommitmentDeadlineList
      commitments={[makeCommitment({ id: "first" }), makeCommitment({ id: "second", promisedBoundary: "2026-10-09" })]}
      workspaceDate="2026-10-10" calendarTimezone="America/New_York" onPreviewWork={onPreviewWork}
    />);
    expect(await screen.findByText(/no linked Work details/)).toBeInTheDocument();
    onPreviewWork.mockClear();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.commitmentEditor.previewDueWork, { count: 1 }) }));
    expect(onPreviewWork).toHaveBeenCalledWith(["work-a"]);
    unmount();
  });

  it("marks stale linked Work IDs unavailable and disables preview", async () => {
    await setLocale("en");
    mocks.links.mockResolvedValue({ revision: 7n, workItemIds: ["deleted-work"] });
    renderWithProviders(<CommitmentDeadlineList commitments={[makeCommitment()]} workspaceDate="2026-10-10" calendarTimezone="America/New_York" onPreviewWork={vi.fn()} />);
    expect(await screen.findByText(/Linked Work is unavailable/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: i18n.t(strings.commitmentEditor.previewDueWork, { count: 1 }) })).toBeDisabled();
  });
});
