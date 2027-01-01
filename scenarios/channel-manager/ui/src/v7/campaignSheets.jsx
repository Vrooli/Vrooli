import { commentKey } from "./links";
import { PublisherBinding } from "./publication/PublisherBinding";
import { useContext, useState } from "react";
import { ReleaseWorkspace, useChange } from "./publication/session";
import {
  B,
  nav,
  Net,
  ArrowRight,
  Blank,
  ChevronRight,
  Hint,
  ShieldCheck,
  Form,
  Field,
} from "./shared";
import { Connect } from "./setup";
import { isPermalink, receiptKey } from "./profile";
import { sections } from "./preferences";
export function Find({
  posts,
  accounts,
  msgs,
  detail,
  reply,
  visit,
  showProfile,
  jump,
}) {
  let [q, U] = useState(""),
    items = [
      ...nav.map(([name]) => [name, () => visit(name)]),
      ...sections.map(([key, name, , hint]) => [
        "Settings · " + name,
        () => jump(key),
        hint,
      ]),
      ...posts.map((p) => [p.name, () => detail(p), p.copy]),
      ...msgs.map((m) => [m.n + " · " + m.q, () => reply(m)]),
      ...accounts.map((a, i) => [a.p + " · " + a.h, () => showProfile(i)]),
    ].filter(([n, , x]) =>
      (n + " " + (x || "")).toLowerCase().includes(q.toLowerCase()),
    );
  return (
    <>
      <input
        placeholder="Find posts, people, accounts…"
        aria-label="Search workspace"
        value={q}
        onChange={(e) => U(e.target.value)}
      />
      {items.map(([n, f], i) => (
        <button className="result" key={i} onClick={f}>
          {n}
          <ChevronRight />
        </button>
      ))}
      {!items.length && <Blank>Nothing matches</Blank>}
    </>
  );
}
export function Handoff({
  text,
  parent,
  account,
  mode,
  message,
  submit,
  existing,
}) {
  const [error, E] = useState("");
  const [issued, setIssued] = useState("");
  const workspace = useContext(ReleaseWorkspace);
  const attempt = useChange();
  if (message && !message.handoffAt) return (
    <>
      <Hint>Check the original conversation for an existing reply and review the account and wording. Starting a handoff saves this reply for one manual send.</Hint>
      <strong>{account.p} · {account.h}</strong>
      <p>{message.n} · {message.q}</p>
      <div className="bubble">{text}</div>
      {attempt.error ? <p role="alert">{attempt.error} Reload the conversation before continuing.</p> :
        <B cls="primary" disabled={attempt.busy} onClick={() =>
          attempt.run(async () => setIssued(await workspace.beginReply(message)))}>
          Begin manual reply
        </B>}
    </>
  );
  return (
    <>
      <Hint>
        {mode ? issued && issued === message?.handoffAt ?
          "Manual handoff saved. Use the original conversation and post the reviewed reply once." :
          "A reply handoff already started. Check the conversation. Do not send it again." : "Find the original public post. Do not send it again."}
        {" "}{account.p} · {account.h}
      </Hint>
      <div className="bubble">{text}</div>
      <Form
        label="Record publication"
        onSubmit={(x) => {
          let v = x.receipt.trim();
          const key = mode ? commentKey(v, account, parent, true) : isPermalink(v, account) && receiptKey(v);
          if (!key) return E("Use the public link for the original post or reply on " + account.p + ".");
          if (existing.some(old => (commentKey(old, account, parent) || receiptKey(old)) === key))
            return E("This receipt already belongs to another post or reply.");
          submit(v);
        }}
      >
        <Field
          label="Public confirmation URL"
          name="receipt"
          required
          minLength="5"
          placeholder="Paste the confirmation here"
        />
        {error && <span role="alert">{error}</span>}
      </Form>
    </>
  );
}
export function LinkCheck({ s, patch, done, detail }) {
  let affected = s.posts.filter((p) => p.link === s.url && p.st !== "Canceled"),
    held = affected.filter((p) =>
      ["Scheduled", "Review", "Held"].includes(p.st),
    ),
    live = affected.filter((p) => p.st === "Published");
  return (
    <>
      <h3>{s.name}</h3>
      <div className="url">
        <a href={s.url} target="_blank" rel="noreferrer">
          {s.url}
        </a>
      </div>
      <Hint warn={s.broken}>
        {s.broken
          ? "Destination flagged. Upcoming posts are on hold."
          : "Open the destination to check it before handing off."}
      </Hint>
      {!s.broken ? (
        <B
          cls="line"
          onClick={() =>
            patch(
              {
                broken: true,
                posts: s.posts.map((p) =>
                  held.includes(p) && !p.releaseId ? { ...p, st: "Held" } : p,
                ),
              },
              "Destination failed · " + held.length + " held",
              "No live posts changed",
            )
          }
        >
          Flag broken link and hold affected posts
        </B>
      ) : (
        <Form
          label="Verify & return to review"
          onSubmit={(x) => {
            patch(
              {
                url: x.url,
                broken: false,
                posts: s.posts.map((p) =>
                  held.includes(p) && !p.releaseId
                    ? { ...p, link: x.url, st: "Review", rev: p.rev + 1 }
                    : p,
                ),
              },
              "Operator confirmed destination · Review required",
              x.url,
            );
            done("Planned posts need fresh approval");
          }}
        >
          <Field
            label="Repaired destination"
            name="url"
            type="url"
            required
            pattern="https://.+"
            defaultValue={s.url}
          />
          <small>
            Check the new URL before confirming. Published posts keep their
            original URLs.
          </small>
        </Form>
      )}
      {[
        [held, "Planned"],
        [live, "Published · check for corrections"],
      ].map(([ps, n]) => (
        <section key={n}>
          <h3>
            {n} ({ps.length})
          </h3>
          {ps.map((p) => (
            <button className="result" key={p.id} onClick={() => detail(p)}>
              {p.name} · {p.st}
              <ChevronRight />
            </button>
          ))}
        </section>
      ))}
    </>
  );
}
export function Account({ s, prefs, i, patch, open, done, visit, A }) {
  let a = s.accounts[i],
    update = (x) =>
      patch(
        { accounts: s.accounts.map((v, j) => (i === j ? { ...v, ...x } : v)) },
        a.p + " · " + (x.mode || "Changes saved"),
        x.h || a.h,
      );
  return (
    <>
      <div className="origin">
        <Net p={a.p} />
        <div>
          <strong>{a.label || a.h}</strong>
          <small>
            {a.p} · {a.mode}
          </small>
        </div>
      </div>
      {a.mode === "Setup" ? (
        <Connect
          s={s}
          baseAccount={a}
          finish={(x) => {
            update(x);
            done("Manual account ready");
          }}
        />
      ) : a.mode === "Warming" ? (
        <Form
          label="Complete profile check"
          onSubmit={(x) => update({ ...x, mode: "Ready" })}
        >
          <Field
            label="Evidence of profile and account ownership"
            name="proof"
            required
          />
          <small>
            Manual setup · Check your public profile before the first post.
          </small>
        </Form>
      ) : a.mode === "Retired" ? (
        <Hint>History retained. Publishing disabled.</Hint>
      ) : (
        <>
          <div className="stats row">
            <div>
              <strong>
                {
                  s.posts.filter((p) => p.a === i && p.st === "Scheduled")
                    .length
                }
              </strong>
              <small>Scheduled</small>
            </div>
            <div>
              <strong>{prefs.gap} min</strong>
              <small>Minimum gap</small>
            </div>
          </div>
          <PublisherBinding account={a} index={i} />
          <B
            cls="line"
            onClick={() => {
              visit("Planner");
              A(String(i));
            }}
          >
            See account queue <ArrowRight />
          </B>
          {a.mode === "Flagged" ? (
            <Hint warn>
              Queue paused. Reach was {a.reach} below the account threshold.
              This doesn’t establish a platform penalty. Review the source
              before resuming.
            </Hint>
          ) : (
            <B
              cls="line"
              onClick={() =>
                update({ mode: a.mode === "Ready" ? "Paused" : "Ready" })
              }
            >
              {a.mode === "Ready" ? "Pause" : "Resume"} handoffs
            </B>
          )}
          <details>
            <summary>Account health</summary>
            <p>
              Hold below {a.threshold || 0} views. Last reading ·{" "}
              {a.reach ?? "Unknown"}
            </p>
            <Form
              label="Record reach"
              onSubmit={(x) =>
                update({
                  ...x,
                  mode:
                    Number(x.reach) < Number(x.threshold)
                      ? "Flagged"
                      : a.mode === "Flagged"
                        ? "Paused"
                        : a.mode,
                })
              }
            >
              <Field
                name="threshold"
                label="Hold below this many views"
                defaultValue={a.threshold || 0}
                min="0"
                type="number"
                required
              />
              <Field
                name="reach"
                type="number"
                min="0"
                label="Views observed"
                required
              />
              <Field name="source" label="Source reference" required />
              <small>
                A reading below the threshold holds the queue until a new
                reading is reviewed.
              </small>
            </Form>
          </details>
          <details>
            <summary>Edit account</summary>
            <Form label="Save details" onSubmit={(x) => update(x)}>
              <Field
                label="Display name"
                name="label"
                defaultValue={a.label || a.h}
              />
              <Field
                label="Operator notes"
                name="notes"
                defaultValue={a.notes}
              />
            </Form>
            <hr />
            <B cls="line" onClick={() => update({ mode: "Retired" })}>
              Retire and keep history
            </B>
          </details>
        </>
      )}
      <B cls="link" onClick={() => open("access")}>
        <ShieldCheck />
        Manual only · Review permissions
      </B>
    </>
  );
}
