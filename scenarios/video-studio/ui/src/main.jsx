import ShowcasePlan, { modelCredits } from "./ShowcasePlan.jsx";
import PurposeFilter from "./PurposeFilter.jsx";
import React, { useCallback, useEffect, useMemo, useState } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";
import Settings from "./settings.jsx";
import ReviewRoomPanel from "./review.jsx";

async function api(path, options = {}) {
  const response = await fetch(path, {
    headers: { "Content-Type": "application/json", ...(options.headers || {}) },
    ...options,
  });
  const text = await response.text();
  let data = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = { error: { message: text } };
  }
  if (!response.ok) {
    const message = data?.error?.message || data?.verification_error || `HTTP ${response.status}`;
    throw new Error(message);
  }
  return data;
}

function primaryVersion(work) {
  const versions = work?.versions || [];
  return (
    versions.find((v) => (v.role === "master" || v.role === "film") && v.status === "deliverable") ||
    versions.find((v) => v.role === "master" || v.role === "film") ||
    versions[0] ||
    null
  );
}

function mediaLocations(version, roles) {
  const out = [];
  for (const media of version?.media || []) {
    if (!roles.includes(media.role)) continue;
    for (const location of media.locations || []) out.push(location);
  }
  return out;
}

function playableLocation(version) {
  const locations = mediaLocations(version, ["picture", "video", "master"]);
  if (!locations.length) return null;
  return (
    locations.find((l) => l.managed && l.available !== false) ||
    locations.find((l) => l.available === true) ||
    locations.find((l) => l.available === null || l.available === undefined) ||
    locations[0]
  );
}

function thumbnailLocation(version) {
  return mediaLocations(version, ["thumbnail"])[0] || null;
}

function latestRating(version) {
  const reviews = (version?.reviews || []).filter((r) => r.rating !== null && r.rating !== undefined);
  if (!reviews.length) return null;
  const sorted = [...reviews].sort((a, b) => String(b.reviewed_at || b.created_at).localeCompare(String(a.reviewed_at || a.created_at)));
  return sorted[0];
}

function formatDuration(seconds) {
  const s = Number(seconds || 0);
  if (!s) return "—";
  const m = Math.floor(s / 60);
  const r = Math.round(s % 60);
  return m > 0 ? `${m}:${String(r).padStart(2, "0")}` : `${s.toFixed(1)}s`;
}

function formatBytes(bytes) {
  const n = Number(bytes || 0);
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  if (n < 1024 ** 3) return `${(n / 1024 ** 2).toFixed(1)} MB`;
  return `${(n / 1024 ** 3).toFixed(2)} GB`;
}

function ratingLabel(rating) {
  if (rating === null || rating === undefined) return "unrated";
  return `${rating}/${rating.scale || 10}`;
}

function LocationRow({ location, onVerify, onPromote, onPromoteAsset, busy }) {
  const availability = location.available === true ? "available" : location.available === false ? "missing" : "unknown";
  return (
    <div className="location-row">
      <div style={{ display: "flex", gap: 6, flexWrap: "wrap", marginBottom: 6 }}>
        <span className={`pill ${location.managed ? "good" : ""}`}>{location.managed ? "managed" : location.scheme}</span>
        <span className={`pill ${availability === "available" ? "good" : availability === "missing" ? "bad" : "warn"}`}>{availability}</span>
        {location.retention && <span className="pill">{location.retention}</span>}
        {location.rights && <span className="pill">{location.rights}</span>}
      </div>
      <div className="location-uri">{location.uri}</div>
      <div className="muted" style={{ marginTop: 5 }}>
        {location.label || "location"} · {formatBytes(location.verified_size_bytes || 0)}
        {location.verified_at ? ` · verified ${location.verified_at.slice(0, 19).replace("T", " ")}` : ""}
      </div>
      <div className="location-actions">
        <a className="btn small secondary" style={{ textDecoration: "none" }} href={`/api/v1/locations/${location.id}/content`} target="_blank" rel="noreferrer">
          Open
        </a>
        <button className="btn small secondary" disabled={busy} onClick={() => onVerify(location.id)}>Verify</button>
        {!location.managed && location.scheme !== "asset" && location.scheme !== "remote" && (
          <>
            <button className="btn small" disabled={busy} onClick={() => onPromote(location.id)}>Promote to managed</button>
            <button className="btn small secondary" disabled={busy} onClick={() => onPromoteAsset(location.id)}>Promote to Asset Studio</button>
          </>
        )}
      </div>
    </div>
  );
}

function ReviewForm({ version, onSubmitted, busy }) {
  const [rating, setRating] = useState("");
  const [decision, setDecision] = useState("");
  const [feedback, setFeedback] = useState("");
  const [error, setError] = useState("");
  async function submit(event) {
    event.preventDefault();
    setError("");
    if (rating === "" || Number.isNaN(Number(rating))) {
      setError("Enter a numeric rating.");
      return;
    }
    try {
      await api(`/api/v1/versions/${version.id}/reviews`, {
        method: "POST",
        body: JSON.stringify({ reviewer: "operator", rating: Number(rating), scale: 10, decision, feedback }),
      });
      setRating("");
      setDecision("");
      setFeedback("");
      onSubmitted();
    } catch (err) {
      setError(err.message);
    }
  }
  return (
    <form onSubmit={submit} className="form-grid">
      <div className="field">
        <label>Operator rating (0–10)</label>
        <input type="number" min="0" max="10" step="0.1" value={rating} onChange={(e) => setRating(e.target.value)} placeholder="e.g. 9.5" />
      </div>
      <div className="field">
        <label>Decision</label>
        <select value={decision} onChange={(e) => setDecision(e.target.value)}>
          <option value="">—</option>
          <option value="publish_as_is">publish_as_is</option>
          <option value="revise">revise</option>
          <option value="reject">reject</option>
          <option value="baseline">baseline</option>
        </select>
      </div>
      <div className="field full">
        <label>Feedback / exact-version notes</label>
        <textarea value={feedback} onChange={(e) => setFeedback(e.target.value)} placeholder="What works, what blocks publish, what to change next..." />
      </div>
      {error && <div className="error-banner full">{error}</div>}
      <div className="full">
        <button className="btn" type="submit" disabled={busy}>Record exact-version review</button>
      </div>
    </form>
  );
}

