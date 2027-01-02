import { useState, useRef, useEffect } from "react";
import {
  ClipboardCheck,
  CalendarClock,
  Link2,
  MessagesSquare,
  Activity,
  Mark,
  Sheet,
  sky,
  B,
  ArrowUpRight,
  CloudOff,
  RefreshCw,
  ChevronLeft,
  ChevronRight,
  Pause,
  Check,
  MonitorSmartphone,
} from "./shared";
import { SRow, LocalToggle } from "./settingsControls";
import { integration } from "./connections";
import { request } from "./request";
import manifest from "../../../.vrooli/notifications.json";

export function effectiveAlerts(preferences) {
  const enabled = [],
    minimum = {},
    channels = {};
  const source = preferences.find((p) => p.category === "");
  for (const category of manifest.categories) {
    const id = category.key;
    const rule = preferences.find((p) => p.category === id) ?? source;
    if (rule?.enabled ?? category.defaultEnabled) enabled.push(id);
    minimum[id] = rule ? rule.min_urgency || "low" : category.defaultMinUrgency;
    channels[id] = rule?.channel_override ?? "";
  }
  return { enabled, minimum, channels };
}
const cmUrgencies = ["low", "normal", "high", "critical"];
const cmUrgencyLabels = [
  "All levels",
  "Normal & up",
  "High & up",
  "Critical only",
];
export function Alerts({ flash, s, prefs, save }) {
  const [a, setAlerts] = useState(() => effectiveAlerts([])),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(true),
    [revision, reload] = useState(0),
    [linkRevision, refreshLink] = useState(0),
    [link, setLink] = useState("");
  const offline = !!error;
  useEffect(() => {
    let active = true;
    setBusy(true);
    request("/settings/alerts")
      .then((data) => {
        if (active) {
          setAlerts(effectiveAlerts(data.preferences));
          setError("");
        }
      })
      .catch((err) => {
        if (active) setError(err.message);
      })
      .finally(() => {
        if (active) setBusy(false);
      });
    return () => {
      active = false;
    };
  }, [revision]);
  useEffect(() => {
    let active = true;
    setLink("");
    integration("Notification Hub")
      .then((status) => {
        if (active) setLink(status.url);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [linkRevision]);
  const account = s.accounts[0],
    draft = s.posts.find((p) => p.st === "Review");
  const examples = [
    {
      id: "review",
      Icon: ClipboardCheck,
      name: "Post approvals",
      description: "A draft is ready for review.",
      level: "normal",
      title: "Ready for review",
      body:
        draft && draft.name?.length < 52 && s.accounts[draft.a]
          ? "Review “" + draft.name + "” for " + s.accounts[draft.a].p + "."
          : "Review your latest draft before scheduling.",
    },
    {
      id: "publishing",
      Icon: CalendarClock,
      name: "Publishing issues",
      description: "A post is on hold or its status is unclear.",
      level: "high",
      title: "Did your post go live?",
      body: "Check the public account before you try publishing again.",
    },
    {
      id: "account",
      Icon: Link2,
      name: "Account access",
      description: "An account needs attention to resume posting.",
      level: "high",
      title: "Posting paused",
      body:
        "Reconnect " + (account?.p || "your account") + " to resume posting.",
    },
    {
      id: "replies",
      Icon: MessagesSquare,
      name: "New conversations",
      description: "A comment or question arrives in your inbox.",
      level: "normal",
      title: "New question in your inbox",
      body: "Open the conversation to read and reply.",
    },
    {
      id: "credits",
      Icon: Activity,
      name: "Credit warnings",
      description: "You approach or reach a credit limit.",
      level: "normal",
      title: "Approaching your credit limit",
      body: "Review usage before your next assisted task.",
    },
  ];
  const [preview, setPreview] = useState(0),
    [sheet, setSheet] = useState(""),
    [failed, setFailed] = useState(null);
  const retryAction = useRef(null),
    returnTo = useRef(null);
  useEffect(() => {
    if (failed) retryAction.current?.focus();
    else if (returnTo.current) {
      returnTo.current.focus({ preventScroll: true });
      returnTo.current = null;
    }
  }, [failed]);
  const sample = examples[preview],
    isMuted = !a.enabled.includes(sample.id);
  const threshold = a.minimum[sample.id],
    low = cmUrgencies.indexOf(sample.level) < cmUrgencies.indexOf(threshold);
  const outcome = !prefs.deliverAlerts
    ? "Preview · Workspace alerts paused"
    : offline
      ? "Showing category defaults"
      : busy
        ? "Checking preferences…"
        : isMuted
          ? "Muted · Category is off"
          : low
            ? "Muted · Requires " + threshold + " urgency"
            : "Included in your alerts";
  async function change(i, patch) {
    const { id, name } = examples[i];
    const next = { ...a, ...patch };
    setPreview(i);
    setBusy(true);
    returnTo.current = document.activeElement;
    try {
      await request("/settings/alerts", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          category: id,
          enabled: next.enabled.includes(id),
          min_urgency: next.minimum[id],
          channel_override: a.channels[id],
        }),
      });
      setFailed(null);
      setAlerts(next);
      flash(
        name +
          " · " +
          (patch.enabled
            ? next.enabled.includes(id)
              ? "On"
              : "Off"
            : cmUrgencyLabels[cmUrgencies.indexOf(next.minimum[id])]),
      );
    } catch (err) {
      setFailed({ i, patch, message: err.message });
    } finally {
      setBusy(false);
    }
  }
  function retry() {
    return change(failed.i, failed.patch);
  }
  function banner() {
    return (
      <div className="cmna-notice">
        <span className="cmna-logo">
          <Mark />
        </span>
        <div>
          <div className="cmna-source">
            Channel Manager <span>{sample.level} urgency</span>
          </div>
          <b>{sample.title}</b>
          <div className="cmna-copy">{sample.body}</div>
        </div>
      </div>
    );
  }
  function hub() {
    return (
      <Sheet title="Notification Hub" close={() => setSheet("")}>
        <div className="body cmna-hub">
          <small>Delivery preview · No notifications will be sent.</small>
          <div
            className="cmna-sky"
            style={{ backgroundImage: "url(" + sky + ")" }}
          >
            {banner()}
          </div>
          <div>
            <h3>Devices & quiet hours</h3>
            <small>
              Notification Hub applies delivery rules across your apps. Open it
              to manage quiet hours and pair your devices.
            </small>
          </div>
          {link ? (
            <a
              className="btn primary"
              href={link}
              target="_blank"
              rel="noopener noreferrer"
            >
              Open Notification Hub <ArrowUpRight />
            </a>
          ) : (
            <div role="status">
              No link to Notification Hub is available.
              <B
                cls="link"
                onClick={() => refreshLink((n) => n + 1)}
                disabled={busy}
              >
                Retry
              </B>
            </div>
          )}
        </div>
      </Sheet>
    );
  }
  return (
    <div className="cmna-page sf-in">
      {offline && !failed && (
        <div className="cmna-error" role="status">
          <CloudOff />
          <div>
            <b>Couldn’t read alert preferences</b>
            <small>{error}</small>
            <B
              cls="link"
              onClick={() => {
                reload((n) => n + 1);
                refreshLink((n) => n + 1);
              }}
            >
              <RefreshCw />
              Retry
            </B>
          </div>
        </div>
      )}
      <div className="cmna-sky" style={{ backgroundImage: "url(" + sky + ")" }}>
        <div className="cmna-caption">
          <b>Alert preview</b>
          <div className="cmna-pager">
            <B
              aria-label="Previous example"
              onClick={() =>
                setPreview((preview + examples.length - 1) % examples.length)
              }
            >
              <ChevronLeft />
            </B>
            <span>
              {preview + 1} / {examples.length}
            </span>
            <B
              aria-label="Next example"
              onClick={() => setPreview((preview + 1) % examples.length)}
            >
              <ChevronRight />
            </B>
          </div>
        </div>
        <div className="cmna-example" aria-live="polite" aria-atomic="true">
          {banner()}
          <div className="cmna-verdict">
            {isMuted || low ? <Pause /> : <Check />}
            {outcome}
          </div>
        </div>
      </div>
      <div className="sf-lines">
        <SRow
          label="Workspace alerts"
          detail="Send private notices about reviews, publishing issues, account access and new conversations through Notification Hub. No captions or customer details are sent."
        >
          <LocalToggle
            label="Workspace alerts"
            value={!!prefs.deliverAlerts}
            set={(deliverAlerts) =>
              save(
                { deliverAlerts },
                deliverAlerts
                  ? "Enabled workspace alerts"
                  : "Paused workspace alerts",
              )
            }
          />
        </SRow>
      </div>
      <div className="cmna-head">
        <div>
          <h3>My alerts</h3>
          <small>Across all your campaigns.</small>
        </div>
        <B cls="link" onClick={() => setSheet("hub")}>
          Notification Hub <ArrowUpRight />
        </B>
      </div>
      <div className="cmna-list">
        <div className="cmna-columns">
          <span>Category</span>
          <span>Minimum urgency</span>
          <span>Alerts</span>
        </div>
        {examples.map(({ id, name, description, Icon }, i) => {
          const on = a.enabled.includes(id),
            minimum = a.minimum[id],
            issue = failed?.i === i;
          return (
            <div key={id} className="cmna-group">
              <div className="cmna-rule">
                <div className="cmna-name">
                  <Icon />
                  <div>
                    <b>{name}</b>
                    <small>{description}</small>
                  </div>
                </div>
                <label className="cmna-floor">
                  <span>Minimum urgency</span>
                  <select
                    disabled={!on || !!failed || offline || busy}
                    aria-label={name + " minimum urgency"}
                    value={minimum}
                    onChange={(e) =>
                      change(i, {
                        minimum: { ...a.minimum, [id]: e.target.value },
                      })
                    }
                  >
                    {cmUrgencies.map((u, j) => (
                      <option value={u} key={u}>
                        {cmUrgencyLabels[j]}
                      </option>
                    ))}
                  </select>
                </label>
                <button
                  className="cmna-toggle"
                  type="button"
                  aria-label={name}
                  role="switch"
                  aria-checked={on}
                  disabled={!!failed || offline || busy}
                  onClick={() =>
                    change(i, {
                      enabled: on
                        ? a.enabled.filter((x) => x !== id)
                        : [...a.enabled, id],
                    })
                  }
                >
                  <span />
                </button>
              </div>
              {issue && (
                <div className="cmna-error" role="alert">
                  <CloudOff />
                  <div>
                    <b>Change couldn’t be saved</b>
                    <small>{failed.message}</small>
                    <button
                      type="button"
                      disabled={busy}
                      ref={retryAction}
                      className="btn link"
                      onClick={retry}
                    >
                      Retry
                    </button>
                    <B onClick={() => setFailed(null)}>Dismiss</B>
                  </div>
                </div>
              )}
            </div>
          );
        })}
      </div>
      <button
        type="button"
        className="cmna-link"
        onClick={() => setSheet("hub")}
      >
        <MonitorSmartphone />
        <div>
          <b>Devices & quiet hours</b>
          <small>Manage delivery in Notification Hub</small>
        </div>
        <ChevronRight />
      </button>
      {sheet === "hub" && hub()}
    </div>
  );
}
