import { useState } from "react";
import {
  ArrowRight,
  ArrowUpRight,
  B,
  Blank,
  ChevronRight,
  Hint,
  MessagesSquare,
  Net,
  PenLine,
  RefreshCw,
  Sparkles,
  Tabs,
  Thumb,
  post,
} from "./shared";
import { cleanDestination } from "./links";
import { Task, checkReplies } from "./inboxAssistant";
import "./inbox.css";

export { Agent } from "./inboxAssistant";

export function ageOf(m) {
  const minutes = Math.floor((Date.now() - Date.parse(m.importedAt)) / 60000);
  if (!Number.isFinite(minutes)) return m.age || "Imported";
  if (minutes < 1) return "Just now";
  if (minutes < 60) return minutes + " min ago";
  if (minutes < 1440) return Math.floor(minutes / 60) + " hr ago";
  return Math.floor(minutes / 1440) + " d ago";
}

function Face({ m, s }) {
  const origin = s.posts.find((p) => p.id === m.from);
  return (
    <div className="face initials">
      {m.n
        .split(/\s+/)
        .slice(0, 2)
        .map((x) => Array.from(x)[0])
        .join("")
        .toUpperCase()}
      <Net p={s.accounts[origin.a].p} />
    </div>
  );
}

export function Inbox(props) {
  const { s, open, visit } = props;
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState("All");
  const [chosen, choose] = useState(null);
  const check = (
    <B
      cls={s.msgs.length ? "line end" : "line"}
      onClick={() => open("agent", null, checkReplies)}
    >
      <RefreshCw />
      Check replies
    </B>
  );
  if (!s.msgs.length)
    return (
      <div className="blank">
        <MessagesSquare />
        <h2>Your first conversation will appear here</h2>
        <p>
          Once a post is public, check its replies and choose which ones to
          answer.
        </p>
        {s.posts.some((p) => p.st === "Published") ? (
          check
        ) : (
          <B cls="line" onClick={() => visit("Planner")}>
            Open Planner <ArrowRight />
          </B>
        )}
      </div>
    );
  const messages = s.msgs.filter((m) => {
    const p = s.posts.find((x) => x.id === m.from),
      a = s.accounts[p.a];
    return (
      (filter === "All" || (filter === "Resolved") === !!m.done) &&
      [m.n, m.q, p.name, a.p, a.h]
        .join(" ")
        .toLowerCase()
        .includes(query.trim().toLowerCase())
    );
  });
  const cur = messages.find((m) => m.id === chosen) || messages[0];
  return (
    <>
      <div className="toolbar">
        <Tabs items={["All", "Open", "Resolved"]} v={filter} set={setFilter} />
        {check}
      </div>
      <div className="paper mailbox">
        <div className="mail">
          <h2>Conversations</h2>
          <input
            placeholder="Find a conversation"
            aria-label="Search conversations"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
          {messages.map((m) => (
            <button
              key={m.id}
              className={"mailitem " + (cur === m ? "selected" : "")}
              aria-pressed={m === cur}
              onClick={() => {
                choose(m.id);
                if (window.matchMedia("(max-width: 840px)").matches)
                  open("reply", m.id);
              }}
            >
              <Face m={m} s={s} />
              <div className="grow">
                <div className="row">
                  <b>{m.n}</b>
                  <small className="end">
                    {m.done ? "Resolved" : ageOf(m)}
                  </small>
                </div>
                <p>{m.q}</p>
              </div>
            </button>
          ))}
          {!messages.length && <Blank>No conversations here</Blank>}
        </div>
        {cur && (
          <Conversation
            key={cur.id}
            {...props}
            m={cur}
            advance={() =>
              choose(messages.find((x) => x !== cur && !x.done)?.id ?? cur.id)
            }
          />
        )}
      </div>
    </>
  );
}

