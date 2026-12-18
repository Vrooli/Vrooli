import { webcrypto } from "node:crypto";
import { fireEvent, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  AI_PRIVACY_CONSENT_SESSION_KEY,
  AI_PRIVACY_CONSENT_SOURCE_SESSION_KEY,
  generateAICommand,
} from "../api/ai";
import { API_BASE } from "../api/client";
import AiInput from "../components/AiInput";
import { strings } from "../consts/strings";
import { renderWithProviders as render } from "../test-utils";

const { getAccessToken, workspace } = vi.hoisted(() => ({
  getAccessToken: vi.fn(),
  workspace: { aiModalOpen: true, setAiModalOpen: vi.fn(), activePane: "fixture" },
}));
vi.mock("../lib/auth", () => ({ getAccessToken }));
vi.mock("../stores/useWorkspaceStore", () => ({
  useWorkspaceStore: (select: (state: typeof workspace) => unknown) => select(workspace),
}));

const paidConsent = "owner-consent-fixture";
const prompt = "List files in the current folder";

function sessionToken(session: string, actor = "buyer", rotation = 1): string {
  const payload = Buffer.from(JSON.stringify({ iss: "lpbs-fixture", sub: actor, sid: session, rotation })).toString("base64url");
  return `header.${payload}.signature`;
}

function restFailure(status: number, code: string, message: string, upgradePath = "", operationID?: string | null): Response {
  return Response.json({
    code, message, category: code === "credits_required" ? "resource_limit" : code === "outcome_uncertain" || status >= 500 ? "dependency" : "validation",
    recovery: "Reuse the same operation ID and exact request only to reconcile uncertainty. The original output may not be recoverable; check usage before starting a new request.", retry: status === 409 || status >= 500,
    details: { ...(upgradePath ? { upgrade_path: upgradePath } : {}), ...(operationID ? { operation_id: operationID } : {}) },
  }, { status });
}

// Failure telemetry must never consume a queued command response.
function stubCommandTransport(send: typeof fetch) {
  vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(input instanceof Request ? input.url : String(input), API_BASE);
    if (url.pathname === "/api/v1/client-failures") return Promise.resolve(new Response(null, { status: 204 }));
    return send(input, init);
  });
}

function headersAt(fetchMock: ReturnType<typeof vi.fn<typeof fetch>>, index: number): Headers {
  const call = fetchMock.mock.calls[index];
  if (!call) throw new Error(`Expected fetch call ${index}`);
  const [path, request] = call;
  expect(path).toBe(new URL("/api/v1/ai/generate", API_BASE).href);
  expect(request?.method).toBe("POST");
  return new Headers(request?.headers);
}

