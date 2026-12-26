import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { act, cleanup, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { InstanceState } from "@vrooli/proto-types/compute-manager/v1/instance/instance_pb";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import { InventoryTable } from "../../components/InventoryTable";

const instance = { id: "instance-1", state: InstanceState.RUNNING, region: "fsn1", size: "small", provider: "fake", displayName: "Worker", remainingSeconds: 3600n, expiresAt: timestampFromDate(new Date("2030-04-03T12:00:00Z")) };

describe("InventoryTable", () => {
  afterEach(() => cleanup());

  it("shows a loading state", () => { // [REQ:COMPUTEM-P1-005]
    renderWithProviders(<InventoryTable instances={[]} loading />);
    expect(screen.getByRole("status")).toBeInTheDocument();
  });

  it("shows a request error", () => { // [REQ:COMPUTEM-P1-005]
    renderWithProviders(<InventoryTable instances={[]} loading={false} error="inventory failed" />);
    expect(screen.getByRole("alert")).toHaveTextContent("inventory failed");
  });

  it("shows an empty state", () => { // [REQ:COMPUTEM-P1-005]
    renderWithProviders(<InventoryTable instances={[]} loading={false} />);
    expect(screen.getByTestId(selectors.pages.dashboardPlaceholder)).toHaveTextContent(strings.pages.dashboard.empty);
  });

  it("shows populated inventory", () => { // [REQ:COMPUTEM-P1-005]
    renderWithProviders(<InventoryTable instances={[instance]} loading={false} />);
    const table = screen.getByTestId(selectors.pages.dashboardPlaceholder);
    expect(screen.getByRole("link", { name: /Worker.*instance-1/ })).toHaveAttribute("href", "/instances/instance-1");
    expect(table).toHaveTextContent(strings.pages.dashboard.running);
    expect(table.querySelector("time")).toHaveAttribute("datetime", "2030-04-03T12:00:00.000Z");
    expect(table).toHaveTextContent("fsn1");
    expect(table).not.toHaveTextContent("3600s");
  });

  it("links unnamed instances and treats missing deadlines and unspecified states as unknown", () => {
    const row = { ...instance, id: "node #2", displayName: "", state: InstanceState.UNSPECIFIED, expiresAt: timestampFromDate(new Date("0001-01-01T00:00:00Z")) };
    renderWithProviders(<InventoryTable instances={[row]} loading={false} />);
    expect(screen.getByRole("link", { name: row.id })).toHaveAttribute("href", "/instances/node%20%232");
    expect(screen.getByText(strings.pages.dashboard.unknown)).toBeVisible();
    expect(screen.getByText(strings.pages.dashboard.unavailable)).toBeVisible();
  });

  it("does not present the old deadline as active after destruction", () => {
    renderWithProviders(<InventoryTable instances={[{ ...instance, state: InstanceState.DESTROYED }]} loading={false} />);
    expect(screen.getByText(strings.pages.dashboard.destroyed)).toBeVisible();
    expect(screen.getByText(strings.pages.dashboard.unavailable)).toBeVisible();
  });
});

it("warns at 30 minutes and rechecks overdue instances when returning to the tab", () => {
  vi.useFakeTimers();
  try {
    const due = Number(instance.expiresAt.seconds) * 1000;
    vi.setSystemTime(due - 1_800_001);
    const { unmount } = renderWithProviders(<InventoryTable instances={[instance, {
      ...instance, id: "gone", state: InstanceState.DESTROYED,
    }]} loading={false} />);
    expect(screen.queryByText(strings.pages.dashboard.deadlineSoon)).toBeNull();
    act(() => { vi.advanceTimersByTime(1); });
    expect(screen.getByText(strings.pages.dashboard.deadlineSoon)).toBeInTheDocument();
    vi.setSystemTime(due);
    act(() => { document.dispatchEvent(new Event("visibilitychange")); });
    expect(screen.getByText(strings.pages.dashboard.deadlinePassed)).toBeInTheDocument();
    expect(screen.queryByText(strings.pages.dashboard.deadlineSoon)).toBeNull();
    unmount();
  } finally {
    vi.useRealTimers();
    cleanup();
  }
});
