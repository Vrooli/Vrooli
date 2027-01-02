import React, { useState, useEffect, useRef } from "react";
import {
  MousePointerClick,
  Mail,
  ShoppingBag,
  CircleCheck,
  Sparkles,
  Check,
  LockKeyhole,
  PenLine,
  ArrowLeft,
  ArrowRight,
  Flag,
  ChevronRight,
  Radio,
} from "lucide-react";
import { B, Field, LocalForm, Mark, Net, sky } from "./shared";
import { cleanDestination } from "./links";
import { Platforms, welcomeSocial } from "./accountSetup";
export { Connect } from "./accountSetup";
export { Reading } from "./publishedPosts";
export { cleanDestination };
export function blank() {
  return {
    name: "My campaign",
    goal: "",
    url: "",
    custom: true,
    accounts: [],
    posts: [],
    msgs: [],
    logs: [],
    checks: [],
    paused: false,
  };
}
const goals = [
  [
    "Get people to try it",
    "Count a first use, like opening an example.",
    MousePointerClick,
  ],
  ["Grow a waitlist", "Count completed sign-ups.", Mail],
  ["Make a sale", "Count confirmed orders.", ShoppingBag],
];
function PlaneArt({ step, choice, name, net, goal, compact }) {
  return (
    <div
      className="welcomeArt"
      aria-hidden="true"
      style={{ "--scene": "url(" + sky + ")" }}
    >
      <div className="scene" />
      <div key={step} className="airMail">
        <svg className="path" viewBox="0 0 380 250">
          <path
            d="M-30 232Q122 200 96 120C67 51 0 139 89 159Q142 170 189 93T316 56"
            fill="none"
            stroke="#11478d"
            strokeWidth="2.5"
            strokeDasharray="4 10"
            strokeLinecap="round"
          />
        </svg>
        <div className="plane">
          <Mark />
        </div>
        <div className="letter">
          <div className="row">
            <div className="letterBrand" key={choice}>
              {step < 2 || compact ? (
                React.createElement(goals[choice][2])
              ) : (
                <Net p={net} />
              )}
            </div>
            <div className="grow">
              <b>{step < 2 || compact ? goal : net}</b>
              <small>{name || "Your first campaign"}</small>
            </div>
            {step === 3 ? <CircleCheck /> : <Sparkles />}
          </div>
          <div className="faux">
            <div />
            <div />
            <div />
          </div>
        </div>
      </div>
    </div>
  );
}

