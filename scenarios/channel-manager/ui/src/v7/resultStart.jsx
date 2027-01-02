import { useState } from "react";
import {
  ArrowRight,
  Plus,
  Play,
  Clock3,
  CircleCheck,
  Flag,
} from "lucide-react";
import { B, sky } from "./shared";

export function ResultStart({
  s,
  accounts,
  posts,
  hasPublished,
  open,
  detail,
  edit,
  visit,
  toolbar,
  notes,
}) {
  const hasAccount = accounts.length > 0,
    upcoming = posts.find((p) =>
      ["Review", "Scheduled", "Draft"].includes(p.st),
    );
  const title = hasPublished
    ? "No attributed events in this period"
    : !hasAccount
      ? "Where will you share your launch?"
      : upcoming
        ? "Results start when your post goes live"
        : "What brings people to your site?";
  const message = hasPublished
    ? "Record new views from a platform report or a tagged visit from your site analytics. Link a confirmed order to its original visit ID."
    : !hasAccount
      ? "Add a channel to prepare a post for this campaign."
      : upcoming
        ? "Check the destination before you publish. A tagged link connects a visit to the post that referred it."
        : "Add your destination to a draft. A tagged link shows which post brought someone to your site.";
  return (
    <div className="oc">
      {toolbar}
      <section className="oc-start" style={{ "--oc-art": "url(" + sky + ")" }}>
        <div className="cap row">
          <Flag />
          Campaign goal
        </div>
        <h2>{s.goal}</h2>
      </section>
      <GoalTrace s={s} />
      <section className="oc-guide">
        <h2>{title}</h2>
        <p>{message}</p>
        <div className="row">
          {!hasAccount ? (
            <B cls="primary" onClick={() => open("add")}>
              <Plus />
              Add account
            </B>
          ) : upcoming ? (
            <B cls="primary" onClick={() => detail(upcoming)}>
              View post <ArrowRight />
            </B>
          ) : (
            <B cls="primary" onClick={() => edit()}>
              Plan a post <ArrowRight />
            </B>
          )}
          {hasAccount && (
            <B cls="link" onClick={() => visit("Planner")}>
              Open Planner
            </B>
          )}
        </div>
      </section>
      {notes}
    </div>
  );
}

function GoalTrace({ s }) {
  const [stage, change] = useState(0),
    [title, how, act] =
      s.goal === "Grow a waitlist"
        ? [
            "Completed sign-up",
            "Count one visitor when their email is accepted by the waitlist. Opening the form alone doesn’t count.",
            "Confirm sample sign-up",
          ]
        : s.goal === "Make a sale"
          ? [
              "Confirmed order",
              "Count a distinct paid order when checkout confirms payment. Opening checkout alone doesn’t count.",
              "Confirm sample payment",
            ]
          : [
              "First use",
              "Count one person when they complete the first product action. Visiting the landing page alone doesn’t count.",
              "Open sample project",
            ];
  return (
    <section className="goalTrace paper">
      <div>
        <span className="cap">Goal tracking · Practice</span>
        <h2>{title}</h2>
        <p>{how}</p>
        <small>
          After publishing, record the visit and completion receipts from your
          site or checkout.
        </small>
      </div>
      <div className="testRun">
        {stage === 0 ? (
          <B cls="line" onClick={() => change(1)}>
            <Play />
            Test with sample data
          </B>
        ) : (
          <>
            <div className="row">
              <CircleCheck />1 tagged visit
            </div>
            <div className="row">
              {stage === 2 ? <CircleCheck /> : <Clock3 />}
              {stage === 2 ? "1" : "0"} · {title}
            </div>
            <B
              cls={stage === 1 ? "primary" : "link"}
              onClick={() => change(stage === 1 ? 2 : 0)}
            >
              {stage === 1 ? act : "Reset sample"}
            </B>
            <small>Practice only · Excluded from totals</small>
          </>
        )}
      </div>
    </section>
  );
}
