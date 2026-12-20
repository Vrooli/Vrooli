import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { create } from "@bufbuild/protobuf";
import { PreviewInstanceResponseSchema } from "@vrooli/proto-types/compute-manager/v1/instance/instance_pb";

import { fetchSpendReceipt, previewInstance, requestInstance, type CapacitySelection } from "../api/compute";
import { fetchProviderCatalogue } from "../api/provider-catalogue";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { RequestCapacityPage } from "./RequestCapacityPage";

vi.mock("../api/compute", () => ({
  previewInstance: vi.fn(),
  requestInstance: vi.fn(),
  fetchSpendReceipt: vi.fn(),
}));
vi.mock("../api/provider-catalogue", () => ({ fetchProviderCatalogue: vi.fn() }));

const key = "compute-manager.pending-spend-request";
const catalogue = (id = "hetzner") =>
  ({
    providers: [
      {
        id,
        name: id,
        offers: [
          { id: "cx23", cpu: "2 vCPU", memory: "4 GB", vcpuCount: 2, memoryGb: 4, regions: ["nbg1"],
            workloads: [{ scenario: "device-control", offerId: "website-verification", browserSlots: 1, executionSeconds: 45,
              drainSeconds: 120, leaseSeconds: 3600, cpuMillis: 2000, memoryMib: 3072, image: "ubuntu-24.04" }] },
          { id: "cx33", regions: ["fsn1"] },
        ],
        billingFacts: {},
      },
    ],
    readiness: {},
  }) as never;

function quote(selection: CapacitySelection) {
  return create(PreviewInstanceResponseSchema, {
    provider: selection.provider,
    image: selection.image,
    size: selection.size,
    region: selection.region,
    lifetimeSeconds: selection.lifetimeSeconds,
    payerReference: "abc123456def",
    reviewDigest: "digest",
    withinCap: true,
    purchaseReady: true,
    offerId: "offer",
    serverMinorPerMonth: 899n,
    ipv4MinorPerMonth: 60n,
    totalMinorPerMonth: 959n,
    currency: "USD",
    capMonthlyMinor: 990n,
    taxBasis: "pre-tax",
    sourceUrl: "https://fixture.invalid/prices",
    sourceVersion: "fixture",
    observedAt: { seconds: 1750000000n },
    expiresAt: { seconds: 4000000000n },
  });
}

async function preview() {
  const button = screen.getByTestId("preview-instance");
  await waitFor(() => expect(button).toBeEnabled());
  await userEvent.setup().click(button);
}

