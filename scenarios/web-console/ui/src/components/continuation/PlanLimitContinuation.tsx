/**
 * Plan-limit continuation: what a user sees when their own coding-agent plan
 * (Codex, Claude Code, OpenCode…) runs out mid-session.
 *
 * The promise is "your work is safe — here is the fastest way to keep going".
 * The server composes a typed offer from the owners of each fact; this
 * component renders exactly one recommended route with one action in the thumb
 * zone, keeps every other eligible route one tap away, and never invents a
 * route, a price or a balance. Choosing another route re-points the single
 * action rather than firing immediately, so the user always sees what a tap
 * will do before doing it.
 */
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { getCodingBackup, removeCodingBackup, type CodingBackupStatus, type CodingLimit } from "../../api/monetization";
import {
  continueSession, formatCredits, formatMoney, getContinuationOffer, resetTime, startFunding,
  type ContinuationOffer, type ContinuationRoute,
} from "../../api/codingContinuation";
import { createFailureSequenceReporter, errorReference, logActionFailure } from "../../lib/errors";
import AgentMark from "../launcher/AgentMark";
import { RouteIllustration, type IllustrationKind } from "./RouteIllustration";
import { SLIDER_STEPS, amountModel, capLabel, centsToSlider, sliderToCents, elapsedShare, hoursLabel, isCreditRoute, otherRoutes, priceFor, relativeTime, routeSubtitle, routeTitle, settleAmount, type AmountModel } from "./continuationModel";
import { clearIntent, readIntent } from "./continuationIntent";
import { useAccountConnect } from "./useAccountConnect";
import "./continuation.css";

const STATUS_POLL_MS = 30_000;
const FUNDING_POLL_MS = 4_000;

type Failure = { message: string; reference?: string };

function failure(operation: string, cause: unknown): Failure {
  const info = logActionFailure(operation, cause);
  return { message: [info.message, info.recovery].filter(Boolean).join(" "), reference: errorReference(info) };
}

const ICONS = {
  arrow: <path d="M5 12h13M13 6.5l5.5 5.5-5.5 5.5" />,
  chevronRight: <path d="M9 5.5l6.5 6.5L9 18.5" />,
  chevronDown: <path d="M5.5 9L12 15.5 18.5 9" />,
  clock: <><circle cx="12" cy="12" r="8.5" /><path d="M12 7.5V12l3 2" /></>,
  cpu: <><rect x="7" y="7" width="10" height="10" rx="1.5" /><rect x="10" y="10" width="4" height="4" rx=".5" /><path d="M9 3v4M12 3v4M15 3v4M9 17v4M12 17v4M15 17v4M3 9h4M3 12h4M3 15h4M17 9h4M17 12h4M17 15h4" /></>,
  key: <><circle cx="8" cy="15" r="3.6" /><path d="M10.6 12.4 19 4M15 8l2.6 2.6M17.4 5.6 20 8.2" /></>,
  swap: <path d="M4 8h14M14 4l4 4-4 4M20 16H6M10 12l-4 4 4 4" />,
  zap: <path d="M13 2.8 5.8 13h5.1l-.9 8.2L18.2 11h-5.2l.9-8.2z" />,
  alert: <><path d="M12 4l8.5 15h-17L12 4z" /><path d="M12 9.5v4.3" /><circle cx="12" cy="16.4" r="1.05" fill="currentColor" /></>,
  shield: <><path d="M12 3.5l7 2.7v5.4c0 4.2-2.8 7.5-7 8.9-4.2-1.4-7-4.7-7-8.9V6.2l7-2.7z" /><path d="M9 12l2 2 4-4.2" /></>,
};

function Icon({ name }: { name: keyof typeof ICONS }) {
  return <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">{ICONS[name]}</svg>;
}

function routeIcon(route: ContinuationRoute) {
  if (route.kind === "handoff") return <AgentMark mark={route.harness} />;
  const name = route.kind === "local" ? "cpu" : route.kind === "own_key" ? "key" : route.kind === "hosted" ? "swap" : "zap";
  return <span className="pl-icon"><Icon name={name} /></span>;
}

// ---------------------------------------------------------------------------
// Component
// ---------------------------------------------------------------------------

function shortfallProvider(limit?: CodingLimit) {
  if (limit?.kind !== "provider_credit_shortfall") return null;
  return limit.provider === "openrouter" ? "OpenRouter" : limit.provider || "API provider";
}

