import { MonthlyPrice } from "./MonthlyPrice";
import { appIcon } from "./icons";
import type { Draft } from "./Listing";
import { preparationWork } from "./preparation";
import { useState } from "react";
import { ArrowLeft, X } from "lucide-react";
import { type Catalog } from "./shops";
import { PlayProgress } from "./OpeningDays";
import type { PlayTest } from "./shops";
import { type Paper, type OfficeData } from "./officeState";

import { Seal } from "./OfficePapers";
import type { ReactNode } from "react";
type Question = { key: string; shops: string[] };
type Task = {
  play?: { app: string; test: PlayTest };
  id: string;
  label: string;
  paper?: Paper;
  draft?: Draft;
  question?: Question;
  destination?: { app: string; id: string; name: string; proof: string };
  app?: string;
};
function Answer({
  draft,
  question,
  busy,
  save,
}: {
  draft: Draft;
  question: Question;
  busy: boolean;
  save: (d: Draft) => void;
}) {
  const [value, setValue] = useState("");
  return (
    <form
      className="turn-answer"
      onSubmit={(event) => {
        event.preventDefault();
        if (!value.trim() || busy) return;
        save({
          ...draft,
          facts: {
            ...draft.facts,
            [question.key]: { source: "operator", value: value.trim() },
          },
        });
      }}
    >
      <p>
        {draft.name || draft.app} · {question.shops.join(" · ")}
      </p>
      {question.key === "sharing" && draft.facts?.collect?.value && (
        <aside className="prior-answer">
          <b>What the app collects</b>
          <p>{draft.facts.collect.value}</p>
        </aside>
      )}
      <label className="field">
        <span>Your answer</span>
        <textarea
          required
          rows={4}
          value={value}
          onChange={(e) => setValue(e.target.value)}
        />
      </label>
      <p className="mut">
        Save once for every shop that asks. This stays in your draft.
      </p>
      <button className="b pri" disabled={busy || !value.trim()}>
        Save answer
      </button>
    </form>
  );
}

function Price({
  draft,
  save,
  busy,
}: {
  draft: Draft;
  save: (d: Draft) => void;
  busy: boolean;
}) {
  const [cents, set] = useState(draft.price.monthly_cents);
  return (
    <>
      <p>A month, across your shops. This saves a draft.</p>
      <MonthlyPrice cents={cents} change={set} disabled={busy} />
      <button
        className="b pri"
        disabled={busy}
        onClick={() =>
          save({
            ...draft,
            price: { ...draft.price, monthly_cents: cents, audience: "new" },
          })
        }
      >
        That’s the price
      </button>
    </>
  );
}

