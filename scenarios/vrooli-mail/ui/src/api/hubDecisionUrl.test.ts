import { renderHook, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { decisionUrl, useHubDecisionUrl } from "./hubDecisionUrl";

afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); window.history.replaceState({}, "", "/"); });
it("keeps discovered base paths and encodes the decision ID", () => {
  expect(decisionUrl("https://hub.example.test/service/", "ask/id")).toBe("https://hub.example.test/service/asks/ask%2Fid");
  expect(decisionUrl("javascript:alert(1)", "ask")).toBeUndefined();
  expect(decisionUrl("https://user:pass@hub.example.test/", "ask")).toBeUndefined();
  expect(decisionUrl("https://hub.example.test/?redirect=elsewhere", "ask")).toBeUndefined();
});
it("discovers Hub and resolves only the requested decision", async () => {
  window.history.replaceState({}, "", "/apps/mail/proxy/drafts");
  const fetchMock = vi.fn().mockResolvedValue({ ok: true, json: () => Promise.resolve({ url: "https://hub.example.test/base" }) });
  vi.stubGlobal("fetch", fetchMock);
  const { result } = renderHook(() => useHubDecisionUrl("ask-1"));
  await waitFor(() => expect(result.current.status).toBe("ready"));
  expect(result.current.url).toBe("https://hub.example.test/base/asks/ask-1");
  expect(new URL(String(fetchMock.mock.calls[0]?.[0])).pathname).toBe("/apps/mail/proxy/embedded/notification-hub/external-url");
});
it("reports discovery failure without inventing a link", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: false }));
  const { result } = renderHook(() => useHubDecisionUrl("ask-2"));
  await waitFor(() => expect(result.current.status).toBe("error"));
  expect(result.current.url).toBeUndefined();
});