export function PlanLimitContinuation({ sessionId, onRestarted }: { sessionId: string; onRestarted?: (id: string) => void }) {
  const [status, setStatus] = useState<CodingBackupStatus | null>(null);
  // Coming back from sign-in reopens the sheet the user left from.
  const [open, setOpen] = useState(() => readIntent(sessionId) !== null);
  const reporter = useRef(createFailureSequenceReporter("coding_backup.status.load"));

  const loadStatus = useCallback(async () => {
    try {
      const value = await getCodingBackup("", sessionId);
      reporter.current.reset();
      return value;
    } catch (cause) {
      reporter.current.report(cause, { session_id: sessionId });
      throw cause;
    }
  }, [sessionId]);

  useEffect(() => {
    let active = true;
    reporter.current.reset();
    // Background polling: a transient read failure keeps the last known state.
    const read = () => { void loadStatus().then((value) => { if (active) setStatus(value); }).catch(() => {}); };
    read();
    const timer = window.setInterval(read, STATUS_POLL_MS);
    return () => { active = false; window.clearInterval(timer); };
  }, [loadStatus]);

  if (!status) return null;
  const provider = !status.revocation_pending && shortfallProvider(status.limit);
  const limited = provider || status.decision !== "subscription";
  if (!status.revocation_pending && !status.on_credits && !limited && !open) return null;
  const label = status.revocation_pending ? "Key revocation pending" : status.on_credits ? "On Vrooli credits" : "Plan limit · continue";
  return <>
    {provider ? <button type="button" data-testid="coding-backup-status" aria-haspopup="dialog" className="pl-shortfall" onClick={() => { setOpen(true); }}>
      <Icon name="alert" />
      <span role="status">{provider} · Insufficient credits for this request</span>
      <strong>View options <Icon name="chevronRight" /></strong>
    </button> : <button type="button" data-testid="coding-backup-status" className="inline-flex min-h-7 items-center gap-1.5 rounded px-2 text-xs font-medium text-wc-warning hover:bg-wc-surface-input/50" onClick={() => { setOpen(true); }}>
      <span aria-hidden className="h-1.5 w-1.5 rounded-full bg-current" />{label}
    </button>}
    {open && <ContinuationSheet provider={provider || null} sessionId={sessionId} onClose={() => { setOpen(false); void loadStatus().then(setStatus).catch(() => {}); }} onRestarted={(id) => { setOpen(false); onRestarted?.(id); }} />}
  </>;
}