export function Setup({ compact = false, finish, reservedNames = [] }) {
  let [step, setStep] = useState(0),
    [choice, setGoal] = useState(0),
    [name, setName] = useState(""),
    [destination, setDestination] = useState(""),
    [net, setNet] = useState("Instagram"),
    [err, setError] = useState(""),
    [edited, setDirty] = useState(false),
    [returning, setReturning] = useState(false),
    focus = useRef();
  let goal = goals[choice][0],
    url = cleanDestination(destination.trim()),
    count = compact ? 3 : 4,
    last = step === 3;
  function move(n) {
    setStep(n);
    setError("");
  }
  useEffect(() => {
    focus.current?.focus({ preventScroll: true });
    if (!compact) window.scrollTo(0, 0);
    else focus.current?.closest("dialog")?.scrollTo(0, 0);
  }, [step, compact]);
  function next() {
    if ((step === 1 || last) && !name.trim()) {
      setError("Give your campaign a name so you can find it later.");
      return;
    }
    if (
      (step === 1 || last) &&
      reservedNames.some((n) => n.toLowerCase() === name.trim().toLowerCase())
    ) {
      setError("That campaign name is already in use. Choose another name.");
      if (last) setStep(1);
      return;
    }
    if ((step === 1 || last) && !url) {
      setError("Enter a secure site address, such as example.com/launch.");
      return;
    }
    if (last) {
      finish({
        name: name.trim(),
        goal,
        url,
        ...(!compact
          ? { accounts: [{ p: net, h: "Choose account", mode: "Setup" }] }
          : {}),
        logs: [["Created " + name.trim(), compact ? goal : goal + " · " + net]],
      });
      return;
    }
    move(returning || (step === 1 && compact) ? 3 : step + 1);
    setReturning(false);
  }
  function revisit(n) {
    setReturning(true);
    move(n);
  }
  const Title = compact ? "h2" : "h1";
  return (
    <div
      className={compact ? "onboard quick" : "onboard"}
      data-unsaved={edited && compact ? "" : undefined}
    >
      {!compact && (
        <div className="welcomeTop">
          <div className="brand">
            <Mark />
            Channel Manager
          </div>
          <small>
            <LockKeyhole />
            Private workspace
          </small>
        </div>
      )}
      <div className="boarding">
        <PlaneArt {...{ step, choice, name, goal, net, compact }} />
        <div className="welcomeContent">
          <div className="stepLine">
            <span>
              Step {last ? count : step + 1} of {count}
            </span>
            <div>
              {Array.from({ length: count }, (_, i) => (
                <i key={i} className={i <= step ? "filled" : ""} />
              ))}
            </div>
          </div>
          <LocalForm
            key={step}
            onSubmit={(e) => {
              e.preventDefault();
              next();
            }}
            onChange={() => setDirty(true)}
            noValidate
          >
            <div className="setupText">
              <Title tabIndex={-1} ref={focus}>
                {
                  [
                    "What would make this launch a success?",
                    "What are you sharing?",
                    "Where will you share it first?",
                    "Ready to start planning?",
                  ][step]
                }
              </Title>
              <p>
                {
                  [
                    "Pick one goal to follow in Results.",
                    "Give your campaign a name and a page to send people to.",
                    "Start with one channel. You can add more later.",
                    compact
                      ? "Your accounts carry over. This campaign starts with an empty plan."
                      : "You can draft right away. Check your account before scheduling.",
                  ][step]
                }
              </p>
            </div>
            {step === 0 && (
              <div className="goalPicks">
                {goals.map(([label, desc, Icon], i) => (
                  <button
                    key={i}
                    type="button"
                    aria-pressed={choice === i}
                    onClick={() => {
                      setGoal(i);
                      setDirty(true);
                    }}
                  >
                    <div>
                      <Icon />
                    </div>
                    <div className="grow">
                      <b>{label}</b>
                      <small>{desc}</small>
                    </div>
                    <i>{choice === i && <Check />}</i>
                  </button>
                ))}
              </div>
            )}
            {step === 1 && (
              <>
                <Field
                  label="Campaign name"
                  maxLength={48}
                  placeholder="e.g. Winter launch"
                  value={name}
                  onChange={(e) => {
                    setName(e.target.value);
                    setError("");
                  }}
                />
                <Field
                  label="Destination"
                  inputMode="url"
                  autoComplete="off"
                  placeholder="example.com/launch"
                  value={destination}
                  onChange={(e) => {
                    setDestination(e.target.value);
                    setError("");
                  }}
                />
                {err && <span role="alert">{err}</span>}
              </>
            )}
            {step === 2 && (
              <>
                <Platforms net={net} setNet={setNet} />
                <div className="channelTip">
                  <Net p={net} />
                  {
                    [
                      "Plan a grid of photos, videos and existing posts.",
                      "Share a company update with your professional network.",
                      "Post short updates and answer questions.",
                      "Plan a video walkthrough for subscribers.",
                      "Publish an article on your own site.",
                    ][welcomeSocial.indexOf(net)]
                  }
                </div>
              </>
            )}
            {last && (
              <div className="summaryList">
                {[
                  ["Goal", goal],
                  ["Campaign", name],
                  ...(!compact ? [["Channel", net]] : []),
                ].map(([n, v], i) => (
                  <button type="button" key={i} onClick={() => revisit(i)}>
                    <div className="grow">
                      <small>{n}</small>
                      <b>{v}</b>
                      {i === 1 && <small>{url}</small>}
                    </div>
                    <PenLine />
                  </button>
                ))}
                {!compact && (
                  <small>Manual publishing · No account access requested</small>
                )}
              </div>
            )}
            <div className="nextLine">
              {step > 0 && (
                <B
                  cls="link"
                  onClick={() => {
                    if (returning && step === 1 && (!name.trim() || !url))
                      return next();
                    move(returning ? 3 : step === 3 && compact ? 1 : step - 1);
                    setReturning(false);
                  }}
                >
                  <ArrowLeft />
                  Back
                </B>
              )}
              <B cls="primary" type="submit">
                {last
                  ? compact
                    ? "Create campaign"
                    : "Open workspace"
                  : returning
                    ? "Save choice"
                    : "Continue"}
                <ArrowRight />
              </B>
            </div>
          </LocalForm>
        </div>
      </div>
    </div>
  );
}

export function FirstDay({ s, edit, open, showProfile }) {
  const idx = Math.max(
    0,
    s.accounts.findIndex((account) => account.mode === "Ready"),
  );
  const a = s.accounts[idx],
    ready = a?.mode === "Ready",
    pending = s.posts.find((p) => p.st === "Draft" && p.a === idx);
  if (!a)
    return (
      <div className="blank">
        <Radio />
        <h2>Choose your first channel</h2>
        <B cls="primary" onClick={() => open("add")}>
          Add account
        </B>
      </div>
    );
  return (
    <>
      <section className="hero" style={{ "--art": "url(" + sky + ")" }}>
        <div className="overline">
          <Flag />
          Campaign goal
        </div>
        <h2>{s.name}</h2>
        <p>{s.goal}</p>
      </section>
      <div className="dayStart">
        <div>
          <Net p={a.p} />
          {pending ? (
            <>
              <h2>{pending.name}</h2>
              <p>
                Draft saved. Finish account setup to schedule your reminder.
              </p>
              <B cls="primary" onClick={() => open("account", idx)}>
                Set up {a.p}
              </B>
              <B cls="subtle" onClick={() => edit(pending)}>
                Edit draft
              </B>
            </>
          ) : (
            <>
              <h2>Plan your first post</h2>
              <p>Start with an idea. See how it will look on {a.p}.</p>
              <B cls="primary" onClick={() => edit()}>
                <PenLine />
                Write a draft
              </B>
            </>
          )}
        </div>
        <div className="paper">
          <button className="result" onClick={() => open("change")}>
            <CircleCheck />
            <div className="grow">
              Review your destination<small>{s.url}</small>
            </div>
            <ChevronRight />
          </button>
          <button
            className="result"
            onClick={() => (ready ? showProfile(idx) : open("account", idx))}
          >
            {ready ? <CircleCheck /> : <Radio />}
            <div className="grow">
              {ready ? "Open " + a.p : "Set up " + a.p}
              <small>{ready ? a.h : "Required to schedule"}</small>
            </div>
            <ChevronRight />
          </button>
        </div>
      </div>
    </>
  );
}
