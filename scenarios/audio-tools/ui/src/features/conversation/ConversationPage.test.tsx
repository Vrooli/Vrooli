import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import type { GPTLiveOpenRequest, GPTLiveSessionEvent, GPTLiveSessionOptions } from "@vrooli/audio-capture-browser";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import type { AppNavigationGuard } from "../../components/AppShell";
import { renderWithProviders } from "../../test-utils";
import { ConversationPage } from "./ConversationPage";
import { getConversationAvailability, type ConversationAvailability } from "./api";

vi.mock("./api", async (load) => ({
  ...await load<typeof import("./api")>(),
  getConversationAvailability: vi.fn<typeof getConversationAvailability>(),
}));
vi.mock("react-router-dom", async (load) => ({
  ...await load<typeof import("react-router-dom")>(),
  useOutletContext: () => navigationGuard,
}));
vi.mock("@vrooli/audio-capture-browser", () => ({
  GPTLiveSessionClient: class {
    start = vi.fn<(details: GPTLiveOpenRequest) => Promise<void>>().mockImplementation(() => startup);
    bargeIn = vi.fn();
    mute = vi.fn();
    close = vi.fn();
    readonly interruptEndsSession = legacyInterrupt;

    constructor(readonly options: GPTLiveSessionOptions) {
      clients.push(this);
    }
  },
}));

type TestClient = {
  options: GPTLiveSessionOptions;
  start: ReturnType<typeof vi.fn<(details: GPTLiveOpenRequest) => Promise<void>>>;
  bargeIn: ReturnType<typeof vi.fn>;
  mute: ReturnType<typeof vi.fn>;
  close: ReturnType<typeof vi.fn>;
};

const clients: TestClient[] = [];
let startup: Promise<void>;
let legacyInterrupt: boolean;
let navigationGuard: AppNavigationGuard | null;
const availability = vi.mocked(getConversationAvailability);
const copy = strings.conversation;
const ready = {
  status: "available",
  provider: "openai-gpt-live",
  model: "gpt-live-1.1",
  minBudgetMicros: 4167,
  maxBudgetMicros: 10000,
  socketUrl: "wss://audio.test/api/v1/duplex/sessions",
} satisfies ConversationAvailability;

function renderConversation() {
  return renderWithProviders(<ConversationPage />);
}

const control = (name: string) => screen.getByRole("button", { name });
const receipt = () => screen.getByLabelText(copy.receipt);
const budget = () => screen.getByRole("spinbutton", { name: copy.budget });
const confirmation = () => screen.getByRole("checkbox");
const change = (input: HTMLElement, value: string) => fireEvent.change(input, { target: { value } });

function approve(receiptValue = "owner-fixture", cap = "0.005123") {
  change(receipt(), receiptValue);
  change(budget(), cap);
  fireEvent.click(confirmation());
}

function latestClient() {
  const client = clients[clients.length - 1];
  if (!client) throw new Error("Expected an open conversation client");
  return client;
}

async function clickStart(name: string) {
  await act(() => {
    fireEvent.click(control(name));
    return Promise.resolve();
  });
}

async function start() {
  await screen.findByText(copy.available);
  approve();
  await clickStart(copy.start);
  return latestClient();
}

function pendingStartup() {
  let resolve = () => {};
  let reject = (_error: Error) => {};
  startup = new Promise<void>((done, failed) => {
    resolve = done;
    reject = failed;
  });
  return { resolve, reject };
}

function deliver(client: TestClient, ...events: GPTLiveSessionEvent[]) {
  act(() => {
    for (const event of events) client.options.onEvent?.(event);
  });
}

beforeEach(() => {
  clients.length = 0;
  availability.mockReset().mockResolvedValue(ready);
  startup = Promise.resolve();
  legacyInterrupt = false;
  navigationGuard = null;
});