function ContinuationSheet({ sessionId, onClose, onRestarted, provider }: { provider: string | null; sessionId: string; onClose: () => void; onRestarted: (id: string) => void }) {
  const [intent] = useState(() => readIntent(sessionId));
  const [offer, setOffer] = useState<ContinuationOffer | null>(null);
  const [loadError, setLoadError] = useState<Failure | null>(null);
  const [selected, setSelected] = useState("");
  const [showOptions, setShowOptions] = useState(false);
  const [mode, setMode] = useState<"topup" | "plan">("topup");
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState<Failure | null>(null);
  const [cap, setCap] = useState(0);
  const [automatic, setAutomatic] = useState(true);
  const [chosenCurrency, chooseCurrency] = useState("");
  const [chosenAmount, setAmount] = useState<number>();
  const [draft, setAmountDraft] = useState<string>();
  const autoContinued = useRef(false);

  const load = useCallback(async (signal?: AbortSignal) => {
    try {
      const next = await getContinuationOffer(sessionId, signal);
      setOffer(next);
      setLoadError(null);
    } catch (cause) {
      if (signal?.aborted) return;
      setLoadError(failure("coding_backup.offer.load", cause));
    }
  }, [sessionId]);

  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    return () => { controller.abort(); };
  }, [load]);

  const connect = useAccountConnect(sessionId, () => { void load(); });
  const { resume } = connect;
  useEffect(() => { if (intent) resume(); }, [intent, resume]);
  const approving = connect.state.phase === "approving" ? connect.state : null;

  // Defaults follow the offer; the user's edits survive refreshes.
  useEffect(() => {
    if (!offer) return;
    setSelected((current) => current && offer.routes.some((r) => r.id === current) ? current : offer.primary ?? "");
    const credits = offer.credits;
    if (credits) {
      setCap((current) => current || credits.default_cap);
      setAutomatic((current) => current && credits.automatic_default);
    }
  }, [offer]);

  const credits = offer?.credits;
  // Derive the price on the first render of the offer. A payment action
  // must never show a placeholder amount while waiting for an effect.
  const currency = chosenCurrency || credits?.currency || credits?.top_ups[0]?.currency || "";
  const model = useMemo(() => credits && currency ? amountModel(credits.top_ups, currency) : null, [credits, currency]);
  const amount = chosenAmount ?? (model && intent?.amount_cents && intent.currency === model.currency
    ? settleAmount(model, intent.amount_cents) : model?.initial ?? 0);
  const amountDraft = draft ?? String(amount / 100);
  const setCurrency = (value: string) => {
    chooseCurrency(value);
    setAmount(undefined);
    setAmountDraft(undefined);
  };

  // The intent is spent once the account is connected (or there is no credit route to connect).
  useEffect(() => {
    if (!offer || !intent) return;
    if (!offer.routes.some((r) => isCreditRoute(r) && r.funding === "signed_out")) clearIntent();
  }, [offer, intent]);

  const awaitingFunding = offer?.funding?.state === "awaiting";
  // While a purchase is open elsewhere, watch for the credits to land.
  useEffect(() => {
    if (!awaitingFunding) return;
    const timer = window.setInterval(() => { void load(); }, FUNDING_POLL_MS);
    const onVisible = () => { if (document.visibilityState === "visible") void load(); };
    document.addEventListener("visibilitychange", onVisible);
    return () => { window.clearInterval(timer); document.removeEventListener("visibilitychange", onVisible); };
  }, [awaitingFunding, load]);

  const run = useCallback((routeId: string) => {
    setBusy(true); setActionError(null);
    const route = offer?.routes.find((r) => r.id === routeId);
    const body = isCreditRoute(route) && cap ? { session_id: sessionId, route_id: routeId, cap_credits: cap, automatic } : { session_id: sessionId, route_id: routeId };
    void continueSession(body).then((created) => { onRestarted(created.id); })
      .catch((cause: unknown) => { setActionError(failure("coding_backup.continue", cause)); void load(); })
      .finally(() => { setBusy(false); });
  }, [automatic, cap, load, offer, onRestarted, sessionId]);

  // The user already chose to continue when they paid; finish it when the credits land.
  useEffect(() => {
    if (!offer || offer.funding?.state !== "credited" || autoContinued.current || busy) return;
    const route = offer.routes.find((r) => r.id === offer.funding?.route_id);
    if (route?.funding === "ready") { autoContinued.current = true; run(route.id); }
  }, [busy, offer, run]);

  const fund = useCallback((routeId: string, priceId: string, cents?: number) => {
    setBusy(true); setActionError(null);
    // Open the tab inside the tap so browsers and installed apps allow it.
    const tab = window.open("", "_blank");
    void startFunding({ session_id: sessionId, route_id: routeId, price_id: priceId, ...(cents ? { amount_cents: cents } : {}) })
      .then(({ url }) => {
        if (tab) { tab.opener = null; tab.location.href = url; } else { window.location.assign(url); }
        void load();
      })
      .catch((cause: unknown) => { tab?.close(); setActionError(failure("coding_backup.funding", cause)); })
      .finally(() => { setBusy(false); });
  }, [load, sessionId]);

  const revoke = useCallback(() => {
    if (!offer) return;
    setBusy(true); setActionError(null);
    void removeCodingBackup(offer.consent?.harness ?? offer.harness).then(() => load())
      .catch((cause: unknown) => { setActionError(failure("coding_backup.revoke", cause)); void load(); })
      .finally(() => { setBusy(false); });
  }, [load, offer]);

  const shortfall = offer ? shortfallProvider(offer.limit) : provider;
  const title = !offer ? (shortfall ? "Insufficient credits" : "Plan limit") : offer.state === "on_credits" ? "Continuing on Vrooli credits"
    : offer.state === "revocation_pending" ? "Turning off credit backup" : offer.state === "clear" ? `${offer.harness_name} is available` : shortfall ? `${shortfall} credit shortfall` : `${offer.harness_name} plan limit reached`;

  let body: ReactNode;
  let footer: ReactNode;
  if (!offer) {
    body = loadError
      ? <ErrorNote title="We couldn't load your options" failure={loadError} onRetry={() => { void load(); }} />
      : <div className="pl-skeleton" aria-busy="true" aria-label="Loading options"><div style={{ blockSize: 22 }} /><div style={{ blockSize: 120 }} /><div style={{ blockSize: 150 }} /></div>;
    footer = <Footer fine="Your session and conversation are unchanged." cta={{ label: "Close", quiet: true, onClick: onClose }} />;
  } else if (offer.state === "clear") {
    body = <div className="pl"><p className="pl-lede">Your {offer.harness_name} plan has usage available again. Nothing needs to change.</p><Visual kind="clear" harness={offer.harness} caption="Plan available" /></div>;
    footer = <Footer cta={{ label: "Done", quiet: true, onClick: onClose }} />;
  } else if (offer.state === "revocation_pending") {
    body = <div className="pl"><ErrorNote title="Credit keys are still being revoked" failure={{ message: "New credit sessions are blocked. Existing keys may work until revocation finishes or they expire." }} />{actionError && <ErrorNote title="Revocation didn't finish" failure={actionError} />}</div>;
    footer = <Footer cta={{ label: busy ? "" : "Retry revocation", busy, onClick: revoke }} />;
  } else if (offer.state === "on_credits") {
    const consent = offer.consent;
    const ends = consent ? new Date(consent.expires_at) : null;
    const switchBack = offer.routes.find((r) => r.kind === "subscription");
    body = <div className="pl">
      <p className="pl-lede">This session runs on your <strong>Vrooli credit backup</strong>. Your {offer.harness_name} plan stays connected for when you switch back.</p>
      <Visual kind="active" harness={offer.harness} fill={ends ? elapsedShare(ends, offer.credits?.consent_hours ?? 24) : 0} caption={ends ? `Backup ends ${relativeTime(ends)} · only what you use is deducted` : "Backup active"} />
      {consent && <section className="pl-card" aria-label="Backup">
        <div className="pl-facts" style={{ borderTop: 0, paddingTop: 0 }}>
          <Fact label="Spending cap" value={capLabel(consent.max_credits, offer.credits)} />
          <Fact label="Ends" value={ends ? ends.toLocaleString(undefined, { weekday: "short", hour: "numeric", minute: "2-digit" }) : "—"} />
        </div>
      </section>}
      {actionError && <ErrorNote title="That didn't work" failure={actionError} />}
    </div>;
    footer = <Footer fine="Switching starts a new session with a summary; this one stays available."
      links={[{ label: "Turn off backup", onClick: revoke }, { label: "Keep using credits", onClick: onClose }]}
      cta={switchBack ? { label: busy ? "" : `Switch back to ${offer.harness_name}`, busy, onClick: () => { run(switchBack.id); } } : { label: "Close", quiet: true, onClick: onClose }} />;
  } else {
    const route = offer.routes.find((r) => r.id === selected) ?? offer.routes.find((r) => r.id === offer.primary) ?? { id: "wait", kind: "wait", harness: offer.harness, harness_name: offer.harness_name, verified: true, charges: "none" } satisfies ContinuationRoute;
    const extras = otherRoutes(offer, route.id);
    const view = describeRoute({ offer, route, mode, cap, setCap, automatic, setAutomatic, currency, setCurrency, model, amount, setAmount, amountDraft, setAmountDraft });
    const reset = !shortfall && resetTime(offer.limit.resets_at);
    const directBilling = offer.limit.provider === "openrouter" && offer.limit.billing_url === "https://openrouter.ai/settings/credits";
    const creditsDown = credits?.state === "unavailable";
    const links: LinkSpec[] = [];
    const signedOut = isCreditRoute(route) && route.funding === "signed_out";
    if (route.kind !== "wait") links.push({ label: shortfall ? "Retry later" : "Wait for reset", onClick: onClose });
    if (signedOut && approving) links.splice(0, links.length, { label: "Open the approval again", onClick: () => { window.open(approving.url, "_blank", "noopener"); } }, { label: "Cancel", onClick: connect.cancel });
    else if (signedOut) links.push({ label: "I have an account · Sign in", onClick: () => { connect.start({ purpose: "sign_in" }); } });
    if (isCreditRoute(route) && route.funding === "low" && credits && !awaitingFunding) {
      if (mode === "topup" && credits.plans.length) links.push({ label: "Subscribe instead", onClick: () => { setMode("plan"); } });
      if (mode === "plan" && credits.top_ups.length) links.push({ label: "One-time top-up", onClick: () => { setMode("topup"); } });
    }
    if (extras.length && !awaitingFunding) links.push({ label: `${showOptions ? "Hide options" : "Other options"} (${String(extras.length)})`, expanded: showOptions, controls: "pl-other-options", onClick: () => { setShowOptions((v) => !v); } });

    let cta: CtaSpec;
    if (awaitingFunding) {
      cta = { label: "Waiting for payment…", busy: true, onClick: () => {} };
    } else if (signedOut && approving) {
      cta = { label: "Waiting for approval…", busy: true, onClick: () => {} };
    } else if (signedOut) {
      const leaving = connect.state.phase === "leaving";
      cta = model
        ? { label: leaving ? "Opening Vrooli…" : `Buy ${formatMoney(amount, model.currency)} credits & continue`, busy: leaving, onClick: () => { connect.start({ purpose: "buy", amount_cents: amount, currency: model.currency }); } }
        : { label: leaving ? "Opening Vrooli…" : "Buy credits & continue", busy: leaving, onClick: () => { connect.start({ purpose: "buy" }); } };
    } else if (isCreditRoute(route) && route.funding === "low") {
      const plan = credits?.plans[0];
      const option = model && credits ? priceFor(credits.top_ups, model.currency, amount) : undefined;
      cta = mode === "plan" && plan
        ? { label: `Subscribe & continue · ${formatMoney(plan.cents, plan.currency)}/${plan.period === "month" ? "mo" : plan.period}`, busy, onClick: () => { fund(route.id, plan.price_id); } }
        : option && model
          ? { label: `Pay ${formatMoney(amount, model.currency)} & continue`, busy, onClick: () => { fund(route.id, option.price_id, option.variable ? amount : undefined); } }
          : { label: "Credits can't be added here right now", busy: true, onClick: () => {} };
    } else if (route.kind === "wait") {
      cta = { label: "Keep this session open", quiet: true, onClick: onClose };
    } else {
      cta = { label: view.action, busy, onClick: () => { run(route.id); } };
    }

    body = <div className="pl">
      {shortfall ? <div>
        <p className="pl-lede">{shortfall} declined this request because it would exceed the available credits. If other requests are running, retry in this session once they finish.</p>
        {directBilling && <a className="pl-link pl-billing" href={offer.limit.billing_url} target="_blank" rel="noopener noreferrer">Manage OpenRouter credits ↗</a>}
        {directBilling && <p className="pl-desc">OpenRouter bills your API key separately from Vrooli.</p>}
      </div> : <p className="pl-lede">{route.kind === "wait" ? "Your work is safe. Nothing changes until you choose." : "Your work is safe. Continue in a fresh session with a summary of this conversation — the original stays available."}</p>}
      {reset && <p className="pl-meta"><Icon name="clock" /><span>Resets {reset.toLocaleString(undefined, { weekday: "short", month: "short", day: "numeric", hour: "numeric", minute: "2-digit" })}</span><span className="pl-sep">·</span><span>{relativeTime(reset)}</span></p>}
      <Visual kind={view.illustration} harness={offer.harness} destination={route.harness} fill={view.fill} caption={view.caption} tone={view.tone} />
      {offer.funding?.state === "held" && <p className="pl-status" role="status"><Icon name="shield" /><span>Your payment went through. Vrooli holds new credits on young accounts for a short safety period, so they can't be spent yet. This session is safe — continue another way or come back once the hold ends.</span></p>}
      {awaitingFunding && <p className="pl-status" role="status"><Icon name="shield" /><span>Finish the secure payment in the other tab. Credits apply automatically and this session continues on its own — you can come back any time.</span></p>}
      {creditsDown && route.kind !== "credits" && <ErrorNote title="Vrooli credits are temporarily unavailable" failure={{ message: "We couldn't check your credit balance or offers. Everything else below still works." }} onRetry={() => { void load(); }} />}
      {approving && <p className="pl-status" role="status"><Icon name="shield" /><span>Approve this computer in the Vrooli tab — check it shows <strong className="pl-code">{approving.reference}</strong>. New here? The same steps create your account. This sheet continues on its own once you approve.</span></p>}
      {!awaitingFunding && !approving && view.card}
      {actionError && <ErrorNote title="That didn't work — nothing was charged" failure={actionError} />}
      {connect.state.phase === "failed" && <ErrorNote title="Sign-in didn't start" failure={connect.state} />}
      {showOptions && extras.length > 0 && <div className="pl-options" id="pl-other-options">
        <div className="pl-group"><span>Other ways to continue</span><span>{extras.length}</span></div>
        {extras.map((r) => <button key={r.id} type="button" className="pl-option" data-route={r.id} disabled={busy} onClick={() => { setSelected(r.id); setShowOptions(false); setMode("topup"); }}>
          {routeIcon(r)}
          <span><strong>{routeTitle(r)}</strong><small>{routeSubtitle(r, credits)}</small></span>
          <span className="pl-tail">{r.id === offer.primary ? "Recommended" : ""}<Icon name="chevronRight" /></span>
        </button>)}
      </div>}
    </div>;
    footer = <Footer fine={view.fine} links={links} cta={cta} />;
  }

  return <ResponsiveDialog open avoidKeyboard onClose={onClose} size="sm" title={title} closeLabel="Close" contentPadding="comfortable" panelClassName="pl-panel" testId="coding-backup-dialog" footer={footer}>
    {body}
  </ResponsiveDialog>;
}

