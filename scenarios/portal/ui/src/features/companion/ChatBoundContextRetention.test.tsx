import { create } from "@bufbuild/protobuf";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ContextRetentionActions } from "./ContextRetention";
import { useContextRetention } from "./ContextRetention";
import { ChatBoundContextRetention } from "./ChatBoundContextRetention";
import { ChatAccountProvider, useActiveChatAccount, useChatAccess } from "../chat/ChatAccount";
import { renderWithProviders } from "../../test-utils";
import { strings } from "../../consts/strings";
import { contextCaptureClient } from "../../api/contextcapture";
import { DocumentSchema, ImportState, ReconcileImportResponseSchema } from "@vrooli/proto-types/portal/v1/contextcapture/contextcapture_pb";
import { contextRetentionKey } from "./contextRetentionStore";
import type { ContextDraft } from "./CompanionPresentation";

const session = vi.hoisted(() => ({ portalAccount: undefined as { id: string; realm: string; token: string; expires: number } | undefined }));
vi.mock("../surfaces/PortalAccount", () => ({
  usePortalAccountSessionOptional: () => session.portalAccount ? { account: session.portalAccount } : null,
}));

const portal = { id: "portal-actor", realm: "portal-realm", token: "portal-token-fixture", expires: Date.now() + 60_000 };
const desktop = { id: "desktop-actor", realm: "desktop-realm", token: "desktop-token-fixture", expires: Date.now() + 60_000 };
let latestRetention: ReturnType<typeof useContextRetention>;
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

function RetentionProbe() {
  const access = useChatAccess();
  const account = useActiveChatAccount();
  const state = useContextRetention();
  latestRetention = state;
  return <>
    <output data-testid="chat-actor">{access?.actor ?? "missing"}</output>
    <output data-testid="context-actor">{account ? JSON.stringify([account.realm, account.id]) : "none"}</output>
    <output data-testid="attached-context">{state?.state?.attachedDocumentId ?? "none"}</output>
    <ContextRetentionActions draft={draft} />
  </>;
}

function Harness({ desktopAccount }: { desktopAccount?: typeof desktop }) {
  return <ChatAccountProvider account={desktopAccount}>
    <ChatBoundContextRetention><RetentionProbe /></ChatBoundContextRetention>
  </ChatAccountProvider>;
}

function installLock() {
  const original = Object.getOwnPropertyDescriptor(navigator, "locks");
  Object.defineProperty(navigator, "locks", { configurable: true, value: { request: (_name: string, _options: unknown, run: (lock: object) => Promise<void>) => run({}) } });
  return () => original ? Object.defineProperty(navigator, "locks", original) : Reflect.deleteProperty(navigator, "locks");
}

