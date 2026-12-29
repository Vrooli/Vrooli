import type { Point, Size } from "./activity.js";
import { pointOn, type Contact, type Frame, type Travel } from "./motion.js";

type Context = CanvasRenderingContext2D;
const ink = "#062f31";
const green = "#087761";
const mint = "#71f1bd";
const white = "#fff";

function disk(ctx: Context, x: number, y: number, radius: number) {
  ctx.beginPath();
  ctx.arc(x, y, radius, 0, Math.PI * 2);
}

function stroke(ctx: Context, color: string, width: number) {
  ctx.strokeStyle = color;
  ctx.lineWidth = width;
  ctx.stroke();
}

function fill(ctx: Context, color: string | CanvasGradient) {
  ctx.fillStyle = color;
  ctx.fill();
}

function ripple(ctx: Context, box: Size, marker: Contact, progress: number) {
  ctx.save();
  ctx.translate(marker.at.x * box.width, marker.at.y * box.height);
  ctx.globalAlpha *= 1 - progress ** 2;
  const r = 9 + 17 * (1 - (1 - progress) ** 3);
  if (marker.kind === "focus") {
    ctx.beginPath();
    const edge = 13 - 3 * progress;
    for (let i = 0; i < 4; i++) {
      ctx.moveTo(-edge, -edge + 6);
      ctx.lineTo(-edge, -edge);
      ctx.lineTo(-edge + 6, -edge);
      ctx.rotate(Math.PI / 2);
    }
  } else {
    disk(ctx, 0, 0, r);
    fill(ctx, "#46deaa38");
  }
  stroke(ctx, "#022e2bbc", 3.5);
  stroke(ctx, mint, 1.8);
  ctx.restore();
}

function gesture(ctx: Context, box: Size, path: Travel, at: Point) {
  const x = path.start.x * box.width;
  const y = path.start.y * box.height;
  const endX = at.x * box.width, endY = at.y * box.height;
  if (Math.hypot(endX - x, endY - y) < 1) return;
  const core = ctx.createLinearGradient(x, y, endX, endY);
  core.addColorStop(0, "#ffffff");
  core.addColorStop(1, mint);
  ctx.beginPath();
  ctx.moveTo(x, y);
  ctx.lineTo(endX, endY);
  stroke(ctx, "#082d33aa", 6);
  ctx.strokeStyle = core;
  ctx.lineWidth = 2.5;
  ctx.stroke();
  disk(ctx, x, y, 4);
  fill(ctx, white);
  stroke(ctx, ink, 1.5);
}

// Demonstration mode leaves a short, tapering trace of the actual reach.
// The endpoint stays unobscured and the trace vanishes when movement stops.
function trail(ctx: Context, box: Size, path: Travel, now: number) {
  const span = Math.min(128, path.duration * 0.75);
  const end = path.startTime + path.duration;
  const fade = 1 - Math.min(1, Math.max(0, (now - end) / span));
  if (fade <= 0) return;
  ctx.save();
  const alpha = ctx.globalAlpha * fade;
  let prior = pointOn(path, now - span);
  for (let index = 1; index <= 12; index++) {
    const width = index / 12;
    const point = pointOn(path, now - span * (1 - width));
    if (point.x === prior.x && point.y === prior.y) continue;
    ctx.beginPath();
    ctx.moveTo(prior.x * box.width, prior.y * box.height);
    ctx.lineTo(point.x * box.width, point.y * box.height);
    ctx.globalAlpha = alpha * width;
    stroke(ctx, "#06363685", 1 + width * 5);
    stroke(ctx, mint, 0.5 + width * 3);
    prior = point;
  }
  ctx.restore();
}

function tip(ctx: Context, point: Point, box: Size, frame: Frame) {
  ctx.save();
  const x = point.x * box.width, y = point.y * box.height;
  ctx.translate(x, y);
  ctx.shadowColor = "#001d2566";
  ctx.shadowBlur = 4;
  ctx.shadowOffsetY = 2;
  const scale = (frame.pace === "demonstration" ? 1.18 : 1) * (frame.pressed ? 0.88 : 1);
  ctx.scale(scale, scale);
  if (frame.kind === "tap" || frame.kind === "swipe") {
    disk(ctx, 0, 0, 11);
    fill(ctx, "#0a8e7899");
    stroke(ctx, ink, 4);
    stroke(ctx, white, 2);
    disk(ctx, 0, 0, 3);
    fill(ctx, white);
  } else {
    if (x > box.width - 24) ctx.scale(-1, 1);
    if (y > box.height - 31) ctx.scale(1, -1);
    ctx.beginPath();
    ctx.moveTo(0, 0);
    ctx.lineTo(20, 12);
    ctx.lineTo(11.5, 13.8);
    ctx.lineTo(16, 22.6);
    ctx.lineTo(11.8, 24.5);
    ctx.lineTo(7.4, 15.5);
    ctx.lineTo(1.5, 22);
    ctx.closePath();
    stroke(ctx, "#041d26b3", 4.2);
    fill(ctx, frame.pressed ? "#0ba87a" : green);
    stroke(ctx, white, 2.1);
  }
  ctx.restore();
}