// ---------------------------------------------------------------------------
// Route → card, illustration and copy.
// ---------------------------------------------------------------------------

interface RouteViewInput {
  offer: ContinuationOffer;
  route: ContinuationRoute;
  mode: "topup" | "plan";
  cap: number; setCap: (value: number) => void;
  automatic: boolean; setAutomatic: (value: boolean) => void;
  currency: string; setCurrency: (value: string) => void;
  model: AmountModel | null;
  amount: number; setAmount: (value: number) => void;
  amountDraft: string; setAmountDraft: (value: string) => void;
}

interface RouteView {
  card: ReactNode;
  illustration: IllustrationKind;
  caption: string;
  tone?: "warn" | "error";
  fill?: number;
  fine: string;
  action: string;
}

function describeRoute(input: RouteViewInput): RouteView {
  const { offer, route } = input;
  const credits = offer.credits;
  const harness = offer.harness_name;
  if (isCreditRoute(route)) {
    const destination = route.harness_name;
    const where = route.kind === "handoff" ? ` in ${destination}` : "";
    if (route.funding === "signed_out") {
      // Purchase-led: the amount is chosen here, sign-in (or sign-up) happens on
      // Vrooli, and the user comes back to this sheet ready to pay that amount.
      const m = input.model;
      const option = m && credits ? priceFor(credits.top_ups, m.currency, input.amount) : undefined;
      const estimate = input.amount * (option?.display_credits_per_cent ?? 0);
      return {
        illustration: "signin", fill: m ? sliderShare(m, input.amount) : 0,
        caption: m ? `Sign in · add ${formatMoney(input.amount, m.currency)} · ${destination} continues` : `Sign in · add credits · ${destination} continues`,
        card: <section className="pl-card" aria-label="Buy credits">
          <h3>Keep going{where} with Vrooli credits</h3>
          <p className="pl-desc">Pick an amount, then sign in or create a free Vrooli account. After you pay, {destination} continues on its own{route.kind === "handoff" ? "" : ` and your ${harness} plan stays as it is`}.</p>
          {m && credits && <AmountComposer input={input} model={m} estimate={estimate} label={credits.credit_label} currencies={[...new Set(credits.top_ups.map((o) => o.currency))]} />}
        </section>,
        fine: "Nothing is charged until you confirm the payment.", action: "Buy credits & continue",
      };
    }
    if (route.funding === "low" && credits) {
      if (input.mode === "plan" && credits.plans[0]) {
        const plan = credits.plans[0];
        return {
          illustration: "credits", caption: "A monthly allowance · your provider plan stays unchanged",
          card: <section className="pl-card" aria-label="Vrooli plan"><h3>Subscribe &amp; continue{where}</h3><p className="pl-desc">A Vrooli plan adds a monthly credit allowance for moments like this. Cancel anytime.</p>
            <div className="pl-plan"><div><span>{plan.name}</span><br /><strong>{formatCredits(plan.monthly_credits)} {credits.credit_label} / month</strong></div><div className="pl-price"><strong>{formatMoney(plan.cents, plan.currency)} <small>/ {plan.period}</small></strong></div></div></section>,
          fine: "Secure checkout opens in a new tab · this session continues on its own once it's done.", action: "Subscribe & continue",
        };
      }
      const m = input.model;
      const option = m ? priceFor(credits.top_ups, m.currency, input.amount) : undefined;
      const perCent = option?.display_credits_per_cent ?? 0;
      const estimate = input.amount * perCent;
      const balance = credits.balance.known ? credits.balance.display : 0;
      const currencies = [...new Set(credits.top_ups.map((o) => o.currency))];
      return {
        illustration: "topup", tone: "warn", fill: m ? sliderShare(m, input.amount) : 0,
        caption: m ? `Add ${formatMoney(input.amount, m.currency)} → about ${formatCredits(estimate)} ${credits.credit_label}` : "Add credits",
        card: <section className="pl-card" aria-label="Add credits">
          <h3>Add credits &amp; continue{where}</h3>
          <p className="pl-desc">{credits.balance.known ? `Your balance is ${formatCredits(balance)} ${credits.credit_label}, which is low for a coding session.` : "Add credits to keep going."} Pay once and {destination} continues automatically.</p>
          {m && <AmountComposer input={input} model={m} estimate={estimate} after={credits.balance.known ? balance + estimate : undefined} label={credits.credit_label} currencies={currencies} />}
        </section>,
        fine: "Secure checkout opens in a new tab · credits apply automatically and the new session starts on its own.", action: "Pay & continue",
      };
    }
    const consented = offer.consent && offer.consent.harness === route.harness && offer.consent.model === route.model;
    return {
      illustration: route.kind === "handoff" ? "handoff" : "credits",
      caption: route.kind === "handoff" ? `${harness} → ${destination} · original conversation stays available` : `New ${harness} session with a summary · original stays available`,
      card: <section className="pl-card" aria-label="Vrooli credits">
        <h3>{route.kind === "handoff" ? `Continue in ${destination} with credits` : "Continue with Vrooli credits"}</h3>
        <p className="pl-desc">{route.kind === "handoff" ? `${harness} can't use Vrooli credits directly, so ${destination} picks up from a summary of this conversation. Your ${harness} session stays intact.` : `Use your Vrooli balance to start a new ${harness} session with a summary of this conversation.`}</p>
        <div className="pl-facts">
          <Fact label="Vrooli balance" value={credits?.balance.known ? credits.balance.unlimited ? "Unlimited" : `${formatCredits(credits.balance.display)} ${credits.credit_label}` : "—"} />
          {consented || !credits?.caps.length
            ? <Fact label="Backup cap" value={capLabel(offer.consent?.max_credits ?? input.cap, credits)} />
            : <div className="pl-fact"><span id="pl-cap-label">Backup cap</span>
              <select aria-labelledby="pl-cap-label" value={input.cap} onChange={(e) => { input.setCap(Number(e.target.value)); }}>
                {credits.caps.map((c) => <option key={c.credits} value={c.credits}>{formatCredits(c.display)} {credits.credit_label} total</option>)}
              </select></div>}
        </div>
        {!consented && credits && <label className="pl-switch">
          <span><strong>Auto-continue new sessions for {hoursLabel(credits.consent_hours)}</strong><small>Only when {harness} is confirmed out of usage.</small></span>
          <input type="checkbox" checked={input.automatic} onChange={(e) => { input.setAutomatic(e.target.checked); }} />
          <span className="pl-track-ui" aria-hidden="true" />
        </label>}
      </section>,
      fine: `Backup ends in ${hoursLabel(credits?.consent_hours ?? 24)} · only what you use is deducted.`,
      action: route.kind === "handoff" ? `Continue in ${destination}` : "Continue on credits",
    };
  }
  if (route.kind === "local") {
    return {
      illustration: "local", caption: "Runs on this machine · no API charge",
      card: <section className="pl-card" aria-label="Local model"><h3>Continue with a local model</h3><p className="pl-desc">Start the next {harness} session on {route.source_label ?? "your local runtime"}. Nothing is billed.</p>
        <div className="pl-facts"><Fact label="Runtime" value={`${route.source_label ?? "Local"} · ready`} /><Fact label="Model" value={route.model_label ?? route.model ?? ""} /></div></section>,
      fine: "New session with a summary · original conversation stays available.", action: "Continue on this machine",
    };
  }
  if (route.kind === "own_key" || route.kind === "hosted") {
    const owner = route.source_label ?? route.source ?? "that provider";
    return {
      illustration: "key", caption: route.kind === "own_key" ? `Billed by ${owner} on your key` : `Uses your ${owner} plan`,
      card: <section className="pl-card" aria-label={routeTitle(route)}><h3>{routeTitle(route)}</h3><p className="pl-desc">{route.kind === "own_key" ? `${harness} will use the ${owner} key configured on this machine. ${owner} bills that key directly.` : `${harness} will use your ${owner} plan and its limits.`} We couldn't confirm it's set up, so if it isn't, the new session will say so.</p>
        <div className="pl-facts"><Fact label="Route" value={owner} /><Fact label="Model" value={route.model_label ?? route.model ?? ""} /></div></section>,
      fine: "New session with a summary · original conversation stays available.", action: `Use ${owner}`,
    };
  }
  if (shortfallProvider(offer.limit)) {
    return {
      illustration: "wait", caption: "Your conversation stays available",
      card: null, fine: "Retry manually when credits are available.", action: "Keep this session open",
    };
  }
  return {
    illustration: "wait", caption: "Session stays open until reset",
    card: <section className="pl-card" aria-label="Wait for reset"><h3>Wait for your plan to reset</h3><p className="pl-desc">{offer.credits?.state === "unavailable" ? "Other routes are unavailable right now." : `No other route is set up for ${harness} yet.`} Keep this session open — nothing is charged and your conversation is safe.</p></section>,
    fine: "Reopen these options anytime from the session status.", action: "Keep this session open",
  };
}

