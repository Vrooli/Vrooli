import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { applyAccountChange, type Permission, type StudioAccount } from "../api/studioAccount";
import { operatorScope, setOperatorScope } from "../app/operator";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";
import { renderWithProviders } from "../test-utils";
import Analysis from "./Analysis";

const words = strings.analysis;
const scope = "studio-fixture";
const proof = "test-permission-proof";
const path = "/api/v1/studio/analysis";
const evidence = { execution_id: "fixture-report", issue: "missing_element", locale: "en" } as const;
const facts = {
  action: "click",
  issue: evidence.issue,
  locale: evidence.locale,
  step: 2,
  steps: 3,
  elapsed_ms: 500,
};
const local = { source: "local", max_cost_micros: 0 };
const online = { source: "vrooli-credits", max_cost_micros: 5000 };
const finding = {
  hypothesis: "Wait for the results.",
  checks: ["Check the selector."],
  operation_id: "test-operation",
};
type Action = (typeof words)["hide" | "preview" | "localRun" | "remoteRun"];
const button = (label: Action) => screen.findByRole("button", { name: i18n.t(label) });
const remote = () => screen.findByRole("radio", { name: new RegExp(i18n.t(strings.account.credits)) });
let close: (() => void) | undefined;

function fixture(
  options: { sources?: (typeof local)[]; response?: () => Response; previewStatus?: number } = {},
) {
  const calls: { route: string; headers: Headers; body: unknown }[] = [];
  const permission: Permission = {
    id: "grant-one",
    source: "vrooli-credits",
    expires_at: new Date(Date.now() + 60_000).toISOString(),
  };
  const account: StudioAccount = {
    status: "connected",
    identity: "operator@example.test",
    session_configured: true,
    sign_in_available: true,
    credit_access: true,
    own_key_configured: false,
    consent_available: true,
    grants: [],
  };
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string, init: RequestInit) => {
      const route = new URL(url, location.origin).pathname;
      const headers = new Headers(init.headers);
      const body: unknown = typeof init.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ route, headers, body });
      if (route === "/api/v1/studio/account") return Promise.resolve(Response.json(account));
      if (route === "/api/v1/ai/privacy-consent") {
        account.grants = [permission];
        return Promise.resolve(Response.json({ grant: permission, receipt: proof }));
      }
      if (route === path + "/preview")
        return Promise.resolve(
          Response.json(
            {
              facts,
              fingerprint: "reviewed",
              output_tokens: 128,
              sources: options.sources ?? [local, online],
            },
            { status: options.previewStatus ?? 200 },
          ),
        );
      if (route === path)
        return Promise.resolve(options.response?.() ?? Response.json({ ...finding, source: "local" }));
      throw new Error("Unexpected request");
    }),
  );
  const render = () => {
    const view = renderWithProviders(<Analysis executionId={evidence.execution_id} issue={evidence.issue} />);
    close = view.unmount;
    return view;
  };
  const grant = () =>
    applyAccountChange({ kind: "grant", source: "vrooli-credits" }, scope, account.identity);
  return {
    render,
    grant,
    calls,
    posts: () => calls.filter((item) => item.route === path),
    account,
    permission,
  };
}

