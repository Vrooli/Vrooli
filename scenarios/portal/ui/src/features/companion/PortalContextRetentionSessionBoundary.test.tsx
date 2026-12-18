import { create } from "@bufbuild/protobuf";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { contextCaptureClient } from "../../api/contextcapture";
import { operatorClient } from "../../api/desktop";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import { ChatAccountProvider, useActiveChatAccount, useChatAccess } from "../chat/ChatAccount";
import { ChatBoundContextRetention } from "./ChatBoundContextRetention";
import { ContextRetentionActions, useContextRetention } from "./ContextRetention";
import { contextRetentionKey } from "./contextRetentionStore";
import { PortalAccountControl, PortalAccountSessionProvider } from "../surfaces/PortalAccount";
import { DocumentSchema, ImportState, ReconcileImportResponseSchema } from "@vrooli/proto-types/portal/v1/contextcapture/contextcapture_pb";
import type { ContextDraft } from "./CompanionPresentation";

const desktop = { id: "desktop-actor", realm: "desktop-realm", token: "desktop-token-fixture", expires: Date.now() + 60_000 };
const portalAccount = { id: "portal-session-actor", realm: "portal-session-realm", email: "session-fixture@example.test" };
const contextId = "59a6140b-a9cd-43d5-992b-2506b0177424";
const bounds = { x: 0, y: 0, width: 1, height: 1 };
const draft: ContextDraft = {
  image: {
    contextId,
    expiresAt: Date.now() + 20_000,
    mimeType: "image/png",
    dataUrl: "data:image/png;base64,aW1hZ2U=",
    sourceBounds: bounds,
    source: {
      surface: { ownerScenario: "device-control", surfaceId: "desktop", target: { ownerScenario: "vrooli-bridge", resourceId: "host", hostNodeId: "host" } },
      captureId: contextId,
      capturedAt: new Date(Date.now() - 1_000).toISOString(),
      displayId: "display-fixture",
      geometryRevision: "geometry-fixture",
      bounds,
    },
  },
  region: bounds,
  strokes: [],
};

function Probe() {
  const access = useChatAccess();
  const account = useActiveChatAccount();
  const retention = useContextRetention();
  return <>
    <output data-testid="chat-actor">{access?.actor ?? "missing"}</output>
    <output data-testid="context-actor">{account ? JSON.stringify([account.realm, account.id]) : "none"}</output>
    <output data-testid="attached-context">{retention?.state?.attachedDocumentId ?? "none"}</output>
    <button data-testid="imperative-recover" onClick={() => void retention?.recover?.()}>recover</button>
    <button data-testid="imperative-attach" onClick={() => retention?.attach?.()}>attach</button>
    <button data-testid="imperative-delete" onClick={() => void retention?.remove?.()}>delete</button>
    <ContextRetentionActions draft={draft} />
  </>;
}

function Harness() {
  return <PortalAccountSessionProvider>
    <ChatAccountProvider account={desktop}>
      <PortalAccountControl />
      <ChatBoundContextRetention><Probe /></ChatBoundContextRetention>
    </ChatAccountProvider>
  </PortalAccountSessionProvider>;
}

function installLock() {
  const original = Object.getOwnPropertyDescriptor(navigator, "locks");
  Object.defineProperty(navigator, "locks", { configurable: true, value: { request: (_name: string, _options: unknown, run: (lock: object) => Promise<void>) => run({}) } });
  return () => original ? Object.defineProperty(navigator, "locks", original) : Reflect.deleteProperty(navigator, "locks");
}

beforeEach(() => { localStorage.removeItem(contextRetentionKey); });
afterEach(() => { vi.restoreAllMocks(); localStorage.removeItem(contextRetentionKey); });

