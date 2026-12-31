import React, { useState, useRef, useEffect } from "react";
import {
  B,
  Field,
  Hint,
  Check,
  ArrowRight,
  ArrowLeft,
  PenLine,
  LockKeyhole,
  dayAt,
  date,
  time,
  fmt,
} from "./shared";
import { ChannelStep } from "./composeChannel";
import { WriteStep } from "./composeWrite";
import { Studio } from "./studio";

export function Editor({
  prefs,
  open,
  s,
  basePost,
  day,
  patch,
  done,
  problem,
  Preview,
}) {
  const old = s.posts.find((x) => x.id === basePost.id);
  const [p, U] = useState({
    ...basePost,
    d: day || basePost.d,
    rev: (old?.rev || 0) + 1,
  });
  const [step, S] = useState(
      old || basePost.name || basePost.copy || s.accounts.length === 1 ? 1 : 0,
    ),
    [studio, T] = useState("");
  const scroll = useRef(),
    heading = useRef(),
    returnFocus = useRef(),
    first = useRef(true);
  const change = (x) => U((v) => ({ ...v, ...x, dirty: true }));
  const bind = (k) => ({
    value: p[k] ?? "",
    onChange: (e) => change({ [k]: e.target.value }),
  });
  const a = s.accounts[p.a],
    platform = a.p,
    ig = platform === "Instagram",
    video = platform === "YouTube",
    tweet = platform === "X";
  const title = Array.from(p.copy.trim().split(/[\n.!?]/)[0] || p.copy.trim())
    .slice(0, 54)
    .join("")
    .trim();
  const draft = {
    ...p,
    name: (p.name || "").trim().replace(/\s+/g, " ") || title,
    link: (p.link || "").trim(),
  };
  const issue = problem(draft);
  const why = !p.d
    ? "Choose a date."
    : issue === "Add a title and caption."
      ? "Write a caption or choose a post from Content Desk."
      : issue;
  const planned = ["Scheduled", "Review"].includes(old?.st);
  const tip = video
    ? "Choose a video and write a caption for the description."
    : ig
      ? "Add an image or video. Direct readers to the link in your bio."
      : tweet
        ? "Keep your caption and link within 280 characters."
        : platform === "LinkedIn"
          ? "Write a post with or without media. You can plan one post per day here."
          : "Write an update and include a link to your campaign.";
  function save(st) {
    if (!draft.name || !p.d || !p.t || (st !== "Draft" && why)) return;
    const copy = {
      ...draft,
      dirty: false,
      st,
      past: old
        ? [old.st + " · v" + old.rev + " · " + old.copy, ...(old.past || [])]
        : [],
    };
    if (!old)
      for (const key of [
        "external",
        "permalink",
        "receipt",
        "likes",
        "comments",
        "approx",
      ])
        delete copy[key];
    patch(
      {
        posts: old
          ? s.posts.map((x) => (x.id === p.id ? copy : x))
          : [...s.posts, copy],
      },
      st === "Scheduled" ? "Reminder scheduled" : "Saved to " + st,
      copy.name + " · " + platform + " · v" + p.rev,
    );
    done(
      st === "Scheduled"
        ? "Scheduled · Manual posting required"
        : st === "Review"
          ? "Ready for review on Today"
          : "Saved to Planner",
      copy.id,
    );
  }
  function launch(name) {
    returnFocus.current = document.activeElement;
    T(name);
  }
  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    if (!studio && returnFocus.current) {
      const el = [...scroll.current.querySelectorAll("button")].find(
        (b) =>
          b.textContent === returnFocus.current.textContent &&
          b.title === returnFocus.current.title,
      );
      returnFocus.current = null;
      if (el) {
        el.focus();
        return;
      }
    }
    scroll.current.scrollTop = 0;
    heading.current?.focus({ preventScroll: true });
  }, [studio, step]);
  const h2 = (label) => (
    <h2 ref={heading} tabIndex="-1">
      {label}
    </h2>
  );
  const banner = planned && (
    <Hint warn>
      Saving replaces the previous plan. Review the new version before
      scheduling.
    </Hint>
  );
  const privacy = p.fromReply && (
    <Hint>
      Adapted from a reader’s question. We left out their name and conversation.
      Check for identifying details before approval.
    </Hint>
  );
  function studioView() {
    return (
      <div className="cf-studio">
        <B cls="link" onClick={() => T("")}>
          <ArrowLeft />
          Back to draft
        </B>
        {h2(studio)}
        <Studio
          platform={platform}
          name={studio}
          post={p}
          enabled={prefs.apps[studio]}
          configure={() => open("integrate", studio)}
          apply={(changes) => {
            change(changes);
            T("");
          }}
        />
      </div>
    );
  }
  function preview() {
    const timings = ["11:00", "14:00", "17:00"];
    const options = [];
    for (let i = 0; i < 14 && options.length < 3; i++) {
      const d = dayAt(i);
      for (const t of [
        ...timings.slice(options.length),
        ...timings.slice(0, options.length),
      ]) {
        if (!problem({ ...draft, d, t })) {
          options.push({ d, t });
          break;
        }
      }
    }
    const fix = a.mode !== "Ready" ? 0 : 1;
    return (
      <>
        <div className="cf-title">
          {h2("Preview your post")}
          <B cls="link" onClick={() => S(1)}>
            <PenLine />
            Edit post
          </B>
        </div>
        <div className="cf-columns">
          <div className="cf-output">
            <Preview p={draft} />
          </div>
          <div className="cf-date">
            <h3>When should we remind you?</h3>
            {!!options.length && (
              <div className="cf-times">
                {options.map(({ d, t }) => (
                  <button
                    key={d}
                    aria-pressed={d === p.d && t === p.t}
                    onClick={() => change({ d, t })}
                  >
                    {d === date
                      ? "Today"
                      : d === dayAt(1)
                        ? "Tomorrow"
                        : fmt(d, { month: "short", day: "numeric" })}
                    <small>{time(t)}</small>
                  </button>
                ))}
              </div>
            )}
            <div className="formcols">
              <Field label="Date" type="date" min={date} {...bind("d")} />
              <Field
                label={
                  "Time (" +
                  (prefs.zone ||
                    Intl.DateTimeFormat().resolvedOptions().timeZone) +
                  ")"
                }
                type="time"
                {...bind("t")}
              />
            </div>
            {why ? (
              <div role="alert">
                <Hint warn>
                  {why}
                  {why.includes("Asset Studio") ? (
                    <B
                      cls="link"
                      onClick={() => open("integrate", "Asset Studio")}
                    >
                      Review Asset Studio
                    </B>
                  ) : (
                    !options.length && (
                      <div>
                        <B cls="link" onClick={() => S(fix)}>
                          {fix ? "Edit details" : "Change channel"}
                          <ArrowRight />
                        </B>
                      </div>
                    )
                  )}
                </Hint>
              </div>
            ) : (
              <Hint>
                Approve v{p.rev} for {platform} on {fmt(p.d)} only. This sets a
                reminder to post manually.
              </Hint>
            )}
            {s.paused && (
              <Hint warn>
                Handoffs are paused. Resume the schedule in Planner to use this
                reminder.
              </Hint>
            )}
          </div>
        </div>
      </>
    );
  }
  return (
    <div className="cf" data-unsaved={p.dirty || studio ? "" : undefined}>
      {!studio && (
        <div className="cf-steps" role="group" aria-label="Post steps">
          {["Channel", "Write", "Preview"].map((name, i) => (
            <React.Fragment key={name}>
              {i > 0 && <span />}
              <button
                aria-current={step === i ? "step" : undefined}
                aria-label={"Step " + (i + 1) + ", " + name}
                onClick={() => S(i)}
              >
                <i>{step > i && (!i || p.copy.trim()) ? <Check /> : i + 1}</i>
                {name}
              </button>
            </React.Fragment>
          ))}
        </div>
      )}
      <div className="cf-body" ref={scroll}>
        <div key={studio || step} className="cf-page">
          {!studio && step > 0 && (
            <>
              {privacy}
              {banner}
            </>
          )}
          {studio ? (
            studioView()
          ) : step === 0 ? (
            <ChannelStep
              s={s}
              p={p}
              tip={tip}
              change={change}
              heading={h2("Where are you posting?")}
            />
          ) : step === 1 ? (
            <WriteStep
              s={s}
              p={p}
              tip={tip}
              title={title}
              change={change}
              bind={bind}
              launch={launch}
              changeChannel={() => S(0)}
              heading={h2("Write your post")}
            />
          ) : (
            preview()
          )}
        </div>
      </div>
      {!studio && (
        <div className={"cf-bottom cf-b" + step}>
          {step === 0 ? (
            <>
              <span className="row">
                <LockKeyhole />
                Nothing posts automatically
              </span>
              <B cls="primary" onClick={() => S(1)}>
                Continue <ArrowRight />
              </B>
            </>
          ) : (
            <>
              <B
                cls="line"
                disabled={!draft.name || !p.d || !p.t}
                onClick={() => save("Draft")}
              >
                Save draft
              </B>
              {step === 1 ? (
                <B cls="primary" onClick={() => S(2)}>
                  Preview <ArrowRight />
                </B>
              ) : (
                <>
                  <B
                    cls="line end"
                    disabled={!!why}
                    onClick={() => save("Review")}
                  >
                    Send to review
                  </B>
                  <B
                    cls="primary"
                    disabled={!!why}
                    onClick={() => save("Scheduled")}
                  >
                    Approve &amp; schedule
                  </B>
                </>
              )}
            </>
          )}
        </div>
      )}
    </div>
  );
}