function fit(ctx: Context, text: string, max: number) {
  if (ctx.measureText(text).width <= max) return text;
  const glyphs = Array.from(text);
  while (glyphs.length > 0 && ctx.measureText(glyphs.join("") + "…").width > max) glyphs.pop();
  return glyphs.length ? glyphs.join("") + "…" : "";
}

function indicator(ctx: Context, frame: Frame, color: string, cx: number, cy: number) {
  const dots = frame.kind === "typing";
  for (let i = 0; i < (dots ? 3 : 1); ++i) {
    const x = dots ? cx + (i - 1) * 6 : cx;
    const t = frame.age / 800 - i * 0.14;
    const rise = dots && frame.pace !== "instant" ? 2.7 * Math.max(0, Math.sin(Math.PI * 2 * t)) ** 2 : 0;
    disk(ctx, x, cy - rise, dots ? 1.8 : 3.3);
    fill(ctx, color);
  }
}

// Pick a side from the verified destination once for the whole reach. A
// label that flips sides mid-flight is harder to track than the pointer.
// On phones dock it along a free edge so it cannot cover the tapped result.
export function labelPosition(box: Size, label: Size, rtl: boolean, at?: Point, destination = at, typing = false): Point {
  const end = box.width - label.width;
  const bottom = box.height - label.height;
  if (!at || !destination || (!typing && box.width < 420) || box.height < 144) {
    const nearTop = destination && destination.y * box.height < label.height + 30;
    return {
      x: rtl ? Math.min(9, end - 4) : Math.max(4, end - 9),
      y: nearTop ? Math.max(4, bottom - 9) : Math.min(9, bottom - 4),
    };
  }
  const x = at.x * box.width;
  const y = at.y * box.height;
  const targetX = destination.x * box.width;
  const left = rtl ? targetX > label.width + 23 : targetX > end - 23;
  const dx = typing ? -label.width / 2 : left ? -label.width - 19 : 19;
  const gap = typing ? 32 : 18;
  const dy = destination.y * box.height >= label.height + gap + 6 ? -label.height - gap : Math.max(24, gap);
  return {
    x: Math.max(5, Math.min(end - 5, Math.round(x + dx))),
    y: Math.max(4, Math.min(bottom - 4, Math.round(y + dy))),
  };
}

function badge(ctx: Context, box: Size, frame: Frame, title: string, family: string) {
  const demo = frame.pace === "demonstration";
  const textSize = demo ? 14 : 13;
  const h = demo ? 31 : 28;
  if (box.width < 56 || box.height < (frame.at ? 2 * h + 56 : h + 8)) return;
  const leading = frame.kind === "typing" ? 33 : 22;
  const rtl = ctx.direction === "rtl";
  ctx.font = `600 ${textSize}px ${family}`;
  const label = fit(ctx, title, Math.min(232, box.width - leading - 24));
  const w = leading + Math.ceil(ctx.measureText(label).width) + 11;
  const position = labelPosition(box, { width: w, height: h }, rtl, frame.typingAnchor ?? frame.at, frame.destination, !!frame.typingAnchor);
  ctx.save();
  ctx.translate(position.x, position.y);
  ctx.beginPath();
  ctx.roundRect(0, 0, w, h, h / 2);
  ctx.shadowColor = "#06222755";
  ctx.shadowOffsetY = 2;
  ctx.shadowBlur = 5;
  fill(ctx, demo ? "#f9fffc" : ink);
  ctx.shadowBlur = ctx.shadowOffsetY = 0;
  ctx.shadowColor = "transparent";
  stroke(ctx, demo ? green : "#fcffffcd", 1.35);
  indicator(ctx, frame, demo ? green : mint, rtl ? w - leading / 2 : leading / 2, h / 2);
  ctx.fillStyle = demo ? ink : white;
  ctx.textAlign = "start";
  ctx.textBaseline = "middle";
  ctx.fillText(label, rtl ? w - leading : leading, h / 2 + 0.8);
  ctx.restore();
}

export function paint(ctx: Context, box: Size, frame: Frame, title: string, family: string) {
  ctx.save();
  ctx.globalAlpha = frame.opacity;
  ctx.lineJoin = "round";
  ctx.lineCap = "round";
  if (frame.tail) trail(ctx, box, frame.tail, frame.now);
  for (const marker of frame.contacts) {
    if (frame.now < marker.when) continue;
    const progress = frame.pace === "instant" ? 0.35 : Math.min(1, (frame.now - marker.when) / 435);
    ripple(ctx, box, marker, progress);
  }
  if (frame.at) {
    if (frame.gesture) gesture(ctx, box, frame.gesture, frame.at);
    tip(ctx, frame.at, box, frame);
  }
  if (title) badge(ctx, box, frame, title, family);
  ctx.restore();
}
