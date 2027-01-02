import React, { useState, useEffect, useRef } from "react";
import {
  Sun,
  CalendarDays,
  MessagesSquare,
  ChartNoAxesColumn,
  Radio,
  History,
  Globe2,
  TriangleAlert,
  ShieldCheck,
  CheckCheck,
  ArrowLeft,
  X,
  ArrowRight,
} from "lucide-react";

import sky from "./sky.webp";
import { Attachment } from "./attachment";
export { sky };
export * from "lucide-react";

export function clock(zone) {
  const now = new Date();
  return {
    day: now.toLocaleDateString("sv-SE", { timeZone: zone }),
    time: now.toLocaleTimeString("en-GB", {
      timeZone: zone,
      hour: "2-digit",
      minute: "2-digit",
    }),
  };
}
export let date = clock().day;
export function refreshDay(zone) {
  date = clock(zone).day;
}
export const post = (id, name, a, day, t, st, art, copy = "", link = "") => ({
  id,
  name,
  a,
  d: dayAt(day),
  t,
  st,
  art,
  copy,
  link,
  rev: 1,
  alt: "",
});
export function Thumb(props) {
  return props.released || props.mediaURL ? <Attachment {...props} /> : null;
}
export const platforms = ["LinkedIn", "X", "YouTube", "Website", "Instagram"],
  abbr = ["in", "𝕏", "▶", ""];
export const fmt = (
  day,
  opts = { weekday: "short", month: "short", day: "numeric" },
) =>
  !day
    ? "Choose date"
    : new Date(day + "T12:00").toLocaleDateString("en-US", opts);
export const dayAt = (n) =>
  new Date(Date.parse(date) + 864e5 * n).toISOString().slice(0, 10);
export const time = (t) =>
  !t
    ? "Choose time"
    : ((+t.slice(0, 2) + 11) % 12) +
      1 +
      t.slice(2) +
      (+t.slice(0, 2) < 12 ? " AM" : " PM");
export const nav = [
  ["Today", Sun],
  ["Planner", CalendarDays],
  ["Inbox", MessagesSquare],
  ["Results", ChartNoAxesColumn],
  ["Accounts", Radio],
  ["Activity", History],
];
export const styles = ["#086ac0", "#10131b", "#ed2733", "#2563eb"];
export function Net({ p }) {
  let i = platforms.indexOf(p);
  if (i === 4)
    return (
      <span role="img" className="net nt4" title={p} aria-label={p}>
        <Gram />
      </span>
    );
  return (
    <span
      role="img"
      className={"net nt" + i}
      aria-label={p}
      title={p}
      style={{ background: styles[i] }}
    >
      {abbr[i] || <Globe2 />}
    </span>
  );
}
export function Mark() {
  return (
    <svg viewBox="0 0 36 36" width="35" height="35" fill="none">
      <path
        fill="#2355ef"
        d="M2 14Q1 12 4 11L32 2Q35 1 34 5L25 32Q24 35 21 33L13 24L28 8L10 21Z"
      />
      <path fill="#759afa" d="M9 23L15 27L8 33Z" />
    </svg>
  );
}
export function B({ children, cls = "", ...p }) {
  return (
    <button type="button" className={"btn " + cls} {...p}>
      {children}
    </button>
  );
}
export function Tabs({ items, v, set }) {
  return (
    <div className="tabs">
      {items.map((x) => (
        <B key={x} aria-pressed={x === v} onClick={() => set(x)}>
          {x}
        </B>
      ))}
    </div>
  );
}
export function Field({ label, children, ...p }) {
  return (
    <label>
      {label}
      {children || <input {...p} />}
    </label>
  );
}
export function Hint({ children, warn }) {
  return (
    <div className={"hint " + (warn ? "warn" : "")}>
      {warn ? <TriangleAlert /> : <ShieldCheck />}
      <div>{children}</div>
    </div>
  );
}
export function Blank({ children }) {
  return (
    <div className="blank">
      <CheckCheck />
      {children}
    </div>
  );
}
export function Sheet({ children, wide, title, close, back }) {
  let d = useRef(),
    [confirm, E] = useState(null);
  useEffect(() => {
    if (d.current) d.current.scrollTop = 0;
  }, [title]);
  function guard(f) {
    if (d.current.querySelector("[data-unsaved]")) E(() => f);
    else f();
  }
  useEffect(() => {
    let x = d.current;
    x.showModal();
    return () => x.close();
  }, []);
  return (
    <dialog
      ref={d}
      aria-label={title}
      className={wide ? "wide" : ""}
      onCancel={(e) => {
        e.preventDefault();
        guard(back || close);
      }}
      onPointerDown={(e) => {
        if (e.target === d.current) guard(close);
      }}
    >
      <div className="sheet">
        <div className="bar">
          {back && (
            <B aria-label="Back" onClick={() => guard(back)}>
              <ArrowLeft />
            </B>
          )}
          <h2>{title}</h2>
          <B aria-label="Close" onClick={() => guard(close)}>
            <X />
          </B>
        </div>
        {children}
        {confirm && (
          <Sheet close={() => E(null)} title="Discard unsaved changes?">
            <div className="body">
              <p>Closing will discard what you’ve entered here.</p>
              <div className="actions">
                <B cls="primary" onClick={() => E(null)}>
                  Keep editing
                </B>
                <B cls="line" onClick={confirm}>
                  Discard edits
                </B>
              </div>
            </div>
          </Sheet>
        )}
      </div>
    </dialog>
  );
}
export function LocalForm({ children, onSubmit, ...props }) {
  return (
    <form
      {...props}
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit(e);
      }}
    >
      {children}
    </form>
  );
}
export function Form({ children, label, onSubmit }) {
  return (
    <LocalForm
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit(Object.fromEntries(new FormData(e.target)));
      }}
    >
      {children}
      <B type="submit" cls="primary">
        {label}
        <ArrowRight />
      </B>
    </LocalForm>
  );
}
export function Gram() {
  return (
    <svg
      viewBox="0 0 24 24"
      width="78%"
      height="78%"
      fill="none"
      stroke="currentColor"
      strokeWidth="2.25"
      aria-hidden
    >
      <rect x="2" y="2" width="20" height="20" rx="6" />
      <circle cx="12" cy="12" r="4.7" />
      <circle cx="18" cy="6.35" r="1.3" fill="currentColor" stroke="none" />
    </svg>
  );
}
