import React, { useState, useRef, useEffect } from "react";
import {
  CalendarClock,
  ShieldCheck,
  ChevronRight,
  B,
  Search,
  X,
  Mark,
  ArrowLeft,
  Blank,
  sky,
  PenLine,
  Radio,
  Check,
  Sun,
  Monitor,
} from "./shared";
import {
  CircleUserRound,
  Bell,
  Palette,
  Wallet,
  Blocks,
  Home,
  Moon,
  Coins,
  Building2,
} from "lucide-react";
import { Alerts } from "./alerts";
import { services, Integrations } from "./connections";
import { Funding, useBilling } from "./funding";
import { SRow, LocalToggle } from "./settingsControls";
import { PrivateProfile, Monogram } from "./PrivateProfile";
import { Publishing, Privacy } from "./WorkspaceSettings";
export { initials } from "./PrivateProfile";
export { SRow, LocalToggle, Monogram };
export const sections = [
  ["home", "Overview", Home, "all settings"],
  [
    "profile",
    "My profile",
    CircleUserRound,
    "local profile display name avatar color time zone timezone operator clock",
  ],
  [
    "notifications",
    "Notifications",
    Bell,
    "alerts reminders notification hub quiet hours devices replies post approvals publishing issues account access new conversations credit warnings phone reconnect minimum urgency",
  ],
  [
    "appearance",
    "Appearance",
    Palette,
    "dark light display language theme accessibility motion",
  ],
  [
    "billing",
    "Plan & credits",
    Wallet,
    "usage subscription wallet billing receipts invoices payments spending monthly limit balance shared credits business account owner sign out sign in top up add credits renewal cancel",
  ],
  [
    "integrations",
    "Integrations",
    Blocks,
    "connections agents access permissions chrome studios mail device control authentication dedicated browser apps secrets",
  ],
  [
    "publishing",
    "Publishing",
    CalendarClock,
    "pause approvals channels scheduling limits cadence accounts",
  ],
  [
    "privacy",
    "Privacy & activity",
    ShieldCheck,
    "data security access history account sign out logs",
  ],
];

