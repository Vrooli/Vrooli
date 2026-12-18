import { checkAccountState } from "./accountExperience";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { HostedAccount } from "../components/settings/HostedAccount";

vi.mock("../api/client", () => ({ API_BASE: "https://console.example" }));
const fetch = vi.fn<typeof globalThis.fetch>();
beforeEach(() => { vi.stubGlobal("fetch", fetch); });
const url = "https://issuer.example/auth/hosted#" + "a".repeat(43);
const expires_at = new Date(Date.now() + 600000).toISOString();
const pending = { status: "pending", approval_url: url, expires_at };
const connected = { status: "connected", expires_at, summary: {
  plan_tier: "Pro", subscription_state: "SUBSCRIPTION_STATE_ACTIVE", balance_credits: "12500",
  display_credits_multiplier: 0.001, display_credits_label: "credits",
} };
function response(body: unknown) {
  return new Response(JSON.stringify(body));
}
function panel(id = "live") {
  return <HostedAccount key={id} workspace={id} name="Terminal">Machine settings</HostedAccount>;
}
afterEach(() => {
  vi.useRealTimers();
  fetch.mockReset();
  vi.unstubAllGlobals();
});

it("checks the session before sign-in and resumes on foreground without navigating the workspace", async () => {
  fetch.mockResolvedValueOnce(response({ status: "disconnected" })).mockResolvedValueOnce(response(pending))
    .mockResolvedValueOnce(response(connected)).mockResolvedValueOnce(response({ status: "disconnected" }));
  render(panel());
  fireEvent.click(await screen.findByText("Sign in to Vrooli"));
  expect((await screen.findByRole("link")).getAttribute("href")).toBe(url);
  checkAccountState("pending");
  expect(screen.getByText("aaaaaaaa")).toBeTruthy();
  fireEvent(window, new Event("pageshow"));
  await screen.findByText(/12.5 credits/);
  checkAccountState("connected");
  expect(screen.getByText("Pro · active")).toBeTruthy();
  fireEvent.click(screen.getByText("Disconnect"));
  await screen.findByText("Sign in to Vrooli");
  expect(fetch.mock.calls.map(([, init]) => init?.body)).toEqual(["resume", "begin", "resume", "disconnect"]
    .map(action => JSON.stringify({ workspace: "live", action })));
});

it("bounds polling and cancels the pending authorization", async () => {
  vi.useFakeTimers();
  fetch.mockImplementation(() => Promise.resolve(response(pending)));
  render(panel());
  for (let step = 0; step < 18; step++) {
    await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
  }
  expect(fetch).toHaveBeenCalledTimes(13);
  fetch.mockResolvedValueOnce(response({ status: "disconnected" }));
  fireEvent.click(screen.getByText("Cancel sign-in"));
  await act(async () => { await vi.advanceTimersByTimeAsync(0); });
  expect(fetch.mock.calls[13]?.[1]?.body).toBe(JSON.stringify({ workspace: "live", action: "disconnect" }));
  expect(screen.queryByRole("link")).toBeNull();
});

it("aborts prior workspace reads and rejects unsafe links", async () => {
  fetch.mockImplementationOnce(() => new Promise(() => {}))
    .mockResolvedValueOnce(response({ ...pending, approval_url: url.replace("https:", "http:") }));
  const { rerender } = render(panel());
  rerender(panel("other"));
  expect(fetch.mock.calls[0]?.[1]?.signal?.aborted).toBe(true);
  await screen.findByRole("alert");
  expect(screen.queryByRole("link")).toBeNull();
});

it.each([
  ["9007199254740993", 1, "9,007,199,254,740,993"],
  ["9223372036854775807", 0.001, "9,223,372,036,854,775.807"],
  ["-12", 0.001, "-0.012"],
  ["12500", 0.001, "12.5"],
  ["3", 1e-7, "0.0000003"],
  ["0", 0.001, "0"],
])("displays %s ledger units at %s without rounding", async (raw, multiplier, expected) => {
  fetch.mockResolvedValueOnce(response({ ...connected, summary: {
    ...connected.summary, balance_credits: raw, display_credits_multiplier: multiplier,
  } }));
  render(panel());
  await screen.findByText(expected + " credits", { exact: false });
});

it.each([connected, pending])("preserves disconnect intent across a failed $status request and foreground", async initial => {
  fetch.mockResolvedValueOnce(response(initial))
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce(response({ status: "disconnected" }));
  render(panel());
  fireEvent.click(await screen.findByText(initial.status === "connected" ? "Disconnect" : "Cancel sign-in"));
  await screen.findByRole("alert");
  expect(screen.queryByRole("link")).toBeNull();
  expect(screen.queryByText(/12.5 credits/)).toBeNull();
  fireEvent(window, new Event("pageshow"));
  fireEvent(window, new Event("focus"));
  expect(fetch).toHaveBeenCalledTimes(2);
  fireEvent.click(screen.getByText("Retry disconnect"));
  await screen.findByText("Sign in to Vrooli");
  expect(fetch.mock.calls.map(([, init]) => init?.body)).toEqual(["resume", "disconnect", "disconnect"]
    .map(action => JSON.stringify({ workspace: "live", action })));
});

