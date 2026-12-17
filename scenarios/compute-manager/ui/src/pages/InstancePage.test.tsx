import { FindingKind, ListFindingsResponseSchema } from "@vrooli/proto-types/compute-manager/v1/reconcile/reconcile_pb";
import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { beforeEach, afterEach, expect, it, vi } from "vitest";
import { GetSpendReceiptResponseSchema, GetInstanceResponseSchema, InstanceState, ReleaseState } from "@vrooli/proto-types/compute-manager/v1/instance/instance_pb";

import { UsageResponseSchema } from "@vrooli/proto-types/compute-manager/v1/meter/meter_pb";
import { fetchUsage, fetchOpenFindings, fetchSpendReceipt, fetchInstance, releaseInstance } from "../api/compute";
import { TestAppRouter } from "../app/routes";
import { strings } from "../consts/strings";
import { i18n } from "../i18n";
import { renderWithProviders } from "../test-utils";

vi.mock("../api/compute", () => ({ fetchUsage: vi.fn(), fetchOpenFindings: vi.fn(), fetchSpendReceipt: vi.fn(), fetchInstance: vi.fn(), releaseInstance: vi.fn() }));

const machine = { id: "vm-01", provider: "hetzner", providerInstanceId: "target", tenant: "person", state: InstanceState.RUNNING };
const receipt = { instanceId: machine.id, provider: machine.provider, providerInstanceId: "target", owner: "person", action: "release", idempotencyKey: "operation-1", state: ReleaseState.AMBIGUOUS };
const labels = strings.pages.instance;
const renderDetail = () => renderWithProviders(<TestAppRouter initialEntries={["/instances/vm-01"]} />, { withoutRouter: true });

beforeEach(() => { vi.mocked(fetchOpenFindings).mockResolvedValue(create(ListFindingsResponseSchema)); });

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

it("requires a matching ID and recovers a lost reply by reading the owner record once", async () => {
  vi.mocked(fetchInstance)
    .mockResolvedValueOnce(create(GetInstanceResponseSchema, { instance: machine, releaseReview: "approved-target" }))
    .mockResolvedValueOnce(create(GetInstanceResponseSchema, { instance: { ...machine, state: InstanceState.UNKNOWN }, releaseReceipt: receipt }));
  vi.mocked(releaseInstance).mockRejectedValueOnce(new Error("timeout"));
  renderDetail();
  fireEvent.click(await screen.findByRole("button", { name: i18n.t(labels.review) }));
  const button = screen.getByRole("button", { name: i18n.t(labels.release) });
  const input = screen.getByRole("textbox");
  fireEvent.change(input, { target: { value: "vm-02" } });
  expect(button).toBeDisabled();
  expect(releaseInstance).not.toHaveBeenCalled();
  fireEvent.change(input, { target: { value: machine.id } });
  fireEvent.click(button);
  expect(await screen.findByText(i18n.t(labels.lost))).toBeVisible();
  expect(releaseInstance).toHaveBeenCalledWith(machine.id, expect.stringMatching(/^[a-f0-9-]{36}$/), "approved-target");
  fireEvent.click(screen.getByRole("button", { name: i18n.t(labels.refresh) }));
  expect(await screen.findByText(i18n.t(labels.unknown))).toBeVisible();
  expect(screen.queryByRole("button", { name: i18n.t(labels.review) })).toBeNull();
  expect(releaseInstance).toHaveBeenCalledTimes(1);
  expect(fetchInstance).toHaveBeenCalledTimes(2);
});

it("shows no release action without a writer review", async () => {
  vi.mocked(fetchInstance).mockResolvedValueOnce(create(GetInstanceResponseSchema, { instance: machine }));
  renderDetail();
  expect(await screen.findByText(i18n.t(labels.unregistered))).toBeVisible();
  expect(await screen.findByText(i18n.t(labels.noReceipt))).toBeVisible();
  expect(screen.queryByRole("button", { name: i18n.t(labels.review) })).toBeNull();
});

it("rejects a receipt for a different target", async () => {
  vi.mocked(fetchInstance).mockResolvedValueOnce(create(GetInstanceResponseSchema, {
    instance: machine, releaseReceipt: { ...receipt, providerInstanceId: "another" },
  }));
  renderDetail();
  expect(await screen.findByText(i18n.t(labels.error))).toBeVisible();
  expect(screen.queryByText(receipt.idempotencyKey)).toBeNull();
});

it("separates a disconnected host from external provider deletion", async () => {
  vi.mocked(fetchInstance).mockResolvedValueOnce(create(GetInstanceResponseSchema, {
    instance: { ...machine, provider: "adopted-vps", state: InstanceState.DESTROYED },
    releaseReceipt: { ...receipt, provider: "adopted-vps", state: ReleaseState.RELEASED },
  }));
  renderDetail();
  expect(await screen.findByText(i18n.t(labels.disconnected))).toBeVisible();
  expect(screen.queryByText(i18n.t(strings.pages.dashboard.destroyed))).toBeNull();
  expect(screen.queryByText(i18n.t(labels.released))).toBeNull();
});

it("keeps an overdue rental separate from verified release", async () => {
  vi.mocked(fetchInstance).mockResolvedValueOnce(create(GetInstanceResponseSchema, {
    instance: { ...machine, expiresAt: { seconds: BigInt(Math.floor(Date.now() / 1000) - 60) } },
  }));
  renderDetail();
  expect(await screen.findByText(i18n.t(strings.pages.dashboard.verifyRelease), { exact: false })).toBeVisible();
  expect(releaseInstance).not.toHaveBeenCalled();
});