function QuickFindingForm({ version, onSubmitted }) {
  const [config, setConfig] = useState(null);
  const [facet, setFacet] = useState("visuals");
  const [kind, setKind] = useState("defect");
  const [severity, setSeverity] = useState("high");
  const [decision, setDecision] = useState("revise");
  const [statement, setStatement] = useState("");
  const [rootCause, setRootCause] = useState("");
  const [sharedEntity, setSharedEntity] = useState("");
  const [sharedEntities, setSharedEntities] = useState([]);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api("/api/v1/quality/config").then((cfg) => {
      setConfig(cfg);
      if ((cfg.facets || []).length) setFacet((current) => cfg.facets.some((item) => item.id === current) ? current : cfg.facets[0].id);
    }).catch(() => {});
  }, []);

  useEffect(() => {
    setSharedEntity("");
    api(`/api/v1/quality/snapshots/${encodeURIComponent(version.id)}`)
      .then((snapshot) => setSharedEntities(snapshot?.features?.shared_entities || []))
      .catch(() => setSharedEntities([]));
  }, [version.id]);

  async function submit(event) {
    event.preventDefault();
    setNotice("");
    setError("");
    if (statement.trim().length < 3) { setError("Describe the finding in a few words."); return; }
    setBusy(true);
    try {
      const payload = {
        version_id: version.id, facet, kind, severity,
        statement: statement.trim(),
        ...(decision ? { decision } : {}),
      };
      if (rootCause || sharedEntity.trim()) {
        payload.root_cause = {
          class: rootCause || "unknown",
          ...(sharedEntity.trim() ? { shared_entity: sharedEntity.trim() } : {}),
        };
      }
      const result = await api("/api/v1/quality/findings", { method: "POST", body: JSON.stringify(payload) });
      setStatement("");
      setSharedEntity("");
      setNotice(`Finding recorded${result.auto_flags ? ` · auto-flagged ${result.auto_flags} related target(s)` : ""}.`);
      onSubmitted();
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }

  const facets = config?.facets || [{ id: "visuals", label: "visuals" }];
  const kinds = config?.finding_kinds || [{ id: "defect", label: "defect" }];
  const severities = config?.severities || [{ id: "high", label: "high" }];
  const decisions = config?.decisions || [{ id: "revise", label: "revise" }];
  const rootCauses = config?.root_cause_classes || [];
  return (
    <div>
      <h3 className="section-title">Facet feedback (quality ledger)</h3>
      <form className="form-grid" onSubmit={submit}>
        <div className="field"><label>Facet</label><select value={facet} onChange={(e) => setFacet(e.target.value)}>{facets.map((item) => <option key={item.id} value={item.id}>{item.label || item.id}</option>)}</select></div>
        <div className="field"><label>Kind</label><select value={kind} onChange={(e) => setKind(e.target.value)}>{kinds.map((item) => <option key={item.id} value={item.id}>{item.label || item.id}</option>)}</select></div>
        <div className="field"><label>Severity</label><select value={severity} onChange={(e) => setSeverity(e.target.value)}>{severities.map((item) => <option key={item.id} value={item.id}>{item.label || item.id}</option>)}</select></div>
        <div className="field"><label>Decision</label><select value={decision} onChange={(e) => setDecision(e.target.value)}><option value="">—</option>{decisions.map((item) => <option key={item.id} value={item.id}>{item.label || item.id}</option>)}</select></div>
        <div className="field"><label>Root cause</label><select value={rootCause} onChange={(e) => setRootCause(e.target.value)}><option value="">—</option>{rootCauses.map((item) => <option key={item.id} value={item.id}>{item.label || item.id}</option>)}</select></div>
        <div className="field"><label>Shared entity</label><input value={sharedEntity} onChange={(e) => setSharedEntity(e.target.value)} placeholder="format:ui-launch-film or aesthetic:botanical" /></div>
        {sharedEntities.filter((entity) => !String(entity).startsWith("work:")).length > 0 && (
          <div className="field full">
            <label>Shared qualities on this exact version (pick one to auto-flag related works)</label>
            <div className="quality-chips">
              {sharedEntities.filter((entity) => !String(entity).startsWith("work:")).slice(0, 12).map((entity) => (
                <button type="button" key={entity} className={`pill ${sharedEntity === entity ? "good" : ""}`} style={{ cursor: "pointer" }} onClick={() => setSharedEntity(sharedEntity === entity ? "" : entity)}>{entity}</button>
              ))}
            </div>
          </div>
        )}
        <div className="field full"><label>Finding statement</label><textarea rows={3} value={statement} onChange={(e) => setStatement(e.target.value)} placeholder="What is wrong, where, and what should be true instead?" /></div>
        {error && <div className="error-banner full">{error}</div>}
        {notice && <div className="error-banner full" style={{ color: "var(--accent-2)" }}>{notice}</div>}
        <div className="full"><button className="btn" type="submit" disabled={busy}>Record finding + auto-flag related work</button></div>
      </form>
    </div>
  );
}