describe("Conversation", () => {
  it("shows loading, verifies sign-in on retry, and leaves the microphone closed", async () => {
    availability.mockResolvedValueOnce({ status: "sign-in" });
    renderConversation();
    expect(screen.getByRole("status")).toHaveTextContent(strings.common.loading);
    expect(await screen.findByText(copy.signIn)).toBeInTheDocument();
    expect(screen.queryByLabelText(copy.receipt)).toBeNull();
    fireEvent.click(control(copy.checkAgain));
    expect(await screen.findByText(copy.available)).toBeInTheDocument();
    expect(control(copy.start)).toBeDisabled();
    expect(clients).toHaveLength(0);
  });

  it.each([
    ["unavailable", copy.unavailable, true],
    ["unsupported-browser", copy.unsupportedBrowser, false],
  ] as const)("keeps session setup closed when %s", async (status, message, retryable) => {
    availability.mockResolvedValue({ status });
    renderConversation();
    expect(await screen.findByText(message)).toBeInTheDocument();
    expect(screen.queryByLabelText(copy.receipt)).toBeNull();
    expect(Boolean(screen.queryByRole("button", { name: copy.checkAgain }))).toBe(retryable);
    expect(clients).toHaveLength(0);
  });

  it("offers recovery after a failed readiness request without exposing a start form", async () => {
    availability.mockRejectedValueOnce(new Error("fixture probe failure"));
    renderConversation();
    expect(await screen.findByText(copy.checkFailed)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.start })).toBeNull();
    fireEvent.click(control(copy.checkAgain));
    expect(await screen.findByText(copy.available)).toBeInTheDocument();
  });

  it("admits only an explicitly approved receipt and exact valid cap, clearing approval on edits", async () => {
    const pending = pendingStartup();
    renderConversation();
    await screen.findByText(copy.available);
    change(receipt(), " fixture-receipt ");
    for (const cap of ["0.004166", "0.010001"]) {
      change(budget(), cap);
      expect(confirmation()).toBeDisabled();
      const form = control(copy.start).closest("form");
      if (!form) throw new Error("Expected a conversation setup form");
      fireEvent.submit(form);
      expect(clients).toHaveLength(0);
    }
    change(budget(), ".005123");
    fireEvent.click(confirmation());
    change(receipt(), " replacement ");
    expect(confirmation()).not.toBeChecked();
    expect(control(copy.start)).toBeDisabled();
    fireEvent.click(confirmation());
    change(budget(), ".005124");
    expect(confirmation()).not.toBeChecked();
    expect(control(copy.start)).toBeDisabled();
    fireEvent.click(confirmation());
    fireEvent.click(control(copy.start));

    expect(clients).toHaveLength(1);
    const client = latestClient();
    expect(client.options.url).toBe(ready.socketUrl);
    expect(client.start).toHaveBeenCalledExactlyOnceWith({
      provider_id: ready.provider, model: ready.model, voice: "", language: "",
      remote_allowed: true, consent: true, consent_receipt: "replacement", budget_micros: 5124,
    });
    expect(screen.getByRole("status")).toHaveFocus();
    expect(control(copy.interrupt)).toBeDisabled();
    expect(control(copy.mute)).toBeDisabled();
    fireEvent.click(control(copy.stop));
    expect(client.close).toHaveBeenCalledOnce();
    await act(() => {
      pending.resolve();
      return startup;
    });
    expect(screen.getByRole("status")).toHaveTextContent(copy.stopped);
    expect(receipt()).toHaveFocus();
    expect(receipt()).toHaveValue("");
    expect(control(copy.start)).toBeDisabled();
  });

  it("renders final text once, operates accessible controls, and handles a terminal server event", async () => {
    renderConversation();
    const client = await start();
    await screen.findByText(copy.live);
    expect(control(copy.mute)).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(control(copy.mute));
    expect(control(copy.mute)).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(control(copy.mute));
    expect(client.mute.mock.calls).toEqual([[true], [false]]);
    fireEvent.click(control(copy.interrupt));
    expect(client.bargeIn).toHaveBeenCalledOnce();
    const utterance = "One final line";
    const response = "The response";
    const partial = "In progress";
    const final: GPTLiveSessionEvent = { Type: "transcript_final", EventID: "utterance-1", TranscriptFinal: { Text: utterance } };
    deliver(client, { Type: "assistant_delta", EventID: "partial", AssistantDelta: { Text: partial } },
      final, final,
      { Type: "assistant_final", EventID: "response-1", AssistantFinal: { Text: response } });
    expect(screen.getAllByText(utterance)).toHaveLength(1);
    expect(screen.getByText(response)).toBeInTheDocument();
    expect(screen.queryByText(partial)).toBeNull();
    deliver(client, { Type: "closed" });
    expect(screen.getByRole("status")).toHaveTextContent(copy.stopped);
    expect(client.close).toHaveBeenCalledOnce();
    expect(screen.getByText(response)).toBeInTheDocument();
  });

  it.each([false, true])("requires fresh consent after an unconfirmed interrupt with legacy mode %s", async (legacy) => {
    legacyInterrupt = legacy;
    renderConversation();
    const old = await start();
    await screen.findByText(copy.live);
    if (legacy) {
      expect(control(copy.interrupt)).toHaveAccessibleDescription(copy.interruptEndsSession);
      fireEvent.click(control(copy.interrupt));
      expect(old.bargeIn).toHaveBeenCalledOnce();
      deliver(old, { Type: "closed", Closed: { Reason: "interrupted-context-unconfirmed" } });
    } else {
      expect(screen.queryByText(copy.interruptEndsSession)).toBeNull();
      deliver(old, { Type: "audio_response_context_unconfirmed" });
    }
    expect(screen.getByRole("status")).toHaveTextContent(copy.contextUnconfirmed);
    expect(old.close).toHaveBeenCalledOnce();
    expect(receipt()).toHaveFocus();
    expect(receipt()).toHaveValue("");
    expect(confirmation()).not.toBeChecked();
    expect(control(copy.startFresh)).toBeDisabled();
    approve("fresh-scoped-receipt");
    await clickStart(copy.startFresh);
    expect(clients).toHaveLength(2);
    expect(latestClient().start).toHaveBeenCalledWith(expect.objectContaining({ consent_receipt: "fresh-scoped-receipt" }));
    deliver(old, { Type: "closed" });
    expect(await screen.findByText(copy.live)).toBeInTheDocument();
  });

  it("shows a dismissible tool refusal and never renders supplier arguments", async () => {
    renderConversation();
    const client = await start();
    await screen.findByText(copy.live);
    const payload = "private tool arguments";
    deliver(client, { Type: "tool", EventID: "unsupported", Tool: { Name: "execute", PayloadJSON: payload } });
    expect(screen.queryByText(copy.handoffTitle)).toBeNull();
    const event: GPTLiveSessionEvent = {
      Type: "tool", EventID: "first-refusal",
      Tool: { Name: "duplex_handoff_unavailable", PayloadJSON: payload },
    };
    deliver(client, event, event);
    expect(screen.getAllByText(copy.handoffTitle)).toHaveLength(1);
    expect(screen.getByText(copy.handoffDetail)).toBeInTheDocument();
    expect(screen.queryByText(payload)).toBeNull();
    fireEvent.click(control(copy.handoffDismiss));
    deliver(client, event);
    expect(screen.queryByText(copy.handoffTitle)).toBeNull();
    deliver(client, { ...event, EventID: "new-refusal" });
    expect(screen.getByText(copy.handoffTitle)).toBeInTheDocument();
    fireEvent.click(control(copy.interrupt));
    expect(client.bargeIn).toHaveBeenCalledOnce();
    expect(screen.queryByText(copy.handoffTitle)).toBeNull();
  });

  it("requires a new approval after interruption fails and ignores events from the replaced session", async () => {
    const view = renderConversation();
    const first = await start();
    await screen.findByText(copy.live);
    first.bargeIn.mockImplementation(() => { throw new Error("Socket disappeared"); });
    fireEvent.click(control(copy.interrupt));
    expect(screen.getByRole("status")).toHaveTextContent(copy.disconnected);
    expect(first.close).toHaveBeenCalledOnce();
    expect(receipt()).toHaveValue("");
    expect(control(copy.reconnect)).toBeDisabled();

    approve();
    await clickStart(copy.reconnect);
    await screen.findByText(copy.live);
    expect(clients).toHaveLength(2);
    const second = latestClient();
    deliver(first, { Type: "closed" });
    act(() => first.options.onError?.(new Error("late old socket error")));
    expect(screen.getByRole("status")).toHaveTextContent(copy.live);
    expect(second.close).not.toHaveBeenCalled();
    view.unmount();
    expect(second.close).toHaveBeenCalledOnce();
  });

  it("clears draft approval on page hide and stops an active session when the tab is hidden", async () => {
    const hidden = vi.spyOn(document, "hidden", "get");
    try {
      renderConversation();
      await screen.findByText(copy.available);
      approve();
      fireEvent(window, new Event("pagehide"));
      expect(receipt()).toHaveValue("");
      expect(confirmation()).not.toBeChecked();
      expect(clients).toHaveLength(0);
      const client = await start();
      await screen.findByText(copy.live);
      hidden.mockReturnValue(false);
      fireEvent(document, new Event("visibilitychange"));
      expect(client.close).not.toHaveBeenCalled();
      hidden.mockReturnValue(true);
      fireEvent(document, new Event("visibilitychange"));
      expect(client.close).toHaveBeenCalledOnce();
      expect(screen.getByRole("status")).toHaveTextContent(copy.stopped);
    } finally {
      hidden.mockRestore();
    }
  });

  it.each(["live", "opening"] as const)("closes a %s session before shell navigation can load the destination", async (phase) => {
    const pending = phase === "opening" ? pendingStartup() : undefined;
    const unregister = vi.fn();
    const registerBeforePageChange = vi.fn<AppNavigationGuard["registerBeforePageChange"]>(() => unregister);
    navigationGuard = { registerBeforePageChange, shouldDelayPageChange: () => false };
    const view = renderConversation();
    const client = await start();
    await screen.findByText(phase === "live" ? copy.live : copy.connecting);
    const leave = registerBeforePageChange.mock.lastCall?.[0];
    expect(leave).toBeDefined();
    act(() => expect(leave?.()).toBe(false));
    expect(client.close).toHaveBeenCalledOnce();
    expect(screen.getByRole("status")).toHaveTextContent(copy.stopped);
    expect(receipt()).toHaveValue("");
    expect(confirmation()).not.toBeChecked();
    if (pending) await act(() => { pending.resolve(); return startup; });
    expect(screen.getByRole("status")).toHaveTextContent(copy.stopped);
    view.unmount();
    expect(unregister).toHaveBeenCalledOnce();
    expect(client.close).toHaveBeenCalledOnce();
  });

  it.each(["provider event", "startup rejection"])("clears a failed startup from the %s", async (source) => {
    const pending = pendingStartup();
    renderConversation();
    const client = await start();
    if (source === "provider event") act(() => client.options.onError?.(new Error("Fixture admission refused")));
    await act(() => {
      pending.reject(new Error("Fixture admission refused"));
      return startup.catch(() => {});
    });
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(copy.disconnected));
    expect(client.close).toHaveBeenCalledOnce();
    expect(control(copy.reconnect)).toBeDisabled();
  });
});

