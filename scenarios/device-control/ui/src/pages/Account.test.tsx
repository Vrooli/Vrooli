import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { applyAccountChange, inThisTab, type Permission, type StudioAccount } from "../api/studioAccount";
import { operatorScope, setOperatorScope } from "../app/operator";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";
import { renderWithProviders } from "../test-utils";
import Account from "./Account";

function bodyOf(init: RequestInit): unknown {
  if (typeof init.body !== "string") throw new Error("A JSON body is required");
  return JSON.parse(init.body) as unknown;
}

const label = strings.account;
const scope = "studio-fixture";
const identity = "operator@example.test";
const receipt = "test-grant-proof";
const requestID = "test-email-challenge";
const path = "/api/v1/studio/account";
const consent = "/api/v1/ai/privacy-consent";
const code = "012345";
const expiry = () => new Date(Date.now() + 60_000).toISOString();
function connected(): StudioAccount {
  return {
    status: "connected",
    identity,
    session_configured: true,
    sign_in_available: true,
    credit_access: true,
    own_key_configured: false,
    consent_available: true,
    grants: [],
  };
}

function setup(
  account: StudioAccount,
  respond: (url: string, init: RequestInit) => Response | Promise<Response>,
) {
  const effects: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string, init: RequestInit) => {
      const route = new URL(url, window.location.origin).pathname;
      expect(init.credentials).toBe("same-origin");
      expect(init.cache).toBe("no-store");
      expect(init.redirect).toBe("error");
      expect(new Headers(init.headers).get("X-Surface-Client")).toBe("studio");
      if (route === path && !init.method) return Promise.resolve(Response.json(account));
      effects.push(String(init.method) + " " + route);
      return Promise.resolve(respond(route, init));
    }),
  );
  return effects;
}

const button = (name: string) => screen.findByRole("button", { name });
const creditReview = () => button(i18n.t(label.reviewSource, { source: i18n.t(label.credits) }));
const activeGrant = (): Permission => ({ source: "vrooli-credits", id: "grant-one", expires_at: expiry() });

function verifyPrivate(view: ReturnType<typeof renderWithProviders>) {
  const state = JSON.stringify([
    view.queryClient
      .getQueryCache()
      .getAll()
      .map((q) => q.state),
    view.queryClient
      .getMutationCache()
      .getAll()
      .map((m) => m.state),
    document.documentElement.outerHTML,
    sessionStorage,
    localStorage,
    location.href,
  ]);
  for (const secret of [receipt, requestID, code]) expect(state).not.toContain(secret);
}

let close: (() => void) | undefined;
function renderAccount() {
  const view = renderWithProviders(<Account />);
  close = view.unmount;
  return view;
}

