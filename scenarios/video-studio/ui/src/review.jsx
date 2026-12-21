import { modelCredits } from "./ShowcasePlan.jsx";
import PurposeFilter from "./PurposeFilter.jsx";
import React, {
  forwardRef, useCallback, useEffect, useImperativeHandle, useMemo, useRef, useState,
} from "react";

async function api(path, options = {}) {
  const response = await fetch(path, {
    headers: { "Content-Type": "application/json", ...(options.headers || {}) },
    ...options,
  });
  const text = await response.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = { error: { message: text } }; }
  if (!response.ok) {
    const message = data?.error?.message || data?.verification_error || `HTTP ${response.status}`;
    throw new Error(message);
  }
  return data;
}

function formatDuration(seconds) {
  const s = Number(seconds || 0);
  if (!s) return "—";
  const m = Math.floor(s / 60);
  const r = Math.round(s % 60);
  return m > 0 ? `${m}:${String(r).padStart(2, "0")}` : `${s.toFixed(1)}s`;
}
function clock(seconds) {
  const s = Math.max(0, Number(seconds || 0));
  const m = Math.floor(s / 60);
  return `${m}:${(s - m * 60).toFixed(1).padStart(4, "0")}`;
}
function shortId(value, length = 12) {
  const text = String(value || "");
  return text.length > length ? `${text.slice(0, length)}…` : text;
}
function formatBytes(n) {
  const v = Number(n) || 0;
  if (v < 1024) return `${v} B`;
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} KB`;
  return `${(v / (1024 * 1024)).toFixed(1)} MB`;
}
function humanize(value) {
  return String(value || "").replace(/[-_]+/g, " ").replace(/\b\w/g, (c) => c.toUpperCase());
}
function mediaLocations(version, roles) {
  const out = [];
  for (const media of version?.media || []) {
    if (!roles.includes(media.role)) continue;
    for (const location of media.locations || []) out.push({ ...location, mediaRole: media.role });
  }
  return out;
}
function thumbnailLocationId(version) {
  return mediaLocations(version, ["thumbnail"])[0]?.id || "";
}
function latestReview(version) {
  const reviews = (version?.reviews || []).filter((r) => r && (r.rating !== null || r.feedback || r.decision));
  if (!reviews.length) return null;
  return [...reviews].sort((a, b) => String(b.reviewed_at || b.created_at).localeCompare(String(a.reviewed_at || a.created_at)))[0];
}
function stateClass(value) {
  if (value === "needs_investigation") return "bad";
  if (value === "needs_revision") return "warn";
  if (value === "publish_ready") return "good";
  return "";
}
function captureFrame(video, maxWidth = 420, quality = 0.7) {
  try {
    const vw = video.videoWidth, vh = video.videoHeight;
    if (!vw || !vh) return "";
    const scale = Math.min(1, maxWidth / vw);
    const canvas = document.createElement("canvas");
    canvas.width = Math.round(vw * scale);
    canvas.height = Math.round(vh * scale);
    canvas.getContext("2d").drawImage(video, 0, 0, canvas.width, canvas.height);
    return canvas.toDataURL("image/jpeg", quality);
  } catch { return ""; }
}

const MARKUP_COLORS = [
  ["#e5484d", "Red", "1"],
  ["#f59e0b", "Amber", "2"],
  ["#2563eb", "Blue", "3"],
  ["#ffffff", "White", "4"],
];
const TOOL_LABEL = { select: "Select", rect: "Box", pin: "Pin", pen: "Draw", frame: "Frame" };
const VERDICTS = [
  { id: "Approve", label: "Approve", hint: "Ready to ship as this exact version.", decision: "publish_as_is", rating: 10, tone: "good" },
  { id: "Promising", label: "Promising", hint: "Right direction; specific fixes remain.", decision: "revise", rating: 7, tone: "info" },
  { id: "Needs work", label: "Needs work", hint: "Blockers remain; not ready.", decision: "revise", rating: 4, tone: "warn" },
];
const ASPECT_RATINGS = [
  ["story", "Story"], ["script", "Script"], ["visuals", "Visuals"],
  ["motion", "Motion"], ["sound", "Sound"], ["packaging", "Packaging"],
];
const ASPECT_LABELS = Object.fromEntries(ASPECT_RATINGS);

function reviewVerdict(review) {
  if (!review) return "";
  if (review.decision === "publish_as_is") return "Approve";
  if (review.decision === "publishable") return Number(review.rating) >= 9.5 ? "Approve" : "Promising";
  if (review.decision === "revise" || review.decision === "reject") {
    return Number(review.rating) >= 7 ? "Promising" : "Needs work";
  }
  if (review.rating !== null && review.rating !== undefined) {
    return Number(review.rating) >= 9 ? "Approve" : Number(review.rating) >= 6 ? "Promising" : "Needs work";
  }
  return "";
}
function verdictTone(label) {
  return VERDICTS.find((v) => v.id === label)?.tone || "";
}

/* ── Evidence rendering ──────────────────────────────────────────────── */

function ShapeSvg({ annotation, dimmed }) {
  const stroke = annotation.color || "#e5484d";
  if (!annotation.shape) return null;
  if (annotation.tool === "rect") {
    return (
      <rect x={annotation.shape.x * 1000} y={annotation.shape.y * 1000}
        width={annotation.shape.w * 1000} height={annotation.shape.h * 1000}
        fill="none" stroke={stroke} strokeWidth="4" vectorEffect="non-scaling-stroke"
        className={dimmed ? "markup-dim" : ""} />
    );
  }
  if (annotation.tool === "pen") {
    return (
      <polyline points={(annotation.shape.points || []).map((p) => `${p.x * 1000},${p.y * 1000}`).join(" ")}
        fill="none" stroke={stroke} strokeWidth="4" strokeLinecap="round" strokeLinejoin="round"
        vectorEffect="non-scaling-stroke" className={dimmed ? "markup-dim" : ""} />
    );
  }
  return null;
}

function MarkupThumb({ item, index, at, image, onSeek, onRemove }) {
  const tool = item.tool || "rect";
  const shape = item.shape || null;
  const time = at ?? item.t ?? 0;
  const src = image || item.thumb || item.image_data_url || "";
  const pin = tool === "pin" && shape;
  const label = tool === "frame" ? `Frame ${clock(time)}` : `${TOOL_LABEL[tool] || "Markup"}${index ? ` #${index}` : ""} · ${clock(time)}`;
  return (
    <div className="evidence-card">
      <button type="button" className="evidence-visual" onClick={() => onSeek?.(time)} title={`Seek to ${clock(time)}`}>
        {src ? <img src={src} alt="" /> : <span className="evidence-blank" />}
        {shape && !pin && (
          <svg viewBox="0 0 1000 1000" preserveAspectRatio="none" aria-hidden="true">
            <ShapeSvg annotation={{ tool, shape, color: item.color }} />
          </svg>
        )}
        {pin && <span className="thumb-pin" style={{ left: `${shape.x * 100}%`, top: `${shape.y * 100}%`, background: item.color || "#e5484d" }}>{index || 1}</span>}
        <span className="evidence-time">{clock(time)}</span>
      </button>
      <div className="evidence-cap">
        <span>{label}</span>
        {onRemove && <button type="button" className="evidence-x" onClick={() => onRemove(item.id)} aria-label="Remove">×</button>}
      </div>
    </div>
  );
}

function RangeThumb({ range, onSeek, onRemove }) {
  const start = Math.min(range.start, range.end);
  const end = Math.max(range.start, range.end);
  return (
    <div className="evidence-card range-evidence-card">
      <div className="range-thumbs">
        <button type="button" className="evidence-visual" onClick={() => onSeek?.(start)} title={`Seek to ${clock(start)}`}>
          {range.startThumb ? <img src={range.startThumb} alt="" /> : <span className="evidence-blank" />}
          <span className="evidence-time">in {clock(start)}</span>
        </button>
        <button type="button" className="evidence-visual" onClick={() => onSeek?.(end)} title={`Seek to ${clock(end)}`}>
          {range.endThumb ? <img src={range.endThumb} alt="" /> : <span className="evidence-blank" />}
          <span className="evidence-time">out {clock(end)}</span>
        </button>
      </div>
      <div className="evidence-cap">
        <span>Segment · {clock(start)}–{clock(end)}</span>
        {onRemove && <button type="button" className="evidence-x" onClick={onRemove} aria-label="Remove segment">×</button>}
      </div>
    </div>
  );
}

function AttachmentCard({ item, onRemove }) {
  const isImage = item.kind === "image" && item.data_url;
  const isText = item.kind === "text";
  return (
    <div className="evidence-card attachment-evidence-card">
      {isImage ? (
        <a className="evidence-visual" href={item.data_url} target="_blank" rel="noreferrer" title={item.name}>
          <img src={item.data_url} alt="" />
          <span className="evidence-time">{formatBytes(item.size_bytes)}</span>
        </a>
      ) : isText ? (
        <div className="evidence-text-card">
          <span className="evidence-file-glyph">TXT</span>
          <span className="evidence-text-excerpt">{(item.preview_text || "").slice(0, 180)}</span>
        </div>
      ) : (
        <div className="evidence-file-card">
          <span className="evidence-file-glyph">FILE</span>
          <span>{item.mime || "file"}</span>
        </div>
      )}
      <div className="evidence-cap">
        <span title={item.name}>{item.name}</span>
        {onRemove && <button type="button" className="evidence-x" onClick={() => onRemove(item.id)} aria-label="Remove attachment">×</button>}
      </div>
    </div>
  );
}

function AspectRatingChips({ scores }) {
  const keys = Object.keys(scores || {});
  if (!keys.length) return null;
  return (
    <div className="finding-ratings">
      {keys.map((key) => (
        <span key={key} className="rating-chip"><span>{ASPECT_LABELS[key] || humanize(key)}</span><b>{scores[key]}</b></span>
      ))}
    </div>
  );
}

function DraftEvidenceTray({
  annotations, range, attachments, aspectRatings, onSeek, onRemoveAnnotation,
  onRemoveAttachment, onClearRange, onClearRatings,
}) {
  const hasRange = range?.start !== null && range?.start !== undefined && range?.end !== null && range?.end !== undefined;
  const hasRatings = Object.keys(aspectRatings || {}).length > 0;
  const count = annotations.length + (hasRange ? 1 : 0) + attachments.length + (hasRatings ? 1 : 0);
  if (!count) return null;
  return (
    <div className="draft-evidence">
      <div className="draft-evidence-head"><strong>Attachments</strong><span>{count} attached to this feedback</span></div>
      <div className="draft-evidence-strip">
        {annotations.map((item, i) => (
          <MarkupThumb key={item.id} item={item} index={item.tool === "frame" ? 0 : i + 1} image={item.thumb} onSeek={onSeek} onRemove={onRemoveAnnotation} />
        ))}
        {hasRange && <RangeThumb range={range} onSeek={onSeek} onRemove={onClearRange} />}
        {attachments.map((item) => (
          <AttachmentCard key={item.id} item={item} onRemove={onRemoveAttachment} />
        ))}
        {hasRatings && (
          <div className="evidence-card ratings-evidence-card">
            <div className="evidence-visual ratings-tile">
              <div className="finding-ratings">
                {Object.entries(aspectRatings).map(([key, value]) => (
                  <span key={key} className="rating-chip"><span>{ASPECT_LABELS[key] || humanize(key)}</span><b>{value}</b></span>
                ))}
              </div>
            </div>
            <div className="evidence-cap">
              <span>Ratings · {Object.keys(aspectRatings).length} set</span>
              <button type="button" className="evidence-x" onClick={onClearRatings} aria-label="Clear ratings">×</button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

function FindingEvidenceStrip({ evidence, onSeek }) {
  const list = Array.isArray(evidence) ? evidence : (evidence ? [evidence] : []);
  if (!list.length) return null;
  const items = [];
  list.forEach((item, i) => {
    if (typeof item === "string") {
      items.push(<div key={`s-${i}`} className="finding-evidence-text">{item}</div>);
      return;
    }
    if (!item || typeof item !== "object") return;
    if (item.type === "video-markup") {
      items.push(<MarkupThumb key={`m-${i}`} item={item} index={i + 1} at={item.at_seconds} image={item.image_data_url} onSeek={onSeek} />);
    } else if (item.type === "frame") {
      items.push(<MarkupThumb key={`f-${i}`} item={{ tool: "frame", color: item.color, thumb: item.image_data_url }} at={item.at_seconds} image={item.image_data_url} onSeek={onSeek} />);
    } else if (item.type === "time-range") {
      items.push(<RangeThumb key={`r-${i}`} range={{ start: item.start_seconds, end: item.end_seconds, startThumb: item.start_image_data_url, endThumb: item.end_image_data_url }} onSeek={onSeek} />);
    } else if (item.type === "attachment") {
      items.push(<AttachmentCard key={`a-${i}`} item={item} />);
    } else if (item.type === "aspect_ratings") {
      items.push(<AspectRatingChips key={`ar-${i}`} scores={item.scores} />);
    } else {
      items.push(<div key={`o-${i}`} className="finding-evidence-text mono">{JSON.stringify(item)}</div>);
    }
  });
  return <div className="finding-evidence-strip">{items}</div>;
}

/* ── Version strip ───────────────────────────────────────────────────── */

function VersionStrip({ work, activeVersionId, onSelect, fallbackThumb }) {
  const versions = work?.versions || [];
  if (!versions.length) return null;
  const sorted = [...versions].sort((a, b) => {
    const rank = (v) => v.baseline ? 4 : (v.status === "deliverable" ? 0 : 1) + (v.role === "master" || v.role === "film" ? 0 : 2);
    return rank(a) - rank(b) || String(b.created_at || "").localeCompare(String(a.created_at || ""));
  });
  return (
    <div className="version-switch" role="group" aria-label="Exact versions">
      {sorted.map((version) => {
        const thumb = thumbnailLocationId(version) || (version.id === activeVersionId ? fallbackThumb : "");
        const review = latestReview(version);
        const active = version.id === activeVersionId;
        return (
          <button type="button" key={version.id} className={`version-thumb ${active ? "active" : ""}`} onClick={() => onSelect(version.id)} aria-pressed={active} title={version.id}>
            <span className="vt-image">
              {thumb ? <img src={`/api/v1/locations/${thumb}/content`} alt="" loading="lazy" /> : <span className="vt-placeholder">{formatDuration(version.duration_seconds)}</span>}
            </span>
            <span className="vt-label">{version.baseline ? version.version_label : shortId(version.id, 18)}</span>
            <span className="vt-sub">{review?.rating !== null && review?.rating !== undefined ? `${review.rating}/10` : (version.status || "—")}</span>
          </button>
        );
      })}
    </div>
  );
}

/* ── Video stage + timeline ──────────────────────────────────────────── */

function useFilmstrip(src, duration, count = 16) {
  const [frames, setFrames] = useState([]);
  useEffect(() => {
    setFrames([]);
    if (!src || !duration) return undefined;
    let cancelled = false;
    const video = document.createElement("video");
    video.muted = true; video.preload = "auto"; video.playsInline = true; video.src = src;
    const seek = (t) => new Promise((resolve) => {
      let settled = false;
      const done = () => { if (settled) return; settled = true; video.removeEventListener("seeked", done); resolve(); };
      video.addEventListener("seeked", done);
      setTimeout(done, 850);
      try { video.currentTime = t; } catch { done(); }
    });
    async function build() {
      const total = Math.max(6, Math.min(count, Math.ceil(duration / 1.6) || 8));
      const out = [];
      for (let i = 0; i < total; i += 1) {
        if (cancelled) return;
        await seek(((i + 0.5) / total) * duration);
        if (cancelled) return;
        if (!video.videoWidth || !video.videoHeight) continue;
        const h = 110;
        const w = Math.max(44, Math.round(h * (video.videoWidth / video.videoHeight)));
        const canvas = document.createElement("canvas");
        canvas.width = w; canvas.height = h;
        try {
          canvas.getContext("2d").drawImage(video, 0, 0, w, h);
          out.push({ t: ((i + 0.5) / total) * duration, url: canvas.toDataURL("image/jpeg", 0.6) });
          if (!cancelled) setFrames([...out]);
        } catch { /* best-effort */ }
      }
      video.removeAttribute("src"); try { video.load(); } catch { /* ignore */ }
    }
    video.addEventListener("loadedmetadata", build, { once: true });
    video.load();
    return () => {
      cancelled = true;
      video.removeAttribute("src");
      try { video.load(); } catch { /* ignore */ }
    };
  }, [src, duration, count]);
  return frames;
}

function useVideoClock(videoRef, playing, onTime) {
  useEffect(() => {
    if (!playing) return undefined;
    let raf = 0;
    const tick = () => {
      const video = videoRef.current;
      if (video) onTime(video.currentTime);
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [playing, videoRef, onTime]);
}

function VideoStage({
  videoRef, version, src, poster, annotations, addAnnotation, removeAnnotation,
  currentTime, setCurrentTime, duration, setDuration, playing, setPlaying,
  tool, setTool, color, setColor, onAddFrame, onUndo, onSeek,
}) {
  const frameRef = useRef(null);
  const dragRef = useRef(null);
  const [draft, setDraft] = useState(null);
  const portrait = (version?.height || 0) > (version?.width || 0);
  const width = version?.width || 1080;
  const height = version?.height || 1920;
  useVideoClock(videoRef, playing, setCurrentTime);

  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    video.pause();
    setPlaying(false);
    setCurrentTime(0);
    setDraft(null);
    try { video.load(); } catch { /* ignore */ }
  }, [src, videoRef, setPlaying, setCurrentTime]);

  function togglePlay() {
    const video = videoRef.current;
    if (!video) return;
    if (video.paused) { video.play().catch(() => {}); setPlaying(true); }
    else { video.pause(); setPlaying(false); }
  }
  function seekTo(t) {
    const video = videoRef.current;
    const clamped = Math.max(0, Math.min(Number.isFinite(duration) && duration > 0 ? duration : t, t));
    if (video) video.currentTime = clamped;
    setCurrentTime(clamped);
  }
  function normPoint(event) {
    const rect = frameRef.current.getBoundingClientRect();
    return {
      x: Math.max(0, Math.min(1, (event.clientX - rect.left) / rect.width)),
      y: Math.max(0, Math.min(1, (event.clientY - rect.top) / rect.height)),
    };
  }
  function onPointerDown(event) {
    if (tool === "select") return;
    event.preventDefault();
    const video = videoRef.current;
    if (video && !video.paused) { video.pause(); setPlaying(false); }
    frameRef.current.setPointerCapture?.(event.pointerId);
    const p = normPoint(event);
    dragRef.current = { tool, start: p };
    if (tool === "rect") setDraft({ tool, shape: { x: p.x, y: p.y, w: 0, h: 0 } });
    else if (tool === "pen") setDraft({ tool, shape: { points: [p] } });
  }
  function onPointerMove(event) {
    const drag = dragRef.current;
    if (!drag) return;
    const p = normPoint(event);
    if (drag.tool === "rect") {
      setDraft({ tool: "rect", shape: { x: Math.min(drag.start.x, p.x), y: Math.min(drag.start.y, p.y), w: Math.abs(p.x - drag.start.x), h: Math.abs(p.y - drag.start.y) } });
    } else if (drag.tool === "pen") {
      setDraft((current) => ({ tool: "pen", shape: { points: [...(current?.shape?.points || [drag.start]), p] } }));
    }
  }
  function onPointerUp(event) {
    const drag = dragRef.current;
    if (!drag) return;
    dragRef.current = null;
    const p = normPoint(event);
    let shape = null;
    if (drag.tool === "rect") {
      const x = Math.min(drag.start.x, p.x), y = Math.min(drag.start.y, p.y);
      const w = Math.abs(p.x - drag.start.x), h = Math.abs(p.y - drag.start.y);
      if (w > 0.015 && h > 0.015) shape = { x, y, w, h };
    } else if (drag.tool === "pin") {
      shape = { x: p.x, y: p.y };
    } else if (drag.tool === "pen") {
      const pts = [...(draft?.shape?.points || [drag.start]), p];
      if (pts.length > 1) shape = { points: pts };
    }
    setDraft(null);
    if (shape) {
      addAnnotation({ id: `m-${Date.now()}-${Math.round(Math.random() * 9999)}`, tool: drag.tool, t: currentTime, color, shape });
    }
  }

  const near = (a) => Math.abs(a.t - currentTime) < 1.1;
  const annotationsShown = annotations.filter((a) => a.tool !== "frame");
  const frag = Math.round(1 / 30 * 100) / 100;

  return (
    <div className="video-stage">
      <div className={`stage-frame ${portrait ? "portrait" : "landscape"}`} style={{ aspectRatio: `${width} / ${height}` }}>
        <div
          className={`stage-inner ${tool !== "select" ? "is-marking" : ""}`}
          ref={frameRef}
          onPointerDown={onPointerDown}
          onPointerMove={onPointerMove}
          onPointerUp={onPointerUp}
          onPointerCancel={() => { dragRef.current = null; setDraft(null); }}
        >
          <video
            ref={videoRef}
            src={src}
            poster={poster || undefined}
            playsInline
            preload="metadata"
            onClick={() => { if (tool === "select") togglePlay(); }}
            onLoadedMetadata={(e) => { setDuration(Number(e.currentTarget.duration) || Number(version?.duration_seconds) || 0); }}
            onTimeUpdate={(e) => setCurrentTime(e.currentTarget.currentTime)}
            onPlay={() => setPlaying(true)}
            onPause={() => setPlaying(false)}
            onEnded={() => setPlaying(false)}
          />
          <svg className="markup-layer" viewBox="0 0 1000 1000" preserveAspectRatio="none" aria-hidden="true">
            {annotationsShown.map((a, i) => (
              <ShapeSvg key={a.id || i} annotation={a} dimmed={!near(a)} />
            ))}
            {draft && <ShapeSvg annotation={{ ...draft, color }} />}
          </svg>
          {annotationsShown.filter((a) => a.tool === "pin").map((a) => (
            <span key={`pin-${a.id}`} className={`markup-pin ${near(a) ? "" : "dim"}`}
              style={{ left: `${a.shape.x * 100}%`, top: `${a.shape.y * 100}%`, background: a.color || "#e5484d" }}>{annotationsShown.indexOf(a) + 1}</span>
          ))}
          {!playing && (
            <button type="button" className="stage-play" onClick={togglePlay} aria-label="Play video"><span /></button>
          )}
        </div>
      </div>

      <div className="markup-toolbar">
        <div className="tool-group" role="group" aria-label="Markup tools">
          {["select", "rect", "pin", "pen"].map((id) => (
            <button type="button" key={id} className={`tool-btn ${tool === id ? "active" : ""}`} onClick={() => setTool(id)}
              aria-pressed={tool === id} title={`${TOOL_LABEL[id]} (${id === "select" ? "V" : id === "rect" ? "B" : id === "pin" ? "P" : "D"})`}>
              {TOOL_LABEL[id]}<kbd>{id === "select" ? "V" : id === "rect" ? "B" : id === "pin" ? "P" : "D"}</kbd>
            </button>
          ))}
          <button type="button" className="tool-btn" onClick={onAddFrame} title="Attach current frame (F)">Frame<kbd>F</kbd></button>
        </div>
        <div className="color-group" role="group" aria-label="Markup colour">
          {MARKUP_COLORS.map(([hex, name, key]) => (
            <button type="button" key={hex} className={`color-dot ${color === hex ? "active" : ""}`} style={{ background: hex }}
              onClick={() => setColor(hex)} aria-label={`${name} (${key})`} title={`${name} (${key})`} />
          ))}
        </div>
        <div className="stage-actions">
          <span className="markup-hint">{tool === "select" ? "Click the frame to play" : `${TOOL_LABEL[tool]} mode — draw on the frame`}</span>
          <button type="button" className="btn small secondary" onClick={onUndo} disabled={!annotations.length} title="Undo last mark (Delete)">Undo</button>
          <button type="button" className="btn small secondary" onClick={() => { setPlaying(false); videoRef.current?.pause(); frameRef.current?.requestFullscreen?.().catch(() => {}); }}>Fullscreen</button>
        </div>
      </div>
      <div className="shortcut-hints" aria-label="Keyboard shortcuts">
        <span><kbd>Space</kbd> play</span><span><kbd>←</kbd><kbd>→</kbd> scrub</span>
        <span><kbd>V</kbd>/<kbd>Esc</kbd> select</span><span><kbd>B</kbd> box</span><span><kbd>P</kbd> pin</span><span><kbd>D</kbd> draw</span>
        <span><kbd>F</kbd> frame</span><span><kbd>I</kbd>/<kbd>O</kbd> range</span><span><kbd>A</kbd> attach</span><span><kbd>Enter</kbd> send</span>
      </div>
    </div>
  );
}

function Timeline({ duration, currentTime, seekTo, range, setRange, annotations, findings, frames, playing, togglePlay, onMarkIn, onMarkOut, onClearRange }) {
  const trackRef = useRef(null);
  const [dragging, setDragging] = useState(false);
  const safeDuration = Math.max(0.01, duration || 1);
  const hasRange = range?.start !== null && range?.start !== undefined && range?.end !== null && range?.end !== undefined;
  const pct = (t) => `${Math.max(0, Math.min(100, (t / safeDuration) * 100))}%`;
  function seekFromEvent(event) {
    const rect = trackRef.current?.getBoundingClientRect();
    if (!rect) return;
    const ratio = Math.max(0, Math.min(1, (event.clientX - rect.left) / rect.width));
    seekTo(ratio * safeDuration);
  }
  const findingMarks = [];
  for (const finding of findings || []) {
    const scope = finding.scope || {};
    if (typeof scope.start_seconds === "number") findingMarks.push(scope.start_seconds);
    if (typeof scope.end_seconds === "number") findingMarks.push(scope.end_seconds);
  }
  return (
    <div className="timeline">
      <div className="filmstrip" aria-label="Video filmstrip">
        {frames.length === 0 && <div className="filmstrip-loading"><span>Loading filmstrip…</span></div>}
        {frames.map((frame, index) => {
          const span = safeDuration / Math.max(6, frames.length);
          const active = currentTime >= frame.t - span / 2 && currentTime < frame.t + span / 2;
          return (
            <button type="button" key={index} className={`film-frame ${active ? "active" : ""}`} onClick={() => seekTo(frame.t)} title={clock(frame.t)}>
              <img src={frame.url} alt="" draggable={false} />
              <span>{clock(frame.t)}</span>
            </button>
          );
        })}
      </div>
      <div className="timeline-controls">
        <button type="button" className="play-btn" onClick={togglePlay} aria-label={playing ? "Pause" : "Play"}>{playing ? "❚❚" : "▶"}</button>
        <div className="timeline-time"><strong>{clock(currentTime)}</strong><span>/ {clock(safeDuration)}</span></div>
        <div
          className="scrubber"
          ref={trackRef}
          role="slider"
          aria-label="Seek video"
          aria-valuemin="0" aria-valuemax={Math.round(safeDuration)} aria-valuenow={Math.round(currentTime)}
          tabIndex={0}
          onPointerDown={(e) => { setDragging(true); trackRef.current?.setPointerCapture?.(e.pointerId); seekFromEvent(e); }}
          onPointerMove={(e) => { if (dragging) seekFromEvent(e); }}
          onPointerUp={(e) => { setDragging(false); try { trackRef.current?.releasePointerCapture?.(e.pointerId); } catch { /* ignore */ } }}
          onPointerCancel={() => setDragging(false)}
        >
          <div className="scrubber-track">
            {hasRange && <div className="scrubber-range" style={{ left: pct(Math.min(range.start, range.end)), width: `${Math.max(0, Math.abs(range.end - range.start) / safeDuration * 100)}%` }} />}
            <div className="scrubber-fill" style={{ width: pct(currentTime) }} />
          </div>
          {annotations.filter((a) => a.tool !== "frame").map((a, i) => (
            <span key={`tick-${a.id}`} className="scrubber-tick" style={{ left: pct(a.t), background: a.color || "#e5484d" }} title={`Mark at ${clock(a.t)}`} />
          ))}
          {annotations.filter((a) => a.tool === "frame").map((a, i) => (
            <span key={`ftick-${a.id}`} className="scrubber-tick frame" style={{ left: pct(a.t) }} title={`Frame at ${clock(a.t)}`} />
          ))}
          {findingMarks.map((t, i) => <span key={`f-${i}`} className="scrubber-tick finding" style={{ left: pct(t) }} title={`Finding at ${clock(t)}`} />)}
          <span className="scrubber-playhead" style={{ left: pct(currentTime) }} />
        </div>
        <div className="range-actions">
          <button type="button" className="btn small secondary" onClick={onMarkIn} title="Mark segment in (I)">Mark in <kbd>I</kbd></button>
          <button type="button" className="btn small secondary" onClick={onMarkOut} title="Mark segment out (O)">Mark out <kbd>O</kbd></button>
          {hasRange && <button type="button" className="btn small secondary" onClick={onClearRange}>Clear</button>}
        </div>
      </div>
      {hasRange && <div className="range-caption">Segment {clock(Math.min(range.start, range.end))} – {clock(Math.max(range.start, range.end))}</div>}
    </div>
  );
}

/* ── Unified feedback composer ───────────────────────────────────────── */

async function processAttachmentFile(file) {
  const id = `att-${Date.now()}-${Math.round(Math.random() * 99999)}`;
  const base = { id, type: "attachment", name: file.name, mime: file.type || "", size_bytes: file.size };
  if (file.type.startsWith("image/")) {
    const dataUrl = await new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onerror = () => reject(new Error(`Could not read ${file.name}`));
      reader.onload = () => {
        const img = new Image();
        img.onerror = () => reject(new Error(`Could not decode ${file.name}`));
        img.onload = () => {
          const maxW = 1200;
          const scale = Math.min(1, maxW / img.width);
          const canvas = document.createElement("canvas");
          canvas.width = Math.round(img.width * scale);
          canvas.height = Math.round(img.height * scale);
          canvas.getContext("2d").drawImage(img, 0, 0, canvas.width, canvas.height);
          resolve({ url: canvas.toDataURL("image/jpeg", 0.8), width: canvas.width, height: canvas.height });
        };
        img.src = String(reader.result);
      };
      reader.readAsDataURL(file);
    });
    return { ...base, kind: "image", data_url: dataUrl.url, width: dataUrl.width, height: dataUrl.height };
  }
  const textual = /\.(txt|md|json|csv|srt|vtt|ya?ml)$/i.test(file.name) || file.type.startsWith("text/");
  if (textual) {
    const text = await file.text();
    return { ...base, kind: "text", preview_text: text.slice(0, 8000) };
  }
  return { ...base, kind: "file" };
}

const ReviewComposer = forwardRef(function ReviewComposer({
  versionId, config, snapshot, annotations, range, busy, onSubmit, onClearEvidence,
  onSeek, error, notice,
}, ref) {
  const [statement, setStatement] = useState("");
  const [facet, setFacet] = useState("whole");
  const [verdict, setVerdict] = useState("");
  const [overall, setOverall] = useState("");
  const [aspectRatings, setAspectRatings] = useState({});
  const [showRatings, setShowRatings] = useState(false);
  const [verdictOpen, setVerdictOpen] = useState(false);
  const [attachments, setAttachments] = useState([]);
  const [more, setMore] = useState(false);
  const [kind, setKind] = useState("defect");
  const [severity, setSeverity] = useState("medium");
  const [desired, setDesired] = useState("");
  const [rootCause, setRootCause] = useState("");
  const [sharedEntity, setSharedEntity] = useState("");
  const [tags, setTags] = useState("");
  const [localError, setLocalError] = useState("");
  const [localNotice, setLocalNotice] = useState("");
  const textRef = useRef(null);
  const fileInputRef = useRef(null);
  const verdictRef = useRef(null);

  useEffect(() => {
    setStatement(""); setFacet("whole"); setVerdict(""); setOverall(""); setAspectRatings({});
    setShowRatings(false); setVerdictOpen(false); setAttachments([]); setMore(false);
    setKind("defect"); setSeverity("medium"); setDesired(""); setRootCause(""); setSharedEntity("");
    setTags(""); setLocalError(""); setLocalNotice("");
  }, [versionId]);

  useEffect(() => {
    function onDoc(event) {
      if (!verdictOpen) return;
      if (verdictRef.current && !verdictRef.current.contains(event.target)) setVerdictOpen(false);
    }
    document.addEventListener("pointerdown", onDoc);
    return () => document.removeEventListener("pointerdown", onDoc);
  }, [verdictOpen]);

  const facets = config?.facets || [{ id: "visuals", label: "Visuals" }];
  const kinds = config?.finding_kinds || [{ id: "defect", label: "Defect" }];
  const severities = config?.severities || [{ id: "medium", label: "Medium" }];
  const rootCauses = config?.root_cause_classes || [];
  const sharedEntities = (snapshot?.features?.shared_entities || []).filter((e) => !String(e).startsWith("work:"));
  const hasRange = range?.start !== null && range?.start !== undefined && range?.end !== null && range?.end !== undefined;
  const ratingCount = (overall !== "" ? 1 : 0) + Object.keys(aspectRatings).length;
  const effectiveOverall = overall !== "" ? Number(overall) : (VERDICTS.find((v) => v.id === verdict)?.rating ?? null);
  const hasContent = Boolean(statement.trim() || verdict || overall !== "" || Object.keys(aspectRatings).length || annotations.length || hasRange || attachments.length || facet !== "whole");

  function pickVerdict(option) {
    const next = verdict === option.id ? "" : option.id;
    setVerdict(next);
    setVerdictOpen(false);
    if (next && overall === "") setOverall(String(option.rating));
    if (next === "Needs work") setSeverity("high");
    else if (next === "Approve") setSeverity("low");
    else if (severity === "low" || severity === "high") setSeverity("medium");
  }

  async function onFilesChosen(event) {
    const files = Array.from(event.target.files || []);
    event.target.value = "";
    if (!files.length) return;
    setLocalError("");
    try {
      const processed = [];
      for (const file of files) processed.push(await processAttachmentFile(file));
      setAttachments((current) => [...current, ...processed]);
    } catch (err) { setLocalError(err.message); }
  }

  async function send() {
    setLocalError(""); setLocalNotice("");
    if (!hasContent) { textRef.current?.focus(); return; }
    const result = await onSubmit({
      statement, facet, verdict, overall, aspectRatings, annotations, range, attachments,
      kind, severity, desired, rootCause, sharedEntity, tags,
    });
    if (result?.ok) {
      setStatement(""); setFacet("whole"); setVerdict(""); setOverall(""); setAspectRatings({});
      setShowRatings(false); setAttachments([]); setMore(false); setKind("defect"); setSeverity("medium");
      setDesired(""); setRootCause(""); setSharedEntity(""); setTags("");
      onClearEvidence();
      setLocalNotice(result.notice || "Feedback saved.");
    }
  }

  useImperativeHandle(ref, () => ({
    submit: () => { send(); },
    openAttach: () => fileInputRef.current?.click(),
    focus: () => textRef.current?.focus(),
  }));

  const facetOptions = [{ id: "whole", label: "Whole film" }, ...facets.filter((f) => f.id !== "other")];
  const activeVerdict = VERDICTS.find((v) => v.id === verdict);

  return (
    <div className="rail-composer">
      {notice && <div className="inline-notice">{notice}</div>}
      {(localError || error) && <div className="inline-error">{localError || error}</div>}
      {localNotice && <div className="inline-notice">{localNotice}</div>}
      {showRatings && (
        <div className="ratings-panel">
          <div className="ratings-head">
            <div><b>Ratings</b><span>Optional · only touched scores are attached</span></div>
            <button type="button" className="ratings-clear" onClick={() => { setOverall(""); setAspectRatings({}); }}>Clear</button>
          </div>
          <div className="rating-grid">
            <label className={`rating-row ${overall !== "" ? "has-value" : ""}`}>
              <span>Overall</span>
              <input type="range" min="1" max="10" step="1" value={overall === "" ? 5 : Number(overall)}
                style={{ "--fill": `${overall === "" ? 0 : Math.round(((Number(overall) - 1) / 9) * 100)}%` }}
                onChange={(e) => setOverall(e.target.value)} aria-label="Overall rating" />
              <output>{overall === "" ? "–" : overall}</output>
            </label>
            {ASPECT_RATINGS.map(([key, label]) => {
              const value = aspectRatings[key];
              return (
                <label key={key} className={`rating-row ${value ? "has-value" : ""}`}>
                  <span>{label}</span>
                  <input type="range" min="1" max="10" step="1" value={value || 5}
                    style={{ "--fill": `${value ? Math.round(((Number(value) - 1) / 9) * 100) : 0}%` }}
                    onChange={(e) => setAspectRatings((current) => ({ ...current, [key]: Number(e.target.value) }))}
                    aria-label={`${label} rating`} />
                  <output>{value || "–"}</output>
                </label>
              );
            })}
          </div>
        </div>
      )}

      <div className={`composer-box ${hasContent ? "has-draft" : ""}`}>
        <textarea
          ref={textRef}
          rows={2}
          value={statement}
          onChange={(e) => setStatement(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); send(); }
          }}
          placeholder="Write a note, or draw on the video…"
          aria-label="Review note"
        />
        <DraftEvidenceTray
          annotations={annotations}
          range={range}
          attachments={attachments}
          aspectRatings={aspectRatings}
          onSeek={onSeek}
          onRemoveAnnotation={(id) => onClearEvidence({ annotationId: id })}
          onRemoveAttachment={(id) => setAttachments((current) => current.filter((a) => a.id !== id))}
          onClearRange={() => onClearEvidence({ clearRange: true })}
          onClearRatings={() => { setAspectRatings({}); setOverall(""); }}
        />
        <div className="composer-actions">
          <div className="composer-left">
            <input ref={fileInputRef} type="file" multiple hidden onChange={onFilesChosen}
              accept="image/*,text/*,.md,.txt,.json,.csv,.srt,.vtt,.pdf,video/*" />
            <button type="button" className="ca-btn" onClick={() => fileInputRef.current?.click()} title="Attach files (A)" aria-label="Attach files">Attach</button>
            <div className="verdict-wrap" ref={verdictRef}>
              <button type="button" className={`ca-btn verdict-btn ${verdict ? `has-verdict ${activeVerdict?.tone || ""}` : ""}`}
                onClick={() => setVerdictOpen((v) => !v)} aria-expanded={verdictOpen}
                title="Optional verdict">
                {verdict ? <>Verdict <b>{verdict}</b></> : <>Verdict <small>optional</small></>}
              </button>
              {verdictOpen && (
                <div className="verdict-menu" role="menu">
                  {VERDICTS.map((option) => (
                    <button type="button" key={option.id} role="menuitem" className={verdict === option.id ? "is-selected" : ""}
                      onClick={() => pickVerdict(option)} aria-pressed={verdict === option.id}>
                      <span className={`vdot ${option.tone}`} />
                      <span><b>{option.label}</b><small>{option.hint}</small></span>
                    </button>
                  ))}
                </div>
              )}
            </div>
            <button type="button" className={`ca-btn ${showRatings ? "active" : ""}`} aria-expanded={showRatings}
              onClick={() => setShowRatings((v) => !v)} title="Optional ratings">
              Ratings <small>{ratingCount ? `${ratingCount} set` : "optional"}</small>
            </button>
            <button type="button" className="ca-btn" aria-expanded={more} onClick={() => setMore((v) => !v)} title="More detail">
              {more ? "Less detail" : "More detail"}
            </button>
          </div>
          <div className="composer-right">
            <button type="button" className="send-btn" onClick={send} disabled={busy || !hasContent} aria-label="Send feedback" title="Send feedback (Enter)">
              {busy ? "…" : "↑"}
            </button>
          </div>
        </div>
        {more && (
          <div className="composer-more-grid">
            <div className="wide composer-facets">
              <span className="mini-label">About</span>
              <div className="chip-row">
                {facetOptions.map((item) => (
                  <button type="button" key={item.id} className={`choice-chip ${facet === item.id ? "selected" : ""}`}
                    onClick={() => setFacet(item.id)}>{item.label}</button>
                ))}
              </div>
            </div>
            <label>Kind
              <select value={kind} onChange={(e) => setKind(e.target.value)}>
                {kinds.map((item) => <option key={item.id} value={item.id}>{item.label || item.id}</option>)}
              </select>
            </label>
            <label>Severity
              <select value={severity} onChange={(e) => setSeverity(e.target.value)}>
                {severities.map((item) => <option key={item.id} value={item.id}>{item.label || item.id}</option>)}
              </select>
            </label>
            <label className="wide">Desired outcome
              <input value={desired} onChange={(e) => setDesired(e.target.value)} placeholder="What success looks like" />
            </label>
            <label>Root cause
              <select value={rootCause} onChange={(e) => setRootCause(e.target.value)}>
                <option value="">—</option>
                {rootCauses.map((item) => <option key={item.id} value={item.id}>{item.label || item.id}</option>)}
              </select>
            </label>
            <label>Tags
              <input value={tags} onChange={(e) => setTags(e.target.value)} placeholder="hook, pacing" />
            </label>
            <label className="wide">Shared quality
              <input list="review-shared-options" value={sharedEntity} onChange={(e) => setSharedEntity(e.target.value)} placeholder="format:faceless-promo or aesthetic:japanese-swiss" />
              <datalist id="review-shared-options">{sharedEntities.map((entity) => <option key={entity} value={entity} />)}</datalist>
            </label>
            {sharedEntities.length > 0 && (
              <div className="wide shared-chip-row">
                {sharedEntities.slice(0, 10).map((entity) => (
                  <button type="button" key={entity} className={`choice-chip tiny ${sharedEntity === entity ? "selected" : ""}`}
                    onClick={() => setSharedEntity(sharedEntity === entity ? "" : entity)}>{entity}</button>
                ))}
              </div>
            )}
          </div>
        )}
      </div>
      <p className="composer-foot">Verdict and ratings are optional. Saved to {shortId(versionId, 22)}.</p>
    </div>
  );
});

/* ── Feedback thread ─────────────────────────────────────────────────── */

function FeedEntry({ entry, busy, onUpdateFinding, onSeek }) {
  if (entry.type === "flag") {
    const flag = entry.data;
    return (
      <article className="feed-entry flag-entry">
        <span className="avatar warn" aria-hidden="true">!</span>
        <div className="entry-main">
          <div className="entry-meta"><b>Related flag</b><span>{flag.facet} · {flag.severity}</span><time>{flag.status}</time></div>
          <p className="entry-body">{flag.why}</p>
          <div className="entry-title">{flag.finding_title}</div>
        </div>
      </article>
    );
  }
  if (entry.type === "review") {
    const review = entry.data;
    const vlabel = reviewVerdict(review);
    return (
      <article className="feed-entry">
        <span className="avatar" aria-hidden="true">OP</span>
        <div className="entry-main">
          <div className="entry-meta">
            <b>{review.reviewer || "Operator"}</b>
            <span>Exact-version verdict</span>
            <time>{shortDate(review.reviewed_at || review.created_at)}</time>
          </div>
          <div className="entry-tags">
            {vlabel && <span className={`verdict-chip ${verdictTone(vlabel)}`}><span className={`vdot ${verdictTone(vlabel)}`} />{vlabel}</span>}
            {review.rating !== null && review.rating !== undefined && <span className="rating-chip"><span>Overall</span><b>{review.rating}/10</b></span>}
            {review.decision && <span className="pill">{humanize(review.decision)}</span>}
          </div>
          {review.feedback && <p className="entry-body">{review.feedback}</p>}
        </div>
      </article>
    );
  }
  const finding = entry.data;
  const closed = ["fixed", "verified", "accepted", "wontfix", "duplicate"].includes(finding.status);
  return (
    <article className="feed-entry">
      <span className="avatar" aria-hidden="true">OP</span>
      <div className="entry-main">
        <div className="entry-meta">
          <b>Operator</b>
          <span>{finding.status === "open" ? "Finding" : humanize(finding.status)}</span>
          <time>{shortDate(finding.created_at)}</time>
        </div>
        <div className="entry-tags">
          <span className="pill">{finding.facet}</span>
          <span className={`pill ${finding.severity === "blocker" ? "bad" : finding.severity === "high" ? "warn" : ""}`}>{finding.severity}</span>
          {finding.decision && <span className="pill">{finding.decision}</span>}
          {closed && <span className="pill good">{finding.status}</span>}
        </div>
        <p className="entry-body">{finding.statement}</p>
        {finding.desired_outcome && <p className="entry-desired"><span>Desired:</span> {finding.desired_outcome}</p>}
        {finding.scope && (finding.scope.start_seconds !== undefined || finding.scope.end_seconds !== undefined) && (
          <div className="entry-scope">{clock(finding.scope.start_seconds || 0)} – {clock(finding.scope.end_seconds ?? finding.scope.start_seconds ?? 0)}</div>
        )}
        <FindingEvidenceStrip evidence={finding.evidence} onSeek={onSeek} />
        {!closed && (
          <div className="entry-actions">
            <button type="button" className="btn small secondary" disabled={busy} onClick={() => onUpdateFinding(finding.id, { status: "investigating" })}>Investigating</button>
            <button type="button" className="btn small secondary" disabled={busy} onClick={() => onUpdateFinding(finding.id, { status: "fixed", resolution_note: "Marked fixed pending exact-version verification." })}>Mark fixed</button>
            <button type="button" className="btn small secondary" disabled={busy} onClick={() => onUpdateFinding(finding.id, { status: "wontfix" })}>Won't fix</button>
          </div>
        )}
      </div>
    </article>
  );
}

function shortDate(value) {
  if (!value) return "";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return String(value);
  const now = new Date();
  if (d.toDateString() === now.toDateString()) return d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
  return d.toLocaleDateString([], { month: "short", day: "numeric" });
}

/* ── Inputs / supply chain simplified ────────────────────────────────── */

function buildInputBlocks(snapshot, production, detailVersion, evidence) {
  const stages = production?.stages || [];
  const artifact = (name, key) => stages.find((s) => s.stage === name)?.artifact?.[key] || {};
  const brief = snapshot?.brief || {};
  const recipe = snapshot?.recipe || {};
  const guidance = recipe.guidance || {};
  const styleCard = production?.style_card || recipe.style_card || {};
  const setSeeded = recipe.set_vs_seeded || {};
  const styleDims = recipe.style_dimensions || {};
  const skills = guidance.skills || recipe.skills || [];
  const deviations = guidance.deviations || [];
  const launch = artifact("format", "launch_direction");
  const script = artifact("script", "script");
  const scriptLint = artifact("script", "lint_report");
  const previs = artifact("previs", "previs");
  const assets = artifact("assets", "assets");
  const edit = artifact("edit", "edit");
  const master = artifact("master", "master");
  const audit = evidence?.audit || edit.audit || {};
  const provenance = evidence?.provenance || {};
  const pins = setSeeded.pins || {};
  const dimRows = Object.entries(styleDims).map(([key, value]) => ({
    label: humanize(key), value: humanize(value), source: pins[key] ? "Set" : "Seeded", raw: value,
  }));
  const skillChips = skills.map((s) => typeof s === "string" ? s : s.id);
  const voiceList = Array.isArray(assets.voice) ? assets.voice : [];
  const voice = voiceList.map((v) => `${v.voice || "voice"} · ${v.provider || v.origin || ""}`).join(", ");
  const floorSummary = master.floor_report?.floor_report?.summary || master.floor_report?.summary || {};
  const audio = master.audio_report || {};
  const firstDraft = launch.approach || {};
  return [
    {
      id: "brief", kind: "brief", label: "Brief", title: "Brief",
      subtitle: "What the film was asked to do",
      summary: brief.objective || production?.objective || "No brief recorded.",
      rows: [
        ["Objective", brief.objective || production?.objective || "—"],
        ["Audience", brief.audience || production?.audience || "—"],
        ["Offer", brief.offer || production?.offer || "—"],
        ["Success metric", brief.production_brief?.success_metric || production?.success_metric || "—"],
      ],
      raw: { brief, production: { objective: production?.objective, audience: production?.audience, offer: production?.offer, success_metric: production?.success_metric } },
    },
    {
      id: "direction", kind: "direction", label: "Direction", title: "Direction & format",
      subtitle: "How the film chose to make its point",
      summary: firstDraft.thesis || launch.approach?.thesis || styleCard.direction_name || "No direction recorded.",
      rows: [
        ["Approach", launch.approach?.name || launch.approach?.id || "—"],
        ["Format", humanize(production?.format_key || styleCard.format || "—")],
        ["Story device", humanize(styleCard.story_device || styleDims.story_device || "—")],
        ["Hook", humanize(production?.hook_archetype || styleCard.hook_archetype || "—")],
        ["Direction", styleCard.direction_name || "—"],
        ["Campaign", production?.campaign || styleCard.campaign || "—"],
      ],
      chips: launch.signature_move ? [{ label: "Signature move", value: launch.signature_move }] : [],
      raw: { launch_direction: launch, style_card: { direction_name: styleCard.direction_name, format: styleCard.format, story_device: styleCard.story_device, hook_archetype: styleCard.hook_archetype, style_key: styleCard.style_key } },
    },
    {
      id: "skills", kind: "skills", label: "Skills", title: "Posture & skills",
      subtitle: "How the agent was instructed to work",
      summary: guidance.posture ? `${humanize(guidance.posture)} posture · ${skillChips.length} skills · ${deviations.length} recorded departure${deviations.length === 1 ? "" : "s"}` : "No guidance recorded.",
      rows: [
        ["Posture", humanize(guidance.posture || recipe.posture || "unrecorded")],
        ["Directive", guidance.directive || "—"],
        ["Ambition", guidance.ambition || "—"],
      ],
      chips: skillChips.map((s) => ({ label: "Skill", value: s })),
      notes: deviations.map((d) => `${d.note}${d.why ? ` — ${d.why}` : ""}`),
      noteLabel: "Departures & stronger alternatives",
      raw: { guidance, skills, deviations },
    },
    {
      id: "look", kind: "style", label: "Look", title: "Look & feel",
      subtitle: "Palette, type, motion and sound choices",
      summary: `${dimRows.filter((d) => d.source === "Set").length} set + ${dimRows.filter((d) => d.source === "Seeded").length} seeded across ${dimRows.length} style axes.`,
      rows: [
        ["Aesthetic", humanize(styleCard.primary_aesthetic || styleDims.aesthetic || "—")],
        ["Style key", styleCard.style_key || "—", "mono"],
      ],
      dimensionRows: dimRows,
      raw: { pins, seeded: setSeeded.seeded, style_dimensions: styleDims, style_key: styleCard.style_key, note: setSeeded.note },
    },
    {
      id: "story", kind: "story", label: "Story", title: "Story & shots",
      subtitle: "The script and shot structure behind the edit",
      summary: script.title ? `“${script.title}” · ${script.words || "—"} words · ${previs.storyboard_shots || "—"} shots` : "No script/storyboard record.",
      rows: [
        ["Title", script.title || detailVersion?.summary || "—"],
        ["Hook", script.hook?.line || "—"],
        ["Structure", script.structure || "—"],
        ["Runtime", script.runtime_seconds ? `${script.runtime_seconds}s` : `${detailVersion?.duration_seconds || "—"}s`],
        ["Storyboard", previs.storyboard_shots ? `${previs.storyboard_shots} shots · ${previs.storyboard_runtime_seconds}s · ${previs.audited_times?.length || 0} audited times` : "—"],
        ["Package", (script.package?.titles || []).join(" · ") || "—"],
        ["Thumbnail", script.package?.thumbnail?.concept || "—"],
      ],
      notes: (script.beats || []).map((b) => `${b.join ? `${b.join}: ` : ""}${b.text}`),
      noteLabel: "Story beats",
      raw: { script, script_lint: scriptLint, previs },
    },
    {
      id: "assets", kind: "assets", label: "Assets", title: "Assets & provenance",
      subtitle: "What imagery, voice and sound went in",
      summary: `${assets.visuals?.origin || "visual origin unrecorded"} · ${assets.music?.origin ? "original score" : "music unrecorded"}`,
      rows: [
        ["Voice", voice || "—"],
        ["Music", assets.music?.origin || "—"],
        ["SFX", assets.sfx?.origin || "—"],
        ["Visuals", assets.visuals ? `${assets.visuals.origin}${assets.visuals.book_title ? ` · ${assets.visuals.book_title} ${assets.visuals.book_version || ""}` : ""}` : "—"],
        ["Fonts", (assets.fonts || []).map((f) => `${f.family} (${f.license})`).join(", ") || "—"],
        ["Disclosure", assets.disclosure || styleCard.disclosure || "—"],
        ["Provenance", `${provenance.artifact_count || 0} retained artifacts · ${Object.entries(provenance.kinds || {}).map(([k, v]) => `${k} ${v}`).join(", ")}`],
      ],
      raw: { assets, provenance },
    },
    {
      id: "checks", kind: "checks", label: "Checks", title: "Checks & delivery",
      subtitle: "What was verified before review",
      summary: audit.passed ? `Audit passed · ${audit.rule_count ?? 0} rules · ${floorSummary.pass ?? "—"}/${floorSummary.total ?? "—"} film floors` : "Audit unresolved or not recorded.",
      rows: [
        ["Audit", `passed=${String(audit.passed)} · failed ${(audit.failed_rules || []).join(", ") || "none"} · warned ${(audit.warned_rules || []).join(", ") || "none"}`],
        ["Film floors", floorSummary.total ? `${floorSummary.pass}/${floorSummary.total} pass · ${floorSummary.warn || 0} warn · ${floorSummary.fail || 0} fail` : "—"],
        ["Audio", audio.integrated_lufs !== undefined ? `${audio.integrated_lufs} LUFS · ${audio.true_peak_dbtp} dBTP` : "—"],
        ["Delivery", master.delivery || detailVersion?.sha256 || "—", "mono"],
        ["Master hash", master.delivery_sha256 || detailVersion?.sha256 || "—", "mono"],
      ],
      raw: { audit, floor_reports: evidence?.floor_reports || [], master, stages },
    },
  ];
}

const INPUT_KIND_LABEL = {
  brief: "Brief", direction: "Direction", skills: "Skills", style: "Look", story: "Story", assets: "Assets", checks: "Checks",
};

function InputsPanel({ snapshot, production, detailVersion, evidence, loading }) {
  const blocks = useMemo(
    () => buildInputBlocks(snapshot, production, detailVersion, evidence),
    [snapshot, production, detailVersion, evidence],
  );
  const [selectedId, setSelectedId] = useState("brief");
  useEffect(() => { setSelectedId("brief"); }, [snapshot?.snapshot_id]);
  if (loading && !snapshot) return <div className="rail-empty">Loading inputs…</div>;
  if (!snapshot) return <div className="rail-empty"><b>No production record</b><p>This exact version has no recorded production inputs.</p></div>;
  const active = blocks.find((b) => b.id === selectedId) || blocks[0];
  const meta = snapshot.recipe || {};
  const stages = production.stages || [];
  const guidance = meta.guidance || {};
  return (
    <div className="inputs-wrap">
      <div className="inputs-head">
        <div>
          <h2>What went into this version</h2>
          <p>The brief, direction, skills and look behind this exact file.</p>
          <p>{modelCredits(detailVersion?.models || snapshot.version?.models)}</p>
        </div>
      </div>
      <div className="run-meta">
        <div className="run-meta-item"><span className="rm-k">Posture</span><span className="rm-v">{humanize(guidance.posture || meta.posture || "unrecorded")}</span></div>
        <div className="run-meta-item"><span className="rm-k">Seed</span><span className="rm-v mono">{meta.set_vs_seeded?.explicit?.seed ?? production.seed ?? "—"}</span></div>
        <div className="run-meta-item"><span className="rm-k">Format</span><span className="rm-v">{humanize(production.format_key || "—")}</span></div>
        <div className="run-meta-item"><span className="rm-k">Created</span><span className="rm-v mono">{shortDate(detailVersion.created_at || production.created_at)}</span></div>
      </div>
      {stages.length > 0 && (
        <div className="stage-strip" aria-label="Production stages">
          {stages.map((stage) => (
            <span key={stage.stage} className={`stage-pill ${stage.status}`} title={`${stage.stage}: ${stage.status}`}>
              <i>{stage.status === "passed" ? "✓" : stage.status === "in_progress" ? "●" : "○"}</i>{stage.stage}
            </span>
          ))}
        </div>
      )}
      <div className="context-card">
        <div className="context-card-head">
          <div><b>Input stack</b><span>{blocks.length} groups</span></div>
          <span className="context-hint">Select a group</span>
        </div>
        <div className="context-bar" role="group" aria-label="Input groups">
          {blocks.map((block) => (
            <button type="button" key={block.id} className={`cb-seg kind-${block.kind} ${block.id === active.id ? "active" : ""}`}
              style={{ flex: 1 }} onClick={() => setSelectedId(block.id)} title={block.title} aria-label={block.title} />
          ))}
        </div>
        <div className="input-block-grid">
          {blocks.map((block) => (
            <button type="button" key={block.id} className={`input-block-chip ${block.id === active.id ? "active" : ""}`}
              onClick={() => setSelectedId(block.id)}>
              <span className={`cr-kind kind-${block.kind}`} aria-hidden="true" />
              <span>{block.title}</span>
              <span className="cr-count">{block.chips?.length || block.dimensionRows?.length || block.rows?.length || 0}</span>
            </button>
          ))}
        </div>
      </div>
      <div className="inspector-card">
        <div className="inspector-head">
          <div>
            <div className="inspector-meta">
              <span className={`cr-kind kind-${active.kind}`} aria-hidden="true" />
              <span>{INPUT_KIND_LABEL[active.kind] || active.kind}</span>
            </div>
            <h3>{active.title}</h3>
            <p className="inspector-summary">{active.summary}</p>
          </div>
        </div>
        {active.dimensionRows && (
          <div className="inspector-section">
            <div className="is-k">Style choices</div>
            <div className="dimension-grid">
              {active.dimensionRows.map((row) => (
                <div className="dimension-row" key={row.label}>
                  <span className="dim-k">{row.label}</span>
                  <span className="dim-v">{row.value}</span>
                  <span className={`dim-source ${row.source === "Set" ? "set" : ""}`}>{row.source}</span>
                </div>
              ))}
            </div>
          </div>
        )}
        {active.rows?.length > 0 && (
          <div className="inspector-section">
            <div className="is-k">Details</div>
            <dl className="input-rows">
              {active.rows.map(([label, value, cls]) => (
                <div key={label}><dt>{label}</dt><dd className={cls || ""}>{value}</dd></div>
              ))}
            </dl>
          </div>
        )}
        {active.chips?.length > 0 && (
          <div className="inspector-section">
            <div className="is-k">{active.id === "skills" ? "Recorded skills" : "Highlights"}</div>
            <div className="input-chips">
              {active.chips.map((chip, i) => (
                active.id === "skills" ? <span key={i} className="pill">{chip.value}</span> : (
                  <div key={i} className="signature-chip"><b>{chip.label}</b><span>{chip.value}</span></div>
                )
              ))}
            </div>
          </div>
        )}
        {active.notes?.length > 0 && (
          <div className="inspector-section">
            <div className="is-k">{active.noteLabel || "Notes"}</div>
            <ul className="input-note-list">
              {active.notes.map((note, i) => <li key={i}>{note}</li>)}
            </ul>
          </div>
        )}
        <details className="raw-details">
          <summary>Raw record</summary>
          <pre>{JSON.stringify(active.raw, null, 2)}</pre>
        </details>
      </div>
    </div>
  );
}

/* ── Main review panel ───────────────────────────────────────────────── */

export default function ReviewRoomPanel({ reloadSignal = 0 }) {
  const [config, setConfig] = useState(null);
  const [queue, setQueue] = useState(null);
  const [purpose, setPurpose] = useState("concept");
  const [status, setStatus] = useState("");
  const [query, setQuery] = useState("");
  const [activeWorkId, setActiveWorkId] = useState("");
  const [activeVersionId, setActiveVersionId] = useState("");
  const [work, setWork] = useState(null);
  const [snapshot, setSnapshot] = useState(null);
  const [findings, setFindings] = useState([]);
  const [loadingDetail, setLoadingDetail] = useState(false);
  const [refreshKey, setRefreshKey] = useState(0);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [annotations, setAnnotations] = useState([]);
  const [range, setRange] = useState({ start: null, end: null, startThumb: "", endThumb: "" });
  const [tool, setTool] = useState("select");
  const [color, setColor] = useState("#e5484d");
  const [currentTime, setCurrentTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [playing, setPlaying] = useState(false);
  const [railTab, setRailTab] = useState("feedback");
  const videoRef = useRef(null);
  const composerRef = useRef(null);

  useEffect(() => { api("/api/v1/quality/config").then(setConfig).catch(() => {}); }, []);

  const loadQueue = useCallback(async () => {
    setError("");
    try {
      const params = new URLSearchParams({ purpose });
      if (status) params.set("status", status);
      if (query.trim()) params.set("q", query.trim());
      const data = await api(`/api/v1/review/queue${params.toString() ? `?${params.toString()}` : ""}`);
      setQueue(data);
      setActiveWorkId((previous) => (
        previous && (data.items || []).some((item) => item.work_id === previous) ? previous : (data.items?.[0]?.work_id || "")
      ));
    } catch (err) { setError(err.message); }
  }, [status, query, purpose]);

  useEffect(() => {
    const timer = setTimeout(loadQueue, query ? 180 : 0);
    return () => clearTimeout(timer);
  }, [loadQueue, query, reloadSignal]);

  const activeItem = useMemo(
    () => (queue?.items || []).find((item) => item.work_id === activeWorkId) || null,
    [queue, activeWorkId],
  );

  useEffect(() => {
    setActiveVersionId(activeItem?.version_id || "");
    setAnnotations([]); setRange({ start: null, end: null, startThumb: "", endThumb: "" });
    setTool("select"); setRailTab("feedback");
  }, [activeItem?.work_id, activeItem?.version_id]);

  useEffect(() => {
    if (!activeItem) { setWork(null); setSnapshot(null); setFindings([]); return undefined; }
    let cancelled = false;
    setLoadingDetail(true);
    Promise.all([
      api(`/api/v1/works/${encodeURIComponent(activeItem.work_id)}`),
      api(`/api/v1/quality/snapshots/${encodeURIComponent(activeVersionId || activeItem.version_id)}`).catch(() => null),
      api(`/api/v1/quality/findings?version_id=${encodeURIComponent(activeVersionId || activeItem.version_id)}`).catch(() => ({ findings: [] })),
    ]).then(([workData, snapshotData, findingData]) => {
      if (cancelled) return;
      setWork(workData); setSnapshot(snapshotData); setFindings(findingData.findings || []);
    }).catch((err) => { if (!cancelled) setError(err.message); })
      .finally(() => { if (!cancelled) setLoadingDetail(false); });
    return () => { cancelled = true; };
  }, [activeItem?.work_id, activeItem?.version_id, activeVersionId, refreshKey]);

  const reloadAll = useCallback(async () => { await loadQueue(); setRefreshKey((v) => v + 1); }, [loadQueue]);

  const activeVersion = useMemo(() => {
    const versions = work?.versions || [];
    return versions.find((v) => v.id === (activeVersionId || activeItem?.version_id))
      || versions.find((v) => v.id === activeItem?.version_id)
      || versions[0] || null;
  }, [work, activeVersionId, activeItem]);

  const contentUrl = activeVersion ? `/api/v1/versions/${encodeURIComponent(activeVersion.id)}/content` : "";
  const thumbId = activeVersion ? (thumbnailLocationId(activeVersion) || (activeVersion.id === activeItem?.version_id ? activeItem?.thumbnail_location_id : "")) : "";
  const posterUrl = thumbId ? `/api/v1/locations/${thumbId}/content` : "";
  const frames = useFilmstrip(contentUrl, duration, 16);
  const targetVersionId = activeVersion?.id || activeItem?.version_id || "";

  useEffect(() => {
    setCurrentTime(0); setDuration(Number(activeVersion?.duration_seconds) || 0); setPlaying(false);
    setAnnotations([]); setRange({ start: null, end: null, startThumb: "", endThumb: "" }); setTool("select");
  }, [contentUrl]);

  function seekTo(t) {
    const video = videoRef.current;
    const max = Number.isFinite(duration) && duration > 0 ? duration : t;
    const clamped = Math.max(0, Math.min(max, t));
    if (video) video.currentTime = clamped;
    setCurrentTime(clamped);
  }
  function togglePlay() {
    const video = videoRef.current;
    if (!video) return;
    if (video.paused) { video.play().catch(() => {}); setPlaying(true); }
    else { video.pause(); setPlaying(false); }
  }
  function addAnnotation(annotation) {
    const video = videoRef.current;
    const thumb = video ? captureFrame(video, 420, 0.7) : "";
    setAnnotations((current) => [...current, { ...annotation, thumb }]);
  }
  function addFrame() {
    const video = videoRef.current;
    const thumb = video ? captureFrame(video, 420, 0.7) : "";
    setAnnotations((current) => [...current, { id: `f-${Date.now()}-${Math.round(Math.random() * 9999)}`, tool: "frame", t: currentTime, color, shape: null, thumb }]);
  }
  function undoAnnotation() { setAnnotations((current) => current.slice(0, -1)); }
  function removeAnnotation(id) { setAnnotations((current) => current.filter((a) => a.id !== id)); }
  function markIn() {
    const video = videoRef.current;
    const thumb = video ? captureFrame(video, 300, 0.65) : "";
    setRange((current) => ({ ...current, start: currentTime, startThumb: thumb }));
  }
  function markOut() {
    const video = videoRef.current;
    const thumb = video ? captureFrame(video, 300, 0.65) : "";
    setRange((current) => ({ ...current, end: currentTime, endThumb: thumb }));
  }
  function clearRange() { setRange({ start: null, end: null, startThumb: "", endThumb: "" }); }
  function clearEvidence(options = {}) {
    if (options.annotationId) removeAnnotation(options.annotationId);
    else if (options.clearRange) clearRange();
    else { setAnnotations([]); clearRange(); }
  }

  const selectedMarkupColor = (index) => setColor(MARKUP_COLORS[index]?.[0] || color);

  useEffect(() => {
    function onKey(event) {
      const target = event.target;
      const tag = target?.tagName;
      const typing = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || target?.isContentEditable;
      if (event.key === "Escape") {
        if (typing) target.blur();
        else setTool("select");
        return;
      }
      if ((event.metaKey || event.ctrlKey) && event.key === "Enter") {
        event.preventDefault();
        composerRef.current?.submit();
        return;
      }
      if (typing) return;
      if (event.metaKey || event.ctrlKey || event.altKey) return;
      if (event.code === "Space") {
        if (tag === "BUTTON" || tag === "A") return;
        event.preventDefault(); togglePlay(); return;
      }
      if (event.key === "ArrowLeft") { event.preventDefault(); seekTo(currentTime - (event.shiftKey ? 1 / 30 : 1)); return; }
      if (event.key === "ArrowRight") { event.preventDefault(); seekTo(currentTime + (event.shiftKey ? 1 / 30 : 1)); return; }
      const key = event.key.toLowerCase();
      if (tag === "BUTTON" && (key === "enter" || key === "a")) return;
      if (key === "b") { event.preventDefault(); setTool("rect"); }
      else if (key === "p") { event.preventDefault(); setTool("pin"); }
      else if (key === "d") { event.preventDefault(); setTool("pen"); }
      else if (key === "v") { event.preventDefault(); setTool("select"); }
      else if (key === "f") { event.preventDefault(); addFrame(); }
      else if (key === "i") { event.preventDefault(); markIn(); }
      else if (key === "o") { event.preventDefault(); markOut(); }
      else if (key === "a") { event.preventDefault(); composerRef.current?.openAttach(); }
      else if (key === "delete" || key === "backspace") {
        if (!["INPUT", "TEXTAREA"].includes(tag)) { event.preventDefault(); undoAnnotation(); }
      }
      else if (["1", "2", "3", "4"].includes(key)) { event.preventDefault(); selectedMarkupColor(Number(key) - 1); }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [currentTime, duration, playing, tool, color, videoRef]);

  function buildEvidencePayload(data) {
    const hasRange = data.range?.start !== null && data.range?.start !== undefined && data.range?.end !== null && data.range?.end !== undefined;
    const evidence = [];
    data.annotations.forEach((a) => {
      if (a.tool === "frame") {
        evidence.push({ type: "frame", at_seconds: Number(a.t.toFixed(3)), color: a.color, image_data_url: a.thumb || "" });
      } else {
        evidence.push({
          type: "video-markup", at_seconds: Number(a.t.toFixed(3)), tool: a.tool, color: a.color,
          shape: a.shape, ...(a.thumb ? { image_data_url: a.thumb } : {}),
        });
      }
    });
    if (hasRange) {
      const start = Math.min(data.range.start, data.range.end), end = Math.max(data.range.start, data.range.end);
      evidence.push({
        type: "time-range", start_seconds: Number(start.toFixed(3)), end_seconds: Number(end.toFixed(3)),
        ...(data.range.startThumb ? { start_image_data_url: data.range.startThumb } : {}),
        ...(data.range.endThumb ? { end_image_data_url: data.range.endThumb } : {}),
      });
    }
    data.attachments.forEach((att) => evidence.push({ ...att }));
    const aspectKeys = Object.keys(data.aspectRatings || {});
    if (aspectKeys.length) {
      const scores = {};
      aspectKeys.forEach((key) => { scores[key] = Number(data.aspectRatings[key]); });
      evidence.push({ type: "aspect_ratings", scores });
    }
    return { evidence, hasRange };
  }

  function reviewEvidenceSummary(data, evidenceInfo) {
    const parts = [];
    if (data.annotations.length) {
      const times = data.annotations.map((a) => a.t);
      parts.push(`${data.annotations.length} frame mark${data.annotations.length === 1 ? "" : "s"} (${clock(Math.min(...times))}${data.annotations.length > 1 ? `–${clock(Math.max(...times))}` : ""})`);
    }
    if (evidenceInfo.hasRange) parts.push(`segment ${clock(Math.min(data.range.start, data.range.end))}–${clock(Math.max(data.range.start, data.range.end))}`);
    if (data.attachments.length) parts.push(`${data.attachments.length} attachment${data.attachments.length === 1 ? "" : "s"} (${data.attachments.slice(0, 3).map((a) => a.name).join(", ")}${data.attachments.length > 3 ? "…" : ""})`);
    const aspectKeys = Object.keys(data.aspectRatings || {});
    if (aspectKeys.length) parts.push(`ratings: ${aspectKeys.map((key) => `${ASPECT_LABELS[key] || humanize(key)} ${data.aspectRatings[key]}`).join(", ")}`);
    return parts.length ? `Evidence: ${parts.join(" · ")}` : "";
  }

  function autoFindingStatement(data, evidenceInfo) {
    if (data.statement.trim()) return data.statement.trim();
    if (data.annotations.length) {
      const times = data.annotations.map((a) => a.t);
      return `Marked ${data.annotations.length} frame${data.annotations.length === 1 ? "" : "s"} at ${clock(Math.min(...times))}${data.annotations.length > 1 ? `–${clock(Math.max(...times))}` : ""}.`;
    }
    if (evidenceInfo.hasRange) return `Feedback on segment ${clock(Math.min(data.range.start, data.range.end))}–${clock(Math.max(data.range.start, data.range.end))}.`;
    if (data.attachments.length) return `Attached evidence: ${data.attachments.map((a) => a.name).join(", ")}.`;
    const aspectKeys = Object.keys(data.aspectRatings || {});
    if (aspectKeys.length) return `Aspect ratings: ${aspectKeys.map((k) => `${ASPECT_LABELS[k] || humanize(k)} ${data.aspectRatings[k]}`).join(", ")}.`;
    const facetLabel = (config?.facets || []).find((f) => f.id === data.facet)?.label || humanize(data.facet);
    return `Feedback on ${facetLabel}.`;
  }

  async function submitFeedback(data) {
    setError(""); setNotice(""); setBusy(true);
    try {
      const activeVerdict = VERDICTS.find((v) => v.id === data.verdict);
      const rating = data.overall !== "" && data.overall !== null && data.overall !== undefined
        ? Number(data.overall) : (activeVerdict ? activeVerdict.rating : null);
      const { evidence, hasRange } = buildEvidencePayload(data);
      const notes = data.statement.trim();
      const evidenceSummary = reviewEvidenceSummary(data, { hasRange });
      const hasFinding = Boolean(notes || evidence.length || data.facet !== "whole");
      let findingResult = null;
      let reviewResult = null;
      if (hasFinding) {
        const statement = autoFindingStatement(data, { hasRange });
        const payload = {
          version_id: targetVersionId,
          facet: data.facet === "whole" ? "other" : data.facet,
          kind: data.kind,
          severity: data.severity,
          statement,
        };
        if (activeVerdict) payload.decision = activeVerdict.id === "Approve" ? "keep" : "revise";
        if (data.desired.trim()) payload.desired_outcome = data.desired.trim();
        if (data.rootCause || data.sharedEntity.trim()) {
          payload.root_cause = { class: data.rootCause || "unknown", ...(data.sharedEntity.trim() ? { shared_entity: data.sharedEntity.trim() } : {}) };
        }
        if (data.tags.trim()) payload.tags = data.tags.split(",").map((t) => t.trim()).filter(Boolean);
        if (evidence.length) payload.evidence = evidence;
        if (rating !== null) payload.rating = rating;
        if (hasRange) {
          payload.scope = {
            type: "timeline",
            start_seconds: Number(Math.min(data.range.start, data.range.end).toFixed(3)),
            end_seconds: Number(Math.max(data.range.start, data.range.end).toFixed(3)),
            note: "Operator review evidence",
          };
        } else if (data.annotations.length) {
          const times = data.annotations.map((a) => a.t);
          payload.scope = {
            type: "timeline",
            start_seconds: Number(Math.min(...times).toFixed(3)),
            end_seconds: Number(Math.max(...times).toFixed(3)),
            note: "Operator frame markup",
          };
        }
        findingResult = await api("/api/v1/quality/findings", { method: "POST", body: JSON.stringify(payload) });
      }
      if (activeVerdict || rating !== null) {
        const parts = [];
        if (notes) parts.push(notes);
        if (evidenceSummary) parts.push(evidenceSummary);
        if (!parts.length && activeVerdict) parts.push(activeVerdict.id);
        const body = {
          reviewer: "operator",
          scale: 10,
          decision: activeVerdict?.decision || "",
          feedback: parts.join("\n\n"),
        };
        if (rating !== null) body.rating = rating;
        reviewResult = await api(`/api/v1/versions/${encodeURIComponent(targetVersionId)}/reviews`, {
          method: "POST", body: JSON.stringify(body),
        });
      }
      const autoFlags = findingResult?.auto_flags || 0;
      const msg = findingResult && reviewResult
        ? `Review and feedback saved${autoFlags ? ` · flagged ${autoFlags} related work` : ""}.`
        : reviewResult ? `Review saved on ${shortId(targetVersionId, 20)}.`
          : `Feedback saved${autoFlags ? ` · flagged ${autoFlags} related work` : ""}.`;
      setNotice(msg);
      await reloadAll();
      return { ok: true, notice: msg };
    } catch (err) {
      setError(err.message);
      return { ok: false };
    } finally { setBusy(false); }
  }

  async function updateFindingStatus(id, patch) {
    setBusy(true); setError(""); setNotice("");
    try {
      await api(`/api/v1/quality/findings/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify(patch) });
      await reloadAll();
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }

  const counts = queue?.counts || {};
  const filters = [
    ["", "All", queue?.total_works ?? 0],
    ["unrated", "Unrated", counts.unrated ?? 0],
    ["needs_revision", "Needs attention", counts.needs_revision ?? 0],
    ["needs_investigation", "Flagged", counts.needs_investigation ?? 0],
    ["rated", "Reviewed", (counts.rated ?? 0) + (counts.publish_ready ?? 0)],
  ];
  const production = snapshot?.production || {};
  const detailVersion = snapshot?.version || activeVersion || {};
  const evidence = snapshot?.evidence || {};
  const activeReviews = activeVersion?.reviews || [];
  const feedEntries = useMemo(() => {
    const list = [];
    findings.forEach((f) => list.push({ type: "finding", time: f.created_at || f.updated_at || "", data: f }));
    activeReviews.forEach((r) => list.push({ type: "review", time: r.reviewed_at || r.created_at || "", data: r }));
    (activeItem?.open_flags || []).forEach((flag) => list.push({ type: "flag", time: "", data: flag }));
    return list.sort((a, b) => String(a.time).localeCompare(String(b.time)));
  }, [findings, activeReviews, activeItem?.open_flags]);
  const workReview = latestReview(activeVersion);

  return (
    <div className="review-studio">
      <div className="review-topline">
        <div>
          <p className="eyebrow">Review</p>
          <h2>Review</h2>
        </div>
        <div className="review-topline-right">
          <PurposeFilter value={purpose} onChange={setPurpose} />
          <div className="filter-chips">
            {filters.map(([value, label, count]) => (
              <button type="button" key={value || "all"} className={`filter-chip ${status === value ? "selected" : ""}`} onClick={() => setStatus(value)}>
                {label} <span>{count}</span>
              </button>
            ))}
          </div>
          <input type="search" value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Search works…" aria-label="Search works" />
        </div>
      </div>

      {error && <div className="error-banner">{error}</div>}

      {!queue ? <div className="empty">Loading review queue…</div> : queue.items.length === 0 ? (
        <div className="empty"><strong>No works in this filter.</strong></div>
      ) : (
        <div className="review-layout">
          <aside className="review-sidebar" aria-label="Review queue">
            {queue.items.map((item) => (
              <button type="button" key={item.work_id} className={`queue-card ${item.work_id === activeWorkId ? "active" : ""}`}
                onClick={() => setActiveWorkId(item.work_id)}>
                <span className="queue-thumb">
                  {item.thumbnail_location_id
                    ? <img loading="lazy" src={`/api/v1/locations/${item.thumbnail_location_id}/content`} alt="" />
                    : <span>{formatDuration(item.duration_seconds)}</span>}
                </span>
                <span className="queue-copy">
                  <span className="queue-title">{item.work_title}</span>
                  <span className="queue-meta">{item.purpose} · {item.format_key || item.category || "—"} · {formatDuration(item.duration_seconds)}</span>
                  <span className="queue-pills">
                    <span className={`pill ${stateClass(item.review_state)}`}>{item.review_state.replace(/_/g, " ")}</span>
                    {item.latest_rating !== null && item.latest_rating !== undefined && <span className="pill rating">{item.latest_rating}/10</span>}
                    {item.open_flag_count > 0 && <span className="pill bad">{item.open_flag_count} flag</span>}
                    {item.open_finding_count > 0 && <span className="pill warn">{item.open_finding_count} finding</span>}
                  </span>
                </span>
              </button>
            ))}
          </aside>

          <main className="review-main">
            {!activeItem ? <div className="empty">Select a work to review.</div> : (
              <>
                <header className="work-head">
                  <div className="work-head-main">
                    <div className="work-head-title">
                      <span className={`pill ${stateClass(activeItem.review_state)}`}>{activeItem.review_state.replace(/_/g, " ")}</span>
                      {workReview && <span className={`verdict-chip ${verdictTone(reviewVerdict(workReview))}`}><span className={`vdot ${verdictTone(reviewVerdict(workReview))}`} />{reviewVerdict(workReview)}</span>}
                      {workReview?.rating !== null && workReview?.rating !== undefined && <span className="pill rating">{workReview.rating}/10</span>}
                    </div>
                    <h1>{activeItem.work_title}</h1>
                    <div className="work-facts">
                      <span>{humanize(activeItem.format_key || activeItem.category || "—")}</span>
                      <span>{formatDuration(activeItem.duration_seconds)}</span>
                      <span>{activeItem.width}×{activeItem.height}</span>
                      <span>{activeItem.has_audio ? "audio" : "silent"}</span>
                      <span className="mono">{shortId(activeItem.version_id, 20)}</span>
                    </div>
                  </div>
                  <div className="work-head-actions">
                    <a className="btn small secondary" href={contentUrl} target="_blank" rel="noreferrer">Open</a>
                    <a className="btn small secondary" href={`${contentUrl}?download=1`}>Download</a>
                  </div>
                </header>

                <VersionStrip work={work} activeVersionId={activeVersion?.id || activeItem.version_id} onSelect={setActiveVersionId} fallbackThumb={activeItem.thumbnail_location_id} />
                {activeVersion?.baseline && <div className="work-facts">Historical baseline · {activeVersion.baseline.at} · Joint feedback stays with {activeVersion.work_id}</div>}

                <div className="review-workspace">
                  <section className="preview-pane">
                    <VideoStage
                      videoRef={videoRef}
                      version={activeVersion || activeItem}
                      src={contentUrl}
                      poster={posterUrl}
                      annotations={annotations}
                      addAnnotation={addAnnotation}
                      removeAnnotation={removeAnnotation}
                      currentTime={currentTime}
                      setCurrentTime={setCurrentTime}
                      duration={duration}
                      setDuration={setDuration}
                      playing={playing}
                      setPlaying={setPlaying}
                      tool={tool}
                      setTool={setTool}
                      color={color}
                      setColor={setColor}
                      onAddFrame={addFrame}
                      onUndo={undoAnnotation}
                      onSeek={seekTo}
                    />
                    <Timeline
                      duration={duration || Number(activeVersion?.duration_seconds) || 0}
                      currentTime={currentTime}
                      seekTo={seekTo}
                      range={range}
                      setRange={setRange}
                      annotations={annotations}
                      findings={findings}
                      frames={frames}
                      playing={playing}
                      togglePlay={togglePlay}
                      onMarkIn={markIn}
                      onMarkOut={markOut}
                      onClearRange={clearRange}
                    />
                  </section>

                  <aside className="review-rail">
                    <div className="rail-tabs" role="tablist">
                      <button type="button" role="tab" aria-selected={railTab === "feedback"} className={`rail-tab ${railTab === "feedback" ? "active" : ""}`}
                        onClick={() => setRailTab("feedback")}>Feedback</button>
                      <button type="button" role="tab" aria-selected={railTab === "inputs"} className={`rail-tab ${railTab === "inputs" ? "active" : ""}`}
                        onClick={() => setRailTab("inputs")}>Inputs</button>
                      <span className="rail-tab-spacer" />
                      {railTab === "feedback" && <span className="rail-entry-count">{feedEntries.length} entr{feedEntries.length === 1 ? "y" : "ies"}</span>}
                    </div>

                    {railTab === "feedback" && (
                      <>
                        <div className="rail-scroll">
                          {feedEntries.length === 0 ? (
                            <div className="rail-empty">
                              <b>No feedback yet</b>
                              <p>Draw on a frame, add a note, or leave a verdict — any one is enough.</p>
                            </div>
                          ) : (
                            <div className="feed">
                              {feedEntries.map((entry, i) => (
                                <FeedEntry key={`${entry.type}-${entry.data.id || i}`} entry={entry} busy={busy}
                                  onUpdateFinding={updateFindingStatus} onSeek={seekTo} />
                              ))}
                            </div>
                          )}
                        </div>
                        <ReviewComposer
                          ref={composerRef}
                          versionId={targetVersionId}
                          config={config}
                          snapshot={snapshot}
                          annotations={annotations}
                          range={range}
                          busy={busy}
                          onSubmit={submitFeedback}
                          onClearEvidence={clearEvidence}
                          onSeek={seekTo}
                          error={error}
                          notice={notice}
                        />
                      </>
                    )}

                    {railTab === "inputs" && (
                      <div className="rail-scroll">
                        <InputsPanel
                          snapshot={snapshot}
                          production={production}
                          detailVersion={detailVersion}
                          evidence={evidence}
                          loading={loadingDetail}
                        />
                      </div>
                    )}
                  </aside>
                </div>
              </>
            )}
          </main>
        </div>
      )}
    </div>
  );
}