function sliderShare(model: AmountModel, cents: number): number {
  return centsToSlider(model, cents) / (model.stops ? Math.max(1, model.stops.length - 1) : SLIDER_STEPS);
}

function AmountComposer({ input, model, estimate, after, label, currencies }: { input: RouteViewInput; model: AmountModel; estimate: number; after?: number; label: string; currencies: string[] }) {
  const symbol = useMemo(() => new Intl.NumberFormat(undefined, { style: "currency", currency: model.currency, currencyDisplay: "narrowSymbol" }).formatToParts(0).find((p) => p.type === "currency")?.value ?? model.currency, [model.currency]);
  const commit = (raw: string) => {
    const cents = settleAmount(model, Math.round(Number.parseFloat(raw) * 100));
    input.setAmount(cents); input.setAmountDraft(String(cents / 100));
  };
  const sliderMax = model.stops ? model.stops.length - 1 : SLIDER_STEPS;
  const sliderValue = centsToSlider(model, input.amount);
  return <div className="pl-topup">
    <div className="pl-amount-row">
      <label className="pl-amount">
        <span aria-hidden>{symbol}</span>
        <input aria-label={`Amount in ${model.currency}`} inputMode="decimal" value={input.amountDraft}
          onChange={(e) => { input.setAmountDraft(e.target.value); const cents = Math.round(Number.parseFloat(e.target.value) * 100); if (Number.isFinite(cents) && cents >= model.min && cents <= model.max) input.setAmount(model.stops ? settleAmount(model, cents) : cents); }}
          onBlur={(e) => { commit(e.target.value); }} onKeyDown={(e) => { if (e.key === "Enter") commit(e.currentTarget.value); }} />
      </label>
      {currencies.length > 1
        ? <label className="pl-currency"><span className="pl-sr">Currency</span><select value={model.currency} onChange={(e) => { input.setCurrency(e.target.value); }}>{currencies.map((c) => <option key={c} value={c}>{c}</option>)}</select></label>
        : <span className="pl-currency pl-currency--static" aria-label={`Currency ${model.currency}`}>{model.currency}</span>}
    </div>
    <p className="pl-hint">Tap the number to type an amount, or drag</p>
    <input className="pl-range" type="range" aria-label="Amount" aria-valuetext={formatMoney(input.amount, model.currency)} min={0} max={sliderMax} step={1} value={sliderValue}
      onChange={(e) => { const cents = sliderToCents(model, Number(e.target.value)); input.setAmount(cents); input.setAmountDraft(String(cents / 100)); }} />
    <div className="pl-range-labels"><span>{formatMoney(model.min, model.currency)}</span><span>{formatMoney(model.max, model.currency)}</span></div>
    <div className="pl-topup-meta"><span>≈ {formatCredits(estimate)} {label} added</span>{after !== undefined && <span>Balance after ≈ {formatCredits(after)}</span>}</div>
  </div>;
}