export function defaults() {
  return {
    name: "Local operator",
    colour: 0,
    zone: Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC",
    theme: "Light",
    still: false,
    lang: "English",
    gap: 30,
    apps: Object.fromEntries(services.map(([name]) => [name, false])),
  };
}
export function Preferences(props) {
  const { prefs, jump, section: key, previous, leave, s } = props;
  const [q, Q] = useState(""),
    head = useRef(null),
    input = useRef(),
    [dialog, D] = useState(false);
  const home = key === "home",
    title = home ? "Settings" : sections.find((x) => x[0] === key)[1];
  const label =
    previous === "Profile" ? s.accounts[props.idx]?.p || "Channels" : previous;
  function back() {
    if (q) {
      Q("");
      return;
    }
    if (home) leave();
    else jump("home");
  }
  function goto(k) {
    Q("");
    jump(k);
  }
  useEffect(() => {
    if (document.hasFocus() && !document.querySelector("dialog[open]"))
      head.current?.focus({ preventScroll: true });
    window.scrollTo(0, 0);
  }, [key]);
  useEffect(() => {
    function keydown(e) {
      if (document.querySelector("dialog[open]")) return;
      if (e.key === "Escape") {
        e.preventDefault();
        back();
      } else if (
        e.key === "/" &&
        !e.ctrlKey &&
        !e.metaKey &&
        !e.altKey &&
        input.current?.offsetWidth &&
        document.activeElement !== input.current
      ) {
        e.preventDefault();
        input.current.focus();
      }
    }
    window.addEventListener("keydown", keydown);
    return () => window.removeEventListener("keydown", keydown);
  });
  const match = sections.filter(
    ([k, n, , t]) =>
      k !== "home" &&
      (
        n +
        " " +
        t +
        (k === "integrations" ? " " + Object.keys(prefs.apps).join(" ") : "")
      )
        .toLowerCase()
        .includes(q.trim().toLowerCase()),
  );
  const navItem = ([k, n, I]) => (
    <B
      key={k}
      aria-current={k === key ? "page" : undefined}
      cls={k === key ? "here" : ""}
      onClick={() => goto(k)}
    >
      <I />
      {n}
    </B>
  );
  const units = [
    ["Personal", 1, 4],
    ["Workspace", 4, 8],
  ];
  const billing = useBilling(),
    info = billing.info;
  const ready = Object.values(prefs.apps).filter(Boolean).length,
    accounts = s.accounts.filter((a) => a.mode !== "Retired");
  const summary = {
    profile: "Name, avatar and time zone",
    notifications: "Alert rules · Notification Hub",
    appearance:
      prefs.theme + " · " + (prefs.still ? "Reduced motion" : prefs.lang),
    billing: info.detail,
    integrations:
      ready + " enabled · " + (services.length - ready) + " available",
    publishing:
      (s.paused ? "Handoffs paused" : "Manual handoff") +
      " · " +
      prefs.gap +
      " min spacing",
    privacy: "Data sharing and recent changes",
  };
  const entry = ([k, n, I]) => (
    <SRow
      key={k}
      icon={I}
      label={n}
      aria-label={n}
      detail={summary[k]}
      next={() => goto(k)}
    />
  );
  const search = (
    <div className="sf-search">
      <Search />
      <input
        ref={input}
        aria-label="Search settings"
        placeholder="Search settings"
        value={q}
        onChange={(e) => Q(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && match.length) goto(match[0][0]);
        }}
      />
      {q ? (
        <B
          aria-label="Clear search"
          onClick={() => {
            Q("");
            input.current.focus();
          }}
        >
          <X />
        </B>
      ) : (
        <kbd>/</kbd>
      )}
    </div>
  );
  const panel = {
    profile: PrivateProfile,
    notifications: Alerts,
    appearance: Appearance,
    billing: Funding,
    integrations: Integrations,
    publishing: Publishing,
    privacy: Privacy,
  }[key];
  return (
    <div className="sf">
      <aside className={home ? "sf-parent" : ""}>
        <div className="brand">
          <Mark />
          Channel Manager
        </div>
        {home ? (
          props.navigation()
        ) : (
          <>
            <B cls="sf-exit" onClick={leave}>
              <ArrowLeft />
              Back to {label}
            </B>
            <nav aria-label="Settings">
              {navItem(sections[0])}
              {units.map(([n, a, b]) => (
                <React.Fragment key={n}>
                  <div className="cap">{n}</div>
                  {sections.slice(a, b).map(navItem)}
                </React.Fragment>
              ))}
            </nav>
            <div className="bottom">
              <B cls="profile" onClick={() => goto("profile")}>
                <Monogram prefs={prefs} />
                <span>
                  {prefs.name}
                  <small>Local profile</small>
                </span>
              </B>
            </div>
          </>
        )}
      </aside>
      <main>
        <div className={"wrap sf-wrap " + (home ? "sf-home" : "")}>
          <div className="sf-top">
            <B
              cls="sf-back"
              aria-label={home ? "Back to " + label : "All settings"}
              onClick={back}
            >
              <ArrowLeft />
            </B>
            <h1 tabIndex="-1" ref={head}>
              {title}
            </h1>
            {search}
          </div>
          {q ? (
            <div className="sf-lines sf-hits">
              {match.map(entry)}
              {!match.length && (
                <Blank>
                  No matching settings
                  <B cls="link" onClick={() => Q("")}>
                    Clear search
                  </B>
                </Blank>
              )}
            </div>
          ) : home ? (
            <div className="sf-in">
              <div className="sf-hero">
                <div
                  className="sf-cover"
                  style={{ "--art": "url(" + sky + ")" }}
                >
                  <Monogram prefs={prefs} large />
                  <div>
                    <div className="cap">Local profile</div>
                    <h2>{prefs.name}</h2>
                    <B
                      cls="link"
                      onClick={() => {
                        D(true);
                        goto("profile");
                      }}
                    >
                      Edit profile <PenLine />
                    </B>
                  </div>
                </div>
                <div className="sf-meter">
                  {[
                    [Building2, info.who, info.role, "billing"],
                    [Coins, info.amount, "Shared credits", "billing"],
                    [
                      Radio,
                      accounts.length +
                        " channel" +
                        (accounts.length === 1 ? "" : "s"),
                      "Social accounts",
                      "publishing",
                    ],
                  ].map(([I, n, d, k]) => (
                    <button key={d} onClick={() => goto(k)}>
                      <I />
                      <span>
                        <small>{d}</small>
                        <strong>{n}</strong>
                      </span>
                      <ChevronRight />
                    </button>
                  ))}
                </div>
              </div>
              <div className="sf-groups">
                {units.map(([n, a, b]) => (
                  <div key={n}>
                    <h2>{n}</h2>
                    <div className="sf-lines">
                      {sections.slice(a, b).map(entry)}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          ) : (
            React.createElement(panel, {
              ...props,
              editing: dialog,
              resetEdit: () => D(false),
              billing,
              key,
            })
          )}
        </div>
      </main>
    </div>
  );
}
function Appearance({ prefs, save }) {
  return (
    <div className="sf-stack sf-in">
      <section>
        <h2>Theme</h2>
        <div className="sf-looks">
          {[
            [Sun, "Light"],
            [Moon, "Dark"],
            [Monitor, "System"],
          ].map(([I, n]) => (
            <button
              key={n}
              aria-pressed={prefs.theme === n}
              onClick={() => save({ theme: n })}
            >
              <span className={"sf-swatch sf-" + n}>
                <i />
                <i />
                <i />
              </span>
              <span>
                <I />
                {n}
                {prefs.theme === n && <Check />}
              </span>
            </button>
          ))}
        </div>
      </section>
      <div className="sf-lines">
        <SRow
          label="Reduce motion"
          detail="Skip transitions and illustration movement. System accessibility preferences always apply."
        >
          <LocalToggle
            value={prefs.still}
            set={(still) => save({ still })}
            label="Reduce motion"
          />
        </SRow>
      </div>
      <section>
        <h2>Language</h2>
        <div className="sf-lines">
          {[["English", "Interface language"]].map(([n, t]) => (
            <SRow key={n} label={n} detail={t}>
              {n === prefs.lang && <Check />}
            </SRow>
          ))}
        </div>
      </section>
    </div>
  );
}
