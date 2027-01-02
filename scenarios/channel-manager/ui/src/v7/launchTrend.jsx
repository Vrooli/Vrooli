import React, { useState } from "react";
import { fmt } from "./shared";

// Daily totals are events. A purchase can follow an earlier visit, so avoid treating these as a cohort.
export function LaunchTrend({ values, label, total, dates }) {
  const [point, setPoint] = useState(null),
    fillId = React.useId();
  const peak = Math.max(...values),
    steps = [
      1, 2, 3, 4, 5, 6, 8, 10, 12, 15, 20, 24, 30, 32, 40, 50, 60, 80, 100, 120,
      150, 200, 300, 500, 600, 800, 1000, 1200, 1500, 2000, 2400, 3000, 4000,
      5000, 6000, 8000, 10000,
    ];
  const ceiling = steps.find((n) => n >= peak) || peak,
    parts = ceiling <= 4 ? ceiling : ceiling % 4 === 0 ? 4 : 3;
  const index = Math.min(
    point ?? (total ? values.length - 1 : values.indexOf(peak)),
    values.length - 1,
  );
  const day = (i) => fmt(dates[i], { month: "short", day: "numeric" }),
    num = (n) => n.toLocaleString("en-US");
  const px = (i) => (i / (values.length - 1)) * 100,
    py = (v) => 100 - (v / ceiling) * 100;
  // Slope-limited cubic joins keep the curve inside the sampled interval.
  const slope = values.map((v, i) => {
    const a = v - values[i - 1],
      b = values[i + 1] - v;
    if (i === 0) return b;
    if (i === values.length - 1) return a;
    return a * b <= 0 ? 0 : (2 * a * b) / (a + b);
  });
  const path = values.reduce((path, v, i) => {
    if (!i) return "M0 " + py(v);
    const d = px(1) / 3;
    return (
      path +
      " C" +
      (px(i - 1) + d) +
      " " +
      py(values[i - 1] + slope[i - 1] / 3) +
      " " +
      (px(i) - d) +
      " " +
      py(v - slope[i] / 3) +
      " " +
      px(i) +
      " " +
      py(v)
    );
  }, "");
  const tick = (n) =>
    n >= 1000
      ? num(Math.round(n / 100) / 10) + "k"
      : num(Math.round(n * 10) / 10);
  const active = day(index) + " · " + num(values[index]);
  function read(e) {
    const box = e.currentTarget.getBoundingClientRect();
    if (!Number.isFinite(e.clientX) || !box.width) return;
    setPoint(
      Math.min(
        values.length - 1,
        Math.max(
          0,
          Math.round(
            ((e.clientX - box.left) / box.width) * (values.length - 1),
          ),
        ),
      ),
    );
  }
  function keys(e) {
    const k = {
      ArrowLeft: index - 1,
      ArrowDown: index - 1,
      ArrowUp: index + 1,
      ArrowRight: index + 1,
      Home: 0,
      End: values.length - 1,
    }[e.key];
    if (k !== undefined) {
      e.preventDefault();
      setPoint(Math.min(values.length - 1, Math.max(0, k)));
    }
  }
  return (
    <div
      className={"oc-plot" + (values.length > 3 ? " oc-week" : "")}
      role="slider"
      tabIndex={0}
      aria-label={(total ? "Cumulative " : "Daily ") + label}
      aria-valuetext={active}
      aria-valuemin={0}
      aria-valuemax={values.length - 1}
      aria-valuenow={index}
      onPointerDown={(e) => {
        e.currentTarget.setPointerCapture(e.pointerId);
        read(e);
      }}
      onPointerMove={(e) => {
        if (e.pointerType === "mouse" || e.buttons) read(e);
      }}
      onPointerLeave={(e) => {
        if (e.pointerType === "mouse") setPoint(null);
      }}
      onKeyDown={keys}
    >
      {Array.from({ length: parts + 1 }, (_, i) => (
        <div
          aria-hidden
          key={i}
          className="oc-grid"
          style={{ top: (i / parts) * 100 + "%" }}
        >
          <span>{tick(ceiling * (1 - i / parts))}</span>
        </div>
      ))}
      <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden>
        <defs>
          <linearGradient id={fillId} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" stopColor="#4c89ff" stopOpacity=".30" />
            <stop offset="1" stopColor="#89c7ff" stopOpacity=".08" />
          </linearGradient>
        </defs>
        <path d={path + " V100 H0Z"} fill={"url(#" + fillId + ")"} />
        <path
          d={path}
          stroke="#2858ee"
          strokeWidth="3"
          fill="none"
          vectorEffect="non-scaling-stroke"
          strokeLinecap="round"
        />
      </svg>
      {values.map((v, i) => (
        <div
          key={i}
          aria-hidden
          className={"oc-pt" + (i === index ? " active" : "")}
          style={{ left: px(i) + "%", top: py(v) + "%" }}
        >
          <i />
          <span>{day(i)}</span>
          {i === index && (
            <b
              style={{
                "--align":
                  i === 0 ? "18%" : i === values.length - 1 ? "82%" : "50%",
              }}
            >
              {active}
            </b>
          )}
        </div>
      ))}
    </div>
  );
}
