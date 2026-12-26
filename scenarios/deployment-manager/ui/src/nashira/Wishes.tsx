import { useState, useRef, useLayoutEffect } from "react";
import { useQuery } from "@tanstack/react-query";
import { appName } from "./appNames";
import { request } from "./shops";

import type { Question } from "./Message";
type Source = Pick<Question, "app" | "wish" | "repair" | "repair_walk_id">;
type Topic = {
  key: string;
  app: string;
  label: string;
  count: number;
  failed: number;
  passed: number;
  unchecked: number;
};

// Count provider references, including answered messages. One customer
// can have several references, so this cannot establish unique people.
function groupWishes(items: Source[]) {
  const groups = new Map<string, Topic>();
  for (const { app, wish, repair, repair_walk_id } of items) {
    const label = wish?.trim().replace(/\s+/gu, " ");
    if (!label) continue;
    const key = JSON.stringify([app, label.normalize("NFC").toLowerCase()]);
    const topic = groups.get(key) ?? {
      key,
      app,
      label,
      count: 0,
      failed: 0,
      passed: 0,
      unchecked: 0,
    };
    topic.count++;
    if (repair) topic[repair.state]++;
    else if (repair_walk_id) topic.unchecked++;
    groups.set(key, topic);
  }
  return [...groups.values()].sort(
    (a, b) =>
      b.failed - a.failed ||
      b.count - a.count ||
      a.label.localeCompare(b.label) ||
      a.app.localeCompare(b.app),
  );
}

function PlanTitle({ suggestion }: { suggestion: string }) {
  const [title, setTitle] = useState(suggestion);
  const planner = useQuery({
    queryKey: ["planner"],
    queryFn: () => request<{ url?: string }>("business/people/planner"),
    retry: false,
  });
  const preview = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    preview.current?.scrollIntoView?.({ block: "nearest" });
  }, [planner.isPending]);
  const valid =
    title.trim() &&
    Array.from(title).length <= 180 &&
    !/[<>\p{Cc}\p{Bidi_Control}\p{Zl}\p{Zp}]/u.test(title);
  return (
    <section ref={preview} className="plan-title">
      <label>
        Plan title
        <input value={title} onChange={(e) => setTitle(e.target.value)} />
      </label>
      {!valid && (
        <small role="alert">
          Use a plain title of 1–180 characters without angle brackets.
        </small>
      )}
      {planner.isPending ? (
        <small>Finding Plan Manager…</small>
      ) : planner.data?.url ? (
        <>
          <small>
            Only this title opens in Plan Manager. Review it there before
            starting.
          </small>
          {valid && (
            <a
              className="b pri"
              href={
                planner.data.url + "#title=" + encodeURIComponent(title.trim())
              }
              target="_blank"
              rel="noreferrer"
            >
              Open Plan Manager
            </a>
          )}
        </>
      ) : (
        <small>
          Plan Manager is unavailable. Copy the title to use when it’s back.
        </small>
      )}
    </section>
  );
}

export function Wishes({
  items,
  names,
}: {
  items: Source[];
  names: ReadonlyMap<string, string>;
}) {
  const [selected, select] = useState("");
  const topics = groupWishes(items);
  if (!topics.length) return null;
  const maximum = Math.max(...topics.map((t) => t.count));
  return (
    <section>
      <h2>What they ask for</h2>
      <div className="asks">
        {topics.map((t) => {
          const name = appName(names, t.app);
          const open = selected === t.key;
          return (
            <div key={t.key}>
              <div>
                <b>{t.label}</b>
                <small>
                  {name}, {t.count} {t.count === 1 ? "message" : "messages"}
                </small>
                {t.failed + t.passed + t.unchecked > 0 && (
                  <small className="wish-evidence">
                    Messages linked to checks ·{" "}
                    {[
                      t.failed && String(t.failed) + " still failing",
                      t.passed && String(t.passed) + " since passed",
                      t.unchecked &&
                        String(t.unchecked) + " without a comparable result",
                    ]
                      .filter(Boolean)
                      .join(" · ")}
                  </small>
                )}
              </div>
              <button
                className="b"
                aria-expanded={open}
                onClick={() => select(open ? "" : t.key)}
              >
                {open ? "Close" : "Plan it"}
              </button>
              <i>
                <u style={{ width: String((t.count / maximum) * 100) + "%" }} />
              </i>
              {open && <PlanTitle suggestion={name + " · " + t.label} />}
            </div>
          );
        })}
      </div>
    </section>
  );
}
