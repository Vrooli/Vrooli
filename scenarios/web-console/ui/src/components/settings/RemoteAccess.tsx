import {
  ArrowLeft,
  ArrowRight,
  Clock,
  LockKeyhole,
  Network,
  Smartphone,
} from "lucide-react";
import { QRCodeSVG } from "qrcode.react";
import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  HomeScreenGuide,
  phonePlatform,
} from "@vrooli/react-component-library/HomeScreenGuide/1";
import { authenticatedRestFetch } from "../../api/client";
import { distributionPolicy } from "../../lib/distribution";
import { INTEGRATION_ACCOUNT_KEY } from "../../hooks/useBusinessAccountData";
import "./remote-access.css";

interface Access {
  address?: string;
  canRegister?: boolean;
  portChange?: { saved: number; current: number; review: string };
  protected: boolean;
  exposed: boolean;
  publicUrl?: string;
  managerUrl?: string;
  leaseId?: string;
  cleanupPending?: boolean;
  expiresAt?: string;
  untilStopped?: boolean;
  policies?: string[];
  review?: string;
}
type Change =
  | { action: "repair"; review: string }
  | { action: "register"; domain: string }
  | { action: "disable"; leaseId: string }
  | {
      action: "enable" | "edit";
      leaseId?: string;
      review: string;
      hours?: number;
      untilStopped?: boolean;
      expiresAt?: string;
    };

async function access(change?: Change): Promise<Access> {
  const response = await authenticatedRestFetch(
    "/api/v1/phone-access",
    change && {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(change),
    },
  );
  if (response.status === 400 && change?.action === "register")
    throw new Error("Enter only your domain, such as example.com.");
  if (response.status === 409 || response.status === 412)
    throw new Error("The address or sign-in rules changed. Review them again.");
  if (!response.ok)
    throw new Error(
      response.status === 401 || response.status === 403
        ? "Open Web Console on the host computer and sign in to manage remote access."
        : "Check that Tunnel Manager is running and try again.",
    );
  return response.status === 204
    ? { protected: false, exposed: false }
    : response.json();
}

export function phoneLink(value?: string, local = false) {
  if (!value) return;
  try {
    const url = new URL(value);
    if (value !== url.origin && value !== url.origin + "/") return;
    const loopback = ["localhost", "127.0.0.1", "[::1]"].includes(url.hostname);
    if (
      local
        ? loopback && ["http:", "https:"].includes(url.protocol)
        : !loopback && url.protocol === "https:"
    )
      return url.href;
  } catch {
    return;
  }
}

function Illustration() {
  return (
    <div className="art" aria-hidden="true">
      <svg viewBox="0 0 740 300">
        <path
          className="wire"
          d="M342 93Q418 17 524 80"
          fill="none"
          stroke="#b5ffed"
          strokeWidth="2"
          strokeDasharray="6 4"
        />
        <circle cx="430" cy="52" r="22" fill="#a1ffe735" />
        <circle cx="430" cy="52" r="16" fill="#a1ffe7" />
        <LockKeyhole
          x="421"
          y="43"
          size={18}
          color="#113032"
          strokeWidth={2.3}
        />
      </svg>
    </div>
  );
}

function Guide() {
  return (
    <>
      <details>
        <summary>Already on the same Wi-Fi?</summary>
        <small>
          If this computer has a private HTTPS address your phone trusts, enter
          it directly on your phone. A localhost address only works on this
          computer.
        </small>
      </details>
    </>
  );
}

type Page =
  "home" | "help" | "connect" | "review" | "test" | "edit" | "stop" | "stopped";
const durations = ["1 hour", "8 hours", "24 hours", "Custom", "Never ends"];

export default function RemoteAccess({ open }: { open: boolean }) {
  const mobile = !!phonePlatform(navigator.userAgent, navigator.maxTouchPoints);
  if (!open || !distributionPolicy.phoneAccess) return null;
  if (mobile || !phoneLink(window.location.origin, true))
    return (
      <>
        <Guide />
        <HomeScreenGuide appName="Web Console" />
      </>
    );
  return <RemoteControls />;
}

