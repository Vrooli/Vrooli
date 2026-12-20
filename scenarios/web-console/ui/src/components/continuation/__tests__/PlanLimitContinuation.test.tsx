import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders as render } from "../../../test-utils";
import type { ContinuationOffer, ContinuationRoute, CreditTerms } from "../../../api/codingContinuation";
import { PlanLimitContinuation } from "../PlanLimitContinuation";
import { amountModel, otherRoutes, settleAmount } from "../continuationModel";

const getCodingBackup = vi.fn();
const removeCodingBackup = vi.fn();
vi.mock("../../../api/monetization", () => ({
  getCodingBackup: (...args: unknown[]) => getCodingBackup(...args) as unknown,
  removeCodingBackup: (...args: unknown[]) => removeCodingBackup(...args) as unknown,
}));

const getContinuationOffer = vi.fn();
const continueSession = vi.fn();
const startFunding = vi.fn();
vi.mock("../../../api/codingContinuation", async (importOriginal) => ({
  ...await importOriginal<typeof import("../../../api/codingContinuation")>(),
  getContinuationOffer: (...args: unknown[]) => getContinuationOffer(...args) as unknown,
  continueSession: (...args: unknown[]) => continueSession(...args) as unknown,
  startFunding: (...args: unknown[]) => startFunding(...args) as unknown,
}));

const limited = { revocation_pending: false, on_credits: false, consent: null, decision: "consent_required", limit: { harness: "codex", kind: "provider_limit" } };

function terms(over: Partial<CreditTerms> = {}): CreditTerms {
  return {
    state: "ready", account: { id: "acct", display_name: "Personal" },
    balance: { known: true, credits: 6_420_000, display: 6420 }, credit_label: "credits",
    caps: [{ credits: 2_000_000, display: 2000, cents: 200 }, { credits: 5_000_000, display: 5000, cents: 500 }],
    default_cap: 5_000_000, consent_hours: 24, automatic_default: true,
    top_ups: [
      { price_id: "custom", name: "Credits", currency: "USD", cents: 2500, variable: { min_cents: 500, max_cents: 50000, step_cents: 100, default_cents: 2500 }, display_credits_per_cent: 10, credit_label: "credits" },
      { price_id: "pack-10", name: "$10 credits", currency: "USD", cents: 1000, display_credits_per_cent: 10, credit_label: "credits" },
    ],
    plans: [{ price_id: "plus", name: "Web Console Plus", cents: 1000, currency: "USD", period: "month", monthly_credits: 7000 }],
    currency: "USD", ...over,
  };
}

const route = (over: Partial<ContinuationRoute>): ContinuationRoute => ({ id: "wait", kind: "wait", harness: "codex", harness_name: "Codex", verified: true, charges: "none", ...over });
const creditsRoute = (funding: ContinuationRoute["funding"] = "ready") => route({ id: "credits:codex", kind: "credits", source: "vrooli-credits", source_label: "Vrooli credits", model: "gpt-5", model_label: "GPT-5", verified: funding === "ready", funding, charges: "credits" });
const localRoute = route({ id: "local:ollama", kind: "local", harness: "opencode", harness_name: "OpenCode", source: "ollama", source_label: "Local Ollama", model: "gemma4:12b", model_label: "Gemma 4 12B" });

function offer(over: Partial<ContinuationOffer> = {}): ContinuationOffer {
  return { state: "limited", harness: "codex", harness_name: "Codex", limit: { harness: "codex", kind: "provider_limit" }, primary: "credits:codex", routes: [creditsRoute(), route({})], credits: terms(), consent: null, ...over };
}

async function openSheet() {
  render(<PlanLimitContinuation sessionId="s1" onRestarted={onRestarted} />);
  fireEvent.click(await screen.findByTestId("coding-backup-status"));
  await screen.findByTestId("coding-backup-dialog");
}