function WorkModal({ workId, onClose, onChanged }) {
  const [work, setWork] = useState(null);
  const [versionId, setVersionId] = useState(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      const data = await api(`/api/v1/works/${workId}`);
      setWork(data);
      setVersionId((current) => current || primaryVersion(data)?.id || null);
    } catch (err) {
      setError(err.message);
    }
  }, [workId]);

  useEffect(() => {
    load();
  }, [load]);

  useEffect(() => {
    function onKey(e) {
      if (e.key === "Escape") onClose();
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  const version = useMemo(() => {
    if (!work) return null;
    return (work.versions || []).find((v) => v.id === versionId) || primaryVersion(work);
  }, [work, versionId]);

  async function verify(locationId) {
    setBusy(true);
    setNotice("");
    try {
      const result = await api(`/api/v1/locations/${locationId}/verify`, { method: "POST", body: "{}" });
      setNotice(result.verified ? "Location verified locally." : result.note || "Location is a non-local reference.");
      await load();
      onChanged();
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }

  async function promote(locationId) {
    setBusy(true);
    setNotice("");
    try {
      await api(`/api/v1/locations/${locationId}/promote`, { method: "POST", body: "{}" });
      setNotice("Promoted into Video Studio managed storage.");
      await load();
      onChanged();
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }

  async function promoteAsset(locationId) {
    const altText = window.prompt("Accessible description for Asset Studio:", work?.title || "");
    if (!altText) return;
    setBusy(true);
    setNotice("");
    try {
      const result = await api(`/api/v1/locations/${locationId}/promote-asset`, {
        method: "POST",
        body: JSON.stringify({ alt_text: altText, strategy: "rendered" }),
      });
      setNotice(`Bytes admitted to Asset Studio (${result.asset?.status || "in_review"}); new location ${result.location?.uri}.`);
      await load();
      onChanged();
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }

  async function reloadAfterMutation() {
    await load();
    onChanged();
  }

  const playerLoc = version ? playableLocation(version) : null;
  const playerUrl = playerLoc ? `/api/v1/versions/${version.id}/content` : null;
  const rating = version ? latestRating(version) : null;
  const allLocations = version
    ? (version.media || []).flatMap((m) => (m.locations || []).map((l) => ({ ...l, mediaRole: m.role })))
    : [];

  return (
    <div className="modal-backdrop" onMouseDown={(e) => { if (e.target === e.currentTarget) onClose(); }}>
      <div className="modal" role="dialog" aria-modal="true" aria-label={work?.title || "Work detail"}>
        <div className="modal-head">
          <div>
            <h2>{work?.title || "Loading…"}</h2>
            <div className="muted mono" style={{ fontSize: 11.5, marginTop: 3 }}>{workId}</div>
          </div>
          <button className="btn secondary small" onClick={onClose}>Close</button>
        </div>
        {error && <div className="error-banner" style={{ margin: "12px 18px" }}>{error}</div>}
        {notice && <div className="error-banner" style={{ margin: "12px 18px", color: "var(--accent-2)" }}>{notice}</div>}
        {work && version && (
          <div className="modal-body">
            <div className="modal-left">
              {playerUrl ? (
                <video key={playerUrl} className="player" controls preload="metadata" poster={thumbnailLocation(version) ? `/api/v1/locations/${thumbnailLocation(version).id}/content` : undefined} src={playerUrl} />
              ) : (
                <div className="empty" style={{ marginTop: 0 }}>No playable picture location is registered for this version.</div>
              )}
              <div style={{ display: "flex", gap: 8, flexWrap: "wrap", marginTop: 14 }}>
                {(work.versions || []).length > 1 && (
                  <div className="field">
                    <label>Version</label>
                    <select value={version.id} onChange={(e) => setVersionId(e.target.value)}>
                      {(work.versions || []).map((v) => (
                        <option key={v.id} value={v.id}>{v.id} · {v.role || "version"} · {v.status || "—"}</option>
                      ))}
                    </select>
                  </div>
                )}
                {playerLoc && (
                  <a className="btn secondary" style={{ textDecoration: "none", alignSelf: "end" }} href={`/api/v1/versions/${version.id}/content?download=1`}>
                    Download
                  </a>
                )}
              </div>
              <dl className="kv">
                <dt>Work</dt><dd>{work.id} · {work.scope} · {work.category || "uncategorized"} / {work.lane || "—"}</dd>
                <dt>Status</dt><dd>{work.status} · format {work.format_key || "—"}</dd>
                <dt>Version</dt><dd>{version.id} · role {version.role || "—"} · {version.status || "—"} {version.version_label ? `· ${version.version_label}` : ""}</dd>
                {version.baseline && <><dt>Baseline</dt><dd>{version.baseline.at} · Joint review under {version.work_id}</dd></>}
                <dt>Duration</dt><dd>{formatDuration(version.duration_seconds)}</dd>
                <dt>Resolution</dt><dd>{version.width ? `${version.width}×${version.height}` : "—"} · {version.fps ? `${version.fps} fps` : "—"}</dd>
                <dt>Codec</dt><dd>{version.video_codec || "—"} / {version.audio_codec || (version.has_audio ? "audio" : "silent")}</dd>
                <dt>Size</dt><dd>{formatBytes(version.size_bytes)}</dd>
                <dt>SHA-256</dt><dd className="mono">{version.sha256 || "—"}</dd>
                <dt>Origin</dt><dd>{version.origin || "—"} · deliverable {version.deliverable_id || "—"}</dd>
                <dt>AI by task</dt><dd>{modelCredits(version.models)}</dd>
                <dt>Owner path</dt><dd className="mono">{version.owner || "—"}</dd>
                <dt>Review</dt><dd>{rating ? `${ratingLabel(rating)} (${rating.reviewer})` : "unrated by operator"}</dd>
              </dl>
              {work.summary && <p className="muted" style={{ fontSize: 12.5, lineHeight: 1.55 }}>{work.summary}</p>}
              {version.summary && version.summary !== work.summary && <p className="muted" style={{ fontSize: 12.5, lineHeight: 1.55 }}>{version.summary}</p>}
              {work.tags?.length > 0 && (
                <div style={{ display: "flex", gap: 6, flexWrap: "wrap", marginTop: 10 }}>
                  {work.tags.map((t) => <span key={t} className="pill">#{t}</span>)}
                </div>
              )}

              <h3 className="section-title" style={{ marginTop: 22 }}>Locations &amp; formats ({allLocations.length})</h3>
              {allLocations.map((loc) => (
                <LocationRow key={loc.id} location={loc} onVerify={verify} onPromote={promote} onPromoteAsset={promoteAsset} busy={busy} />
              ))}
            </div>
            <div className="modal-right">
              <div>
                <h3 className="section-title">Operator reviews</h3>
                {(version.reviews || []).length === 0 && <div className="muted" style={{ fontSize: 12.5 }}>No reviews recorded for this exact version.</div>}
                {(version.reviews || []).map((r) => (
                  <div className="review" key={r.id}>
                    <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center" }}>
                      <span className="pill rating">{r.rating !== null && r.rating !== undefined ? `${r.rating}/${r.scale || 10}` : "no rating"}</span>
                      {r.decision && <span className="pill">{r.decision}</span>}
                      <span className="muted">{r.reviewer}</span>
                      <span className="muted">{r.source}</span>
                    </div>
                    {r.feedback && <div style={{ marginTop: 6, lineHeight: 1.45 }}>{r.feedback}</div>}
                    {r.reviewed_at && <div className="muted" style={{ marginTop: 4, fontSize: 11 }}>{r.reviewed_at}</div>}
                  </div>
                ))}
              </div>
              <div>
                <h3 className="section-title">Add exact-version review</h3>
                <ReviewForm version={version} busy={busy} onSubmitted={reloadAfterMutation} />
              </div>
              <QuickFindingForm key={version.id} version={version} onSubmitted={reloadAfterMutation} />
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

function ResearchSelect({ config, value, onChange }) {
  if (!config?.research_modes) return null;
  const active = value || config.default_research;
  return (
    <select aria-label="Research" value={active} title={config.research_modes[active]?.directive} onChange={(e) => onChange(e.target.value)}>
      {Object.entries(config.research_modes).map(([key, mode]) => <option key={key} value={key}>{mode.label}</option>)}
    </select>
  );
}

function ProductionCreateForm({ onCreated }) {
  const [formats, setFormats] = useState([]);
  const [adFormats, setAdFormats] = useState([]);
  const [hooks, setHooks] = useState([]);
  const [qualityConfig, setQualityConfig] = useState(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [form, setForm] = useState({
    title: "", campaign: "", category: "", lane: "", format_key: "", ad_format: "", hook_archetype: "",
    objective: "", audience: "", offer: "", success_metric: "", seed: 1, posture: "adaptive", ambition: "",
  });
  useEffect(() => {
    api("/api/v1/formats").then((d) => setFormats(d.items || [])).catch(() => {});
    api("/api/v1/ad-formats").then((d) => setAdFormats(d.items || [])).catch(() => {});
    api("/api/v1/hooks").then((d) => setHooks(d.items || [])).catch(() => {});
    api("/api/v1/quality/config").then(setQualityConfig).catch(() => {});
  }, []);
  function set(field, value) { setForm((current) => ({ ...current, [field]: value })); }
  async function submit(e) {
    e.preventDefault();
    setError("");
    if (!form.title.trim()) { setError("Title is required."); return; }
    setBusy(true);
    try {
      const { ambition, research, ...rest } = form;
      const body = { ...rest, seed: Number(form.seed) || 1 };
      if (ambition.trim() || research) body.guidance = { ambition: ambition.trim(), research };
      await api("/api/v1/productions", { method: "POST", body: JSON.stringify(body) });
      setForm({ title: "", campaign: "", category: "", lane: "", format_key: "", ad_format: "", hook_archetype: "", objective: "", audience: "", offer: "", success_metric: "", seed: 1, posture: "adaptive", ambition: "" });
      onCreated();
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }
  const postureOptions = Object.entries(qualityConfig?.postures || {}).filter(([id]) => id !== "unrecorded");
  const categories = Array.from(new Set(formats.map((f) => f.category).filter(Boolean))).sort();
  const adFormatGroups = adFormats.reduce((groups, item) => {
    const key = item.family || "other";
    (groups[key] ||= []).push(item);
    return groups;
  }, {});
  return (
    <form onSubmit={submit} className="panel" style={{ marginBottom: 18 }}>
      <h3 className="section-title">New production</h3>
      <div className="form-grid" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))" }}>
        <div className="field"><label>Title</label><input value={form.title} onChange={(e) => set("title", e.target.value)} placeholder="Launch film title" /></div>
        <div className="field"><label>Campaign</label><input value={form.campaign} onChange={(e) => set("campaign", e.target.value)} placeholder="aquila-launch" /></div>
        <div className="field"><label>Format category</label><select value={form.category} onChange={(e) => set("category", e.target.value)}><option value="">Auto</option>{categories.map((c) => <option key={c} value={c}>{c}</option>)}</select></div>
        <div className="field"><label>Format key (optional)</label><select value={form.format_key} onChange={(e) => set("format_key", e.target.value)}><option value="">Auto-pick with seed</option>{formats.filter((f) => !form.category || f.category === form.category).map((f) => <option key={f.key} value={f.key}>{f.key}</option>)}</select></div>
        <div className="field"><label>Lane</label><input value={form.lane} onChange={(e) => set("lane", e.target.value)} placeholder="launch-films" /></div>
        <div className="field"><label>Ad format ({adFormats.length})</label><select value={form.ad_format} onChange={(e) => set("ad_format", e.target.value)}><option value="">—</option>{Object.entries(adFormatGroups).sort(([a], [b]) => a.localeCompare(b)).map(([family, items]) => <optgroup key={family} label={family}>{items.map((f) => <option key={f.id} value={f.id}>{f.name} — {f.id}</option>)}</optgroup>)}</select></div>
        <div className="field"><label>Hook archetype</label><select value={form.hook_archetype} onChange={(e) => set("hook_archetype", e.target.value)}><option value="">Auto with style card</option>{hooks.map((h) => <option key={h.id} value={h.id}>{h.id}</option>)}</select></div>
        <div className="field"><label>Seed</label><input type="number" value={form.seed} onChange={(e) => set("seed", e.target.value)} /></div>
        <div className="field"><label>Objective</label><input value={form.objective} onChange={(e) => set("objective", e.target.value)} placeholder="One decision or action" /></div>
        <div className="field"><label>Audience</label><input value={form.audience} onChange={(e) => set("audience", e.target.value)} placeholder="Who this is for" /></div>
        <div className="field"><label>Offer / idea</label><input value={form.offer} onChange={(e) => set("offer", e.target.value)} placeholder="What is promised" /></div>
        <div className="field"><label>Success metric</label><input value={form.success_metric} onChange={(e) => set("success_metric", e.target.value)} placeholder="How we judge outcome" /></div>
        <div className="field">
          <label>Research</label>
          <ResearchSelect config={qualityConfig} value={form.research} onChange={(value) => set("research", value)} />
        </div>
        <div className="field">
          <label>Creative freedom</label>
          <select value={form.posture} onChange={(e) => set("posture", e.target.value)}>
            {(postureOptions.length ? postureOptions : [["strict", { label: "Strict recipe" }], ["adaptive", { label: "Adaptive" }], ["open", { label: "Open / surpass" }]]).map(([id, posture]) => (
              <option key={id} value={id}>{posture.label || id}</option>
            ))}
          </select>
        </div>
        <div className="field" style={{ gridColumn: "1 / -1" }}>
          <label>Ambition / craft goal (optional)</label>
          <input value={form.ambition} onChange={(e) => set("ambition", e.target.value)} placeholder="What would make this exceptional rather than merely compliant?" />
        </div>
      </div>
      {form.posture && qualityConfig?.postures?.[form.posture] && (
        <div className="muted" style={{ fontSize: 12, marginTop: 8, lineHeight: 1.5 }}>
          {qualityConfig.postures[form.posture].summary} <em>{qualityConfig.postures[form.posture].directive}</em>
        </div>
      )}
      {error && <div className="error-banner">{error}</div>}
      <div style={{ marginTop: 10 }}><button className="btn" disabled={busy} type="submit">Create production + pick style card</button></div>
    </form>
  );
}

function ProductionModal({ productionId, onClose, onChanged }) {
  const [prod, setProd] = useState(null);
  const [pipeline, setPipeline] = useState(null);
  const [qualityConfig, setQualityConfig] = useState(null);
  const [researchDraft, setResearchDraft] = useState("");
  const [postureDraft, setPostureDraft] = useState("");
  const [ambitionDraft, setAmbitionDraft] = useState("");
  const [artifactText, setArtifactText] = useState("{}");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [variantAxis, setVariantAxis] = useState("");
  const [variantValue, setVariantValue] = useState("");
  const [variantNotes, setVariantNotes] = useState("");
  const [seed, setSeed] = useState("");
  const load = useCallback(async () => {
    try {
      const [p, pipe, config] = await Promise.all([
        api(`/api/v1/productions/${productionId}`),
        api("/api/v1/pipeline"),
        api("/api/v1/quality/config").catch(() => null),
      ]);
      setProd(p);
      setPipeline(pipe);
      setQualityConfig(config);
      setSeed(String(p.seed ?? 1));
      setResearchDraft(p.guidance?.research || "");
      setPostureDraft(p.posture || p.guidance?.posture || "");
      setAmbitionDraft(p.guidance?.ambition || "");
      if (p.stages) {
        const current = p.stages.find((s) => s.stage === p.stage);
        if (current?.artifact && Object.keys(current.artifact).length) setArtifactText(JSON.stringify(current.artifact, null, 2));
      }
    } catch (err) { setError(err.message); }
  }, [productionId]);
  useEffect(() => { load(); }, [load]);
  useEffect(() => {
    function onKey(e) { if (e.key === "Escape") onClose(); }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  async function submitStage() {
    setError(""); setNotice("");
    let artifact;
    try { artifact = JSON.parse(artifactText || "{}"); } catch (err) { setError(`Artifact must be valid JSON: ${err.message}`); return; }
    setBusy(true);
    try {
      const result = await api(`/api/v1/productions/${productionId}/stages/${prod.stage}`, {
        method: "POST", body: JSON.stringify({ artifact }),
      });
      const gate = result.gate || {};
      setNotice(`Stage ${result.stage.stage}: ${result.stage.status}${gate.ok ? "" : ` — missing ${(gate.missing || []).join(", ")}`}`);
      await load();
      onChanged();
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }
  async function repick() {
    setBusy(true); setError(""); setNotice("");
    try {
      await api(`/api/v1/productions/${productionId}/format/pick`, {
        method: "POST", body: JSON.stringify({ seed: Number(seed) || 1 }),
      });
      setNotice("Style card re-picked with campaign diversity guard.");
      await load(); onChanged();
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }
  async function generateDirections() {
    setBusy(true); setError(""); setNotice("");
    try {
      const result = await api(`/api/v1/productions/${productionId}/directions`, {
        method: "POST", body: JSON.stringify({ count: 3, seed: Number(seed) || 1 }),
      });
      setNotice(`Generated ${(result.directions || []).length} materially distinct directions (anchor / contrast / bold).`);
      await load(); onChanged();
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }
  async function selectDirection(index) {
    setBusy(true); setError(""); setNotice("");
    try {
      await api(`/api/v1/productions/${productionId}/directions/select`, {
        method: "POST", body: JSON.stringify({ index }),
      });
      setNotice(`Direction ${index + 1} is now the production style card.`);
      await load(); onChanged();
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }
  async function addVariant(e) {
    e.preventDefault();
    setError("");
    if (!variantAxis || !variantValue) { setError("Choose an axis and value."); return; }
    setBusy(true);
    try {
      await api(`/api/v1/productions/${productionId}/variants`, {
        method: "POST", body: JSON.stringify({ axis: variantAxis, value: variantValue, notes: variantNotes, status: "planned" }),
      });
      setVariantNotes("");
      await load(); onChanged();
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }
  async function updateVariant(id, status) {
    setBusy(true); setError("");
    try {
      await api(`/api/v1/variants/${id}`, { method: "PATCH", body: JSON.stringify({ status }) });
      await load(); onChanged();
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }
  async function generateVariants() {
    setError(""); setNotice("");
    setBusy(true);
    try {
      const axis = variantAxis || axes[0]?.id;
      if (!axis) throw new Error("No variant axis synced");
      const result = await api(`/api/v1/productions/${productionId}/variants/generate`, {
        method: "POST", body: JSON.stringify({ axes: [axis] }),
      });
      setNotice(`Generated ${(result.created || []).length} planned variants for ${axis}; skipped ${(result.skipped || []).length} existing.`);
      await load(); onChanged();
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }
  async function saveGuidance() {
    setError(""); setNotice("");
    setBusy(true);
    try {
      const guidance = { ...(prod?.guidance || {}), ambition: ambitionDraft };
      if (researchDraft) guidance.research = researchDraft;
      await api(`/api/v1/productions/${productionId}`, {
        method: "PATCH", body: JSON.stringify({ posture: postureDraft, guidance }),
      });
      setNotice(`Guidance posture updated to ${postureDraft}.`);
      await load(); onChanged();
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }
  const axes = pipeline?.variant_axes || [];
  const activeAxis = axes.find((a) => a.id === variantAxis);
  const currentDef = pipeline?.stages?.find((s) => s.id === prod?.stage);
  return (
    <div className="modal-backdrop" onMouseDown={(e) => { if (e.target === e.currentTarget) onClose(); }}>
      <div className="modal" role="dialog" aria-modal="true" aria-label={prod?.title || "Production"}>
        <div className="modal-head">
          <div><h2>{prod?.title || "Loading…"}</h2><div className="muted mono" style={{ fontSize: 11.5 }}>{productionId} · stage {prod?.stage}</div></div>
          <button className="btn secondary small" onClick={onClose}>Close</button>
        </div>
        {error && <div className="error-banner" style={{ margin: "12px 18px" }}>{error}</div>}
        {notice && <div className="error-banner" style={{ margin: "12px 18px", color: "var(--accent-2)" }}>{notice}</div>}
        {prod && (
          <div className="modal-body">
            <div className="modal-left">
              <div className="card-meta" style={{ marginBottom: 12 }}>
                <span className="pill good">{prod.status}</span>{prod.campaign && <span className="pill">{prod.campaign}</span>}
                {prod.category && <span className="pill">{prod.category}</span>}{prod.lane && <span className="pill">{prod.lane}</span>}
                {prod.format_key && <span className="pill">{prod.format_key}</span>}{prod.ad_format && <span className="pill">ad:{prod.ad_format}</span>}
              </div>
              <dl className="kv">
                <dt>Objective</dt><dd>{prod.objective || "—"}</dd>
                <dt>Audience</dt><dd>{prod.audience || "—"}</dd>
                <dt>Offer</dt><dd>{prod.offer || "—"}</dd>
                <dt>Success metric</dt><dd>{prod.success_metric || "—"}</dd>
                <dt>Hook</dt><dd>{prod.hook_archetype || "—"}</dd>
                <dt>Seed</dt><dd>{prod.seed}</dd>
              </dl>
              <h3 className="section-title" style={{ marginTop: 20 }}>Guidance posture</h3>
              <div className="location-row">
                <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center" }}>
                  <span className={`pill ${prod.posture === "open" ? "warn" : prod.posture ? "good" : ""}`}>{prod.posture || "unrecorded"}</span>
                  {prod.guidance?.recorded === true ? <span className="pill good">recorded</span> : <span className="pill warn">historical / partial provenance</span>}
                </div>
                {prod.guidance?.directive && <div className="muted" style={{ marginTop: 6, lineHeight: 1.45 }}>{prod.guidance.directive}</div>}
                {!prod.guidance?.directive && qualityConfig?.postures?.[prod.posture]?.directive && <div className="muted" style={{ marginTop: 6, lineHeight: 1.45 }}>{qualityConfig.postures[prod.posture].directive}</div>}
                {prod.guidance?.ambition && <div className="muted" style={{ marginTop: 6, lineHeight: 1.45 }}><strong>Ambition:</strong> {prod.guidance.ambition}</div>}
                {Array.isArray(prod.guidance?.skills) && prod.guidance.skills.length > 0 && (
                  <div className="card-meta" style={{ marginTop: 6 }}>
                    {prod.guidance.skills.slice(0, 12).map((skill) => <span className="pill" key={typeof skill === "string" ? skill : skill.id}>{typeof skill === "string" ? skill : skill.id}</span>)}
                  </div>
                )}
                {Array.isArray(prod.guidance?.deviations) && prod.guidance.deviations.length > 0 && (
                  <div className="muted" style={{ marginTop: 6, lineHeight: 1.45 }}>
                    <strong>Deviations:</strong> {prod.guidance.deviations.map((deviation) => typeof deviation === "string" ? deviation : deviation.note).filter(Boolean).join(" · ")}
                  </div>
                )}
                <div className="location-actions" style={{ alignItems: "center" }}>
                  <ResearchSelect config={qualityConfig} value={researchDraft} onChange={setResearchDraft} />
                  <select aria-label="Creative freedom" value={postureDraft} onChange={(e) => setPostureDraft(e.target.value)} style={{ padding: "4px 6px", fontSize: 12 }}>
                    <option value="">—</option>
                    {Object.entries(qualityConfig?.postures || { strict: { label: "Strict recipe" }, adaptive: { label: "Adaptive" }, open: { label: "Open / surpass" } }).filter(([id]) => id !== "unrecorded").map(([id, posture]) => (
                      <option key={id} value={id}>{posture.label || id}</option>
                    ))}
                  </select>
                  <input value={ambitionDraft} onChange={(e) => setAmbitionDraft(e.target.value)} placeholder="Ambition / craft goal" style={{ minWidth: 240, padding: "4px 8px", fontSize: 12 }} />
                  <button className="btn small" disabled={busy || !postureDraft} onClick={saveGuidance}>Save guidance</button>
                </div>
              </div>
              <h3 className="section-title" style={{ marginTop: 20 }}>Style card</h3>
              <div className="location-row">
                <div className="location-uri">{prod.style_card?.format || "no format picked"} · {prod.style_card?.primary_aesthetic || "no aesthetic"} · {prod.style_card?.hook_archetype || "no hook"}</div>
                <div className="muted" style={{ marginTop: 6 }}>seed {prod.style_card?.seed ?? "—"} · {Array.isArray(prod.style_card?.design_aesthetics) ? prod.style_card.design_aesthetics.join(", ") : ""}</div>
                <div className="muted" style={{ marginTop: 4 }}>
                  story {prod.style_card?.story_device?.id || "—"} · kit {prod.style_card?.text_kit?.id || "—"} · palette {prod.style_card?.palette_system?.id || "—"} · type {prod.style_card?.type_treatment?.id || "—"} · motion {prod.style_card?.motion_language?.id || "—"} · sound {prod.style_card?.sound_palette?.id || "—"}
                </div>
                <div className="muted" style={{ marginTop: 4 }}>
                  {prod.style_card?.direction_role ? `${prod.style_card.direction_role} direction · #${Number(prod.style_card.direction_index) + 1}` : "single seeded pick"}
                  {prod.style_card?.diversity?.conflict ? " · diversity CONFLICT" : prod.style_card?.diversity ? ` · campaign unique (${prod.style_card.diversity.conflicts_avoided || 0} collisions avoided)` : ""}
                </div>
                {prod.style_card?.direction_note && <div className="muted" style={{ marginTop: 4 }}>{prod.style_card.direction_note}</div>}
                <div className="location-actions">
                  <input type="number" style={{ width: 90 }} value={seed} onChange={(e) => setSeed(e.target.value)} title="Seed" />
                  <button className="btn small" disabled={busy} onClick={repick}>Re-pick style card</button>
                  <button className="btn small" disabled={busy} onClick={generateDirections}>Generate 3 directions</button>
                </div>
              </div>
              {(prod.plan?.directions || []).length > 0 && (
                <>
                  <h3 className="section-title" style={{ marginTop: 18 }}>Flagship directions</h3>
                  {(prod.plan.directions || []).map((direction, index) => (
                    <div className="location-row" key={direction.style_key || index} style={Number(prod.plan?.selected_direction) === index ? { borderColor: "var(--accent)" } : undefined}>
                      <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center" }}>
                        <span className={`pill ${direction.direction_role === "bold" ? "warn" : "good"}`}>{direction.direction_role || "direction"}</span>
                        <strong>{direction.direction_name || direction.format}</strong>
                        {Number(prod.plan?.selected_direction) === index && <span className="pill">selected</span>}
                      </div>
                      <div className="muted" style={{ marginTop: 5 }}>
                        {direction.format} · aesthetic {direction.primary_aesthetic} · hook {direction.hook_archetype} · story {direction.story_device?.id || "—"} · type {direction.type_treatment?.id || "—"} · motion {direction.motion_language?.id || "—"}
                      </div>
                      <div className="mono muted" style={{ marginTop: 4, fontSize: 10.5 }}>{direction.style_key}</div>
                      <div className="location-actions">
                        <button className="btn small secondary" disabled={busy || Number(prod.plan?.selected_direction) === index} onClick={() => selectDirection(index)}>Use direction {index + 1}</button>
                      </div>
                    </div>
                  ))}
                </>
              )}
              <h3 className="section-title" style={{ marginTop: 20 }}>Stage gates</h3>
              {(prod.stages || []).map((stage) => {
                const def = pipeline?.stages?.find((s) => s.id === stage.stage);
                const isCurrent = stage.stage === prod.stage;
                return (
                  <div className="location-row" key={stage.stage} style={isCurrent ? { borderColor: "var(--accent)" } : undefined}>
                    <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center" }}>
                      <span className={`pill ${stage.status === "passed" ? "good" : stage.status === "blocked" ? "bad" : stage.status === "in_progress" ? "warn" : ""}`}>{stage.status}</span>
                      <strong>{def?.name || stage.stage}</strong>
                      {isCurrent && <span className="pill">current</span>}
                    </div>
                    {def?.gate && <div className="muted" style={{ marginTop: 5 }}>{def.gate}</div>}
                    {stage.gate && Array.isArray(stage.gate.missing) && stage.gate.missing.length > 0 && <div className="muted" style={{ marginTop: 4 }}>Missing: {stage.gate.missing.join(", ")}</div>}
                    {stage.gate && Array.isArray(stage.gate.issues) && stage.gate.issues.length > 0 && <div className="muted" style={{ marginTop: 4 }}>Blocked: {stage.gate.issues.join(" · ")}</div>}
                  </div>
                );
              })}
              {currentDef && (
                <>
                  <h3 className="section-title" style={{ marginTop: 18 }}>Update current stage: {currentDef.name} ({prod.stage})</h3>
                  <div className="muted" style={{ fontSize: 12, marginBottom: 6 }}>Required: {(currentDef.required || []).join(", ")}</div>
                  <textarea value={artifactText} onChange={(e) => setArtifactText(e.target.value)} style={{ minHeight: 110 }} placeholder='{"script": {...}, "package": {...}}' />
                  <div style={{ marginTop: 8 }}><button className="btn" disabled={busy} onClick={submitStage}>Evaluate gate &amp; submit artifact</button></div>
                </>
              )}
            </div>
            <div className="modal-right">
              <div>
                <h3 className="section-title">Marketing variants ({prod.variants?.length || 0})</h3>
                {(prod.variants || []).length === 0 && <div className="muted" style={{ fontSize: 12.5 }}>No variants yet. Change one axis at a time and record outcomes honestly.</div>}
                {(prod.variants || []).map((v) => (
                  <div className="location-row" key={v.id}>
                    <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center" }}>
                      <span className="pill">{v.axis} = {v.value}</span>
                      <select value={v.status} disabled={busy} onChange={(e) => updateVariant(v.id, e.target.value)} style={{ padding: "3px 6px", fontSize: 11 }}>
                        {["planned", "produced", "published", "retired"].map((s) => <option key={s} value={s}>{s}</option>)}
                      </select>
                    </div>
                    {v.notes && <div className="muted" style={{ marginTop: 4 }}>{v.notes}</div>}
                    {v.outcome && Object.keys(v.outcome).length > 0 && <div className="mono muted" style={{ marginTop: 4, fontSize: 11 }}>{JSON.stringify(v.outcome)}</div>}
                  </div>
                ))}
              </div>
              <form onSubmit={addVariant}>
                <h3 className="section-title">Add a variant axis</h3>
                <div className="form-grid">
                  <div className="field"><label>Axis</label><select value={variantAxis} onChange={(e) => { setVariantAxis(e.target.value); setVariantValue(""); }}><option value="">—</option>{axes.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</select></div>
                  <div className="field"><label>Value</label><select value={variantValue} onChange={(e) => setVariantValue(e.target.value)}><option value="">—</option>{(activeAxis?.values || []).map((v) => <option key={v} value={v}>{v}</option>)}</select></div>
                  <div className="field full"><label>Notes</label><input value={variantNotes} onChange={(e) => setVariantNotes(e.target.value)} placeholder="hypothesis or one-change note" /></div>
                </div>
                <div style={{ marginTop: 8, display: "flex", gap: 8, flexWrap: "wrap" }}>
                  <button className="btn" disabled={busy} type="submit">Add variant</button>
                  <button className="btn secondary" type="button" disabled={busy || axes.length === 0} onClick={generateVariants}>Generate planned set for selected axis</button>
                </div>
              </form>
              <div className="muted" style={{ fontSize: 11.5 }}>Outcomes are recorded from measured posts; no fabricated performance numbers.</div>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

function ProductionsPanel({ onChanged }) {
  const [items, setItems] = useState([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [selected, setSelected] = useState(null);
  const [showCreate, setShowCreate] = useState(false);
  const load = useCallback(async () => {
    setLoading(true); setError("");
    try {
      const data = await api("/api/v1/productions?limit=200");
      setItems(data.items || []); setTotal(data.total || 0);
    } catch (err) { setError(err.message); }
    finally { setLoading(false); }
  }, []);
  useEffect(() => { load(); }, [load]);
  return (
    <>
      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", margin: "18px 0" }}>
        <div className="muted" style={{ fontSize: 12.5 }}>{total} production(s) · brief → format → script → previs → assets → edit → master → review → learn</div>
        <button className="btn" onClick={() => setShowCreate((v) => !v)}>{showCreate ? "Hide new production" : "New production"}</button>
      </div>
      {showCreate && <ProductionCreateForm onCreated={() => { setShowCreate(false); load(); onChanged(); }} />}
      {error && <div className="error-banner">{error}</div>}
      {loading ? <div className="empty">Loading productions…</div> : items.length === 0 ? (
        <div className="empty">No productions yet. Create one to pick a seeded style card and run the stage gates.</div>
      ) : (
        <div className="grid">
          {items.map((p) => (
            <article className="card" key={p.id} onClick={() => setSelected(p.id)}>
              <div className="card-body">
                <div className="card-title">{p.title}</div>
                <div className="card-meta">
                  <span className={`pill ${p.status === "active" ? "good" : ""}`}>{p.status}</span>
                  <span className="pill warn">stage: {p.stage}</span>
                  {p.campaign && <span className="pill">{p.campaign}</span>}
                </div>
                <div className="card-meta">
                  {p.format_key && <span className="pill">{p.format_key}</span>}
                  {p.style_card?.primary_aesthetic && <span className="pill">{p.style_card.primary_aesthetic}</span>}
                  {p.hook_archetype && <span className="pill">hook:{p.hook_archetype}</span>}
                </div>
                <div className="muted" style={{ fontSize: 11.5 }}>{p.stages?.filter((s) => s.status === "passed").length || 0}/{p.stages?.length || 0} gates passed · {p.variants?.length || 0} variants</div>
              </div>
            </article>
          ))}
        </div>
      )}
      {selected && <ProductionModal productionId={selected} onClose={() => setSelected(null)} onChanged={() => { load(); onChanged(); }} />}
    </>
  );
}

function KitsPanel() {
  const [kits, setKits] = useState(null);
  const [error, setError] = useState("");
  useEffect(() => {
    api("/api/v1/kits").then((d) => setKits(d.items || [])).catch((e) => setError(e.message));
  }, []);
  if (error) return <div className="error-banner">{error}</div>;
  if (!kits) return <div className="empty">Loading kits…</div>;
  return (
    <>
      <p className="muted" style={{ fontSize: 13, lineHeight: 1.5 }}>
        Kits are generated from synced format records, hooks and variant axes. A format is <code>pending</code> until an exact-version operator-rated proof film (≥ 9.5, publishable) is attached; nothing claims performance without measured outcomes.
      </p>
      <div className="formats-grid">
        {kits.map((k) => (
          <div className="format-card" key={k.format_key}>
            <div style={{ display: "flex", gap: 6, flexWrap: "wrap", marginBottom: 8 }}>
              <span className="pill good">{k.category}</span>
              <span className={`pill ${k.proof_status === "proven" ? "good" : "warn"}`}>proof: {k.proof_status}</span>
              <span className="pill">outcomes: {k.outcome_count || 0}</span>
              <span className="pill">{k.evidence_grade || "—"}</span>
            </div>
            <h3>{k.name}</h3>
            <div className="mono muted" style={{ fontSize: 11, marginBottom: 8 }}>{k.format_key}</div>
            <p>{k.description || "No description."}</p>
            <div style={{ display: "flex", gap: 5, flexWrap: "wrap", marginTop: 10 }}>
              {(k.technologies || []).slice(0, 6).map((t) => <span className="pill" key={String(t)}>{String(t)}</span>)}
            </div>
            <div style={{ marginTop: 12, display: "flex", gap: 8, flexWrap: "wrap" }}>
              <a className="btn small" style={{ textDecoration: "none" }} href={`/kits/${k.format_key}`} target="_blank" rel="noreferrer">Open public kit page</a>
              <a className="btn small secondary" style={{ textDecoration: "none" }} href={`/api/v1/kits/${k.format_key}`} target="_blank" rel="noreferrer">JSON</a>
            </div>
          </div>
        ))}
      </div>
    </>
  );
}

function FormatsPanel() {
  const [formats, setFormats] = useState(null);
  const [adapters, setAdapters] = useState([]);
  const [error, setError] = useState("");
  useEffect(() => {
    api("/api/v1/formats")
      .then((data) => setFormats(data.items || []))
      .catch((err) => setError(err.message));
    api("/api/v1/adapters").then((data) => setAdapters(data.items || [])).catch(() => {});
  }, []);
  if (error) return <div className="error-banner">{error}</div>;
  if (!formats) return <div className="empty">Loading formats…</div>;
  return (
    <>
      <ShowcasePlan api={api} />
      <p className="muted" style={{ fontSize: 13, lineHeight: 1.5 }}>
        Formats are synced from <code>templates/video/formats/*.json</code> through the CLI. Adding a new format is a data change, then <code>video-studio registries sync</code>.
      </p>
      {formats.length === 0 ? (
        <div className="empty">No formats synced yet. Run <code>video-studio registries sync</code>.</div>
      ) : (
        <div className="formats-grid">
          {formats.map((f) => (
            <div className="format-card" key={f.key}>
              <div style={{ display: "flex", gap: 6, marginBottom: 8, flexWrap: "wrap" }}>
                <span className="pill good">{f.category || "uncategorized"}</span>
                <span className={`pill ${f.status === "active" ? "good" : "warn"}`}>{f.status || "unknown"}</span>
                <span className={`pill ${f.proof_status === "proven" ? "good" : "warn"}`}>{f.proof_status === "proven" ? `proven ×${f.proof_count || 0}` : "incubating"}</span>
              </div>
              <h3>{f.name}</h3>
              <div className="mono muted" style={{ fontSize: 11, marginBottom: 8 }}>{f.key}</div>
              {f.record?.description && <p>{f.record.description}</p>}
              {f.record?.technologies && (
                <div style={{ display: "flex", gap: 5, flexWrap: "wrap", marginTop: 10 }}>
                  {(f.record.technologies || []).slice(0, 6).map((t) => <span className="pill" key={String(t)}>{String(t)}</span>)}
                </div>
              )}
            </div>
          ))}
        </div>
      )}
      <h3 className="section-title" style={{ marginTop: 28 }}>Technology adapters ({adapters.length})</h3>
      <p className="muted" style={{ fontSize: 12.5, lineHeight: 1.5 }}>
        Each adapter declares what it can take in, what it outputs, whether it supports deterministic seeds, source-project export and render receipts. Add a JSON record in <code>templates/video/adapters/</code> to extend the system.
      </p>
      <div className="formats-grid">
        {adapters.map((a) => (
          <div className="format-card" key={a.id}>
            <div style={{ display: "flex", gap: 6, flexWrap: "wrap", marginBottom: 8 }}>
              <span className="pill good">{a.kind}</span>
              <span className={`pill ${a.status === "available" ? "good" : a.status === "planned" ? "warn" : ""}`}>{a.status}</span>
              <span className="pill">{a.owner_type}</span>
            </div>
            <h3>{a.name}</h3>
            <div className="mono muted" style={{ fontSize: 11, marginBottom: 6 }}>{a.id}</div>
            <p>{a.description}</p>
            <div style={{ display: "flex", gap: 5, flexWrap: "wrap", marginTop: 8 }}>
              {(a.capabilities || []).slice(0, 5).map((c) => <span className="pill" key={String(c)}>{String(c)}</span>)}
            </div>
            <div className="muted" style={{ fontSize: 11, marginTop: 8 }}>
              seed {a.deterministic_seed ? "yes" : "no"} · source export {a.source_project_export ? "yes" : "no"} · receipts {a.render_receipts ? "yes" : "no"}
            </div>
          </div>
        ))}
      </div>
    </>
  );
}

function CollectionsPanel() {
  const [collections, setCollections] = useState(null);
  const [error, setError] = useState("");
  useEffect(() => {
    api("/api/v1/collections").then((d) => setCollections(d.items || [])).catch((e) => setError(e.message));
  }, []);
  if (error) return <div className="error-banner">{error}</div>;
  if (!collections) return <div className="empty">Loading collections…</div>;
  if (!collections.length) return <div className="empty">No collections yet. Create them through the API <code>POST /api/v1/collections</code> or CLI workflow.</div>;
  return (
    <div className="formats-grid">
      {collections.map((c) => (
        <div className="format-card" key={c.id}>
          <h3>{c.name}</h3>
          <p>{c.description || "No description."}</p>
          <div className="muted" style={{ marginTop: 8, fontSize: 12 }}>{(c.work_ids || []).length} work(s)</div>
        </div>
      ))}
    </div>
  );
}

function App() {
  const initialParams = new URLSearchParams(window.location.search);
  const initialTab = initialParams.get("tab") === "quality" ? "review" : (initialParams.get("tab") || "library");
  const [tab, setTab] = useState(initialTab);
  const [scope, setScope] = useState("project");
  const [purpose, setPurpose] = useState("concept");
  const [category, setCategory] = useState("");
  const [lane, setLane] = useState("");
  const [status, setStatus] = useState("");
  const [query, setQuery] = useState("");
  const [sort, setSort] = useState("title");
  const [works, setWorks] = useState([]);
  const [total, setTotal] = useState(0);
  const [stats, setStats] = useState(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [selected, setSelected] = useState(initialParams.get("work") || null);
  const [queueVersion, bumpQueue] = useState(0);

  const loadStats = useCallback(() => {
    api("/api/v1/stats").then(setStats).catch(() => {});
  }, []);

  const loadWorks = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const params = new URLSearchParams({ scope, purpose, sort, limit: "200" });
      if (category) params.set("category", category);
      if (lane) params.set("lane", lane);
      if (status) params.set("status", status);
      if (query.trim()) params.set("q", query.trim());
      const data = await api(`/api/v1/works?${params.toString()}`);
      setWorks(data.items || []);
      setTotal(data.total || 0);
    } catch (err) {
      setError(err.message);
    } finally {
      setLoading(false);
    }
  }, [scope, purpose, category, lane, status, query, sort]);

  useEffect(() => { loadStats(); }, [loadStats]);
  useEffect(() => {
    const timer = setTimeout(loadWorks, query ? 180 : 0);
    return () => clearTimeout(timer);
  }, [loadWorks, query]);

  const categories = useMemo(() => Array.from(new Set(works.map((w) => w.category).filter(Boolean))).sort(), [works]);
  const lanes = useMemo(() => Array.from(new Set(works.map((w) => w.lane).filter(Boolean))).sort(), [works]);
  const statuses = useMemo(() => Array.from(new Set(works.map((w) => w.status).filter(Boolean))).sort(), [works]);

  return (
    <div className="app">
      <header className="topbar">
        <div className="brand">
          <div>
            <p className="eyebrow">Vrooli video</p>
            <h1>Video Studio</h1>
          </div>
          <p>Library, formats and exact-version review.</p>
        </div>
        {stats && (
          <div className="stat-row">
            <div className="stat"><div className="n">{stats.works}</div><div className="l">works</div></div>
            <div className="stat"><div className="n">{stats.versions}</div><div className="l">versions</div></div>
            <div className="stat"><div className="n">{stats.managed_locations}</div><div className="l">managed files</div></div>
            <div className="stat"><div className="n">{formatBytes(stats.managed_bytes)}</div><div className="l">managed bytes</div></div>
            <div className="stat"><div className="n">{stats.formats}</div><div className="l">formats</div></div>
          </div>
        )}
      </header>

      <nav className="tabs">
        <button className={`tab ${tab === "library" ? "active" : ""}`} onClick={() => setTab("library")}>Library</button>
        <button className={`tab ${tab === "review" ? "active" : ""}`} onClick={() => setTab("review")}>Review</button>
        <button className={`tab ${tab === "settings" ? "active" : ""}`} onClick={() => setTab("settings")}>Settings</button>
        <button className={`tab ${tab === "productions" ? "active" : ""}`} onClick={() => setTab("productions")}>Productions</button>
        <button className={`tab ${tab === "kits" ? "active" : ""}`} onClick={() => setTab("kits")}>Kits</button>
        <button className={`tab ${tab === "formats" ? "active" : ""}`} onClick={() => setTab("formats")}>Formats</button>
        <button className={`tab ${tab === "collections" ? "active" : ""}`} onClick={() => setTab("collections")}>Collections</button>
      </nav>

      {tab === "library" && (
        <>
          <div className="controls">
            <div className="field">
              <label>Purpose</label>
              <PurposeFilter value={purpose} onChange={setPurpose} />
            </div>
            <div className="field">
              <label>Scope</label>
              <select value={scope} onChange={(e) => { setScope(e.target.value); setPurpose(""); }}>
                <option value="project">Project works</option>
                <option value="research">Research partials</option>
                <option value="all">All material</option>
              </select>
            </div>
            <div className="field" style={{ flex: 1 }}>
              <label>Search title, id, owner, deliverable, SHA-256</label>
              <input type="search" value={query} onChange={(e) => setQuery(e.target.value)} placeholder="e.g. chicken, Roblox, promo, launch…" />
            </div>
            <div className="field">
              <label>Category</label>
              <select value={category} onChange={(e) => setCategory(e.target.value)}>
                <option value="">All</option>
                {categories.map((c) => <option key={c} value={c}>{c}</option>)}
              </select>
            </div>
            <div className="field">
              <label>Lane</label>
              <select value={lane} onChange={(e) => setLane(e.target.value)}>
                <option value="">All</option>
                {lanes.map((l) => <option key={l} value={l}>{l}</option>)}
              </select>
            </div>
            <div className="field">
              <label>Status</label>
              <select value={status} onChange={(e) => setStatus(e.target.value)}>
                <option value="">All</option>
                {statuses.map((s) => <option key={s} value={s}>{s}</option>)}
              </select>
            </div>
            <div className="field">
              <label>Sort</label>
              <select value={sort} onChange={(e) => setSort(e.target.value)}>
                <option value="title">Title</option>
                <option value="rating">Rating</option>
                <option value="recent">Recent</option>
                <option value="duration">Duration</option>
              </select>
            </div>
          </div>

          {error && <div className="error-banner">{error}</div>}

          {loading ? (
            <div className="empty">Loading library…</div>
          ) : works.length === 0 ? (
            <div className="empty">
              <strong>No video works match.</strong>
              <p>Import a catalog or reset filters:</p>
              <p><code>video-studio import-catalog --catalog seeds/video-library-catalog.json --mode managed</code></p>
              <p><code>video-studio formats sync --dir ../../templates/video</code></p>
            </div>
          ) : (
            <>
              <div className="muted" style={{ fontSize: 12, marginBottom: 12 }}>{total} work(s) · showing {works.length}</div>
              <div className="grid">
                {works.map((work) => {
                  const version = primaryVersion(work);
                  const thumb = thumbnailLocation(version);
                  const loc = playableLocation(version);
                  const review = latestRating(version);
                  return (
                    <article className="card" key={work.id} onClick={() => setSelected(work.id)}>
                      <div className="thumb">
                        {thumb ? <img loading="lazy" src={`/api/v1/locations/${thumb.id}/content`} alt="" /> : <span className="placeholder">no thumbnail</span>}
                        <span className="play">{formatDuration(version?.duration_seconds)}</span>
                      </div>
                      <div className="card-body">
                        <div className="card-title">{work.title}</div>
                        <div className="card-meta">
                          <span className={`pill ${work.scope === "research" ? "warn" : ""}`}>{work.purpose} · {work.scope}</span>
                          {work.category && <span className="pill">{work.category}</span>}
                          {work.lane && <span className="pill">{work.lane}</span>}
                        </div>
                        <div className="card-meta">
                          {review && <span className="pill rating">{review.rating}/{review.scale || 10}</span>}
                          {!review && <span className="pill">unrated</span>}
                          <span className={`pill ${loc?.managed ? "good" : ""}`}>{loc?.managed ? "managed" : loc ? loc.scheme : "no file"}</span>
                          {work.status && <span className="pill">{work.status}</span>}
                        </div>
                      </div>
                    </article>
                  );
                })}
              </div>
            </>
          )}
        </>
      )}

      {tab === "review" && <ReviewRoomPanel reloadSignal={queueVersion} />}
      {tab === "settings" && <Settings api={api} />}
      {tab === "productions" && <ProductionsPanel onChanged={() => { loadStats(); }} />}
      {tab === "kits" && <KitsPanel />}
      {tab === "formats" && <FormatsPanel />}
      {tab === "collections" && <CollectionsPanel />}

      {selected && (
        <WorkModal
          workId={selected}
          onClose={() => setSelected(null)}
          onChanged={() => { loadWorks(); loadStats(); bumpQueue((value) => value + 1); }}
        />
      )}
    </div>
  );
}

createRoot(document.getElementById("root")).render(<App />);