describe("Portal session account transition for chat context", () => {
  it("switches retention from Desktop fallback to Portal and back through the real session provider", async () => {
    const restoreLock = installLock();
    const expires = Math.floor(Date.now() / 1000) + 3600;
    vi.spyOn(operatorClient, "login").mockResolvedValue({
      account: portalAccount,
      tokens: { accessToken: "portal-session-token-fixture", refreshToken: "portal-refresh-fixture", accessTokenExpiresAt: { seconds: BigInt(expires) } },
    } as never);
    vi.spyOn(operatorClient, "logout").mockResolvedValue({} as never);
    try {
      renderWithProviders(<Harness />);
      expect(screen.getByTestId("chat-actor")).toHaveTextContent(JSON.stringify([desktop.realm, desktop.id]));
      expect(screen.getByTestId("context-actor")).toHaveTextContent(JSON.stringify([desktop.realm, desktop.id]));

      fireEvent.click(screen.getByTestId("portal-account-control"));
      fireEvent.change(screen.getByTestId("portal-account-email"), { target: { value: portalAccount.email } });
      fireEvent.change(screen.getByTestId("portal-account-password"), { target: { value: "mocked-session-password" } });
      fireEvent.click(screen.getByTestId("portal-account-submit"));
      await waitFor(() => expect(screen.getByTestId("chat-actor")).toHaveTextContent(JSON.stringify([portalAccount.realm, portalAccount.id])));
      expect(screen.getByTestId("context-actor")).toHaveTextContent(JSON.stringify([portalAccount.realm, portalAccount.id]));

      const imported = vi.spyOn(contextCaptureClient, "import").mockRejectedValueOnce(new Error("lost reply"));
      const remove = vi.spyOn(contextCaptureClient, "delete").mockResolvedValue({} as never);
      fireEvent.click(screen.getByRole("button", { name: strings.companion.retainContext }));
      await waitFor(() => expect(JSON.parse(localStorage.getItem(contextRetentionKey) ?? "{}").actor).toEqual({ id: portalAccount.id, realm: portalAccount.realm }));
      expect(localStorage.getItem(contextRetentionKey)).not.toContain("portal-session-token-fixture");
      const request = imported.mock.calls[0]?.[0];
      if (!request) throw new Error("expected Portal-owned context import request");
      expect(imported.mock.calls[0]?.[1]?.headers).toEqual({ Authorization: "Bearer portal-session-token-fixture" });

      const nowSeconds = BigInt(Math.floor(Date.now() / 1000));
      const document = create(DocumentSchema, {
        id: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
        requestId: request.requestId,
        source: request.source,
        region: request.region,
        strokes: request.strokes,
        originalSha256: "b".repeat(64),
        createdAt: { seconds: nowSeconds },
        expiresAt: { seconds: nowSeconds + 3600n },
      });
      const reconcile = vi.spyOn(contextCaptureClient, "reconcileImport").mockResolvedValue(create(ReconcileImportResponseSchema, {
        requestId: request.requestId,
        state: ImportState.READY,
        document,
      }));
      fireEvent.click(await screen.findByRole("button", { name: strings.companion.recoverContext }));
      await screen.findByText(strings.companion.contextRetained);
      expect(reconcile.mock.calls[0]?.[1]?.headers).toEqual({ Authorization: "Bearer portal-session-token-fixture" });
      fireEvent.click(screen.getByRole("button", { name: strings.companion.attachContext }));
      await waitFor(() => expect(screen.getByTestId("attached-context")).toHaveTextContent(document.id));

      fireEvent.click(screen.getByTestId("portal-account-control"));
      fireEvent.click(await screen.findByTestId("portal-account-sign-out"));
      await waitFor(() => expect(screen.getByTestId("chat-actor")).toHaveTextContent(JSON.stringify([desktop.realm, desktop.id])));
      expect(screen.getByTestId("context-actor")).toHaveTextContent(JSON.stringify([desktop.realm, desktop.id]));
      expect(screen.getByTestId("attached-context")).toHaveTextContent("none");
      expect(screen.getByRole("button", { name: strings.companion.recoverContext })).toBeDisabled();
      expect(localStorage.getItem(contextRetentionKey)).toContain(JSON.stringify({ id: portalAccount.id, realm: portalAccount.realm }));
      expect(localStorage.getItem(contextRetentionKey)).not.toContain(desktop.id);
      expect(reconcile).toHaveBeenCalledOnce();
      fireEvent.click(screen.getByTestId("imperative-recover"));
      fireEvent.click(screen.getByTestId("imperative-attach"));
      fireEvent.click(screen.getByTestId("imperative-delete"));
      await act(async () => { await Promise.resolve(); });
      expect(reconcile).toHaveBeenCalledOnce();
      expect(remove).not.toHaveBeenCalled();
      expect(operatorClient.logout).toHaveBeenCalledOnce();
    } finally { restoreLock(); }
  });
});