function RemoteControls() {
  const client = useQueryClient();
  const key = [
    ...INTEGRATION_ACCOUNT_KEY,
    "phone-access",
    window.location.origin,
  ];
  const state = useQuery({
    queryKey: key,
    meta: { operation: "settings.phone_access.status" },
    queryFn: () => access(),
    retry: false,
    gcTime: 0,
    refetchInterval: (q) => (q.state.data?.cleanupPending ? 5000 : 30000),
  });
  const [page, setPage] = useState<Page>("home");
  // Polling can replace a lease while a confirmation is open.
  const [selectedLease, setSelectedLease] = useState<string>();
  const [domain, setDomain] = useState("");
  const [choice, setChoice] = useState("1 hour");
  const [custom, setCustom] = useState("");
  const [approval, setApproval] = useState("");
  const [copy, setCopy] = useState("");
  const [now, setNow] = useState(Date.now);
  const heading = useRef<HTMLHeadingElement>(null);
  const change = useMutation({
    meta: { operation: "settings.phone_access.change" },
    mutationFn: (request: Change) => access(request),
    onSuccess: (_, request) => {
      setApproval("");
      setCopy("");
      setPage(
        request.action === "register" || request.action === "repair"
          ? "connect"
          : request.action === "disable"
            ? "stopped"
            : request.action === "enable"
              ? "test"
              : "home",
      );
    },
    onSettled: () => client.invalidateQueries({ queryKey: key }),
  });
  const data = state.isError ? undefined : state.data;
  const lease = data?.leaseId;
  const deadline = Date.parse(data?.expiresAt ?? "");
  const expired = !!lease && !data?.untilStopped && !(deadline > now);
  const pending = data?.cleanupPending || expired;
  const active = !!lease || data?.exposed;
  const error = change.error ?? state.error;
  const busy = state.isFetching || change.isPending;
  const manager = phoneLink(data?.managerUrl, true);
  const ready = Boolean(data?.protected && data.review && data.policies?.length);
  const link =
    ready &&
    lease &&
    data.exposed &&
    !pending &&
    !change.isPending &&
    data.publicUrl === data.address &&
    phoneLink(data.publicUrl);
  const end = data?.untilStopped
    ? "Until you stop access"
    : Number.isFinite(deadline)
      ? "Ends " + new Date(deadline).toLocaleString()
      : "Expiry unknown";
  const customEnd = Date.parse(custom);
  const editing = page === "edit" && !!link && selectedLease === lease;
  const reviewing = editing || (page === "review" && !active && ready);
  const stop = lease && page === "stop" && selectedLease === lease;
  const go = (next: Page) => {
    change.reset();
    setNow(Date.now());
    setApproval("");
    setSelectedLease(next === "edit" || next === "stop" ? lease : undefined);
    setPage(next);
  };
  useEffect(() => {
    if (!change.isPending && page !== "home") heading.current?.focus();
  }, [page, change.isPending]);
  useEffect(() => {
    if (!lease && !reviewing) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [lease, reviewing]);
  const refresh = (
    <button
      disabled={busy}
      onClick={() => {
        change.reset();
        void state.refetch();
      }}
    >
      Check again
    </button>
  );
  const policies = (
    <div className="row">
      <span className="box">
        <LockKeyhole />
      </span>
      <div>
        <b>Public sign-in page</b>
        <small>{data?.address}</small>
        {data?.policies?.map((p, i) => (
          <small key={i}>{p}</small>
        ))}
      </div>
    </div>
  );
  const setup = manager && (
    <a
      href={new URL("/admin/settings?phone=web-console", manager).href}
      target="_blank"
      rel="noreferrer"
    >
      Set up Web Console in Tunnel Manager
    </a>
  );
  const off = !active && data && !pending;
  const connect = (
    <button className="primary" disabled={busy} onClick={() => go("connect")}>
      <Smartphone />
      Connect my phone
      <ArrowRight />
    </button>
  );
  const showHome = page === "home" && off;
  const showGuide = page === "help" || (!!link && !reviewing && !stop);
  return (
    <section className="wc-remote" aria-label="Remote access">
      {error && (
        <div role="alert" className="note">
          {error.message}
          {refresh}
        </div>
      )}
      {change.isPending ? (
        <div role="status">
          {change.variables.action === "disable"
            ? "Closing remote access…"
            : "Checking the address and sign-in rules…"}
        </div>
      ) : state.isLoading ? (
        <div role="status">Checking access…</div>
      ) : !data ? null : showHome ? (
        <>
          <div className="hero">
            <Illustration />
            <h1>Take Web Console with you</h1>
            <p>
              Use the same sessions and files on your phone, even away from
              home. Keep this computer awake.
            </p>
            <div className="actions">
              {connect}
              <button className="secondary" onClick={() => go("help")}>
                How it works
              </button>
            </div>
          </div>
          <div className="line">
            <LockKeyhole />
            Remote access is off
          </div>
          {manager && (
            <a className="line" href={manager} target="_blank" rel="noreferrer">
              <Network />
              Tunnel Manager · Open settings
              <ArrowRight />
            </a>
          )}
        </>
      ) : (
        <div className="stack">
          {!pending && page !== "home" && (
            <button disabled={change.isPending} onClick={() => go("home")}>
              <ArrowLeft />
              Back
            </button>
          )}
          {(reviewing || page === "connect" || page === "test") && (
            <div className="rail">
              {["Connect", "Review", "Phone test"].map((label, i) => (
                <span
                  key={label}
                  className={
                    i <= (reviewing ? 1 : active ? 2 : 0) ? "past" : ""
                  }
                >
                  {label}
                </span>
              ))}
            </div>
          )}
          {pending ? (
            <>
              <h1>Closing remote access</h1>
              <p>
                Cleanup is pending. Treat this address as reachable until Tunnel
                Manager confirms removal.
              </p>
              {lease && (
                <button
                  disabled={busy}
                  className="danger"
                  onClick={() =>
                    change.mutate({ action: "disable", leaseId: lease })
                  }
                >
                  Retry cleanup
                </button>
              )}
              {refresh}
            </>
          ) : stop ? (
            <>
              <h1 ref={heading} tabIndex={-1}>
                Stop remote access?
              </h1>
              <p>
                Web Console will stop accepting connections at this address.
                Your local work stays open.
              </p>
              <button
                className="danger"
                disabled={busy}
                onClick={() =>
                  change.mutate({ action: "disable", leaseId: lease })
                }
              >
                Stop now
              </button>
            </>
          ) : reviewing ? (
            <>
              <h1 ref={heading} tabIndex={-1}>
                {editing ? "Edit expiry" : "Allow access to Web Console?"}
              </h1>
              <p>
                Your phone will be able to run commands and use files with your
                account’s permissions.
              </p>
              {policies}
              <label>
                <input
                  type="checkbox"
                  checked={approval === data.review}
                  onChange={(e) =>
                    setApproval(e.target.checked ? (data.review ?? "") : "")
                  }
                />{" "}
                I checked that only the intended accounts can sign in.
              </label>
              <fieldset>
                <legend>Access duration</legend>
                <div className="choices">
                  {durations.map((d) => (
                    <button
                      key={d}
                      aria-pressed={choice === d}
                      onClick={() => setChoice(d)}
                    >
                      {d}
                    </button>
                  ))}
                </div>
                {choice === "Custom" && (
                  <label>
                    End date and time ·{" "}
                    {Intl.DateTimeFormat().resolvedOptions().timeZone}
                    <input
                      type="datetime-local"
                      value={custom}
                      onChange={(e) => setCustom(e.target.value)}
                      required
                    />
                  </label>
                )}
                <small role="status">
                  {choice === "Never ends"
                    ? "Your phone can run commands whenever Web Console is online until you stop access."
                    : choice === "Custom" && !(customEnd > now)
                      ? "Choose a future date and time."
                      : "Ends " +
                        new Date(
                          choice === "Custom"
                            ? customEnd
                            : now + parseInt(choice) * 3600000,
                        ).toLocaleString(undefined, {
                          dateStyle: "medium",
                          timeStyle: "short",
                        })}
                </small>
              </fieldset>
              <div className="actions">
                <button
                  className="primary"
                  disabled={
                    busy ||
                    !approval ||
                    approval !== data.review ||
                    (choice === "Custom" && !(customEnd > now))
                  }
                  onClick={() =>
                    change.mutate({
                      action: editing ? "edit" : "enable",
                      leaseId: lease,
                      review: approval,
                      ...(choice === "Never ends"
                        ? { untilStopped: true }
                        : choice === "Custom"
                          ? { expiresAt: new Date(customEnd).toISOString() }
                          : { hours: parseInt(choice) }),
                    })
                  }
                >
                  {editing
                    ? "Save expiry"
                    : choice === "Never ends"
                      ? "Allow until I stop access"
                      : "Open protected website"}
                  <ArrowRight />
                </button>
                <button disabled={busy} onClick={() => go("home")}>
                  Cancel
                </button>
              </div>
            </>
          ) : active ? (
            <>
              {link ? (
                <>
                  <h1 ref={heading} tabIndex={-1}>
                    {page === "test"
                      ? "Try it away from Wi-Fi"
                      : "Access is on"}
                  </h1>
                  <p>
                    {page === "test"
                      ? "Turn off Wi-Fi on your phone, then open the address below and sign in."
                      : "Test from your phone before leaving home."}
                  </p>
                  {policies}
                  <button
                    className="row"
                    onClick={() => {
                      setChoice(data.untilStopped ? "Never ends" : "1 hour");
                      go("edit");
                    }}
                  >
                    <span className="box">
                      <Clock />
                    </span>
                    <span>
                      Edit expiry<small>{end}</small>
                    </span>
                  </button>
                  <QRCodeSVG
                    value={link}
                    size={144}
                    marginSize={4}
                    title="Open Web Console on your phone"
                  />
                  <small>This code contains only the address.</small>
                  <button
                    onClick={async () => {
                      try {
                        await navigator.clipboard.writeText(link);
                        setCopy("Address copied");
                      } catch {
                        setCopy("Select the address above to copy it.");
                      }
                    }}
                  >
                    Copy address
                  </button>
                  <small role="status">{copy}</small>
                </>
              ) : (
                <>
                  <h1>Web Console may be exposed</h1>
                  <p>
                    {lease
                      ? "Sign-in protection could not be verified. Stop access before checking the address and sign-in rules."
                      : "Another operator or service controls this address. Check its sign-in rules in Tunnel Manager."}
                  </p>
                  {setup}
                  {refresh}
                </>
              )}
              {lease && (
                <button
                  className="danger"
                  disabled={change.isPending}
                  onClick={() => go("stop")}
                >
                  {link ? "Stop access" : "Close exposed link"}
                </button>
              )}
            </>
          ) : page === "help" ? (
            <>
              <h1 ref={heading} tabIndex={-1}>
                How it works
              </h1>
              <p>
                This computer runs Web Console. Your phone signs in to a
                protected address.
              </p>
              <div className="row">
                <Network />
                Connect your domain through Cloudflare and require sign-in.
              </div>
              <div className="row">
                <Clock />
                Choose how long access lasts. Review who gets access, then test
                over mobile data.
              </div>
              {connect}
            </>
          ) : page === "stopped" ? (
            <>
              <h1 ref={heading} tabIndex={-1}>
                Remote access stopped
              </h1>
              <p>Local work continues on this computer.</p>
            </>
          ) : data.portChange ? (
            <>
              <h1 ref={heading} tabIndex={-1}>
                Web Console moved to a new port
              </h1>
              <p>{data.address}</p>
              <p>
                Update the saved address from local port {data.portChange.saved}{" "}
                to {data.portChange.current}. Access stays off until you review
                the sign-in rules and allow access.
              </p>
              <button
                className="primary"
                disabled={busy}
                onClick={() => {
                  if (data.portChange)
                    change.mutate({ action: "repair", review: data.portChange.review });
                }}
              >
                Update saved port
              </button>
              {refresh}
            </>
          ) : data.canRegister ? (
            <>
              <h1 ref={heading} tabIndex={-1}>
                Set up Cloudflare
              </h1>
              <p>
                Connect your own domain. Saving an address leaves access off.
              </p>
              {setup}
              <label>
                Your Cloudflare domain
                <input
                  type="text"
                  autoComplete="off"
                  value={domain}
                  placeholder="example.com"
                  onChange={(e) => setDomain(e.target.value)}
                />
              </label>
              <small>
                web-console.{domain.trim().toLowerCase() || "example.com"}
              </small>
              <div className="actions">
                <button
                  className="primary"
                  disabled={!domain.trim() || busy}
                  onClick={() =>
                    change.mutate({ action: "register", domain: domain.trim() })
                  }
                >
                  Save address
                </button>
              </div>
            </>
          ) : ready ? (
            <>
              <h1 ref={heading} tabIndex={-1}>
                Ready for your review
              </h1>
              <p>Access is still off. We checked the sign-in rules.</p>
              {policies}
              <button className="primary" onClick={() => go("review")}>
                Review access
                <ArrowRight />
              </button>
            </>
          ) : (
            <>
              <h1 ref={heading} tabIndex={-1}>
                Protect the address first
              </h1>
              <p>{data.address}</p>
              {setup}
              <div className="row">
                <LockKeyhole />
                In Cloudflare Access, restrict this address to your account.
                Keep the public route off.
              </div>
              <a
                href="https://one.dash.cloudflare.com/"
                target="_blank"
                rel="noreferrer"
              >
                Open Cloudflare Access
              </a>
              {refresh}
            </>
          )}
          {showGuide && <Guide />}
        </div>
      )}
      {showGuide && (
        <details>
          <summary>Add to Home Screen</summary>
          <HomeScreenGuide appName="Web Console" />
        </details>
      )}
    </section>
  );
}
