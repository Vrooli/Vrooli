import { useState, useRef, useEffect } from "react";
import {
  Building2,
  B,
  ChevronsUpDown,
  sky,
  Wallet,
  RefreshCw,
  Hint,
  Sparkles,
  ArrowRight,
  Layers,
  ChartNoAxesColumn,
  LogOut,
  Sheet,
  HardDrive,
  ArrowUpRight,
  ReceiptText,
} from "./shared";
import { SRow } from "./settingsControls";
import { SignIn, Receipt } from "./BillingForms";
import { RunReview } from "./RunReview";
import { request } from "./request";

const payerKey = "channel-manager.payer";
function payer() {
  try {
    return sessionStorage.getItem(payerKey);
  } catch {
    return null;
  }
}
function credits(amount, data) {
  if (!Number.isSafeInteger(amount) || !(data.multiplier > 0)) return "—";
  if (amount < 0) return "Unlimited";
  return (amount * data.multiplier).toLocaleString(undefined, {
    maximumFractionDigits: 6,
  });
}

// Payer identity is private to this tab. Every selection invalidates the
// previous snapshot before starting its request, including sign-out.
export function useBilling() {
  const [id, setID] = useState(payer),
    [snapshot, setSnapshot] = useState(null),
    [error, fail] = useState(""),
    [version, bump] = useState(0);
  const sequence = useRef(0);
  function select(next) {
    ++sequence.current;
    setSnapshot(null);
    fail("");
    setID(next);
    bump((n) => n + 1);
    try {
      if (next === null) sessionStorage.removeItem(payerKey);
      else sessionStorage.setItem(payerKey, next);
    } catch {
      // Private browsing can disable storage. Keep the selection in memory.
    }
  }
  useEffect(() => {
    if (id === null) return;
    const ticket = ++sequence.current;
    const abort = new AbortController();
    request("/settings/billing?account=" + encodeURIComponent(id), {
      signal: abort.signal,
    })
      .then((result) => {
        if (sequence.current !== ticket) return;
        if (
          id &&
          result.linked &&
          (!result.accounts.some((a) => a.id === id) ||
            result.usage?.business_account_id !== id)
        )
          throw Error("Account changed. Select a business account again.");
        setSnapshot(result);
      })
      .catch((err) => {
        if (ticket === sequence.current) fail(err.message);
      });
    return () => {
      sequence.current++;
      abort.abort();
    };
  }, [id, version]);
  useEffect(() => {
    if (!id || !snapshot?.linked) return;
    function refreshOnReturn() {
      if (document.visibilityState === "visible") select(id);
    }
    document.addEventListener("visibilitychange", refreshOnReturn);
    return () =>
      document.removeEventListener("visibilitychange", refreshOnReturn);
  }, [id, snapshot]);
  const account = snapshot?.accounts?.find((a) => a.id === id);
  const usage = account ? snapshot.usage : null;
  const busy = id !== null && !snapshot && !error;
  const info = {
    who:
      account?.display_name ||
      (busy
        ? "Checking…"
        : snapshot?.linked
          ? "Choose account"
          : "Connect account"),
    role: account ? "Business · " + account.role : "Billing account",
    amount: usage
      ? credits(usage.wallet?.available, snapshot)
      : id === null
        ? "Signed out"
        : "—",
    detail: error
      ? "Check connection"
      : usage
        ? usage.tier + " · " + usage.billing_period
        : "Business accounts and usage",
  };
  return { info, account, usage, select, id, busy, error, data: snapshot };
}