describe("Explicit analysis of a failed browser run", () => {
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

  it("waits for review, shows six facts and chooses a free, local analysis without sending consent", async () => {
    const user = userEvent.setup();
    const { calls, posts, render, grant } = fixture();
    await grant();
    calls.length = 0;
    render();
    expect(calls).toHaveLength(0);
    await user.click(await button(words.preview));
    const send = await button(words.localRun);
    expect(calls[0]).toMatchObject({ route: path + "/preview", body: evidence });
    expect(calls.every((call) => !call.headers.has("X-Vrooli-AI-Consent-Grant"))).toBe(true);
    expect(screen.getAllByRole("definition")).toHaveLength(6);
    expect(screen.getByText(i18n.t(words.tokens, { count: 128 }))).toBeVisible();
    expect(posts()).toHaveLength(0);
    await user.dblClick(send);
    expect(await screen.findByText(finding.hypothesis)).toBeVisible();
    expect(posts()).toHaveLength(1);
    expect(posts()[0]?.body).toEqual({ ...evidence, ...local, fingerprint: "reviewed" });
    expect(posts()[0]?.headers.get("Idempotency-Key")).toBeTruthy();
    expect(posts()[0]?.headers.has("X-Vrooli-AI-Consent-Grant")).toBe(false);
    expect(posts()[0]?.headers.has("X-Vrooli-AI-Consent-Source")).toBe(false);
  });

  it("never switches to paid inference or accepts a grant listed in another tab", async () => {
    const user = userEvent.setup();
    const { render, account, permission, posts } = fixture({ sources: [online] });
    account.grants = [permission];
    render();
    await user.click(await button(words.preview));
    expect(await screen.findByText(i18n.t(words.noLocal))).toBeVisible();
    expect(await remote()).toBeDisabled();
    expect(screen.queryByRole("radio", { checked: true })).toBeNull();
    expect(screen.getByRole("link")).toHaveAttribute("href", "/settings?section=account");
    expect(posts()).toHaveLength(0);
  });

  it("binds the exact cap to a single confirmation and keeps the proof out of UI and cache", async () => {
    const user = userEvent.setup();
    const { render, grant, calls, posts } = fixture({
      response: () =>
        Response.json({ ...finding, source: online.source, cost_micros: 2300, credits_charged: 0 }),
    });
    await grant();
    const { queryClient } = render();
    await user.click(await button(words.preview));
    const paid = await remote();
    await waitFor(() => expect(paid).toBeEnabled());
    await user.click(paid);
    expect(await button(words.remoteRun)).toBeDisabled();
    await user.click(screen.getByRole("checkbox"));
    await user.click(screen.getByRole("radio", { name: new RegExp(i18n.t(words.local)) }));
    await user.click(paid);
    expect(screen.getByRole("checkbox")).not.toBeChecked();
    await user.click(screen.getByRole("checkbox"));
    await user.click(await button(words.remoteRun));
    expect(await screen.findByText(i18n.t(words.used, { amount: "0" }))).toBeVisible();
    expect(posts()).toHaveLength(1);
    expect(posts()[0]?.body).toEqual({ ...evidence, ...online, fingerprint: "reviewed" });
    expect(posts()[0]?.headers.get("X-Vrooli-AI-Consent-Source")).toBe(online.source);
    expect(posts()[0]?.headers.get("X-Vrooli-AI-Consent-Grant")).toBe(proof);
    expect(
      calls
        .filter((item) => item.route !== path)
        .every((item) => !item.headers.has("X-Vrooli-AI-Consent-Grant")),
    ).toBe(true);
    expect(
      JSON.stringify([
        document.body.innerHTML,
        localStorage,
        sessionStorage,
        queryClient
          .getQueryCache()
          .getAll()
          .map((q) => q.state),
        queryClient
          .getMutationCache()
          .getAll()
          .map((m) => m.state),
      ]),
    ).not.toContain(proof);
  });

  it("rechecks permission after the user confirms, then stops on revocation", async () => {
    const user = userEvent.setup();
    const { render, account, grant, posts } = fixture();
    await grant();
    render();
    await user.click(await button(words.preview));
    const paid = await remote();
    await waitFor(() => expect(paid).toBeEnabled());
    await user.click(paid);
    await user.click(screen.getByRole("checkbox"));
    account.grants = [];
    await user.click(await button(words.remoteRun));
    expect(await screen.findByText(i18n.t(words.denied))).toBeVisible();
    expect(posts()).toHaveLength(0);
  });

  it("keeps the operation ID on uncertain delivery and never retries on reopening", async () => {
    const user = userEvent.setup();
    const operation = "uncertain-operation";
    const { render, posts } = fixture({
      response: () => Response.json({ operation_id: operation, reason: "outcome_unknown" }, { status: 502 }),
    });
    render();
    await user.click(await button(words.preview));
    await user.click(await button(words.localRun));
    expect(await screen.findByText(operation)).toBeVisible();
    await user.click(await button(words.hide));
    await user.click(await button(words.preview));
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(words.uncertain));
    expect(screen.queryByRole("button", { name: i18n.t(words.localRun) })).toBeNull();
    expect(posts()).toHaveLength(1);
  });

  it("requires a fresh review after a stale evidence response", async () => {
    const user = userEvent.setup();
    const { render, posts, calls } = fixture({
      response: () => Response.json({ reason: "stale_evidence" }, { status: 409 }),
    });
    render();
    await user.click(await button(words.preview));
    await user.click(await button(words.localRun));
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(words.stale));
    await user.click(await button(words.preview));
    expect(await button(words.localRun)).toBeEnabled();
    expect(posts()).toHaveLength(1);
    expect(calls.filter((call) => call.route === path + "/preview")).toHaveLength(2);
  });

  it("leaves Studio authority unchanged on an analysis-only denial", async () => {
    const user = userEvent.setup();
    const { render, posts } = fixture({ previewStatus: 403 });
    render();
    await user.click(await button(words.preview));
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(words.denied));
    expect(operatorScope()).toBe(scope);
    expect(posts()).toHaveLength(0);
  });

  it.each([0, 50001, -1, 0.5])(
    "rejects invalid online caps %s before enabling a model",
    async (max_cost_micros) => {
      const user = userEvent.setup();
      const { render, posts } = fixture({ sources: [{ ...online, max_cost_micros }] });
      render();
      await user.click(await button(words.preview));
      expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(words.invalid));
      expect(posts()).toHaveLength(0);
    },
  );
});