const onRestarted = vi.fn();
const signIn = vi.fn();
vi.mock("../../../stores/authStore", () => ({
  useAuthStore: (select: (state: { signIn: () => Promise<null> }) => unknown) => select({ signIn: () => { signIn(); return Promise.resolve(null); } }),
}));
let onThisMachine = true;
vi.mock("../../../lib/auth", () => ({ canStartMachineSignIn: () => onThisMachine }));
const machineConnect = vi.fn();
vi.mock("../../../api/machineConnect", async (importOriginal) => ({
  ...await importOriginal<typeof import("../../../api/machineConnect")>(),
  machineConnect: (...args: unknown[]) => machineConnect(...args) as unknown,
}));

describe("plan-limit continuation sheet", () => {
  beforeEach(() => {
    for (const mock of [getCodingBackup, removeCodingBackup, getContinuationOffer, continueSession, startFunding, onRestarted, signIn, machineConnect]) mock.mockReset();
    onThisMachine = true;
    sessionStorage.clear();
    getCodingBackup.mockResolvedValue(limited);
  });
  afterEach(() => { vi.restoreAllMocks(); });

  it("stays out of the way while the user's own plan has usage", async () => {
    getCodingBackup.mockResolvedValue({ ...limited, decision: "subscription" });
    render(<PlanLimitContinuation sessionId="s1" />);
    await waitFor(() => { expect(getCodingBackup).toHaveBeenCalled(); });
    expect(screen.queryByTestId("coding-backup-status")).toBeNull();
  });

  it("leads with one credits action and continues with the stated cap in one tap", async () => {
    getContinuationOffer.mockResolvedValue(offer());
    continueSession.mockResolvedValue({ id: "s2", name: "codex", route_id: "credits:codex" });
    await openSheet();
    expect(await screen.findByText("Codex plan limit reached")).toBeTruthy();
    expect(screen.getByText("6,420 credits")).toBeTruthy();
    const primary = screen.getByTestId("coding-backup-primary");
    expect(primary.textContent).toContain("Continue on credits");
    expect(screen.queryByText(/Other options/)).toBeNull();
    fireEvent.click(primary);
    await waitFor(() => { expect(continueSession).toHaveBeenCalledWith({ session_id: "s1", route_id: "credits:codex", cap_credits: 5_000_000, automatic: true }); });
    await waitFor(() => { expect(onRestarted).toHaveBeenCalledWith("s2"); });
  });

  it("re-points the single action when another route is chosen instead of firing it", async () => {
    getContinuationOffer.mockResolvedValue(offer({ routes: [creditsRoute(), localRoute, route({})] }));
    continueSession.mockResolvedValue({ id: "s4", name: "opencode", route_id: "local:ollama" });
    await openSheet();
    fireEvent.click(await screen.findByRole("button", { name: /Other options \(1\)/ }));
    fireEvent.click(screen.getByRole("button", { name: /Use Gemma 4 12B on this machine/ }));
    expect(continueSession).not.toHaveBeenCalled();
    const primary = screen.getByTestId("coding-backup-primary");
    expect(primary.textContent).toContain("Continue on this machine");
    fireEvent.click(primary);
    await waitFor(() => { expect(continueSession).toHaveBeenCalledWith({ session_id: "s1", route_id: "local:ollama" }); });
    await waitFor(() => { expect(onRestarted).toHaveBeenCalledWith("s4"); });
  });

  it("composes a top-up from the live catalog and opens the secure payment", async () => {
    getContinuationOffer.mockResolvedValue(offer({ routes: [creditsRoute("low"), route({})], credits: terms({ state: "low", balance: { known: true, credits: 180_000, display: 180 } }) }));
    startFunding.mockResolvedValue({ url: "https://pay.example/session", route_id: "credits:codex" });
    const tab = { opener: {}, location: { href: "" }, close: vi.fn() };
    vi.spyOn(window, "open").mockReturnValue(tab as unknown as Window);
    await openSheet();
    const primary = await screen.findByTestId("coding-backup-primary");
    expect(primary.textContent).toContain("Pay $25 & continue");
    const amount = screen.getByLabelText("Amount in USD");
    fireEvent.change(amount, { target: { value: "40" } });
    fireEvent.blur(amount);
    expect(screen.getByTestId("coding-backup-primary").textContent).toContain("Pay $40 & continue");
    expect(screen.getByText("≈ 40,000 credits added")).toBeTruthy();
    fireEvent.click(screen.getByTestId("coding-backup-primary"));
    await waitFor(() => { expect(startFunding).toHaveBeenCalledWith({ session_id: "s1", route_id: "credits:codex", price_id: "custom", amount_cents: 4000 }); });
    await waitFor(() => { expect(tab.location.href).toBe("https://pay.example/session"); });
    expect(tab.opener).toBeNull();
  });

  it("offers the subscription as the alternative to a one-time top-up", async () => {
    getContinuationOffer.mockResolvedValue(offer({ routes: [creditsRoute("low"), route({})], credits: terms({ state: "low" }) }));
    await openSheet();
    fireEvent.click(await screen.findByRole("button", { name: "Subscribe instead" }));
    expect(screen.getByTestId("coding-backup-primary").textContent).toContain("Subscribe & continue · $10/mo");
    expect(screen.getByRole("button", { name: "One-time top-up" })).toBeTruthy();
  });

  it("finishes the continuation the user already paid for once credits land", async () => {
    getContinuationOffer.mockResolvedValue(offer({ funding: { route_id: "credits:codex", state: "credited", cents: 2500, currency: "USD" } }));
    continueSession.mockResolvedValue({ id: "s3", name: "codex", route_id: "credits:codex" });
    await openSheet();
    await waitFor(() => { expect(continueSession).toHaveBeenCalledTimes(1); });
    await waitFor(() => { expect(onRestarted).toHaveBeenCalledWith("s3"); });
  });

  it("leads a signed-out user with a purchase and keeps sign-in one smaller tap away", async () => {
    getContinuationOffer.mockResolvedValue(offer({ routes: [creditsRoute("signed_out"), route({})], credits: terms({ state: "signed_out", account: undefined, balance: { known: false, credits: 0, display: 0 } }) }));
    await openSheet();
    const primary = await screen.findByTestId("coding-backup-primary");
    expect(primary.textContent).toContain("Buy $25 credits & continue");
    expect(screen.queryByText(/Balance after/)).toBeNull();
    expect(screen.queryByText(/6,420/)).toBeNull();
    fireEvent.change(screen.getByLabelText("Amount in USD"), { target: { value: "40" } });
    fireEvent.blur(screen.getByLabelText("Amount in USD"));
    fireEvent.click(screen.getByTestId("coding-backup-primary"));
    await waitFor(() => { expect(signIn).toHaveBeenCalledTimes(1); });
    expect(JSON.parse(sessionStorage.getItem("web-console.continuation.intent") ?? "{}")).toMatchObject({ session_id: "s1", purpose: "buy", amount_cents: 4000, currency: "USD" });
    expect(screen.getByRole("button", { name: "I have an account · Sign in" })).toBeTruthy();
  });

  it("connects a remote device by approval in a Vrooli tab without leaving the workspace", async () => {
    onThisMachine = false;
    const signedOut = offer({ routes: [creditsRoute("signed_out"), route({})], credits: terms({ state: "signed_out", account: undefined, balance: { known: false, credits: 0, display: 0 } }) });
    getContinuationOffer.mockResolvedValue(signedOut);
    const url = "https://vrooli.example/auth/hosted#AbCd12_-" + "x".repeat(35);
    machineConnect.mockResolvedValueOnce({ status: "pending", reference: "AbCd12_-", approvalUrl: url, expiresAt: Date.now() + 300_000, pollAfterMs: 5000 });
    const tab = { opener: {}, location: { href: "" }, close: vi.fn() };
    vi.spyOn(window, "open").mockReturnValue(tab as unknown as Window);
    await openSheet();
    fireEvent.click(await screen.findByTestId("coding-backup-primary"));
    await waitFor(() => { expect(tab.location.href).toBe(url); });
    expect(machineConnect).toHaveBeenCalledWith("s1", "begin");
    expect(signIn).not.toHaveBeenCalled();
    expect(await screen.findByText("AbCd12_-")).toBeTruthy();
    expect(screen.getByTestId("coding-backup-primary").textContent).toContain("Waiting for approval");
    // Approval lands: the sheet reloads the offer and offers the purchase.
    machineConnect.mockResolvedValue({ status: "connected" });
    getContinuationOffer.mockResolvedValue(offer({ routes: [creditsRoute("low"), route({})], credits: terms({ state: "low", balance: { known: true, credits: 0, display: 0 } }) }));
    act(() => { document.dispatchEvent(new Event("visibilitychange")); });
    expect((await screen.findByTestId("coding-backup-primary", {}, { timeout: 3000 })).textContent).toMatch(/Pay \$25 & continue|Waiting/);
    await waitFor(() => { expect(screen.getByTestId("coding-backup-primary").textContent).toContain("Pay $25 & continue"); });
  });

  it("returns from sign-in to the same sheet with the amount the user picked", async () => {
    sessionStorage.setItem("web-console.continuation.intent", JSON.stringify({ session_id: "s1", purpose: "buy", amount_cents: 4000, currency: "USD", at: Date.now() }));
    getContinuationOffer.mockResolvedValue(offer({ routes: [creditsRoute("low"), route({})], credits: terms({ state: "low", balance: { known: true, credits: 0, display: 0 } }) }));
    render(<PlanLimitContinuation sessionId="s1" onRestarted={onRestarted} />);
    expect((await screen.findByTestId("coding-backup-primary")).textContent).toContain("Pay $40 & continue");
    await waitFor(() => { expect(sessionStorage.getItem("web-console.continuation.intent")).toBeNull(); });
  });

  it("keeps the session open as a quiet action when nothing else is eligible", async () => {
    getContinuationOffer.mockResolvedValue(offer({ primary: "wait", routes: [route({})], credits: undefined }));
    await openSheet();
    const primary = await screen.findByTestId("coding-backup-primary");
    expect(primary.textContent).toContain("Keep this session open");
    expect(primary.className).toContain("pl-cta--quiet");
    expect(screen.queryByRole("button", { name: "Wait for reset" })).toBeNull();
  });

  it("explains a failed load without a raw dependency error", async () => {
    getContinuationOffer.mockRejectedValue(new Error("boom"));
    await openSheet();
    expect(await screen.findByText("We couldn't load your options")).toBeTruthy();
    await act(async () => { await Promise.resolve(); });
    expect(screen.queryByText(/A required service is unavailable/)).toBeNull();
  });
});