it("recovers an expired quote only after the machine, provider and purchase reference match", async () => {
  const spend = {
    payerReference: "abc123456def", idempotencyKey: "purchase-1", instanceId: machine.id, provider: machine.provider,
    serverMinorPerMonth: 700n, ipv4MinorPerMonth: 50n, totalMinorPerMonth: 750n,
    capCurrency: "EUR", currency: "EUR", capMonthlyMinor: 800n,
    offerId: "cx33", sourceUrl: "https://example.org/", sourceVersion: "v1",
    taxBasis: "pre-tax", observedAt: { seconds: 100n }, expiresAt: { seconds: 200n },
  };
  vi.mocked(fetchInstance).mockResolvedValue(create(GetInstanceResponseSchema, {
    instance: { ...machine, spendIdempotencyKey: spend.idempotencyKey }, releaseReview: "safe",
  }));
  for (const mismatch of [{ instanceId: "other" }, { provider: "other" }, { idempotencyKey: "other" }, {}]) {
    vi.mocked(fetchSpendReceipt).mockResolvedValueOnce(create(GetSpendReceiptResponseSchema, {
      receipt: { ...spend, ...mismatch },
    }));
  }
  renderDetail();
  for (let i = 0; i < 3; i++) {
    expect(await screen.findByText(i18n.t(labels.purchaseMissing))).toBeVisible();
    expect(screen.queryByText(spend.payerReference)).toBeNull();
    expect(screen.queryByText("EUR 7.50")).toBeNull();
    expect(screen.getByRole("button", { name: i18n.t(labels.review) })).toBeEnabled();
    fireEvent.click(screen.getByRole("button", { name: i18n.t(labels.refresh) }));
  }
  expect(await screen.findByText(i18n.t(labels.invoiceNote))).toBeVisible();
  fireEvent.click(screen.getByText(i18n.t(strings.pages.request.receiptHeading)));
  expect(screen.getByText(spend.payerReference)).toBeVisible();
  expect(screen.getByText("EUR 8.00")).toBeVisible();
  expect(screen.getAllByText("EUR 7.50").length).toBe(2);
  expect(releaseInstance).not.toHaveBeenCalled();
});

it("retains a late billing dispute after release and excludes unrelated targets", async () => {
  vi.mocked(fetchInstance).mockResolvedValueOnce(create(GetInstanceResponseSchema, {
    instance: { ...machine, state: InstanceState.DESTROYED },
    releaseReceipt: { ...receipt, state: ReleaseState.RELEASED },
  }));
  const finding = { instanceId: machine.id, provider: machine.provider, providerInstanceId: machine.providerInstanceId, kind: FindingKind.COST_DIVERGENCE,
    detail: JSON.stringify({ from: "2026-09-01T00:00:00Z", to: "2026-09-03T00:00:00Z", metered_minutes: 180, provider_minutes: 193, secret: "private" }) };
  vi.mocked(fetchOpenFindings).mockResolvedValueOnce(create(ListFindingsResponseSchema, {
    findings: [{ ...finding, id: "1" }, { ...finding, id: "2", provider: "other" }, { ...finding, id: "3", instanceId: "other" }, { ...finding, id: "4", instanceId: "" }],
  }));
  renderDetail();
  expect(await screen.findByText(i18n.t(strings.pages.findings.releaseConflict))).toBeVisible();
  expect(screen.getByText(strings.pages.findings.minutes)).toBeVisible();
  expect(screen.queryByText(/private/)).toBeNull();
  expect(screen.queryByText(i18n.t(labels.released))).toBeNull();
});

it("distinguishes registration from a live connection", async () => {
  vi.mocked(fetchInstance).mockResolvedValueOnce(create(GetInstanceResponseSchema, {
    instance: { ...machine, bridgeMachineId: "machine-1" },
  }));
  renderDetail();
  expect(await screen.findByText(i18n.t(labels.registered))).toBeVisible();
  expect(screen.queryByText(i18n.t(labels.unregistered))).toBeNull();
});

it.each(["matched", "other owner", "other interval", "duplicate"])("checks rental usage against the original interval and owner (%s)", async mode => {
  const createdAt = { seconds: 1700000000n };
  const destroyedAt = { seconds: 1700002520n };
  vi.mocked(fetchInstance).mockResolvedValueOnce(create(GetInstanceResponseSchema, {
    instance: { ...machine, state: InstanceState.DESTROYED, createdAt, destroyedAt },
  }));
  const row = { instanceId: machine.id, tenant: mode === "other owner" ? "other" : machine.tenant,
    quantity: 42n, startedAt: mode === "other interval" ? destroyedAt : createdAt, endedAt: destroyedAt };
  vi.mocked(fetchUsage).mockResolvedValueOnce(create(UsageResponseSchema, { usage: mode === "duplicate" ? [row,row] : [row] }));
  renderDetail();
  const minutes = i18n.t(labels.minutesUsed, { minutes: 42 });
  expect(await screen.findByText(mode === "matched" ? minutes : i18n.t(labels.unsettled))).toBeVisible();
  expect(fetchUsage).toHaveBeenCalledWith(machine.id);
  if (mode !== "matched") expect(screen.queryByText(minutes)).toBeNull();
});