async function retainAndAttach(account: typeof portal | typeof desktop) {
  const imported = vi.spyOn(contextCaptureClient, "import").mockRejectedValueOnce(new Error("lost reply"));
  fireEvent.click(screen.getByRole("button", { name: strings.companion.retainContext }));
  await waitFor(() => expect(JSON.parse(localStorage.getItem(contextRetentionKey) ?? "{}").actor).toEqual({ id: account.id, realm: account.realm }));
  expect(localStorage.getItem(contextRetentionKey)).not.toContain(account.token);
  expect(imported).toHaveBeenCalledOnce();
  expect(imported.mock.calls[0]?.[1]?.headers).toEqual({ Authorization: `Bearer ${account.token}` });
  const request = imported.mock.calls[0]?.[0];
  if (!request) throw new Error("expected context import request");
  const nowSeconds = BigInt(Math.floor(Date.now() / 1000));
  const document = create(DocumentSchema, {
    id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
    requestId: request.requestId,
    source: request.source,
    region: request.region,
    strokes: request.strokes,
    originalSha256: "a".repeat(64),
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
  expect(reconcile).toHaveBeenCalledWith({ requestId: request.requestId }, expect.objectContaining({ headers: { Authorization: `Bearer ${account.token}` } }));
  fireEvent.click(screen.getByRole("button", { name: strings.companion.attachContext }));
  await waitFor(() => expect(screen.getByTestId("attached-context")).toHaveTextContent(document.id));
  return { document, request, imported, reconcile };
}

beforeEach(() => {
  session.portalAccount = undefined;
  localStorage.removeItem(contextRetentionKey);
});
afterEach(() => {
  vi.restoreAllMocks();
  localStorage.removeItem(contextRetentionKey);
});

describe("ChatBoundContextRetention", () => {
  it("uses the Portal account for retain, recovery and attachment when no Desktop account exists", async () => {
    const restoreLock = installLock();
    session.portalAccount = portal;
    try {
      renderWithProviders(<Harness />);
      await screen.findByRole("button", { name: strings.companion.retainContext });
      expect(screen.getByTestId("chat-actor")).toHaveTextContent(JSON.stringify([portal.realm, portal.id]));
      expect(screen.getByTestId("context-actor")).toHaveTextContent(JSON.stringify([portal.realm, portal.id]));
      const { imported, reconcile } = await retainAndAttach(portal);
      expect(imported).toHaveBeenCalledOnce();
      expect(reconcile).toHaveBeenCalledOnce();
    } finally { restoreLock(); }
  });

  it("uses the Desktop account for legacy chat and context when no Portal account exists", async () => {
    const restoreLock = installLock();
    try {
      renderWithProviders(<Harness desktopAccount={desktop} />);
      await screen.findByRole("button", { name: strings.companion.retainContext });
      expect(screen.getByTestId("chat-actor")).toHaveTextContent(JSON.stringify([desktop.realm, desktop.id]));
      expect(screen.getByTestId("context-actor")).toHaveTextContent(JSON.stringify([desktop.realm, desktop.id]));
      const { imported, reconcile } = await retainAndAttach(desktop);
      expect(imported.mock.calls[0]?.[1]?.headers).toEqual({ Authorization: `Bearer ${desktop.token}` });
      expect(reconcile.mock.calls[0]?.[1]?.headers).toEqual({ Authorization: `Bearer ${desktop.token}` });
    } finally { restoreLock(); }
  });

  it("keeps the Portal actor authoritative over a mismatched Desktop account and prevents cross-actor recovery", async () => {
    const restoreLock = installLock();
    session.portalAccount = portal;
    try {
      const view = renderWithProviders(<Harness desktopAccount={desktop} />);
      await screen.findByRole("button", { name: strings.companion.retainContext });
      expect(screen.getByTestId("chat-actor")).toHaveTextContent(JSON.stringify([portal.realm, portal.id]));
      expect(screen.getByTestId("context-actor")).toHaveTextContent(JSON.stringify([portal.realm, portal.id]));
      const { imported, reconcile, document } = await retainAndAttach(portal);
      expect(imported.mock.calls[0]?.[1]?.headers).toEqual({ Authorization: `Bearer ${portal.token}` });
      expect(reconcile.mock.calls[0]?.[1]?.headers).toEqual({ Authorization: `Bearer ${portal.token}` });

      session.portalAccount = undefined;
      view.rerender(<Harness desktopAccount={desktop} />);
      await waitFor(() => expect(screen.getByTestId("chat-actor")).toHaveTextContent(JSON.stringify([desktop.realm, desktop.id])));
      expect(screen.getByTestId("context-actor")).toHaveTextContent(JSON.stringify([desktop.realm, desktop.id]));
      expect(screen.getByTestId("attached-context")).toHaveTextContent("none");
      expect(screen.getByRole("button", { name: strings.companion.recoverContext })).toBeDisabled();
      expect(localStorage.getItem(contextRetentionKey)).toContain(JSON.stringify({ id: portal.id, realm: portal.realm }));
      expect(localStorage.getItem(contextRetentionKey)).not.toContain(desktop.id);
      expect(reconcile).toHaveBeenCalledTimes(1);
      expect(document.id).toBe("aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa");
    } finally { restoreLock(); }
  });

  it("rebinds imperative retention actions before a switched actor can use prior credentials", async () => {
    const restoreLock = installLock();
    session.portalAccount = portal;
    const requestId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
    localStorage.setItem(contextRetentionKey, JSON.stringify({ version: 1, actor: { id: portal.id, realm: portal.realm }, requestId }));
    const now = BigInt(Math.floor(Date.now() / 1000));
    const document = create(DocumentSchema, {
      id: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
      requestId,
      originalSha256: "b".repeat(64),
      createdAt: { seconds: now },
      expiresAt: { seconds: now + 3600n },
    });
    const reconcile = vi.spyOn(contextCaptureClient, "reconcileImport").mockResolvedValue(create(ReconcileImportResponseSchema, {
      requestId,
      state: ImportState.READY,
      document,
    }));
    const remove = vi.spyOn(contextCaptureClient, "delete").mockResolvedValue({} as never);
    try {
      const view = renderWithProviders(<Harness desktopAccount={desktop} />);
      await act(async () => { await latestRetention?.recover?.(); });
      expect(reconcile).toHaveBeenCalledOnce();
      expect(reconcile.mock.calls[0]?.[1]?.headers).toEqual({ Authorization: `Bearer ${portal.token}` });

      session.portalAccount = undefined;
      view.rerender(<Harness desktopAccount={desktop} />);
      expect(screen.getByTestId("context-actor")).toHaveTextContent(JSON.stringify([desktop.realm, desktop.id]));
      await act(async () => {
        await latestRetention?.recover?.();
        latestRetention?.attach?.();
        await latestRetention?.remove?.();
      });
      expect(reconcile).toHaveBeenCalledOnce();
      expect(remove).not.toHaveBeenCalled();
      expect(screen.getByTestId("attached-context")).toHaveTextContent("none");
    } finally { restoreLock(); }
  });
});