// ---------------------------------------------------------------------------
// Small building blocks
// ---------------------------------------------------------------------------

function Visual({ kind, harness, destination, fill, caption, tone }: { kind: IllustrationKind; harness: string; destination?: string; fill?: number; caption: string; tone?: "warn" | "error" }) {
  return <div className="pl-visual">
    <RouteIllustration kind={kind} harness={harness} destination={destination} fill={fill} label={caption} />
    <p className="pl-caption" data-tone={tone}>{caption}</p>
  </div>;
}

function Fact({ label, value, tone }: { label: string; value: string; tone?: "warn" }) {
  return <div className="pl-fact"><span>{label}</span><strong data-tone={tone}>{value}</strong></div>;
}

function ErrorNote({ title, failure: f, onRetry }: { title: string; failure: Failure; onRetry?: () => void }) {
  return <div className="pl-alert" role="alert">
    <Icon name="alert" />
    <div><strong>{title}</strong><p>{f.message}</p>{f.reference && <p className="pl-ref">Reference {f.reference}</p>}
      {onRetry && <button type="button" className="pl-link" onClick={onRetry}>Try again</button>}</div>
  </div>;
}

interface LinkSpec { label: string; onClick: () => void; expanded?: boolean; controls?: string }
interface CtaSpec { label: string; onClick: () => void; busy?: boolean; quiet?: boolean }

function Footer({ fine, links = [], cta }: { fine?: string; links?: LinkSpec[]; cta: CtaSpec }) {
  return <div className="pl-footer">
    {fine && <p className="pl-fine">{fine}</p>}
    {links.length > 0 && <div className="pl-links">{links.map((link, index) => <span key={link.label} style={{ display: "contents" }}>
      {index > 0 && <span className="pl-sep" aria-hidden>·</span>}
      <button type="button" className="pl-link" aria-expanded={link.expanded} aria-controls={link.controls} onClick={link.onClick}>{link.label}{link.expanded !== undefined && <Icon name="chevronDown" />}</button>
    </span>)}</div>}
    <button type="button" data-testid="coding-backup-primary" className={`pl-cta ${cta.quiet ? "pl-cta--quiet" : "pl-cta--primary"}`} disabled={cta.busy} onClick={cta.onClick}>
      {cta.busy ? <><span className="pl-spinner" aria-hidden />{cta.label && <span>{cta.label}</span>}</> : <>{cta.label}{!cta.quiet && <Icon name="arrow" />}</>}
    </button>
  </div>;
}
