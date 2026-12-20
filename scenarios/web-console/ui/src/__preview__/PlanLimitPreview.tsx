// TEMPORARY review harness (deleted after the design review). Renders every
// dusk scene and the plan-limit sheet against fixture offers.
import { createRoot } from "react-dom/client";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "../design-tokens.css";
import "../styles.css";
import { PlanLimitContinuation } from "../components/continuation/PlanLimitContinuation";
import AccountSection from "../components/settings/AccountSection";
import { AccountScene } from "../components/settings/AccountScene";
import { RouteIllustration as Diagram } from "./RouteIllustrationDiagram";
import { RouteIllustration, type IllustrationKind } from "../components/continuation/RouteIllustration";

const q = new URLSearchParams(location.search);
document.documentElement.dataset.resolvedTheme = q.get("theme") ?? "dark";
document.body.style.background = "var(--color-background)";
document.body.style.margin = "0";
const s = q.get("s") ?? "gallery";

const terms = (over: Record<string, unknown> = {}) => ({
  state: "ready", account: { id: "acct", display_name: "Personal" }, balance: { known: true, credits: 6_420_000, display: 6420 }, credit_label: "credits",
  caps: [{ credits: 2_000_000, display: 2000, cents: 200 }, { credits: 5_000_000, display: 5000, cents: 500 }], default_cap: 5_000_000, consent_hours: 24, automatic_default: true,
  top_ups: [{ price_id: "custom", name: "Credits", currency: "USD", cents: 2500, variable: { min_cents: 500, max_cents: 50000, step_cents: 100, default_cents: 2500 }, display_credits_per_cent: 10, credit_label: "credits" }],
  plans: [{ price_id: "plus", name: "Web Console Plus", cents: 1000, currency: "USD", period: "month", monthly_credits: 7000 }], currency: "USD", ...over,
});
const base = { id: "wait", kind: "wait", harness: "codex", harness_name: "Codex", verified: true, charges: "none" };
const credits = (funding: string) => ({ ...base, id: "credits:codex", kind: "credits", source: "vrooli-credits", source_label: "Vrooli credits", model: "gpt-5", model_label: "GPT-5", verified: funding === "ready", funding, charges: "credits" });
const local = { ...base, id: "local:ollama", kind: "local", harness: "opencode", harness_name: "OpenCode", source: "ollama", source_label: "Local Ollama", model: "gemma4:12b", model_label: "Gemma 4 12B" };
const reset = new Date(Date.now() + 3 * 3600e3).toISOString();
const offerBase = { state: "limited", harness: "codex", harness_name: "Codex", limit: { harness: "codex", kind: "provider_limit", resets_at: reset }, consent: null };
const OFFERS: Record<string, unknown> = {
  credits: { ...offerBase, primary: "credits:codex", routes: [credits("ready"), local, base], credits: terms() },
  topup: { ...offerBase, primary: "credits:codex", routes: [credits("low"), base], credits: terms({ state: "low", balance: { known: true, credits: 180_000, display: 180 } }) },
  signin: { ...offerBase, primary: "credits:codex", routes: [credits("signed_out"), base], credits: terms({ state: "signed_out", account: undefined, balance: { known: false, credits: 0, display: 0 } }) },
  local: { ...offerBase, primary: "local:ollama", routes: [local, credits("ready"), base], credits: terms() },
  wait: { ...offerBase, primary: "wait", routes: [base] },
  clear: { ...offerBase, state: "clear", primary: "", routes: [] },
};

const realFetch = window.fetch.bind(window);
window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
  const url = String(input instanceof Request ? input.url : input);
  const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
  if (url.includes("/coding-backup/offer")) return json(OFFERS[s] ?? OFFERS.credits);
  if (url.includes("/coding-backup")) return json({ revocation_pending: false, on_credits: false, consent: null, decision: "consent_required", limit: { harness: "codex", kind: "provider_limit" } });
  if (url.includes("/api/")) return json({});
  return realFetch(input, init);
};

const KINDS: [IllustrationKind, string, number][] = [["credits", "codex", 0], ["topup", "codex", .35], ["signin", "codex", .35], ["local", "opencode", 0], ["key", "opencode", 0], ["handoff", "codex", 0], ["active", "codex", .4], ["wait", "codex", 0], ["clear", "codex", 0], ["unavailable", "codex", 0]];

function Gallery() {
  return <div style={{ padding: 16, display: "grid", gap: 14, color: "var(--color-foreground)", fontFamily: "system-ui" }}>
    {KINDS.map(([kind, harness, fill]) => <figure key={kind} style={{ margin: 0 }} className="pl-visual">
      {q.get("v") === "old" ? <Diagram kind={kind === "clear" ? "wait" : kind} harness={harness} destination={kind === "handoff" ? "opencode" : harness} fill={fill} label={kind} /> : <RouteIllustration kind={kind} harness={harness} destination={kind === "handoff" ? "opencode" : harness} fill={fill} label={kind} />}
      <figcaption className="pl-caption">{kind}</figcaption>
    </figure>)}
  </div>;
}

createRoot(document.getElementById("root")!).render(<QueryClientProvider client={new QueryClient()}><MemoryRouter>
  {s === "account" ? <div style={{ padding: 16 }}><AccountSection /></div> : s === "scenes" ? <div style={{ padding: 16, display: "grid", gap: 12 }}><AccountScene connected={false} label="a" /><AccountScene connected fill={0.6} label="b" /></div> : s === "gallery" ? <Gallery /> : <div style={{ padding: 16 }}><PlanLimitContinuation sessionId="s1" /></div>}
</MemoryRouter></QueryClientProvider>);