type Target = {
  data?: Catalog & { app: string; listing?: Draft };
  isError: boolean;
  isFetching: boolean;
};
function officeTasks(data: OfficeData, papers: Paper[], targets: Target[]) {
  const tasks: Task[] = [];
  if (!data.seller.kind) tasks.push({ label: "Who’s selling?", id: "seller" });
  const paperwork: Task[] = [];
  for (const p of papers)
    if (
      p.state === "expired" ||
      p.state === "soon" ||
      ((p.state === "missing" || p.due) &&
        !p.blocked_by &&
        targets.some((t) =>
          t.data?.shops.some((s) =>
            s.parts.some((part) => part.office_id === "paper:" + p.id),
          ),
        ))
    )
      paperwork.push({ id: "paper:" + p.id, label: p.name, paper: p });
  tasks.push(...paperwork.filter((t) => t.paper?.state !== "missing"));
  const remaining: Task[] = [];
  for (const { data: c } of targets) {
    if (!c) continue;
    const d = c.listing;
    if (d && !d.price.audience)
      tasks.push({
        id: "price:" + c.app,
        label: "What should " + (d.name || c.app) + " cost?",
        draft: d,
      });
    if (d) {
      const work = preparationWork([c]);
      for (const { part, shops } of work.questions) {
        if (!part.question_id) continue;
        tasks.push({
          id: "answer:" + c.app + ":" + part.question_id,
          label: part.what,
          draft: d,
          question: { key: part.question_id, shops: [...shops] },
        });
      }
    }
    const test = c.shops.find((s) => s.id === "play")?.opening?.play;
    if (
      test?.pending &&
      test.checked !== test.today &&
      !c.shops.some(
        (s) =>
          s.id === "play" &&
          s.parts.some((p) => p.office_id?.startsWith("paper:")),
      )
    ) {
      tasks.push({
        id: "play:" + c.app,
        label: "Google Play · " + (d?.name || c.app),
        play: { app: c.app, test },
      });
    }
    for (const shop of c.shops) {
      for (const p of shop.parts) {
        if (!p.shop_action || p.who.toLowerCase() !== "you") continue;
        remaining.push({
          id: ["shop", c.app, shop.id, p.shop_action].join(":"),
          label: p.what,
          destination: {
            app: c.app,
            id: shop.id,
            name: shop.name,
            proof: p.proof,
          },
        });
      }
    }
    const parts = new Set(
      c.shops.flatMap((s) =>
        s.parts
          .filter(
            (p) =>
              p.who.toLowerCase() === "you" &&
              !p.office_id &&
              !p.question_id &&
              !p.shop_action,
          )
          .map((p) => p.what),
      ),
    );
    if (parts.size)
      remaining.push({
        id: "listing:" + c.app,
        label: (d?.name || c.app) + " · " + [...parts].join(" · "),
        app: c.app,
      });
  }
  tasks.push(
    ...paperwork.filter((t) => t.paper?.state === "missing"),
    ...remaining,
  );

  return tasks;
}
export function OfficeTurn({
  data,
  papers,
  targets,
  focusPaper,
  back,
  leave,
  problem,
  seller,
  editPaper,
  busy,
  saveListing,
  visit,
  listing,
  update,
  refresh,
}: {
  data: OfficeData;
  papers: Paper[];
  targets: Target[];
  focusPaper?: string;
  back?: () => void;
  leave: () => void;
  problem: ReactNode;
  seller: ReactNode;
  editPaper: (paper: Paper) => ReactNode;
  busy: boolean;
  saveListing: (draft: Draft) => void;
  visit?: (app: string, shop: string) => void;
  listing: (app: string) => void;
  update: (edit: { kind: "later"; id: string; value: "later" | "now" }) => void;
  refresh: () => void;
}) {
  const tasks = officeTasks(data, papers, targets);
  const focused = papers.find((p) => p.id === focusPaper);
  const pending: Task[] = focused
      ? [{ id: "paper:" + focused.id, label: focused.name, paper: focused }]
      : tasks.filter((t) => !data.later.includes(t.id)),
    first = pending[0];
  const problemReading = targets.some((t) => t.isError);
  return (
    <section className="turn office">
      <header className="th">
        <button
          className="x2"
          aria-label={focused ? "Back to shop" : "Back to Office"}
          onClick={() => (focused ? back?.() : leave())}
        >
          <ArrowLeft />
        </button>
        <div className="tdots">
          {pending.slice(0, 12).map((t) => (
            <i className={t === first ? "at" : ""} key={t.id} />
          ))}
        </div>
        <span>{pending.length} left</span>
        <button
          className="x2"
          aria-label="Stop for now"
          onClick={() => (focused ? back?.() : leave())}
        >
          <X />
        </button>
      </header>
      <div className="tcard" key={first?.id}>
        {problem}
        {first ? (
          <>
            {first.draft && (
              <img
                className="turn-app"
                src={appIcon(first.draft.app)}
                alt=""
                onError={(e) => {
                  e.currentTarget.hidden = true;
                }}
              />
            )}
            {first.paper && <Seal id={first.paper.id} />}
            {first.id === "seller" ? seller : <h1>{first.label}</h1>}
            {first.paper && editPaper(first.paper)}
            {first.play && (
              <PlayProgress app={first.play.app} test={first.play.test} />
            )}
            {first.draft && first.question && (
              <Answer
                key={first.draft.revision}
                draft={first.draft}
                question={first.question}
                busy={busy}
                save={saveListing}
              />
            )}
            {first.draft && !first.question && (
              <Price
                key={first.draft.revision}
                draft={first.draft}
                save={saveListing}
                busy={busy}
              />
            )}
            {first.destination && (
              <>
                <p>{first.destination.proof}</p>
                <button
                  className="b pri"
                  onClick={() => {
                    if (first.destination)
                      visit?.(first.destination.app, first.destination.id);
                  }}
                >
                  Open {first.destination.name}
                </button>
              </>
            )}
            {first.app && (
              <button
                className="b pri"
                onClick={() => listing(first.app ?? "")}
              >
                Edit listing
              </button>
            )}
            <button
              className="b txt"
              disabled={busy}
              onClick={() =>
                update({ kind: "later", id: first.id, value: "later" })
              }
            >
              Later
            </button>
          </>
        ) : problemReading ? (
          <>
            <h1>Couldn’t check every app</h1>
            <button className="b" onClick={refresh}>
              Try again
            </button>
          </>
        ) : targets.some((t) => t.isFetching) ? (
          <p>Checking your apps…</p>
        ) : (
          <>
            <h1>{tasks.length ? "For later" : "That’s all of it"}</h1>
            {tasks.map((t) => (
              <button
                key={t.id}
                disabled={busy}
                className="arow"
                onClick={() =>
                  update({ kind: "later", id: t.id, value: "now" })
                }
              >
                {t.label}
              </button>
            ))}
            <button
              className="b pri"
              onClick={() => (focused ? back?.() : leave())}
            >
              Back to Office
            </button>
          </>
        )}
      </div>
    </section>
  );
}