export function Funding({ billing, prefs, jump }) {
  const { account, usage, data, select, id, busy, error, info } = billing;
  const [view, V] = useState("");
  const close = () => V("");
  useEffect(() => {
    if (!usage && ["details", "receipt"].includes(view)) close();
  }, [usage, view]);
  const num = (n) => credits(n, data);
  const used = usage?.usage?.ai_credits,
    held = usage?.reserved?.ai_credits,
    limit = usage?.limits?.ai_credits;
  const width = (n) => ({
    width: limit > 0 && n > 0 ? Math.min(100, (n / limit) * 100) + "%" : "0%",
  });
  const hosted = account?.role?.toLowerCase() === "owner";
  const refresh = () => {
    close();
    select(id ?? "");
  };
  const titles = {
    out: "Sign out of billing?",
    cost: "Cost preview",
    details: "Usage by service",
    plans: "Compare access",
    receipt: "Usage receipt",
  };
  const portal = (path, label, style = "link") => (
    <a
      href={data.portal + path}
      target="_blank"
      rel="noopener noreferrer"
      className={"btn " + style}
    >
      {label} <ArrowUpRight />
    </a>
  );
  function panel() {
    switch (view) {
      case "out":
        return (
          <>
            <p>
              Hide billing in this tab. Your workspace, subscription and shared
              computer session stay in place.
            </p>
            {data?.portal && portal("/security", "Manage computer sessions")}
            <B
              cls="primary"
              onClick={() => {
                close();
                select(null);
              }}
            >
              Sign out of billing
            </B>
            <B cls="line" onClick={close}>
              Stay connected
            </B>
          </>
        );
      case "plans":
        return (
          <>
            <div className="sf-lines">
              <SRow
                icon={HardDrive}
                label="Local workspace"
                detail="Draft, review, schedule and record results. Manual actions use zero credits."
              />
              <SRow
                icon={Building2}
                label={usage?.tier || "Business accounts"}
                detail="View shared credits and review usage. Plan access to paid tasks must be verified separately."
              />
            </div>
            {hosted && portal("", "Manage billing")}
            <B cls="primary" onClick={close}>
              Done
            </B>
          </>
        );
      case "details":
        return (
          usage && (
            <>
              <h3>
                {account.display_name} · {usage.billing_period}
              </h3>
              <div className="sf-lines">
                {usage.wallet?.history?.map((item, index) => (
                  <SRow
                    key={index}
                    label={item.feature_id || "Other usage"}
                    detail={item.calls + " calls"}
                  >
                    <b>{num(item.credits)}</b>
                  </SRow>
                ))}
                <SRow label="Total used">
                  <b>{num(used)}</b>
                </SRow>
                <SRow label="Reserved">
                  <b>{num(held)}</b>
                </SRow>
              </div>
              <B cls="line" onClick={close}>
                Done
              </B>
            </>
          )
        );
      case "receipt":
        return account && <Receipt data={data} account={account} format={num} />;
      case "cost":
        return (
          <RunReview
            key={account?.id}
            enabled={prefs.apps["Device Control"]}
            billing={billing}
            format={num}
            manage={() => jump("integrations")}
            close={() => {
              close();
              if (id) select(id);
            }}
          />
        );
    }
  }
  return (
    <div className="sf-stack sf-in fn">
      <div className="fn-head">
        <div className="row">
          <span className="fn-emblem">
            <Building2 />
          </span>
          <div>
            <strong>{account?.display_name || "Local workspace"}</strong>
            <small>
              {account
                ? account.role + " · Business account"
                : busy
                  ? "Checking account…"
                  : data?.linked
                    ? "Business accounts"
                    : "Billing disconnected"}
            </small>
          </div>
        </div>
        <B cls="link" onClick={() => select("")} disabled={busy && !id}>
          {id ? "Switch account" : "Connect account"}
          <ChevronsUpDown />
        </B>
      </div>
      {!usage ? (
        <>
          <div className="sf-hero">
            <div className="sf-cover" style={{ "--art": "url(" + sky + ")" }}>
              <div>
                <div className="cap">Business account</div>
                <h2>
                  {error
                    ? "Balance unavailable"
                    : busy
                      ? "Checking access…"
                      : data?.linked
                        ? "Choose who pays"
                        : "Connect a plan"}
                </h2>
                <B cls="primary" disabled={busy} onClick={refresh}>
                  {error
                    ? "Retry"
                    : id === null
                      ? "Sign in with Vrooli"
                      : "Refresh"}
                </B>
              </div>
            </div>
          </div>
          {data?.linked === false && <SignIn select={select} />}
          {data?.linked && (
            <div className="sf-lines">
              {data.accounts.length ? (
                data.accounts.map((a) => (
                  <SRow
                    key={a.id}
                    icon={Building2}
                    label={a.display_name}
                    detail={a.role}
                    next={() => select(a.id)}
                  />
                ))
              ) : (
                <SRow label="No business accounts available">
                  {portal("", "Open Vrooli")}
                </SRow>
              )}
            </div>
          )}
          <Hint warn={!!error}>
            {error || "Sign in to view shared credits and review usage."} Drafts
            and manual posting remain available.
          </Hint>
        </>
      ) : (
        <>
          <div className="fn-book">
            <div className="fn-cash">
              <div className="row">
                <Wallet />
                <b>Shared balance</b>
              </div>
              <div className="fn-value">
                {info.amount} <span>{data.label}</span>
              </div>
              <small>
                {usage.wallet?.livemode === false ? "Test mode · " : ""}
                Available across apps after holds
              </small>
              <div className="actions">
                {hosted && portal("/credits", "Add credits", "primary")}
                <B cls="link" onClick={refresh}>
                  <RefreshCw />
                  Refresh
                </B>
              </div>
            </div>
            <div className="fn-usage">
              <div className="row">
                <b>Monthly limit</b>
                <b className="end">{num(limit)}</b>
              </div>
              <div className="fn-bar">
                <i style={width(used)} />
                <i style={width(held)} />
              </div>
              {[
                ["Used", used],
                ["Reserved", held],
                ["Left under limit", usage.remaining?.ai_credits],
              ].map(([n, c]) => (
                <div key={n} className="fn-legend">
                  <i />
                  {n}
                  <b className="end">{num(c)}</b>
                </div>
              ))}
            </div>
          </div>
          {(!usage.wallet || !(data.multiplier > 0)) && (
            <Hint warn>
              Credit amounts could not be verified. Refresh before relying on
              this balance.
            </Hint>
          )}
          {!hosted && (
            <Hint>Ask an account owner to manage billing and payments.</Hint>
          )}
        </>
      )}
      <button
        className="fn-try"
        onClick={() => {
          V("cost");
        }}
      >
        <span className="fn-star">
          <Sparkles />
        </span>
        <span className="grow">
          <strong>What would a task cost?</strong>
          <small>Compare manual checks, local AI and a paid run review.</small>
        </span>
        <b>Try a cost preview</b>
        <ArrowRight />
      </button>
      <section>
        <h2>Plan & usage</h2>
        <div className="sf-lines">
          <SRow
            label={usage?.tier || "Compare access"}
            icon={Layers}
            detail={usage?.billing_period || "Local and business features"}
            next={() => V("plans")}
          />
          {usage && (
            <>
              <SRow
                icon={ChartNoAxesColumn}
                label="Usage by service"
                detail={num(used) + " " + (data.label || "credits") + " used"}
                next={() => V("details")}
              />
              <SRow
                icon={ReceiptText}
                label="Find a usage receipt"
                detail="Look up a Device Control reservation"
                next={() => V("receipt")}
              />
            </>
          )}
          {hosted && (
            <>
              <SRow
                icon={Wallet}
                label="Manage billing"
                detail="Review subscriptions and invoices for the correct account on Vrooli."
              >
                {portal("", "Manage")}
              </SRow>
              <SRow
                label="Spending limit"
                detail="Adding credits does not change your monthly cap."
              >
                {portal("/credits", "Review")}
              </SRow>
            </>
          )}
          {id !== null && (
            <SRow
              icon={LogOut}
              label="Sign out"
              detail="Disconnect billing here and keep local work"
              next={() => V("out")}
            />
          )}
        </div>
      </section>
      {view && (
        <Sheet title={titles[view]} close={close}>
          <div className="body">{panel()}</div>
        </Sheet>
      )}
    </div>
  );
}
