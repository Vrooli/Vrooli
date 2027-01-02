import { useState, useEffect } from "react";
import {
  FileText,
  PenLine,
  Image,
  Video,
  Bot,
  Monitor,
  Mail,
  FileCheck2,
  ChartSpline,
  ShoppingBag,
  Tabs,
  ChevronRight,
  Blank,
  B,
  Radio,
  Hint,
  Mark,
  RefreshCw,
  KeyRound,
  Bell,
  CheckCircle2,
  Unplug,
  ArrowUpRight,
} from "./shared";
import { SRow } from "./settingsControls";
import { request } from "./request";

export function integration(name) {
  return request("/settings/integration?name=" + encodeURIComponent(name));
}

export const services = [
  [
    "Content Desk",
    FileText,
    "Reuse approved content",
    "Reads draft previews and the caption revision you select.",
    "Existing drafts keep their text. Copying from Content Desk pauses.",
  ],
  [
    "Prose Studio",
    PenLine,
    "Edit a caption",
    "Copy your caption into Prose Studio and paste the revision back here.",
    "Write captions here until you reconnect.",
  ],
  [
    "Graphics Studio",
    Image,
    "Create or revise artwork",
    "Open Graphics Studio and paste the exported image link into your post.",
    "Saved artwork stays in place. Studio edits pause.",
  ],
  [
    "Video Studio",
    Video,
    "Trim and select clips",
    "Open Video Studio and paste the exported clip link into your post.",
    "Saved clips stay attached. New video edits pause.",
  ],
  [
    "Agent Manager",
    Bot,
    "Analyze a launch or draft a reply",
    "Saves the public post and optional comment in a task for your review.",
    "New agent tasks pause. Local reply suggestions stay available.",
  ],
  [
    "Device Control",
    Monitor,
    "Review browser access",
    "Preview public comments and views from a completed execution you select.",
    "Manual imports and handoffs still work.",
  ],
  [
    "Secrets Manager",
    KeyRound,
    "Handle protected sign-in",
    "Manage credentials in Secrets Manager. Never copy passwords into a post.",
    "Complete sign-in yourself in the dedicated browser.",
  ],
  [
    "Vrooli Mail",
    Mail,
    "Verify an approved sign-in",
    "Review verification messages directly in Vrooli Mail. Channel Manager cannot read your mailbox.",
    "Enter verification codes yourself in the browser.",
  ],
  [
    "Asset Studio",
    FileCheck2,
    "Verify released media",
    "Searches released media metadata and checks the selected release before scheduling.",
    "Handoffs with a release reference will pause. Drafts and public posts stay intact.",
  ],
  [
    "Site analytics",
    ChartSpline,
    "Check tagged visits and confirmed live orders",
    "Uses the site’s metrics reader. No customer records.",
    "Results will show the last saved visits and actions.",
  ],
  [
    "Offer Desk",
    ShoppingBag,
    "Review offers",
    "Check which offers are active. Sales are confirmed by Site analytics.",
    "Open Offer Desk directly to review offers.",
  ],
];
export function Integrations({ prefs, open, jump }) {
  const [filter, F] = useState("All"),
    [q, Q] = useState("");
  const groups = [
    ["Creative work", 0, 4],
    ["Agents & browser access", 4, 8],
    ["Release checks & results", 8, 11],
  ];
  const results = groups.map(([n, a, b]) => [
    n,
    services
      .slice(a, b)
      .filter(
        ([name, , t]) =>
          (filter === "All" || prefs.apps[name] === (filter === "Enabled")) &&
          (name + " " + t).toLowerCase().includes(q.toLowerCase().trim()),
      ),
  ]);
  return (
    <div className="sf-stack sf-in">
      <div className="cn-top">
        <Tabs items={["All", "Enabled", "Available"]} v={filter} set={F} />
        <input
          aria-label="Filter integrations"
          value={q}
          onChange={(e) => Q(e.target.value)}
          placeholder="Find an app"
        />
      </div>
      {results.map(
        ([title, items]) =>
          items.length > 0 && (
            <section key={title}>
              <h2>{title}</h2>
              <div className="sf-lines">
                {items.map(([name, I, t]) => (
                  <button
                    key={name}
                    className="sf-row"
                    aria-label={name}
                    onClick={() => open("integrate", name)}
                  >
                    <span
                      className={
                        "cn-icon cn-" + services.findIndex((x) => x[0] === name)
                      }
                    >
                      <I />
                    </span>
                    <span className="grow">
                      <b>{name}</b>
                      <small>{t}</small>
                    </span>
                    <span
                      className={
                        "cn-state " + (prefs.apps[name] ? "cn-on" : "")
                      }
                    >
                      {prefs.apps[name] ? "Enabled" : "Connect"}
                    </span>
                    <ChevronRight />
                  </button>
                ))}
              </div>
            </section>
          ),
      )}
      {!results.some(([, l]) => l.length) && (
        <Blank>
          No matching apps
          <B
            cls="link"
            onClick={() => {
              Q("");
              F("All");
            }}
          >
            Show all
          </B>
        </Blank>
      )}
      <div className="sf-lines">
        <SRow
          icon={Radio}
          label="Social accounts"
          detail="Review channel identities and manual handoffs"
          next={() => jump("publishing")}
        />
        <SRow
          icon={Bell}
          label="Notification Hub"
          detail="Manage alerts and paired devices"
          next={() => jump("notifications")}
        />
      </div>
    </div>
  );
}
export function MissingApp({ name, open }) {
  return (
    <>
      <Hint warn>
        {name} is disconnected. Your draft and scheduled reminders are safe.
      </Hint>
      <B cls="line" onClick={() => open("integrate", name)}>
        Review {name}
      </B>
    </>
  );
}
export function ConnectionDetail({ prefs, name, dismiss, save, s }) {
  const [phase, P] = useState(""),
    item = services.find((x) => x[0] === name),
    [, Icon, desc, read, consequence] = item,
    on = prefs.apps[name];
  const needs = name === "Vrooli Mail" && !prefs.apps["Secrets Manager"],
    drop = name === "Secrets Manager" && prefs.apps["Vrooli Mail"];
  const sub = services.indexOf(item);
  const [check, setCheck] = useState({}),
    [revision, refresh] = useState(0);
  useEffect(() => {
    let current = true;
    setCheck({ busy: true });
    integration(name)
      .then((status) => {
        if (current) setCheck(status);
      })
      .catch(() => {
        if (current) setCheck({ ready: false });
      });
    return () => {
      current = false;
    };
  }, [name, revision]);
  function apply() {
    save(
      {
        apps: {
          ...prefs.apps,
          [name]: !on,
          ...(drop ? { "Vrooli Mail": false } : {}),
        },
      },
      (on ? "Disconnected " : "Enabled ") +
        name +
        (drop ? " and Vrooli Mail" : ""),
    );
    P("done");
  }
  return (
    <>
      <div className="cn-path">
        <span>
          <Mark />
        </span>
        <i />
        {on ? <CheckCircle2 /> : <Unplug />}
        <i />
        <span className={"cn-icon cn-" + sub}>
          <Icon />
        </span>
      </div>
      <div className="cn-title">
        <h3>{name}</h3>
        <small>{desc}</small>
      </div>
      {phase === "done" ? (
        <>
          <Hint>
            {name} {on ? "enabled" : "disconnected"}.{" "}
            {on ? "No data was sent." : consequence}
          </Hint>
          <B cls="primary" onClick={dismiss}>
            Done
          </B>
        </>
      ) : phase === "confirm" ? (
        <>
          <h3>
            {on ? "Disconnect " + name + "?" : "Allow access for " + name + "?"}
          </h3>
          <p>{on ? consequence : read}</p>
          {drop && (
            <Hint warn>
              Vrooli Mail will disconnect too. Verification requires Secrets
              Manager.
            </Hint>
          )}
          <small>
            Applies to this Channel Manager workspace. Your other apps and
            public accounts won’t change.
          </small>
          <B cls="primary" onClick={apply}>
            {on ? "Confirm disconnect" : "Confirm connection"}
          </B>
          <B cls="line" onClick={() => P("")}>
            Cancel
          </B>
        </>
      ) : (
        <>
          <div className="sf-lines">
            <SRow
              label={on ? "Enabled" : "Available"}
              detail={
                check.busy
                  ? "Checking service…"
                  : check.ready
                    ? "Service responded to a health check."
                    : "Service unavailable. Open the app and retry."
              }
            />
            <SRow label="What it can use" detail={read} />
          </div>
          {sub >= 4 && sub < 8 && (
            <Hint>
              Connection alone never approves a browser action, publication or
              paid request.
            </Hint>
          )}
          {name === "Asset Studio" && (
            <small>
              {s.posts.filter((x) => x.st === "Scheduled" && x.released).length}{" "}
              scheduled posts in this campaign use release references.
            </small>
          )}
          {name === "Device Control" && (
            <small>
              Review paid browser usage separately in Plan & credits.
            </small>
          )}
          {needs && (
            <Hint warn>
              Enable Secrets Manager first to review protected sign-in.
            </Hint>
          )}
          {check.url && (
            <a
              className="btn link"
              href={check.url}
              target="_blank"
              rel="noopener noreferrer"
            >
              Open {name}
              <ArrowUpRight />
            </a>
          )}
          <B
            cls={on ? "primary" : "line"}
            disabled={check.busy}
            onClick={() => refresh((n) => n + 1)}
          >
            <RefreshCw />
            {check.busy ? "Checking…" : "Test connection"}
          </B>
          <B
            cls={on ? "line" : "primary"}
            disabled={needs || (!on && !check.ready)}
            onClick={() => P("confirm")}
          >
            {on ? "Disconnect" : "Connect"} {name}
          </B>
          <small>
            Enabling this app allows handoffs here. The app checks your
            permissions separately.
          </small>
        </>
      )}
    </>
  );
}