const local = { id: "local", kind: "local", provider: "local-duplex", model: "local-chain-v1",
  minBudgetMicros: 0, maxBudgetMicros: 0 } as const;

it("opens local speech without remote consent or spend and clears approval when switching providers", async () => {
  const remote = { ...ready, id: "paid", kind: "hosted" } as const;
  availability.mockResolvedValue({ ...ready, ...local, routes: [remote, local] });
  renderConversation();
  await screen.findByText(copy.localDestination);
  expect(screen.queryByLabelText(copy.receipt)).toBeNull();
  expect(control(copy.start)).toBeEnabled();
  const choose = screen.getByRole("combobox", { name: copy.route });
  change(choose, "paid");
  expect(control(copy.start)).toBeDisabled();
  approve();
  expect(control(copy.start)).toBeEnabled();
  fireEvent.click(confirmation());
  expect(control(copy.start)).toBeDisabled();
  fireEvent.click(confirmation());
  change(choose, "local");
  change(choose, "paid");
  expect(receipt()).toHaveValue("");
  expect(confirmation()).not.toBeChecked();
  expect(control(copy.start)).toBeDisabled();
  change(choose, "local");
  await clickStart(copy.start);
  expect(latestClient().start).toHaveBeenCalledExactlyOnceWith({
    route_id: "local", provider_id: local.provider, model: local.model, voice: "", language: "",
    remote_allowed: false, consent: false, consent_receipt: "", budget_micros: 0,
  });
  expect(screen.getByText(copy.localDestination)).toBeInTheDocument();
  expect(screen.queryByRole("checkbox")).toBeNull();
  fireEvent.click(control(copy.stop));
});

it("keeps a disconnected local call local when reconnecting", async () => {
  availability.mockResolvedValue({ ...ready, ...local, routes: [local] });
  renderConversation();
  await screen.findByText(copy.localDestination);
  await clickStart(copy.start);
  const first = latestClient();
  await screen.findByText(copy.live);
  act(() => { first.options.onError?.(new Error("socket closed")); });
  expect(first.close).toHaveBeenCalledOnce();
  expect(screen.getByRole("status")).toHaveTextContent(copy.localDisconnected);
  expect(screen.queryByRole("spinbutton")).toBeNull();
  expect(screen.queryByLabelText(copy.receipt)).toBeNull();
  await clickStart(copy.reconnect);
  const next = latestClient();
  expect(next).not.toBe(first);
  expect(next.start).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
    route_id: local.id, provider_id: local.provider, model: local.model,
    budget_micros: 0, remote_allowed: false, consent: false, consent_receipt: "",
  }));
  await screen.findByText(copy.live);
  fireEvent.click(control(copy.stop));
});