it("explains an unregistered tunnel without presenting an unusable sign-in action", async () => {
  fetch.mockResolvedValueOnce(new Response(null, { status: 404 }));
  render(panel());
  await screen.findByText(/isn’t enabled on this installation/);
  expect(screen.getByText("Machine settings")).toBeTruthy();
  expect(screen.queryByText("Sign in to Vrooli")).toBeNull();
  fireEvent(window, new Event("focus"));
  expect(fetch).toHaveBeenCalledTimes(1);
});

it.each([
  ["TRIALING", "trialing", "0", "0 credits"],
  ["PAST_DUE", "past due", "-1", "-0.001 credits"],
  ["CANCELED", "canceled", "9007199254740993", "9,007,199,254,740.993 credits"],
  ["INACTIVE", "inactive", null, "Unavailable"],
  ["UNSPECIFIED", "Status unavailable", undefined, "Unavailable"],
  ["FUTURE", "Status unavailable", "9223372036854775808", "Unavailable"],
] as const)("keeps %s independent of balance and read-only expiry", async (state, label, units, amount) => {
  fetch.mockResolvedValueOnce(response({ ...connected, summary: {
    ...connected.summary, subscription_state: "SUBSCRIPTION_STATE_" + state, balance_credits: units,
  } }));
  render(panel());
  await screen.findByText("Pro · " + label);
  expect(screen.getByText(amount)).toBeVisible();
  expect(screen.getByText(/Read-only access ends at/)).toBeVisible();
  expect(screen.queryByText(/free tier/i)).toBeNull();
});

it("clears private details during an outage and restores only newly verified facts", async () => {
  fetch.mockResolvedValueOnce(response(connected)).mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce(response({ ...connected, summary: { ...connected.summary, balance_credits: "0" } }));
  render(panel());
  await screen.findByText("12.5 credits");
  fireEvent(window, new Event("focus"));
  await screen.findByRole("alert");
  expect(screen.queryByText("12.5 credits")).toBeNull();
  checkAccountState("degraded");
  expect(screen.queryByText("0 credits")).toBeNull();
  expect(screen.getByText("Machine subscription and provider keys")).toBeVisible();
  fireEvent.click(screen.getByRole("button", {name: "Retry"}));
  await screen.findByText("0 credits");
  expect(screen.queryByRole("alert")).toBeNull();
});

it("keeps local access visible when the installation has no hosted provider", async () => {
  fetch.mockResolvedValueOnce(new Response(null, { status: 404 }));
  render(panel());
  await screen.findByText(/Workspace sign-in isn’t enabled/);
  checkAccountState("unsupported");
  expect(screen.queryByRole("link")).toBeNull();
  expect(screen.queryByRole("button", {name: "Sign in to Vrooli"})).toBeNull();
  expect(screen.getByText(/Machine settings/)).toBeVisible();
});

it("keeps keyboard focus in the account flow when the selected control disappears", async () => {
  fetch.mockResolvedValueOnce(response({ status: "disconnected" })).mockResolvedValueOnce(response(pending))
    .mockResolvedValueOnce(response({ status: "disconnected" }));
  render(panel());
  const signIn = await screen.findByRole("button", {name: "Sign in to Vrooli"});
  signIn.focus();
  fireEvent.click(signIn);
  expect(await screen.findByRole("link")).toHaveFocus();
  const cancel = screen.getByRole("button", {name: "Cancel sign-in"});
  cancel.focus();
  fireEvent.click(cancel);
  expect(await screen.findByRole("button", {name: "Sign in to Vrooli"})).toHaveFocus();
});

it("leaves focus on machine settings if the user moves on during sign-in", async () => {
  let finish!: (value: Response) => void;
  fetch.mockResolvedValueOnce(response({status: "disconnected"}))
    .mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
  render(panel());
  const signIn = await screen.findByRole("button", {name: "Sign in to Vrooli"});
  signIn.focus();
  fireEvent.click(signIn);
  const settings = screen.getByText("Machine subscription and provider keys");
  settings.focus();
  finish(response(pending));
  await screen.findByRole("link");
  expect(settings).toHaveFocus();
});

it.each(["a".repeat(43), "customer@example.invalid", "bad/ref!"])("omits an invalid approval reference (%s)", async reference => {
  fetch.mockResolvedValueOnce(response({ ...connected, reference }));
  render(panel());
  await screen.findByText("Pro · active");
  expect(screen.queryByText(/Approved request/)).toBeNull();
  expect(screen.queryByText(reference)).toBeNull();
});