export function Conversation({
  m,
  s,
  patch,
  done,
  detail,
  open,
  edit,
  advance,
}) {
  const p = s.posts.find((x) => x.id === m.from),
    a = s.accounts[p.a];
  function change(fields, label) {
    patch(
      { msgs: s.msgs.map((x) => (x.id === m.id ? { ...x, ...fields } : x)) },
      label,
      m.n + " · " + a.p,
    );
    if (label) {
      if (fields.done) advance?.();
      done(label);
    }
  }
  function turnIntoPost() {
    const draft = post(
      Date.now(),
      "Reader question · " + p.name,
      p.a,
      4,
      "10:00",
      "Draft",
      4,
      "",
      p.link,
    );
    edit({
      ...draft,
      source: "Inbox · General audience version",
      fromReply: true,
    });
  }
  const blocked = s.paused || a.mode !== "Ready" || m.visibility !== "public" || !m.sourceId;
  return (
    <div className="thread">
      <h2>Thread with {m.n}</h2>
      <button className="origin" onClick={() => detail(p)}>
        <Thumb {...p} />
        <div className="grow">
          <small>
            {a.p} · {a.h}
          </small>
          <strong>{p.name}</strong>
        </div>
        <ChevronRight />
      </button>
      <div className="task">
        <Face m={m} s={s} />
        <div>
          <strong>{m.n}</strong>
          <small>Imported · {ageOf(m)}</small>
          {m.sourceId && <small>{m.origin === "operator_reviewed_reading" ? "Reviewed reading" : "Manual import"} · Partial coverage</small>}
          <p>{m.q}</p>
          {m.sourceURL && cleanDestination(m.sourceURL) && (
            <a
              className="btn link public-comment"
              target="_blank"
              rel="noreferrer"
              href={m.sourceURL}
            >
              Open comment <ArrowUpRight />
            </a>
          )}
        </div>
      </div>
      {m.sent && (
        <div className="bubble">
          {m.sent}
          <small>Reply recorded · {m.receipt}</small>
        </div>
      )}
      {m.sent ? null : m.handoffAt ? (
        <>
          <Hint warn>A reply was prepared for handoff. Check the original conversation before doing anything else. Do not reply twice.</Hint>
          <B cls="line" onClick={() => open("handoff", m.id, "reply")}>Record existing reply</B>
        </>
      ) : m.done ? (
        <B
          cls="line"
          onClick={() => change({ done: false }, "Conversation reopened")}
        >
          Reopen
        </B>
      ) : (
        <>
          <div className="row">
            <b>Reply as {a.h}</b>
            <B cls="link end" onClick={() => open("suggest", m.id)}>
              <Sparkles />
              Suggest reply
            </B>
          </div>
          <textarea
            aria-label="Reply"
            maxLength={4000}
            placeholder={"Reply to " + m.n + "…"}
            value={m.draft || ""}
            onChange={(e) => change({ draft: e.target.value })}
          />
          <small>Public comment · {a.p}</small>
          {blocked && (
            <Hint warn>{!m.sourceId || m.visibility !== "public" ? "The source is unconfirmed. Keep this reply private." : "Resume handoffs before recording a public reply."}</Hint>
          )}
          <div className="actions">
            <B
              cls="primary"
              disabled={!m.draft?.trim() || blocked}
              onClick={() => open("handoff", m.id, "reply")}
            >
              Review reply <ArrowRight />
            </B>
            <B
              cls="line"
              onClick={() => change({ done: true }, "Marked as resolved")}
            >
              Resolve
            </B>
          </div>
        </>
      )}
      <hr />
      <B cls="link" onClick={turnIntoPost}>
        <PenLine />
        Turn answer into a post
      </B>
    </div>
  );
}

export function Suggest({ s, m, prefs, patch, back, open }) {
  const p = s.posts.find((x) => x.id === m.from);
  const question = m.q.toLowerCase();
  const starter = /\b(price|pricing|cost|buy|paid|free)\b/.test(question)
    ? "Thanks for asking! Which option are you considering? I’d like to check the details before quoting a price."
    : /\b(error|broken|failed|bug|issue)\b/.test(question)
      ? "Thanks for flagging this. Which step failed? Please leave out any private account details."
      : /\b(link|where|try|start|find)\b/.test(question) &&
          !s.broken &&
          cleanDestination(p.link || "")
        ? "Thanks for your interest! Here’s the link from our post: " + p.link
        : "Thanks for getting in touch! Could you tell me a little more about what you’re trying to do?";
  return (
    <>
      <div className="row blue">
        <Sparkles />
        Local suggestion · Draft only
      </div>
      <h3>{m.n} asked</h3>
      <p>{m.q}</p>
      <div className="bubble">{starter}</div>
      <Hint>
        Check this starting point against the original post. Nothing has been
        sent.
      </Hint>
      <B
        cls="primary"
        onClick={() => {
          patch(
            {
              msgs: s.msgs.map((x) =>
                x.id === m.id ? { ...x, draft: starter } : x,
              ),
            },
            "Drafted reply",
            p.name,
          );
          back();
        }}
      >
        {m.draft ? "Replace draft" : "Use suggestion"}
      </B>
      <Task {...{ p, m, prefs, patch, open }} />
    </>
  );
}