describe("Studio account and online-model permission", () => {
  beforeEach(async () => {
    await setLocale("en");
    setOperatorScope(scope);
  });
  afterEach(() => {
    close?.();
    close = undefined;
    cleanup();
    setOperatorScope(null);
    vi.unstubAllGlobals();
  });

  it("leaves local work free, requires review and issues only the selected one-day permission", async () => {
    const account = connected();
    const grant = activeGrant();
    const effects = setup(account, (route, init) => {
      if (route === consent) {
        expect(bodyOf(init)).toEqual({ source: "vrooli-credits", lifetime_days: 1 });
        account.grants = [grant];
        return Response.json({ grant, receipt });
      }
      expect(route).toBe(consent + "/" + grant.id);
      account.grants = [];
      return new Response(null, { status: 204 });
    });
    const user = userEvent.setup();
    const view = renderAccount();
    expect(screen.getByText(i18n.t(label.local))).toBeVisible();
    await user.click(await creditReview());
    expect(screen.queryByText(i18n.t(label.balance))).not.toBeInTheDocument();
    const allow = await button(i18n.t(label.grant));
    expect(allow).toBeDisabled();
    expect(within(screen.getByRole("dialog")).getByText(i18n.t(label.disclosure))).toBeVisible();
    await user.click(screen.getByRole("checkbox"));
    expect(effects).toEqual([]);
    await user.click(allow);
    await screen.findByText(i18n.t(label.granted));
    expect(effects).toEqual(["POST " + consent]);
    expect(inThisTab(grant)).toBe(true);
    verifyPrivate(view);
    await user.click(await button(i18n.t(label.revoke)));
    const modal = within(screen.getByRole("dialog"));
    expect(effects).toHaveLength(1);
    await user.click(modal.getByRole("button", { name: i18n.t(label.revoke) }));
    await screen.findByText(i18n.t(label.revoked));
    expect(effects).toEqual(["POST " + consent, "DELETE " + consent + "/" + grant.id]);
    expect(inThisTab(grant)).toBe(false);
    verifyPrivate(view);
  });

  it("rechecks account ownership before approving and never transfers decisions between accounts", async () => {
    const account = connected();
    const effects = setup(account, () => new Response(null, { status: 400 }));
    const user = userEvent.setup();
    renderAccount();
    await user.click(await creditReview());
    await user.click(screen.getByRole("checkbox"));
    account.identity = "other@example.test";
    await user.click(await button(i18n.t(label.grant)));
    await screen.findByText(i18n.t(label.unconfirmed));
    expect(effects).toEqual([]);
  });

  it("drops proof if page ownership changes before issuance finishes", async () => {
    const grant = activeGrant();
    let finish!: (value: Response) => void;
    const response = new Promise<Response>((done) => {
      finish = done;
    });
    const effects = setup(connected(), () => response);
    const action = applyAccountChange({ kind: "grant", source: "vrooli-credits" }, scope, identity);
    await waitFor(() => expect(effects).toHaveLength(1));
    window.dispatchEvent(new Event("pagehide"));
    finish(Response.json({ grant, receipt }));
    await expect(action).rejects.toThrow();
    expect(inThisTab(grant)).toBe(false);
  });

  it("keeps an invalid verification code separate from permission to control the current device", async () => {
    const account = connected();
    account.status = "signed_out";
    account.session_configured = false;
    const effects = setup(account, (route, init) => {
      if (route === path + "/sign-in") return Response.json({ request_id: requestID, expires_at: expiry() });
      const body = bodyOf(init) as { code: string };
      if (body.code !== code)
        return Response.json({ reason: "code_invalid", error: receipt }, { status: 401 });
      expect(body).toEqual({ email: identity, request_id: requestID, code });
      account.status = "connected";
      account.session_configured = true;
      return Response.json({ configured: true });
    });
    const user = userEvent.setup();
    const view = renderAccount();
    await user.click(await button(i18n.t(label.signIn)));
    await user.type(screen.getByLabelText(i18n.t(label.email)), identity);
    expect(effects).toHaveLength(0);
    await user.click(await button(i18n.t(label.send)));
    const input = await screen.findByLabelText(i18n.t(label.code));
    await user.type(input, "654321");
    await user.click(await button(i18n.t(label.verify)));
    await screen.findByText(i18n.t(label.codeFailed));
    expect(input).toHaveValue("");
    expect(operatorScope()).toBe(scope);
    verifyPrivate(view);
    await user.type(input, code);
    await user.click(await button(i18n.t(label.verify)));
    await screen.findByText(i18n.t(label.signedIn));
    expect(effects).toEqual([
      "POST " + path + "/sign-in",
      "POST " + path + "/confirm",
      "POST " + path + "/confirm",
    ]);
    verifyPrivate(view);
  });

  it("checks shared session state after an uncertain confirmation instead of resending a code", async () => {
    const account = { ...connected(), status: "signed_out" as const, session_configured: false };
    const effects = setup(account, (route) =>
      route.endsWith("/sign-in")
        ? Response.json({ request_id: requestID, expires_at: expiry() })
        : Response.json({ reason: "storage_unavailable" }, { status: 503 }),
    );
    const user = userEvent.setup();
    renderAccount();
    await user.click(await button(i18n.t(label.signIn)));
    await user.type(screen.getByLabelText(i18n.t(label.email)), identity);
    await user.click(await button(i18n.t(label.send)));
    await user.type(await screen.findByLabelText(i18n.t(label.code)), code);
    await user.click(await button(i18n.t(label.verify)));
    await screen.findByText(i18n.t(label.verifyFailed));
    expect(screen.queryByLabelText(i18n.t(label.code))).not.toBeInTheDocument();
    await user.click(await button(i18n.t(label.reload)));
    expect(effects).toEqual(["POST " + path + "/sign-in", "POST " + path + "/confirm"]);
  });

  it("distinguishes a permission outage from an empty permission list", async () => {
    const account = connected();
    account.consent_available = false;
    const effects = setup(account, () => new Response(null, { status: 503 }));
    renderAccount();
    expect(await screen.findByText(i18n.t(label.noConsent))).toBeVisible();
    expect(screen.queryByText(i18n.t(label.none))).not.toBeInTheDocument();
    expect(effects).toEqual([]);
  });

  it("presents zero credits honestly and requires confirmation before a shared sign-out", async () => {
    const account = connected();
    account.credits_remaining = 0;
    const effects = setup(account, () => {
      account.status = "signed_out";
      account.session_configured = false;
      return new Response(null, { status: 204 });
    });
    const user = userEvent.setup();
    renderAccount();
    const count = await screen.findByText(i18n.t(label.balance));
    expect(count.nextElementSibling).toHaveTextContent("0");
    await user.click(await button(i18n.t(label.disconnect)));
    const modal = within(screen.getByRole("dialog"));
    expect(modal.getByText(i18n.t(label.disconnectHint))).toBeVisible();
    await user.click(modal.getByRole("button", { name: i18n.t(strings.common.cancel) }));
    expect(effects).toEqual([]);
    await user.click(await button(i18n.t(label.disconnect)));
    await user.click(
      within(screen.getByRole("dialog")).getByRole("button", { name: i18n.t(label.disconnect) }),
    );
    await screen.findByText(i18n.t(label.removed));
    expect(effects).toEqual(["DELETE /api/v1/auth/subscription/session"]);
  });
});
