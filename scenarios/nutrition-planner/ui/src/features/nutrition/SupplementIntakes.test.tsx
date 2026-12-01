import { create } from "@bufbuild/protobuf";
import { CatalogRevisionSchema } from "@vrooli/proto-types/nutrition-planner/v1/catalog/catalog_pb";
import { IntakeSchema } from "@vrooli/proto-types/nutrition-planner/v1/supplement/supplement_pb";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { SupplementSchedule } from "../../api/supplement";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders, requireArrayItem, requireValue } from "../../test-utils";

const listIntakes = vi.hoisted(() => vi.fn());
const recordIntake = vi.hoisted(() => vi.fn());
vi.mock("../../api/supplement", () => ({
  listSupplementIntakes: listIntakes,
  recordSupplementIntake: recordIntake,
  scheduleAppliesOnLocalDate: (schedule: SupplementSchedule, date: string) => schedule.confirmed && !schedule.paused
    && date >= schedule.startDate && (!schedule.endDate || date <= schedule.endDate)
    && schedule.weekdays.includes(new Date(`${date}T00:00:00Z`).getUTCDay()),
}));

import { SupplementIntakes } from "./SupplementIntakes";

const today = "2026-12-01";
const product = create(CatalogRevisionSchema, {
  id: "product", revision: 2n, conceptId: "vitamin-d", name: "Daily D", productName: "Daily D",
  servingQuantity: "1", servingUnit: "capsule",
});
const intake = (overrides: Record<string, unknown> = {}) => create(IntakeSchema, {
  id: "intake-1", date: today, productRevisionId: "product@2", quantity: "1", unit: "capsule",
  scheduleId: "", scheduleRevision: 0n, scheduledLocalTime: "", correctionOf: "", recordedAt: "2026-12-01T12:00:00Z",
  ...overrides,
});
const schedule: SupplementSchedule = {
  id: "daily", revision: 3n, productRevisionId: "product@2", dose: "1", doseUnit: "capsule",
  weekdays: [2], startDate: "2026-11-01", endDate: "", paused: false, confirmed: true,
  createdAt: "", localTimes: ["08:00", "20:00"],
};
const labels = new Map([["product@2", "Daily D · r2"]]);
const products = new Map([["product@2", product]]);
const renderIntakes = (props: Partial<React.ComponentProps<typeof SupplementIntakes>> = {}, path = "/nutrition") => renderWithProviders(<SupplementIntakes
  workspaceId="w1" today={today} productLabels={labels} products={products} schedules={[]} onChange={vi.fn()} {...props}
/> , { routerEntries: [path] });
const intakeCopy = strings.nutritionPage.supplementIntake;

beforeEach(async () => {
  await setLocale("en");
  vi.resetAllMocks();
  listIntakes.mockResolvedValue([]);
});