describe("continuation model", () => {
  it("settles typed amounts to the catalog range and step", () => {
    const model = amountModel(terms().top_ups, "USD");
    expect(model).not.toBeNull();
    if (!model) return;
    expect(model.initial).toBe(2500);
    expect(settleAmount(model, 4049)).toBe(4000);
    expect(settleAmount(model, 10)).toBe(500);
    expect(settleAmount(model, 9_999_999)).toBe(50000);
  });

  it("snaps to the nearest pack when the catalog only has fixed amounts", () => {
    const fixed = terms().top_ups.filter((o) => !o.variable).concat({ price_id: "pack-50", name: "$50", currency: "USD", cents: 5000, display_credits_per_cent: 10, credit_label: "credits" });
    const model = amountModel(fixed, "USD");
    expect(model?.stops).toEqual([1000, 5000]);
    if (!model) return;
    expect(settleAmount(model, 3500)).toBe(5000);
  });

  it("never lists waiting or the current selection as another option", () => {
    expect(otherRoutes(offer({ routes: [creditsRoute(), localRoute, route({})] }), "credits:codex").map((r) => r.id)).toEqual(["local:ollama"]);
  });
});

describe("amount slider curve", () => {
  it("round-trips catalog amounts and gives small amounts most of the travel", async () => {
    const { centsToSlider, sliderToCents, SLIDER_STEPS } = await import("../continuationModel");
    const model = amountModel(terms().top_ups, "USD");
    if (!model) throw new Error("variable model expected");
    for (const cents of [500, 2500, 10000, 50000]) expect(sliderToCents(model, centsToSlider(model, cents))).toBe(cents);
    expect(centsToSlider(model, 5000)).toBeGreaterThan(SLIDER_STEPS / 10);
    expect(sliderToCents(model, SLIDER_STEPS)).toBe(50000);
  });
});