describe("RequestCapacityPage", () => {
  afterEach(() => {
    cleanup();
    vi.resetAllMocks();
    vi.restoreAllMocks();
    sessionStorage.clear();
    window.history.replaceState({}, "", "/");
  });

  beforeEach(() => {
    vi.mocked(fetchProviderCatalogue).mockResolvedValue(catalogue());
    vi.mocked(previewInstance).mockImplementation((selection) => Promise.resolve(quote(selection)));
  });

  it("reviews one verification slot without acquiring a machine or overwriting user choices", async () => {
    renderWithProviders(<RequestCapacityPage />);
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: strings.pages.request.compareWebsite }));
    expect(screen.getByText(strings.pages.request.websiteTitle)).toBeVisible();
    expect(screen.getByText(strings.pages.request.websiteDetails)).toBeVisible();
    const field = screen.getByLabelText(strings.pages.request.image);
    fireEvent.change(field, { target: { value: "my-other-image" } });
    expect(screen.getByText(strings.pages.request.websiteLease)).toHaveAttribute("role", "alert");
    await user.click(screen.getByRole("button", { name: strings.pages.request.removeJob }));
    expect(field).toHaveValue("my-other-image");
    expect(previewInstance).not.toHaveBeenCalled();
    expect(requestInstance).not.toHaveBeenCalled();
  });

  it("compares the linked job with the offer without changing the rental or requesting a quote", async () => {
    window.history.replaceState({}, "", "/request#job?cpuMillis=2000&memoryMib=8192&minutes=90&vramMib=4096");
    renderWithProviders(<RequestCapacityPage />);
    expect(await screen.findByText("cx23 · 2 vCPU · 4 GB")).toBeVisible();
    expect(screen.getByText(strings.pages.request.jobSmall)).toBeVisible();
    expect(screen.getByText(strings.pages.request.jobGpu)).toBeVisible();
    expect(screen.getByText(/4096 MiB VRAM/)).toBeVisible();
    expect(screen.getByText(strings.pages.request.jobShort)).toBeVisible();
    await userEvent.setup().click(screen.getAllByRole("button", { name: strings.pages.request.hours })[1]!);
    expect(screen.queryByText(strings.pages.request.jobShort)).toBeNull();
    expect(previewInstance).not.toHaveBeenCalled();
    expect(requestInstance).not.toHaveBeenCalled();
  });

  it("retains resource and time warnings through price preview", async () => {
    window.history.replaceState({}, "", "/request#job?cpuMillis=3000&memoryMib=1024&minutes=90");
    renderWithProviders(<RequestCapacityPage />);
    await preview();
    expect(await screen.findByText("abc123456def")).toBeVisible();
    expect(await screen.findByTestId("catalogue-admission")).toHaveTextContent(strings.pages.request.jobSmall);
    expect(screen.getByText(strings.pages.request.jobShort)).toBeVisible();
    expect(requestInstance).not.toHaveBeenCalled();
  });

  it.each([
    "cpuMillis=2000&memoryMib=65536&minutes=60",
    "cpuMillis=3000&memoryMib=1024&minutes=60",
    "cpuMillis=2000&memoryMib=1024&minutes=120",
  ])("keeps prices visible but stops an undersized order for %s", async (query) => {
    window.history.replaceState({}, "", "/request#job?" + query);
    renderWithProviders(<RequestCapacityPage />);
    await preview();
    const user = userEvent.setup();
    expect(screen.getByText(strings.pages.request.jobMismatch)).toBeVisible();
    const submit = screen.getByTestId("page-request-submit");
    expect(submit).toBeDisabled();
    await user.click(submit);
    expect(requestInstance).not.toHaveBeenCalled();
    expect(sessionStorage.getItem(key)).toBeNull();
    await user.click(screen.getByText(strings.pages.request.edit));
    await user.click(screen.getByText(strings.pages.request.removeJob));
    expect(window.location.hash).toBe("");
    expect(screen.queryByTestId("page-request-submit")).toBeNull();
    await preview();
    expect(screen.getByTestId("page-request-submit")).toBeEnabled();
    expect(requestInstance).not.toHaveBeenCalled();
  });

  it("ignores extra link fields including provider and lifetime", async () => {
    window.history.replaceState({}, "", "/request#job?cpuMillis=2000&memoryMib=8192&provider=other&lifetime=0");
    renderWithProviders(<RequestCapacityPage />);
    await preview();
    expect(screen.getByText(strings.pages.request.cleanupEstimate, { exact: false })).toBeVisible();
    expect(screen.queryByText(strings.pages.request.jobTitle)).toBeNull();
    expect(previewInstance).toHaveBeenCalledWith(expect.objectContaining({ provider: "hetzner", lifetimeSeconds: 3600n }));
    expect(requestInstance).not.toHaveBeenCalled();
  });

  it("recovers an earlier request in a new tab without previewing or submitting", async () => {
    const user = userEvent.setup();
    const labels = strings.pages.request;
    vi.mocked(fetchSpendReceipt).mockResolvedValueOnce({
      receipt: { idempotencyKey: "ui-earlier", requestState: "open", capCurrency: "USD", capMonthlyMinor: 990n },
    } as never);
    renderWithProviders(<RequestCapacityPage />);
    await user.click(screen.getByText(labels.findRequest));
    expect(screen.queryByTestId("preview-instance")).toBeNull();
    await user.type(screen.getByLabelText(labels.receiptKey), " ui-earlier ");
    await user.click(screen.getByText(labels.lookup));
    expect(fetchSpendReceipt).toHaveBeenCalledWith("ui-earlier");
    expect(await screen.findByTestId("spend-receipt")).toHaveTextContent("ui-earlier");
    expect(screen.getByText(labels.receiptPending)).toBeVisible();
    expect(screen.queryByText(labels.newRequest)).toBeNull();
    expect(sessionStorage.getItem(key)).toBeNull();
    expect(previewInstance).not.toHaveBeenCalled();
    expect(requestInstance).not.toHaveBeenCalled();
  });

  it("keeps a mismatched receipt out of the page and lets the user correct the reference", async () => {
    const user = userEvent.setup();
    const labels = strings.pages.request;
    vi.mocked(fetchSpendReceipt).mockResolvedValueOnce({ receipt: { idempotencyKey: "other" } } as never);
    renderWithProviders(<RequestCapacityPage />);
    await user.click(screen.getByText(labels.findRequest));
    await user.type(screen.getByLabelText(labels.receiptKey), "unknown");
    await user.click(screen.getByText(labels.lookup));
    expect(await screen.findByText(labels.lookupFailed)).toBeVisible();
    expect(screen.queryByTestId("spend-receipt")).toBeNull();
    expect(screen.getByLabelText(labels.receiptKey)).toBeEnabled();
    expect(requestInstance).not.toHaveBeenCalled();
  });

  it("keeps lookup available and blocks paid confirmation without storage", async () => {
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("blocked"); });
    renderWithProviders(<RequestCapacityPage />);
    expect(screen.getByText(strings.pages.request.storageUnavailable)).toBeVisible();
    expect(screen.getByText(strings.pages.request.findRequest)).toBeVisible();
    await preview();
    expect(screen.getByTestId("page-request-submit")).toBeDisabled();
    expect(requestInstance).not.toHaveBeenCalled();
  });

  it.each(["hetzner", "digitalocean"])(
    "sends only a confirmed %s selection and its original key and digest",
    async (provider) => {
      vi.mocked(fetchProviderCatalogue).mockResolvedValue(catalogue(provider));
      vi.mocked(requestInstance).mockResolvedValue({} as never);
      vi.mocked(fetchSpendReceipt).mockRejectedValue(new Error("not yet"));
      renderWithProviders(<RequestCapacityPage />);
      await preview();
      expect(requestInstance).not.toHaveBeenCalled();
      expect(sessionStorage.getItem(key)).toBeNull();
      expect(screen.getByTestId("catalogue-admission")).toHaveTextContent("USD 9.59");
      const selection = vi.mocked(previewInstance).mock.calls[0]?.[0];
      expect(selection).toEqual({
        provider,
        image: "ubuntu-24.04",
        region: "nbg1",
        size: "cx23",
        lifetimeSeconds: 3600n,
        idempotencyKey: expect.stringMatching(/^ui-/),
      });
      await userEvent.setup().click(screen.getByTestId("page-request-submit"));
      expect(requestInstance).toHaveBeenCalledWith({ ...selection, reviewDigest: "digest" });
      expect(screen.getByText(strings.pages.request.success)).toBeInTheDocument();
      expect(sessionStorage.getItem(key)).toBe(selection?.idempotencyKey);
      await userEvent.setup().click(screen.getByText(strings.pages.request.retryReceipt));
      expect(fetchSpendReceipt).toHaveBeenCalledTimes(2);
      expect(requestInstance).toHaveBeenCalledTimes(1);
    },
  );

  it("shows the rounded subscription hold independently of the monthly cap", async () => {
    renderWithProviders(<RequestCapacityPage />);
    await waitFor(() => expect(screen.getByTestId("preview-instance")).toBeEnabled());
    fireEvent.click(screen.getByText(strings.pages.request.custom));
    fireEvent.change(screen.getByLabelText(strings.pages.request.lifetime), { target: { value: "3601" } });
    await preview();
    expect(screen.getByText(strings.pages.request.quotaHold).nextElementSibling).toHaveTextContent("61");
    expect(screen.getByText(strings.pages.request.durationPrice)).toBeVisible();
    expect(requestInstance).not.toHaveBeenCalled();
  });

  it.each(["0", "0.5", "-1", "", "2e3"])("rejects custom seconds '%s'", async (value) => {
    renderWithProviders(<RequestCapacityPage />);
    await waitFor(() => expect(screen.getByTestId("preview-instance")).toBeEnabled());
    fireEvent.click(screen.getByText(strings.pages.request.custom));
    fireEvent.change(screen.getByLabelText(strings.pages.request.lifetime), { target: { value } });
    fireEvent.submit(screen.getByTestId("page-request-form"));
    expect(screen.getByRole("alert")).toBeInTheDocument();
    expect(previewInstance).not.toHaveBeenCalled();
  });

  it.each([{ capMonthlyMinor: 958n }, { withinCap: false }, { purchaseReady: false }, { reviewDigest: "" }])(
    "requires all purchase gates %o",
    async (change) => {
      vi.mocked(previewInstance).mockImplementation((selection) =>
        Promise.resolve({ ...quote(selection), ...change }),
      );
      renderWithProviders(<RequestCapacityPage />);
      await preview();
      expect(screen.getByTestId("page-request-submit")).toBeDisabled();
      expect(requestInstance).not.toHaveBeenCalled();
    },
  );

  it.each([
    { sourceUrl: "" },
    { image: "other" },
    { region: "nyc1" },
    { provider: "other" },
    { size: "cx33" },
    { lifetimeSeconds: 2n },
    { expiresAt: { seconds: 1n, nanos: 0 } },
  ])("rejects missing, mismatched or stale evidence %#", async (change) => {
    vi.mocked(previewInstance).mockImplementation((selection) =>
      Promise.resolve({ ...quote(selection), ...change } as ReturnType<typeof quote>),
    );
    renderWithProviders(<RequestCapacityPage />);
    await preview();
    expect(screen.getByRole("alert")).toBeInTheDocument();
    expect(screen.queryByTestId("page-request-submit")).toBeNull();
    expect(requestInstance).not.toHaveBeenCalled();
  });

  it("returns to preview only when the server explicitly aborts a changed review before admission", async () => {
    vi.mocked(requestInstance).mockRejectedValue(
      new ConnectError("purchase review changed or expired; preview this selection again", Code.Aborted),
    );
    renderWithProviders(<RequestCapacityPage />);
    await preview();
    await userEvent.setup().click(screen.getByTestId("page-request-submit"));
    expect(screen.getByRole("alert")).toHaveTextContent(strings.pages.request.expiredReview);
    expect(sessionStorage.getItem(key)).toBeNull();
    expect(fetchSpendReceipt).not.toHaveBeenCalled();
    await preview();
    expect(requestInstance).toHaveBeenCalledTimes(1);
  });

  it.each([Code.Unavailable, Code.AlreadyExists])("keeps the reference and recovers the receipt without ordering twice for code %s", async (code) => {
    vi.mocked(requestInstance).mockRejectedValue(new ConnectError("check the receipt", code));
    vi.mocked(fetchSpendReceipt).mockRejectedValueOnce(new Error("pending"));
    renderWithProviders(<RequestCapacityPage />);
    await preview();
    await userEvent.setup().click(screen.getByTestId("page-request-submit"));
    const request = sessionStorage.getItem(key);
    expect(request).toBeTruthy();
    expect(screen.queryByTestId("preview-instance")).toBeNull();
    vi.mocked(fetchSpendReceipt).mockResolvedValueOnce({
      receipt: {
        idempotencyKey: request,
        requestState: "refused",
        capCurrency: "USD",
        capMonthlyMinor: 990n,
      },
    } as never);
    await userEvent.setup().click(screen.getByText(strings.pages.request.retryReceipt));
    expect(screen.getByTestId("spend-receipt")).toHaveTextContent("refused");
    expect(requestInstance).toHaveBeenCalledTimes(1);
  });

  it("rechecks expiry during confirmation", async () => {
    renderWithProviders(<RequestCapacityPage />);
    await preview();
    vi.spyOn(Date, "now").mockReturnValue(4000000000000);
    fireEvent.click(screen.getByTestId("page-request-submit"));
    expect(requestInstance).not.toHaveBeenCalled();
  });

  it("requires another review after editing and resets the region when size changes", async () => {
    renderWithProviders(<RequestCapacityPage />);
    await preview();
    fireEvent.click(screen.getByText(strings.pages.request.edit));
    expect(screen.queryByTestId("page-request-submit")).toBeNull();
    fireEvent.change(screen.getByLabelText(strings.pages.request.size), { target: { value: "cx33" } });
    fireEvent.change(screen.getByLabelText(strings.pages.request.image), { target: { value: " " } });
    expect(screen.getByTestId("preview-instance")).toBeDisabled();
    fireEvent.change(screen.getByLabelText(strings.pages.request.image), { target: { value: "debian-12" } });
    await preview();
    expect(previewInstance).toHaveBeenLastCalledWith(
      expect.objectContaining({ region: "fsn1", size: "cx33", image: "debian-12" }),
    );
    expect(requestInstance).not.toHaveBeenCalled();
  });

  it("keeps unsupported providers unavailable and preserves adoption", async () => {
    vi.mocked(fetchProviderCatalogue).mockResolvedValue(catalogue("akash"));
    renderWithProviders(<RequestCapacityPage />);
    await screen.findByText(strings.pages.request.blocked);
    expect(screen.getByTestId("preview-instance")).toBeDisabled();
    await userEvent.setup().selectOptions(screen.getByLabelText(strings.pages.request.provider), "adopted-vps");
    expect(screen.getByRole("link")).toHaveAttribute("href", "/adopt");
    expect(previewInstance).not.toHaveBeenCalled();
  });

  it.each([
    { sourceUrl: "http://fixture.invalid/pricing" },
    { totalMinorPerMonth: 1n },
    { taxBasis: "" },
  ])("leaves unverifiable receipt prices unknown for case %#", async (change) => {
    sessionStorage.setItem(key, "earlier");
    vi.mocked(fetchSpendReceipt).mockResolvedValueOnce({
      receipt: { ...quote({} as CapacitySelection), idempotencyKey: "earlier", requestState: "open", ...change },
    } as never);
    renderWithProviders(<RequestCapacityPage />);
    const receipt = await screen.findByTestId("spend-receipt");
    expect(receipt).toHaveTextContent(strings.pages.request.priceUnavailable);
    expect(receipt).not.toHaveTextContent("USD 9.59");
    expect(receipt.querySelector("a")).toBeNull();
  });

  it("recovers the stored receipt after reload without another provider request", async () => {
    sessionStorage.setItem(key, "request-cx33");
    vi.mocked(fetchSpendReceipt).mockResolvedValueOnce({
      receipt: {
        idempotencyKey: "request-cx33",
        provider: "hetzner",
        offerId: "cx33-nbg1",
        region: "nbg1",
        size: "cx33",
        ipv4: true,
        term: "monthly",
        currency: "USD",
        serverMinorPerMonth: 899n,
        ipv4MinorPerMonth: 60n,
        totalMinorPerMonth: 959n,
        taxBasis: "pre-tax",
        sourceUrl: "https://api.hetzner.cloud/v1/pricing",
        sourceVersion: "etag-2",
        observedAt: { seconds: 1795435200n, nanos: 0 },
        expiresAt: { seconds: 1795435500n, nanos: 0 },
        quoteState: "refused_over_cap",
        quoteReason: "monthly quote USD 959 exceeds cap 709",
        capCurrency: "USD",
        capMonthlyMinor: 709n,
        capTaxBasis: "pre-tax",
        admissionDecision: "refused_over_cap",
        admissionReason: "monthly quote USD 959 exceeds cap 709",
        createdAt: { seconds: 1795435201n, nanos: 0 },
        requestState: "refused",
      },
    } as never);
    renderWithProviders(<RequestCapacityPage />);
    const receipt = await screen.findByTestId("spend-receipt");
    expect(receipt).toHaveTextContent("USD 8.99");
    expect(receipt).toHaveTextContent("USD 0.60");
    expect(receipt).toHaveTextContent("USD 9.59");
    expect(receipt).toHaveTextContent("USD 7.09");
    expect(receipt).toHaveTextContent("refused_over_cap");
    expect(receipt).toHaveTextContent("etag-2");
    expect(requestInstance).not.toHaveBeenCalled();
    expect(previewInstance).not.toHaveBeenCalled();
  });
});