describe("SupplementIntakes", () => {
  it("records a scheduled occurrence and excludes times already recorded for that date", async () => {
    const user = userEvent.setup();
    listIntakes.mockResolvedValue([intake({ scheduleId: "daily", scheduledLocalTime: "08:00" })]);
    const onChange = vi.fn();
    recordIntake.mockImplementation((input: Record<string, unknown>) => Promise.resolve(intake({ ...input, id: String(input.id) })));
    renderIntakes({ schedules: [schedule], onChange });

    const form = requireValue(screen.getByRole("region", { name: i18n.t(strings.nutritionPage.supplementIntake.heading) }).querySelector("form"), "supplement intake form");
    const occurrence = await within(form).findByLabelText(i18n.t(intakeCopy.occurrence));
    expect(within(occurrence).queryByText(/08:00/)).not.toBeInTheDocument();
    expect(within(occurrence).getByText(/20:00/)).toBeInTheDocument();
    await user.selectOptions(occurrence, "daily:3:20:00");
    expect(within(form).getByLabelText(i18n.t(intakeCopy.unit))).toHaveValue("capsule");
    await user.type(within(form).getByLabelText(i18n.t(intakeCopy.quantity)), "1");
    await user.click(within(form).getByRole("button", { name: i18n.t(intakeCopy.record) }));

    await waitFor(() => expect(recordIntake).toHaveBeenCalledWith(expect.objectContaining({
      workspaceId: "w1", date: today, productRevisionId: "product@2", scheduleId: "daily",
      scheduleRevision: 3n, scheduledLocalTime: "20:00", quantity: "1", unit: "capsule",
    })));
    expect(onChange).toHaveBeenCalledOnce();
    expect(screen.getByRole("status")).toHaveTextContent(i18n.t(intakeCopy.saved));
  });

  it("corrects the latest entry as a separate record and keeps its history", async () => {
    const user = userEvent.setup();
    listIntakes.mockResolvedValue([intake({ id: "old", quantity: "2" }), intake()]);
    recordIntake.mockImplementation((input: Record<string, unknown>) => Promise.resolve(intake({ ...input, id: "correction-1", correctionOf: "intake-1" })));
    renderIntakes();

    const history = await screen.findByRole("list", { name: i18n.t(strings.nutritionPage.supplementIntake.history) });
    await user.click(requireArrayItem(within(history).getAllByRole("button", { name: i18n.t(intakeCopy.correct) }), 0, "correction button"));
    const form = requireValue(screen.getByRole("region", { name: i18n.t(strings.nutritionPage.supplementIntake.heading) }).querySelector("form"), "supplement intake form");
    expect(within(form).getByText(/Correcting Daily D · r2 from/)).toBeVisible();
    expect(within(form).getByLabelText(i18n.t(intakeCopy.quantity))).toHaveValue("1");
    await user.clear(within(form).getByLabelText(i18n.t(intakeCopy.quantity)));
    await user.type(within(form).getByLabelText(i18n.t(intakeCopy.quantity)), "1.5");
    await user.click(within(form).getByRole("button", { name: i18n.t(intakeCopy.saveCorrection) }));

    await waitFor(() => expect(recordIntake).toHaveBeenCalledWith(expect.objectContaining({
      date: today, productRevisionId: "product@2", quantity: "1.5", correctionOf: "intake-1",
    })));
    expect(await screen.findByText(i18n.t(intakeCopy.corrected))).toBeVisible();
    expect(screen.getByText(i18n.t(intakeCopy.correction))).toBeVisible();
  });

  it("keeps zero, future dates, and missing units out of the record path", async () => {
    const user = userEvent.setup();
    renderIntakes({ schedules: [schedule] });
    const form = requireValue(screen.getByRole("region", { name: i18n.t(strings.nutritionPage.supplementIntake.heading) }).querySelector("form"), "supplement intake form");
    const submit = within(form).getByRole("button", { name: i18n.t(intakeCopy.record) });
    await user.selectOptions(within(form).getByLabelText(i18n.t(intakeCopy.occurrence)), "");
    await user.selectOptions(within(form).getByLabelText(i18n.t(intakeCopy.product)), "product@2");
    await user.type(within(form).getByLabelText(i18n.t(intakeCopy.quantity)), "0");
    expect(submit).toBeDisabled();
    await user.clear(within(form).getByLabelText(i18n.t(intakeCopy.quantity)));
    await user.type(within(form).getByLabelText(i18n.t(intakeCopy.quantity)), "1");
    await user.clear(within(form).getByLabelText(i18n.t(intakeCopy.unit)));
    expect(submit).toBeDisabled();
    await user.type(within(form).getByLabelText(i18n.t(intakeCopy.unit)), "capsule");
    await user.clear(within(form).getByLabelText(i18n.t(intakeCopy.date)));
    await user.type(within(form).getByLabelText(i18n.t(intakeCopy.date)), "2026-12-02");
    expect(submit).toBeDisabled();
    expect(recordIntake).not.toHaveBeenCalled();
  });

  it("shows unavailable products and retains the history when intake loading fails", async () => {
    listIntakes.mockRejectedValue(new Error("offline"));
    renderIntakes({ productLabels: new Map(), products: new Map() });
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(intakeCopy.loadFailed));
    expect(screen.getByText(i18n.t(intakeCopy.noProducts))).toBeVisible();
    expect(screen.getByRole("region", { name: i18n.t(strings.nutritionPage.supplementIntake.heading) }).querySelector("form")).toBeNull();
  });

  it("focuses the intake deep link and falls back to a manual product when schedules have no times", async () => {
    const user = userEvent.setup();
    const untimed = { ...schedule, localTimes: [] };
    renderIntakes({ schedules: [untimed] }, "/nutrition#nutrition-supplement-intake");
    const region = screen.getByRole("region", { name: i18n.t(intakeCopy.heading) });
    expect(region.querySelector("h3")).toHaveFocus();
    const form = requireValue(region.querySelector("form"), "supplement intake form");
    const occurrence = await within(form).findByLabelText(i18n.t(intakeCopy.occurrence));
    expect(within(occurrence).getByText(/Daily D · r2 · 1 capsule/)).toBeInTheDocument();

    await user.selectOptions(within(form).getByLabelText(i18n.t(intakeCopy.product)), "product@2");
    await user.selectOptions(occurrence, "");
    expect(within(form).getByLabelText(i18n.t(intakeCopy.unit))).toHaveValue("capsule");
  });

  it("retries a failed record with the same operation id and replaces its receipt in history", async () => {
    const user = userEvent.setup();
    recordIntake.mockRejectedValueOnce(new Error("Connection lost"))
      .mockImplementation((input: Record<string, unknown>) => Promise.resolve(intake({ ...input, id: String(input.id) })));
    renderIntakes();
    const region = screen.getByRole("region", { name: i18n.t(intakeCopy.heading) });
    const form = requireValue(region.querySelector("form"), "supplement intake form");
    await waitFor(() => expect(form.querySelector("fieldset")).not.toBeDisabled());
    await user.selectOptions(within(form).getByLabelText(i18n.t(intakeCopy.product)), "product@2");
    await user.type(within(form).getByLabelText(i18n.t(intakeCopy.quantity)), "2");
    await user.type(within(form).getByLabelText(i18n.t(intakeCopy.unit)), "capsule");
    const save = within(form).getByRole("button", { name: i18n.t(intakeCopy.record) });
    await user.click(save);
    expect(await screen.findByRole("alert")).toHaveTextContent("Connection lost");
    await user.click(save);

    await waitFor(() => expect(recordIntake).toHaveBeenCalledTimes(2));
    expect(requireArrayItem(requireArrayItem(recordIntake.mock.calls, 1, "retry intake call"), 0, "retry intake request").id)
      .toBe(requireArrayItem(requireArrayItem(recordIntake.mock.calls, 0, "first intake call"), 0, "first intake request").id);
    expect(await screen.findByRole("status")).toHaveTextContent(i18n.t(intakeCopy.saved));
    expect(screen.getByRole("list", { name: i18n.t(intakeCopy.history) }).querySelectorAll("li")).toHaveLength(1);
  });

  it("lets a person cancel a correction and labels an unlinked saved product by its revision id", async () => {
    const user = userEvent.setup();
    listIntakes.mockResolvedValue([intake({ productRevisionId: "manual-product-r1" })]);
    renderIntakes();
    const history = await screen.findByRole("list", { name: i18n.t(intakeCopy.history) });
    expect(within(history).getByText(/manual-product-r1/)).toBeVisible();
    await user.click(within(history).getByRole("button", { name: i18n.t(intakeCopy.correct) }));
    const region = screen.getByRole("region", { name: i18n.t(intakeCopy.heading) });
    expect(within(region).getByText(/Correcting manual-product-r1 from/)).toBeVisible();
    await user.click(within(region).getByRole("button", { name: i18n.t(strings.actions.cancel) }));
    expect(within(region).getByLabelText(i18n.t(intakeCopy.date))).toHaveValue(today);
    expect(within(region).queryByText(/Correcting/)).not.toBeInTheDocument();
  });
});