describe("paid command generation", () => {
  beforeEach(() => {
    sessionStorage.clear();
    getAccessToken.mockReset().mockResolvedValue(sessionToken("same-login"));
    sessionStorage.setItem(AI_PRIVACY_CONSENT_SESSION_KEY, paidConsent);
    sessionStorage.setItem(AI_PRIVACY_CONSENT_SOURCE_SESSION_KEY, "vrooli-credits");
    vi.stubGlobal("crypto", webcrypto);
  });

  it("shows lost output, retries the original operation, and gives an explicit new paid request a fresh root", async () => {
    const fetchMock = vi.fn<typeof fetch>()
      .mockRejectedValueOnce(new TypeError("response lost"))
      .mockImplementationOnce(async (_path, request) => restFailure(
        409, "outcome_uncertain", "The paid command is unavailable. Its credit usage is unresolved.", "",
        new Headers(request?.headers).get("X-Idempotency-Key"),
      ))
      .mockResolvedValueOnce(restFailure(402, "credits_required", "The credit balance or spending limit blocked this command.", "/credits"));
    stubCommandTransport(fetchMock);
    render(<AiInput onExecute={vi.fn()} />);
    fireEvent.change(screen.getByTestId("ai-input-prompt"), { target: { value: prompt } });
    fireEvent.click(screen.getByRole("button", { name: strings.aiInput.generatePaidTitle }));
    expect(await screen.findByRole("alert")).toHaveTextContent("response was lost");
    const original = headersAt(fetchMock, 0);
    const root = original.get("X-Idempotency-Key");
    expect(root).toMatch(/^[0-9a-f-]{36}$/u);
    expect(screen.getByText(strings.aiInput.operationReference)).toHaveTextContent(String(root));
    getAccessToken.mockResolvedValue(sessionToken("same-login", "buyer", 2));
    fireEvent.click(screen.getByRole("button", { name: strings.aiInput.retryPaidTitle }));
    expect(await screen.findByRole("alert")).toHaveTextContent("credit usage is unresolved");
    expect(screen.getByText(strings.aiInput.operationReference)).toHaveTextContent(String(root));
    fireEvent.click(screen.getByRole("button", { name: strings.aiInput.newPaidRequest }));
    expect(await screen.findByRole("link", { name: strings.aiInput.checkCredits })).toHaveAttribute("href", "/credits");
    expect(screen.getByText(strings.aiInput.previousOperationReference)).toHaveTextContent(String(root));
    expect(screen.queryByTestId("ai-input-result")).toBeNull();
    expect(screen.queryByRole("button", { name: strings.aiInput.retryPaidTitle })).toBeNull();

    const replay = headersAt(fetchMock, 1);
    const fresh = headersAt(fetchMock, 2);
    expect(replay.get("X-Idempotency-Key")).toBe(root);
    expect(fresh.get("X-Idempotency-Key")).not.toBe(root);
    for (const headers of [original, replay, fresh]) {
      expect(headers.get("X-Vrooli-AI-Source")).toBe("vrooli-credits");
      expect(headers.get("X-Vrooli-AI-Consent-Grant")).toBe(paidConsent);
    }
    expect(original.get("Authorization")).toBe(`Bearer ${sessionToken("same-login")}`);
    expect(replay.get("Authorization")).toBe(`Bearer ${sessionToken("same-login", "buyer", 2)}`);
    expect(fresh.get("Authorization")).toBe(`Bearer ${sessionToken("same-login", "buyer", 2)}`);
    for (const [, request] of fetchMock.mock.calls) expect(JSON.parse(String(request?.body))).toEqual({ prompt, context: "" });
  });

  it("restores a lost request after modal remount and access-token refresh", async () => {
    const fetchMock = vi.fn<typeof fetch>()
      .mockRejectedValueOnce(new TypeError("response lost"))
      .mockResolvedValueOnce(restFailure(409, "outcome_uncertain", "Credit usage is unresolved."));
    stubCommandTransport(fetchMock);
    const originalDialog = render(<AiInput onExecute={vi.fn()} />);
    fireEvent.change(screen.getByTestId("ai-input-prompt"), { target: { value: prompt } });
    fireEvent.click(screen.getByRole("button", { name: strings.aiInput.generatePaidTitle }));
    await screen.findByRole("alert");
    originalDialog.unmount();

    getAccessToken.mockResolvedValue(sessionToken("same-login", "buyer", 2));
    render(<AiInput onExecute={vi.fn()} />);
    fireEvent.change(screen.getByTestId("ai-input-prompt"), { target: { value: prompt } });
    fireEvent.click(screen.getByRole("button", { name: strings.aiInput.generatePaidTitle }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Credit usage is unresolved");
    expect(headersAt(fetchMock, 1).get("X-Idempotency-Key")).toBe(headersAt(fetchMock, 0).get("X-Idempotency-Key"));
    expect(headersAt(fetchMock, 1).get("Authorization")).toBe(`Bearer ${sessionToken("same-login", "buyer", 2)}`);
  });

  it("keeps the reference visible without retrying under a replacement sign-in", async () => {
    const fetchMock = vi.fn<typeof fetch>().mockRejectedValueOnce(new TypeError("response lost"));
    stubCommandTransport(fetchMock);
    render(<AiInput onExecute={vi.fn()} />);
    fireEvent.change(screen.getByTestId("ai-input-prompt"), { target: { value: prompt } });
    fireEvent.click(screen.getByRole("button", { name: strings.aiInput.generatePaidTitle }));
    await screen.findByRole("alert");
    const root = headersAt(fetchMock, 0).get("X-Idempotency-Key");
    getAccessToken.mockResolvedValue(sessionToken("replacement-login", "other-account"));
    fireEvent.click(screen.getByRole("button", { name: strings.aiInput.retryPaidTitle }));
    expect(await screen.findByRole("alert")).toHaveTextContent("different sign-in");
    expect(screen.getByText(strings.aiInput.operationReference)).toHaveTextContent(String(root));
    expect(fetchMock).toHaveBeenCalledOnce();
  });

  it("reuses a single root across simultaneous retries for one paid input and scopes roots to input and sign-in", async () => {
    const fetchMock = vi.fn<typeof fetch>(async () => {
      throw new TypeError("response lost");
    });
    stubCommandTransport(fetchMock);
    const requests = Promise.allSettled([generateAICommand(prompt, "one"), generateAICommand(prompt, "one")]);
    await requests;
    const calls = fetchMock.mock.calls.length;
    expect(calls).toBeGreaterThanOrEqual(1);
    expect(calls).toBeLessThanOrEqual(2);
    const root = headersAt(fetchMock, 0).get("X-Idempotency-Key");
    for (let i = 1; i < calls; i++) expect(headersAt(fetchMock, i).get("X-Idempotency-Key")).toBe(root);
    await expect(generateAICommand(prompt, "two")).rejects.toMatchObject({ code: "outcome_uncertain" });
    expect(headersAt(fetchMock, calls).get("X-Idempotency-Key")).not.toBe(root);
    getAccessToken.mockResolvedValue(sessionToken("different-login", "someone-else"));
    await expect(generateAICommand(prompt, "one")).rejects.toMatchObject({ code: "outcome_uncertain" });
    expect(headersAt(fetchMock, calls + 1).get("X-Idempotency-Key")).not.toBe(root);
  });

  it("keeps signed-out generation on the ordinary configured source path", async () => {
    sessionStorage.clear();
    getAccessToken.mockResolvedValue(null);
    const fetchMock = vi.fn<typeof fetch>(async () => Response.json({ command: "ls", provider: "ollama" }));
    stubCommandTransport(fetchMock);
    await expect(generateAICommand(prompt)).resolves.toEqual({ command: "ls", provider: "ollama" });
    expect(headersAt(fetchMock, 0).has("X-Vrooli-AI-Source")).toBe(false);
  });

  it("keeps the original route for a pending paid request when the tab's consent source changes", async () => {
    const fetchMock = vi.fn<typeof fetch>()
      .mockRejectedValueOnce(new TypeError("response lost"))
      .mockResolvedValueOnce(restFailure(503, "ai_provider_unavailable", "AI provider unavailable"));
    stubCommandTransport(fetchMock);
    await expect(generateAICommand(prompt)).rejects.toMatchObject({ code: "outcome_uncertain" });
    sessionStorage.setItem(AI_PRIVACY_CONSENT_SOURCE_SESSION_KEY, "own-key");
    sessionStorage.setItem(AI_PRIVACY_CONSENT_SESSION_KEY, "own-key-consent");
    await expect(generateAICommand(prompt)).rejects.toMatchObject({ code: "ai_provider_unavailable" });
    const retry = headersAt(fetchMock, 1);
    expect(retry.get("X-Idempotency-Key")).toBe(headersAt(fetchMock, 0).get("X-Idempotency-Key"));
    expect(retry.get("X-Vrooli-AI-Source")).toBe("vrooli-credits");
    expect(retry.get("X-Vrooli-AI-Consent-Source")).toBe("own-key");
  });
});
