import React, { useCallback, useEffect, useMemo, useState } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";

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
                <dt>Duration</dt><dd>{formatDuration(version.duration_seconds)}</dd>
                <dt>Resolution</dt><dd>{version.width ? `${version.width}×${version.height}` : "—"} · {version.fps ? `${version.fps} fps` : "—"}</dd>
                <dt>Codec</dt><dd>{version.video_codec || "—"} / {version.audio_codec || (version.has_audio ? "audio" : "silent")}</dd>
                <dt>Size</dt><dd>{formatBytes(version.size_bytes)}</dd>
                <dt>SHA-256</dt><dd className="mono">{version.sha256 || "—"}</dd>
                <dt>Origin</dt><dd>{version.origin || "—"} · deliverable {version.deliverable_id || "—"}</dd>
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
      const { ambition, ...rest } = form;
      const body = { ...rest, seed: Number(form.seed) || 1 };
      if (ambition.trim()) body.guidance = { ambition: ambition.trim() };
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
          <label>Guidance posture</label>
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
                  <select value={postureDraft} onChange={(e) => setPostureDraft(e.target.value)} style={{ padding: "4px 6px", fontSize: 12 }}>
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

function shortId(value, length = 12) {
  const text = String(value || "");
  return text.length > length ? `${text.slice(0, length)}…` : text;
}

function QualityPanel() {
  const [config, setConfig] = useState(null);
  const [snapshots, setSnapshots] = useState([]);
  const [findings, setFindings] = useState([]);
  const [flags, setFlags] = useState([]);
  const [trust, setTrust] = useState(null);
  const [versionId, setVersionId] = useState("");
  const [snapshot, setSnapshot] = useState(null);
  const [snapshotLoading, setSnapshotLoading] = useState(false);
  const [selectedFindingId, setSelectedFindingId] = useState("");
  const [findingDetail, setFindingDetail] = useState(null);
  const [propagation, setPropagation] = useState(null);
  const [findingFilter, setFindingFilter] = useState({ facet: "", status: "", severity: "" });
  const [form, setForm] = useState({
    version_id: "", facet: "visuals", kind: "defect", severity: "medium", decision: "",
    rating: "", title: "", statement: "", desired_outcome: "", root_cause: "style-data",
    shared_entity: "", tags: "", scope_type: "version", start_seconds: "", end_seconds: "", shot: "",
  });
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [cfg, snapshotData, findingData, flagData, trustData] = await Promise.all([
        api("/api/v1/quality/config"),
        api("/api/v1/quality/snapshots?scope=project"),
        api("/api/v1/quality/findings"),
        api("/api/v1/quality/flags"),
        api("/api/v1/quality/trust"),
      ]);
      setConfig(cfg);
      const rows = snapshotData.snapshots || [];
      setSnapshots(rows);
      setFindings(findingData.findings || []);
      setFlags(flagData.flags || []);
      setTrust(trustData);
      setVersionId((previous) => previous && rows.some((row) => row.version_id === previous) ? previous : (rows[0]?.version_id || previous));
      setForm((previous) => ({ ...previous, version_id: previous.version_id && rows.some((row) => row.version_id === previous.version_id) ? previous.version_id : (rows[0]?.version_id || previous.version_id) }));
    } catch (err) {
      setError(err.message);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { load(); }, [load]);

  useEffect(() => {
    if (!versionId) { setSnapshot(null); return; }
    let cancelled = false;
    setSnapshotLoading(true);
    api(`/api/v1/quality/snapshots/${encodeURIComponent(versionId)}`)
      .then((data) => { if (!cancelled) setSnapshot(data); })
      .catch((err) => { if (!cancelled) setError(err.message); })
      .finally(() => { if (!cancelled) setSnapshotLoading(false); });
    return () => { cancelled = true; };
  }, [versionId]);

  function selectVersion(id) {
    setVersionId(id);
    setForm((previous) => ({ ...previous, version_id: id }));
  }

  async function syncSnapshots() {
    setBusy(true); setNotice(""); setError("");
    try {
      const result = await api("/api/v1/quality/sync", { method: "POST", body: JSON.stringify({ scope: "project" }) });
      setNotice(`Rebuilt ${result.count} project snapshot(s); ${result.changed} changed.`);
      await load();
      if (result.snapshots?.length) selectVersion(result.snapshots[0].version_id);
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }

  function setField(field, value) {
    setForm((previous) => ({ ...previous, [field]: value }));
  }

  async function createFinding(event) {
    event.preventDefault();
    setError(""); setNotice("");
    if (!form.version_id) { setError("Select an exact version first."); return; }
    if (!form.statement.trim()) { setError("Write the finding statement."); return; }
    setBusy(true);
    try {
      const payload = {
        version_id: form.version_id, facet: form.facet, kind: form.kind, severity: form.severity,
        statement: form.statement.trim(),
      };
      if (form.title.trim()) payload.title = form.title.trim();
      if (form.desired_outcome.trim()) payload.desired_outcome = form.desired_outcome.trim();
      if (form.decision) payload.decision = form.decision;
      if (form.rating !== "") payload.rating = Number(form.rating);
      if (form.root_cause || form.shared_entity.trim()) {
        payload.root_cause = { class: form.root_cause || "unknown" };
        if (form.shared_entity.trim()) payload.root_cause.shared_entity = form.shared_entity.trim();
      }
      if (form.tags.trim()) payload.tags = form.tags.split(",").map((tag) => tag.trim()).filter(Boolean);
      const scope = { type: form.scope_type || "version" };
      if (form.start_seconds !== "") scope.start_seconds = Number(form.start_seconds);
      if (form.end_seconds !== "") scope.end_seconds = Number(form.end_seconds);
      if (form.shot.trim()) scope.shot = form.shot.trim();
      if (Object.keys(scope).length > 1) payload.scope = scope;
      const result = await api("/api/v1/quality/findings", { method: "POST", body: JSON.stringify(payload) });
      const autoFlags = result.auto_flags || 0;
      setNotice(`Finding ${shortId(result.finding_id)} recorded${autoFlags ? ` · auto-flagged ${autoFlags} related production/version target(s)` : ""}.`);
      setForm((previous) => ({ ...previous, statement: "", title: "", desired_outcome: "", shared_entity: "", tags: "", rating: "", decision: "", start_seconds: "", end_seconds: "", shot: "" }));
      setSelectedFindingId(result.finding_id);
      await load();
      await openFinding(result.finding_id);
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }

  async function openFinding(id) {
    setSelectedFindingId(id);
    setFindingDetail(null);
    setPropagation(null);
    try {
      const [detail, candidates] = await Promise.all([
        api(`/api/v1/quality/findings/${encodeURIComponent(id)}`),
        api(`/api/v1/quality/findings/${encodeURIComponent(id)}/propagation`),
      ]);
      setFindingDetail(detail);
      setPropagation(candidates);
    } catch (err) { setError(err.message); }
  }

  async function updateFinding(id, patch) {
    setBusy(true); setError(""); setNotice("");
    try {
      await api(`/api/v1/quality/findings/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify(patch) });
      await load();
      if (selectedFindingId) await openFinding(selectedFindingId);
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }

  async function refreshPropagation(id) {
    try {
      setPropagation(await api(`/api/v1/quality/findings/${encodeURIComponent(id)}/propagation`));
    } catch (err) { setError(err.message); }
  }

  async function propagate(findingId, target) {
    setBusy(true); setError(""); setNotice("");
    try {
      const body = target ? { targets: [target] } : {};
      const result = await api(`/api/v1/quality/findings/${encodeURIComponent(findingId)}/propagate`, { method: "POST", body: JSON.stringify(body) });
      setNotice(`Propagated finding ${shortId(findingId)}: ${result.created} new flag(s), ${result.selected} selected.`);
      await load();
      await openFinding(findingId);
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }

  async function updateFlag(id, patch) {
    setBusy(true); setError(""); setNotice("");
    try {
      await api(`/api/v1/quality/flags/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify(patch) });
      await load();
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }

  async function syncTrustSnapshot() {
    setBusy(true); setError(""); setNotice("");
    try {
      await api("/api/v1/quality/sync", { method: "POST", body: JSON.stringify({ version_id: versionId }) });
      setNotice(`Refreshed the exact production snapshot for ${shortId(versionId)}.`);
      await load();
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }

  const options = (items) => (items || []).map((item) => <option key={item.id} value={item.id}>{item.label || item.id}</option>);
  const filteredFindings = findings.filter((finding) => {
    if (findingFilter.facet && finding.facet !== findingFilter.facet) return false;
    if (findingFilter.status && finding.status !== findingFilter.status) return false;
    if (findingFilter.severity && finding.severity !== findingFilter.severity) return false;
    return true;
  });
  const openFlagCount = flags.filter((flag) => !["resolved", "dismissed"].includes(flag.status)).length;
  const openFindingCount = findings.filter((finding) => !["fixed", "verified", "accepted", "wontfix", "duplicate"].includes(finding.status)).length;
  const detailVersion = snapshot?.version || {};
  const production = snapshot?.production || {};
  const recipe = snapshot?.recipe || {};
  const guidance = recipe.guidance || {};
  const setVsSeeded = recipe.set_vs_seeded || {};
  const evidence = snapshot?.evidence || {};
  const audit = evidence.audit || {};
  const trustDimensions = trust?.dimensions || {};

  if (loading && !config) return <div className="empty">Loading quality ledger…</div>;

  return (
    <div className="quality-shell">
      <div className="quality-summary">
        <div>
          <h3 className="section-title" style={{ marginBottom: 4 }}>Quality, supply chain and review</h3>
          <p className="muted" style={{ margin: 0, fontSize: 12.5, lineHeight: 1.5 }}>
            Exact-version production snapshots show what was set vs seeded, what skills and posture were used, and what evidence exists. Structured findings attach to facets, propagate to related productions under review, and block review gates until resolved.
          </p>
        </div>
        <div className="quality-stats">
          <div className="stat"><div className="n">{snapshots.length}</div><div className="l">snapshots</div></div>
          <div className="stat"><div className="n">{openFindingCount}</div><div className="l">open findings</div></div>
          <div className="stat"><div className="n">{openFlagCount}</div><div className="l">open flags</div></div>
          <button className="btn" disabled={busy} onClick={syncSnapshots}>Rebuild project snapshots</button>
        </div>
      </div>
      {error && <div className="error-banner">{error}</div>}
      {notice && <div className="error-banner" style={{ color: "var(--accent-2)" }}>{notice}</div>}

      <section className="quality-section">
        <h3 className="section-title">Exact-version snapshots</h3>
        {snapshots.length === 0 ? (
          <div className="empty" style={{ marginTop: 8 }}>
            No production snapshots yet. <button className="btn small" disabled={busy} onClick={syncSnapshots}>Rebuild project snapshots</button>
          </div>
        ) : (
          <div className="quality-columns">
            <div className="quality-list">
              {snapshots.map((item) => (
                <button key={item.version_id} className={`quality-list-item ${item.version_id === versionId ? "active" : ""}`} onClick={() => selectVersion(item.version_id)}>
                  <span className="quality-list-title">{item.title || item.work_id} <span className="muted mono">{item.version_label || ""}</span></span>
                  <span className="quality-chips">
                    <span className={`pill ${item.audit_passed ? "good" : "warn"}`}>audit {item.audit_passed ? "pass" : "open"}</span>
                    <span className="pill">{item.posture || "unrecorded"}</span>
                    {item.production_stage && <span className="pill">stage:{item.production_stage}</span>}
                    {item.unknown_count > 0 && <span className="pill warn">{item.unknown_count} unknown</span>}
                  </span>
                  <span className="muted mono" style={{ fontSize: 10.5 }}>{shortId(item.version_id, 20)} · {shortId(item.snapshot_id, 16)}</span>
                </button>
              ))}
            </div>
            <div className="quality-detail">
              {snapshotLoading && <div className="empty" style={{ marginTop: 0 }}>Loading snapshot…</div>}
              {!snapshotLoading && snapshot && (
                <>
                  <div className="quality-card">
                    <div style={{ display: "flex", justifyContent: "space-between", gap: 10, flexWrap: "wrap" }}>
                      <div>
                        <h4 style={{ margin: 0 }}>{detailVersion.title || detailVersion.work_title || detailVersion.work_id}</h4>
                        <div className="muted mono" style={{ fontSize: 11, marginTop: 3 }}>{detailVersion.id} · {detailVersion.version_label || detailVersion.role} · {detailVersion.status}</div>
                      </div>
                      <div className="quality-chips">
                        <span className="pill">{detailVersion.format_key || "no format"}</span>
                        <span className={`pill ${guidance.posture === "open" ? "warn" : guidance.recorded ? "good" : "warn"}`}>posture {guidance.posture || "unrecorded"}</span>
                        <span className={`pill ${audit.passed ? "good" : "warn"}`}>audit {audit.passed ? "pass" : "unresolved"}</span>
                        <button className="btn small secondary" disabled={busy} onClick={syncTrustSnapshot}>Refresh snapshot</button>
                      </div>
                    </div>
                    <div className="muted mono" style={{ fontSize: 10.5, marginTop: 6 }}>snapshot {snapshot.snapshot_id} · sha256 {detailVersion.sha256 || "—"}</div>
                    <video className="snapshot-video" controls preload="metadata" src={`/api/v1/versions/${encodeURIComponent(versionId)}/content`} />
                    <div className="muted" style={{ fontSize: 11.5, marginTop: 6 }}>
                      Exact file playback · <a href={`/api/v1/versions/${encodeURIComponent(versionId)}/content?download=1`}>download</a>
                    </div>
                  </div>

                  {production.id && (
                    <div className="quality-card">
                      <h4>Production and direction</h4>
                      <dl className="kv">
                        <dt>Production</dt><dd>{production.title} · {production.id} · {production.status} / {production.stage}</dd>
                        <dt>Objective</dt><dd>{production.objective || "—"}</dd>
                        <dt>Audience</dt><dd>{production.audience || "—"}</dd>
                        <dt>Offer</dt><dd>{production.offer || "—"}</dd>
                        <dt>Success metric</dt><dd>{production.success_metric || "—"}</dd>
                        <dt>Direction</dt><dd>{production.style_card?.direction_name || "—"} {production.style_card?.direction_role ? `· ${production.style_card.direction_role}` : ""}</dd>
                        <dt>Style key</dt><dd className="mono">{production.style_card?.style_key || "—"}</dd>
                        {production.style_card?.code_style && <><dt>Code-drawn style</dt><dd>{production.style_card.code_style.name || production.style_card.code_style.id} <span className="mono muted">({production.style_card.code_style.id})</span></dd></>}
                        <dt>Technologies</dt><dd>{(production.style_card?.technologies || []).join(", ") || "—"}</dd>
                      </dl>
                    </div>
                  )}

                  <div className="quality-card">
                    <h4>Guidance posture: {guidance.posture || "unrecorded"}</h4>
                    {guidance.directive && <p style={{ fontSize: 12.5, lineHeight: 1.55, marginTop: 4 }}>{guidance.directive}</p>}
                    {guidance.ambition && <p className="muted" style={{ fontSize: 12.5, lineHeight: 1.5 }}><strong>Ambition:</strong> {guidance.ambition}</p>}
                    <div className="muted" style={{ fontSize: 12 }}>{guidance.recorded ? "Recorded explicitly with the production" : "Historical/unrecorded provenance: posture and skills were not explicitly recorded."}</div>
                    {Array.isArray(guidance.skills) && guidance.skills.length > 0 && (
                      <div style={{ marginTop: 8 }}>
                        <div className="muted" style={{ fontSize: 11, marginBottom: 4 }}>Recorded skills</div>
                        <div className="quality-chips">
                          {guidance.skills.map((skill) => <span className="pill" key={skill.id}>{skill.id}{skill.source && skill.source !== "recorded" ? ` (${skill.source})` : ""}</span>)}
                        </div>
                      </div>
                    )}
                    {Array.isArray(guidance.inferred_skills) && guidance.inferred_skills.length > 0 && (
                      <div style={{ marginTop: 8 }}>
                        <div className="muted" style={{ fontSize: 11, marginBottom: 4 }}>Inferred launchpad skills (not recorded explicitly)</div>
                        <div className="quality-chips">
                          {guidance.inferred_skills.map((skill) => <span className="pill warn" key={skill.id}>{skill.id}</span>)}
                        </div>
                      </div>
                    )}
                    {Array.isArray(guidance.deviations) && guidance.deviations.length > 0 && (
                      <div style={{ marginTop: 8 }}>
                        <div className="muted" style={{ fontSize: 11, marginBottom: 4 }}>Deviations and stronger alternatives</div>
                        {guidance.deviations.map((deviation, index) => (
                          <div className="muted" key={index} style={{ fontSize: 12, lineHeight: 1.5 }}>• {deviation.note}{deviation.why ? ` — ${deviation.why}` : ""}</div>
                        ))}
                      </div>
                    )}
                  </div>

                  <div className="quality-card">
                    <h4>What was set vs seeded</h4>
                    {Object.keys(setVsSeeded).length === 0 ? <div className="muted" style={{ fontSize: 12 }}>No recorded style card, so set-vs-seeded provenance is unavailable.</div> : (
                      <>
                        <div className="muted" style={{ fontSize: 11, marginBottom: 4 }}>Pins / explicit choices</div>
                        <div className="quality-chips">
                          {Object.entries(setVsSeeded.sources || {}).map(([key, value]) => <span className={`pill ${value === "set" ? "good" : ""}`} key={key}>{key}: {value}</span>)}
                        </div>
                        <div className="muted" style={{ fontSize: 11.5, marginTop: 8, lineHeight: 1.5 }}>{setVsSeeded.note}</div>
                        <pre className="quality-pre">{JSON.stringify({ pins: setVsSeeded.pins, explicit: setVsSeeded.explicit, seeded: setVsSeeded.seeded, selected_direction: setVsSeeded.selected_direction }, null, 2)}</pre>
                      </>
                    )}
                  </div>

                  <div className="quality-card">
                    <h4>Stages and evidence</h4>
                    {(production.stages || []).length === 0 && <div className="muted" style={{ fontSize: 12 }}>No stage artifacts recorded for this production.</div>}
                    {(production.stages || []).map((stage) => (
                      <div className="stage-row" key={stage.stage}>
                        <span className={`pill ${stage.status === "passed" ? "good" : stage.status === "blocked" ? "bad" : ""}`}>{stage.status}</span>
                        <strong>{stage.stage}</strong>
                        <span className="muted">gate ok={String(stage.gate_ok)} · updated {stage.updated_at || "—"}</span>
                        <span className="muted mono" style={{ fontSize: 10.5 }}>artifact {shortId(stage.artifact_sha256, 16)} · keys {(stage.artifact_keys || []).join(", ")}</span>
                      </div>
                    ))}
                    <div className="muted" style={{ fontSize: 12, marginTop: 10 }}>
                      Audit: passed={String(audit.passed)} · reports {audit.report_count ?? 0} · rules {audit.rule_count ?? 0} · failed {(audit.failed_rules || []).join(", ") || "none"} · warned {(audit.warned_rules || []).join(", ") || "none"}
                    </div>
                    {(evidence.floor_reports || []).map((report, index) => (
                      <div className="muted" key={index} style={{ fontSize: 11.5, marginTop: 4 }}>
                        • <span className="mono">{report.path}</span> · {report.passed ? "pass" : "fail"} · {report.total} rules · failed {(report.failed_rules || []).join(", ") || "none"}
                      </div>
                    ))}
                    {(evidence.reviews || []).length > 0 && (
                      <div style={{ marginTop: 10 }}>
                        <div className="muted" style={{ fontSize: 11, marginBottom: 4 }}>Exact-version reviews</div>
                        {evidence.reviews.map((review) => (
                          <div className="review" key={review.id}>
                            <span className="pill rating">{review.rating ?? "—"}/{review.scale || 10}</span>{" "}
                            <span className="pill">{review.decision || "no decision"}</span>{" "}
                            <span className="muted">{review.reviewer} · {review.source}</span>
                            {review.feedback && <div style={{ marginTop: 4 }}>{review.feedback}</div>}
                          </div>
                        ))}
                      </div>
                    )}
                    {(snapshot.unknowns || []).length > 0 && (
                      <div style={{ marginTop: 10 }}>
                        <div className="muted" style={{ fontSize: 11, marginBottom: 4 }}>Honest unknowns</div>
                        {snapshot.unknowns.map((unknown) => <div className="muted" key={unknown} style={{ fontSize: 11.5 }}>• {unknown}</div>)}
                      </div>
                    )}
                  </div>

                  <div className="quality-card">
                    <h4>Source provenance ({evidence.provenance?.artifact_count ?? 0} discovered artifact(s))</h4>
                    {evidence.provenance ? (
                      <>
                        <div className="quality-chips" style={{ marginBottom: 6 }}>
                          {Object.entries(evidence.provenance.kinds || {}).map(([kind, count]) => <span className="pill" key={kind}>{kind}: {count}</span>)}
                          {evidence.provenance.truncated && <span className="pill warn">truncated inventory</span>}
                        </div>
                        <div className="muted" style={{ fontSize: 11.5, lineHeight: 1.5 }}>{evidence.provenance.note}</div>
                        <details style={{ marginTop: 8 }}>
                          <summary className="muted" style={{ cursor: "pointer", fontSize: 12 }}>Inspect discovered source/evidence files</summary>
                          <div className="muted mono" style={{ marginTop: 6, fontSize: 10.5 }}>roots: {(evidence.provenance.roots || []).join(", ") || "—"}</div>
                          <div style={{ maxHeight: 240, overflow: "auto", marginTop: 6 }}>
                            {(evidence.provenance.artifacts || []).slice(0, 80).map((artifact, index) => (
                              <div key={artifact.path || index} className="stage-row" style={{ alignItems: "baseline" }}>
                                <span className="pill">{artifact.kind}</span>
                                <span className="mono" style={{ fontSize: 10.5, wordBreak: "break-all" }}>{artifact.relative_path || artifact.path}</span>
                                <span className="muted" style={{ fontSize: 10.5 }}>{artifact.size_bytes} B</span>
                                {artifact.sha256 && <span className="muted mono" style={{ fontSize: 10 }}>{shortId(artifact.sha256, 10)}</span>}
                              </div>
                            ))}
                          </div>
                        </details>
                      </>
                    ) : <div className="muted" style={{ fontSize: 12 }}>No provenance inventory was recorded for this snapshot.</div>}
                  </div>
                </>
              )}
            </div>
          </div>
        )}
      </section>

      <section className="quality-section">
        <h3 className="section-title">Record a structured finding for an exact version</h3>
        <div className="quality-columns">
          <form className="quality-card" onSubmit={createFinding}>
            <div className="form-grid">
              <div className="field">
                <label>Exact version</label>
                <select value={form.version_id} onChange={(e) => { setField("version_id", e.target.value); selectVersion(e.target.value); }}>
                  <option value="">—</option>
                  {(snapshots.length ? snapshots : [{ version_id: versionId, title: versionId }]).map((item) => (
                    <option key={item.version_id} value={item.version_id}>{item.title || item.work_id} · {item.version_label || shortId(item.version_id, 10)}</option>
                  ))}
                </select>
              </div>
              <div className="field"><label>Facet</label><select value={form.facet} onChange={(e) => setField("facet", e.target.value)}>{options(config?.facets)}</select></div>
              <div className="field"><label>Kind</label><select value={form.kind} onChange={(e) => setField("kind", e.target.value)}>{options(config?.finding_kinds)}</select></div>
              <div className="field"><label>Severity</label><select value={form.severity} onChange={(e) => setField("severity", e.target.value)}>{options(config?.severities)}</select></div>
              <div className="field"><label>Decision</label><select value={form.decision} onChange={(e) => setField("decision", e.target.value)}><option value="">—</option>{options(config?.decisions)}</select></div>
              <div className="field"><label>Rating (optional 0–10)</label><input type="number" min="0" max="10" step="0.1" value={form.rating} onChange={(e) => setField("rating", e.target.value)} /></div>
              <div className="field full"><label>Short title (optional)</label><input value={form.title} onChange={(e) => setField("title", e.target.value)} placeholder="e.g. Product capture reads like a static slide" /></div>
              <div className="field full"><label>Finding statement</label><textarea value={form.statement} onChange={(e) => setField("statement", e.target.value)} placeholder="What is wrong or what must change, with observable detail…" /></div>
              <div className="field full"><label>Desired outcome (optional)</label><input value={form.desired_outcome} onChange={(e) => setField("desired_outcome", e.target.value)} placeholder="What a successful fix must achieve for the viewer" /></div>
              <div className="field"><label>Root cause class</label><select value={form.root_cause} onChange={(e) => setField("root_cause", e.target.value)}>{options(config?.root_cause_classes)}</select></div>
              <div className="field"><label>Shared entity (optional)</label><input value={form.shared_entity} onChange={(e) => setField("shared_entity", e.target.value)} placeholder="e.g. aesthetic:japanese-swiss" /></div>
              <div className="field"><label>Scope type</label><select value={form.scope_type} onChange={(e) => setField("scope_type", e.target.value)}>{["version", "timeline", "shot", "frame", "artifact", "channel"].map((value) => <option key={value} value={value}>{value}</option>)}</select></div>
              <div className="field"><label>Tags (comma separated)</label><input value={form.tags} onChange={(e) => setField("tags", e.target.value)} placeholder="capture, scale, hook" /></div>
              <div className="field"><label>Start seconds</label><input type="number" min="0" step="0.1" value={form.start_seconds} onChange={(e) => setField("start_seconds", e.target.value)} /></div>
              <div className="field"><label>End seconds</label><input type="number" min="0" step="0.1" value={form.end_seconds} onChange={(e) => setField("end_seconds", e.target.value)} /></div>
              <div className="field full"><label>Shot / artifact anchor (optional)</label><input value={form.shot} onChange={(e) => setField("shot", e.target.value)} placeholder="proof-one, 30_text/captions.srt…" /></div>
            </div>
            <div style={{ marginTop: 10, display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
              <button className="btn" type="submit" disabled={busy}>Record finding + auto-flag related work</button>
              <span className="muted" style={{ fontSize: 11.5 }}>Blocker/high findings automatically flag related productions in review sharing anchor style features.</span>
            </div>
          </form>
          <div className="quality-card">
            <div style={{ display: "flex", gap: 8, flexWrap: "wrap", alignItems: "end", marginBottom: 8 }}>
              <div className="field"><label>Facet</label><select value={findingFilter.facet} onChange={(e) => setFindingFilter((f) => ({ ...f, facet: e.target.value }))}><option value="">All</option>{options(config?.facets)}</select></div>
              <div className="field"><label>Status</label><select value={findingFilter.status} onChange={(e) => setFindingFilter((f) => ({ ...f, status: e.target.value }))}><option value="">All</option>{options(config?.statuses)}</select></div>
              <div className="field"><label>Severity</label><select value={findingFilter.severity} onChange={(e) => setFindingFilter((f) => ({ ...f, severity: e.target.value }))}><option value="">All</option>{options(config?.severities)}</select></div>
            </div>
            <div className="quality-list quality-findings-list">
              {filteredFindings.length === 0 && <div className="muted" style={{ fontSize: 12 }}>No structured findings match.</div>}
              {filteredFindings.map((finding) => (
                <button key={finding.id} type="button" className={`quality-list-item ${finding.id === selectedFindingId ? "active" : ""}`} onClick={() => openFinding(finding.id)}>
                  <span className="quality-list-title">{finding.title}</span>
                  <span className="quality-chips">
                    <span className="pill">{finding.facet}</span>
                    <span className={`pill ${finding.severity === "blocker" ? "bad" : finding.severity === "high" ? "warn" : ""}`}>{finding.severity}</span>
                    <span className={`pill ${["fixed", "verified", "accepted"].includes(finding.status) ? "good" : ""}`}>{finding.status}</span>
                  </span>
                  <span className="muted" style={{ fontSize: 11 }}>{shortId(finding.version_id, 18)} · {shortId(finding.id, 10)}</span>
                </button>
              ))}
            </div>
          </div>
        </div>
      </section>

      {selectedFindingId && (findingDetail || propagation) && (
        <section className="quality-section">
          <h3 className="section-title">Finding detail and propagation — {shortId(selectedFindingId)}</h3>
          <div className="quality-columns">
            <div className="quality-card">
              {findingDetail ? (
                <>
                  <h4 style={{ marginTop: 0 }}>{findingDetail.title}</h4>
                  <div className="quality-chips" style={{ marginBottom: 8 }}>
                    <span className="pill">{findingDetail.facet}</span>
                    <span className="pill">{findingDetail.kind}</span>
                    <span className={`pill ${findingDetail.severity === "blocker" ? "bad" : findingDetail.severity === "high" ? "warn" : ""}`}>{findingDetail.severity}</span>
                    <span className="pill">{findingDetail.status}</span>
                    {findingDetail.decision && <span className="pill">decision:{findingDetail.decision}</span>}
                    {findingDetail.rating !== null && findingDetail.rating !== undefined && <span className="pill rating">{findingDetail.rating}/10</span>}
                  </div>
                  <p style={{ fontSize: 12.5, lineHeight: 1.55 }}>{findingDetail.statement}</p>
                  {findingDetail.desired_outcome && <p className="muted" style={{ fontSize: 12.5 }}><strong>Desired outcome:</strong> {findingDetail.desired_outcome}</p>}
                  <dl className="kv">
                    <dt>Exact version</dt><dd>{findingDetail.version_id} · {findingDetail.version_label || ""}</dd>
                    <dt>Scope</dt><dd className="mono">{JSON.stringify(findingDetail.scope || {})}</dd>
                    <dt>Root cause</dt><dd className="mono">{JSON.stringify(findingDetail.root_cause || {})}</dd>
                    <dt>Tags</dt><dd>{(findingDetail.tags || []).join(", ") || "—"}</dd>
                    <dt>Linked versions</dt><dd className="mono">{(findingDetail.linked_versions || []).join(", ") || "—"}</dd>
                    <dt>Snapshot</dt><dd className="mono">{findingDetail.snapshot_id}</dd>
                  </dl>
                  <div className="location-actions">
                    <button className="btn small secondary" disabled={busy} onClick={() => updateFinding(findingDetail.id, { status: "investigating" })}>Investigating</button>
                    <button className="btn small" disabled={busy} onClick={() => updateFinding(findingDetail.id, { status: "fixed", resolution_note: "Marked fixed pending verification." })}>Mark fixed</button>
                    <button className="btn small secondary" disabled={busy} onClick={() => updateFinding(findingDetail.id, { status: "verified", resolution_note: "Verified on a new exact version." })}>Verified</button>
                    <button className="btn small secondary" disabled={busy} onClick={() => updateFinding(findingDetail.id, { status: "wontfix" })}>Won't fix</button>
                  </div>
                  {Array.isArray(findingDetail.flags) && findingDetail.flags.length > 0 && (
                    <div style={{ marginTop: 12 }}>
                      <div className="muted" style={{ fontSize: 11, marginBottom: 4 }}>Flags created from this finding</div>
                      {findingDetail.flags.map((flag) => (
                        <div key={flag.id} className="flag-item">
                          <span className="pill">{flag.target_kind}:{flag.target_id}</span>
                          <span className={`pill ${["resolved", "dismissed"].includes(flag.status) ? "good" : "warn"}`}>{flag.status}</span>
                          <span className="muted" style={{ fontSize: 11.5 }}>{flag.target_title} · score {flag.score}</span>
                        </div>
                      ))}
                    </div>
                  )}
                </>
              ) : <div className="muted">Loading finding…</div>}
            </div>
            <div className="quality-card">
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
                <h4 style={{ margin: 0 }}>Propagation candidates ({propagation?.count ?? 0})</h4>
                <div className="location-actions" style={{ margin: 0 }}>
                  <button className="btn small secondary" disabled={busy} onClick={() => propagate(selectedFindingId)}>Flag eligible related</button>
                  <button className="btn small secondary" disabled={busy} onClick={() => refreshPropagation(selectedFindingId)}>Refresh</button>
                </div>
              </div>
              <p className="muted" style={{ fontSize: 11.5, lineHeight: 1.5, marginTop: 6 }}>{propagation?.note || "Candidates are derived from shared production features."}</p>
              {(propagation?.candidates || []).length === 0 && <div className="muted" style={{ fontSize: 12 }}>No related production or review/draft version shares an anchor production feature.</div>}
              {(propagation?.candidates || []).map((candidate) => (
                <div className="flag-item" key={`${candidate.target_kind}:${candidate.target_id}`}>
                  <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center" }}>
                    <span className="pill">{candidate.target_kind}:{candidate.target_id}</span>
                    <span className={`pill ${candidate.eligible ? "good" : ""}`}>{candidate.eligible ? "eligible" : "not under review"}</span>
                    <span className="pill">score {candidate.score}</span>
                    {candidate.existing_flags > 0 && <span className="pill warn">{candidate.existing_flags} existing flag(s)</span>}
                    <strong style={{ fontSize: 12.5 }}>{candidate.title}</strong>
                  </div>
                  <div className="muted" style={{ marginTop: 5, fontSize: 11.5 }}>{candidate.why}</div>
                  <div className="location-actions">
                    <button className="btn small" disabled={busy} onClick={() => propagate(selectedFindingId, { kind: candidate.target_kind, id: candidate.target_id })}>Flag {candidate.target_kind}</button>
                  </div>
                </div>
              ))}
            </div>
          </div>
        </section>
      )}

      <section className="quality-section">
        <h3 className="section-title">Related-work investigation flags ({flags.length})</h3>
        <p className="muted" style={{ fontSize: 12, lineHeight: 1.5, marginTop: 0 }}>
          Blocker/high findings auto-flag related productions in review sharing anchor production features. An unresolved flag blocks that production's review stage gate until resolved or dismissed.
        </p>
        {flags.length === 0 && <div className="muted" style={{ fontSize: 12.5 }}>No propagation flags yet.</div>}
        <div className="quality-flags-grid">
          {flags.map((flag) => (
            <div className="quality-card flag-item" key={flag.id}>
              <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center" }}>
                <span className="pill">{flag.target_kind}:{flag.target_id}</span>
                <span className={`pill ${["resolved", "dismissed"].includes(flag.status) ? "good" : flag.status === "open" ? "warn" : ""}`}>{flag.status}</span>
                <span className="pill">{flag.facet} · {flag.severity}</span>
                <span className="pill">score {flag.score}</span>
              </div>
              <div style={{ marginTop: 6, fontWeight: 600, fontSize: 12.5 }}>{flag.target_title}</div>
              <div className="muted" style={{ marginTop: 4, fontSize: 11.5, lineHeight: 1.45 }}>{flag.why}</div>
              {flag.finding_title && <div style={{ marginTop: 6, fontSize: 12 }}>From: <button type="button" className="link-button" onClick={() => openFinding(flag.finding_id)}>{flag.finding_title}</button></div>}
              {flag.notice && <div className="muted" style={{ marginTop: 4, fontSize: 11.5 }}>{flag.notice}</div>}
              {flag.note && <div style={{ marginTop: 4, fontSize: 11.5 }}><strong>Note:</strong> {flag.note}</div>}
              <div className="location-actions">
                <button className="btn small secondary" disabled={busy} onClick={() => updateFlag(flag.id, { status: "acknowledged" })}>Acknowledge</button>
                <button className="btn small secondary" disabled={busy} onClick={() => updateFlag(flag.id, { status: "investigating" })}>Investigating</button>
                <button className="btn small" disabled={busy} onClick={() => updateFlag(flag.id, { status: "resolved", note: "Fixed and verified on a new exact version." })}>Resolve</button>
                <button className="btn small secondary" disabled={busy} onClick={() => updateFlag(flag.id, { status: "dismissed", note: "Not applicable to this target." })}>Dismiss</button>
              </div>
            </div>
          ))}
        </div>
      </section>

      <section className="quality-section">
        <h3 className="section-title">Trust summary by production dimension</h3>
        <p className="muted" style={{ fontSize: 12, lineHeight: 1.5, marginTop: 0 }}>{trust?.note}</p>
        {trust && (
          <>
            <div className="quality-chips" style={{ marginBottom: 12 }}>
              {(trust.states || []).map((state) => <span className="pill" key={state.id} title={state.meaning}>{state.label}: {state.meaning}</span>)}
            </div>
            {Object.entries(trustDimensions).map(([dimension, data]) => (
              <details key={dimension} className="trust-dim" open={["formats", "postures"].includes(dimension)}>
                <summary>{dimension.replace(/_/g, " ")} ({data.count})</summary>
                {data.items.length === 0 ? <div className="muted" style={{ fontSize: 12 }}>No snapshots recorded yet.</div> : (
                  <table className="trust-table">
                    <thead><tr><th>Id</th><th>State</th><th>Versions</th><th>Audit pass</th><th>Rated</th><th>Approved</th><th>Open</th><th>Blockers</th></tr></thead>
                    <tbody>
                      {data.items.map((row) => (
                        <tr key={row.id}>
                          <td className="mono">{row.id}</td>
                          <td><span className={`pill ${row.trust_state === "verified" ? "good" : row.trust_state === "experimental" ? "warn" : ""}`}>{row.trust_state}</span></td>
                          <td>{row.versions}</td><td>{row.audit_passed}</td><td>{row.rated}</td><td>{row.approved}</td><td>{row.open_findings}</td><td>{row.open_blockers}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}
              </details>
            ))}
          </>
        )}
      </section>
    </div>
  );
}

function ReviewRoomPanel({ reloadSignal }) {
  const [config, setConfig] = useState(null);
  const [queue, setQueue] = useState(null);
  const [status, setStatus] = useState("");
  const [query, setQuery] = useState("");
  const [activeWorkId, setActiveWorkId] = useState("");
  const [work, setWork] = useState(null);
  const [snapshot, setSnapshot] = useState(null);
  const [findings, setFindings] = useState([]);
  const [loadingDetail, setLoadingDetail] = useState(false);
  const [refreshKey, setRefreshKey] = useState(0);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [reviewForm, setReviewForm] = useState({ rating: "", decision: "", feedback: "" });
  const [findingForm, setFindingForm] = useState({
    facet: "visuals", kind: "defect", severity: "high", decision: "revise",
    statement: "", desired_outcome: "", rating: "", root_cause: "style-data",
    shared_entity: "", start_seconds: "", end_seconds: "", shot: "", tags: "",
  });
  const [findingResult, setFindingResult] = useState(null);

  useEffect(() => {
    api("/api/v1/quality/config").then(setConfig).catch(() => {});
  }, []);

  const loadQueue = useCallback(async () => {
    setError("");
    try {
      const params = new URLSearchParams();
      if (status) params.set("status", status);
      if (query.trim()) params.set("q", query.trim());
      const data = await api(`/api/v1/review/queue${params.toString() ? `?${params.toString()}` : ""}`);
      setQueue(data);
      setActiveWorkId((previous) => (
        previous && (data.items || []).some((item) => item.work_id === previous)
          ? previous
          : (data.items?.[0]?.work_id || "")
      ));
    } catch (err) {
      setError(err.message);
    }
  }, [status, query]);

  useEffect(() => {
    const timer = setTimeout(loadQueue, query ? 180 : 0);
    return () => clearTimeout(timer);
  }, [loadQueue, query, reloadSignal]);

  const activeItem = useMemo(
    () => (queue?.items || []).find((item) => item.work_id === activeWorkId) || null,
    [queue, activeWorkId],
  );

  useEffect(() => {
    if (!activeItem) {
      setWork(null);
      setSnapshot(null);
      setFindings([]);
      return;
    }
    let cancelled = false;
    setLoadingDetail(true);
    setFindingResult(null);
    Promise.all([
      api(`/api/v1/works/${encodeURIComponent(activeItem.work_id)}`),
      api(`/api/v1/quality/snapshots/${encodeURIComponent(activeItem.version_id)}`).catch(() => null),
      api(`/api/v1/quality/findings?version_id=${encodeURIComponent(activeItem.version_id)}`).catch(() => ({ findings: [] })),
    ]).then(([workData, snapshotData, findingData]) => {
      if (cancelled) return;
      setWork(workData);
      setSnapshot(snapshotData);
      setFindings(findingData.findings || []);
    }).catch((err) => {
      if (!cancelled) setError(err.message);
    }).finally(() => {
      if (!cancelled) setLoadingDetail(false);
    });
    return () => { cancelled = true; };
  }, [activeItem?.work_id, activeItem?.version_id, refreshKey]);

  useEffect(() => {
    setReviewForm({ rating: "", decision: "", feedback: "" });
    setFindingResult(null);
  }, [activeWorkId]);

  const reloadAll = useCallback(async () => {
    await loadQueue();
    setRefreshKey((value) => value + 1);
  }, [loadQueue]);

  const activeVersion = (work?.versions || []).find((version) => version.id === activeItem?.version_id) || null;

  async function submitReview(advance) {
    if (!activeItem) return;
    setError(""); setNotice("");
    if (reviewForm.rating === "" || Number.isNaN(Number(reviewForm.rating))) {
      setError("Enter a numeric rating before saving the review.");
      return;
    }
    setBusy(true);
    try {
      await api(`/api/v1/versions/${encodeURIComponent(activeItem.version_id)}/reviews`, {
        method: "POST",
        body: JSON.stringify({
          reviewer: "operator", rating: Number(reviewForm.rating), scale: 10,
          decision: reviewForm.decision, feedback: reviewForm.feedback,
        }),
      });
      setReviewForm({ rating: "", decision: "", feedback: "" });
      const nextUnrated = (queue?.items || []).find((item) => item.work_id !== activeWorkId && item.review_state === "unrated");
      setNotice("Exact-version review recorded.");
      await reloadAll();
      if (advance && nextUnrated) setActiveWorkId(nextUnrated.work_id);
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }

  async function submitFinding(event) {
    event.preventDefault();
    if (!activeItem) return;
    setError(""); setNotice("");
    if (findingForm.statement.trim().length < 3) {
      setError("Describe the finding in a few words.");
      return;
    }
    setBusy(true);
    try {
      const payload = {
        version_id: activeItem.version_id,
        facet: findingForm.facet,
        kind: findingForm.kind,
        severity: findingForm.severity,
        statement: findingForm.statement.trim(),
      };
      if (findingForm.desired_outcome.trim()) payload.desired_outcome = findingForm.desired_outcome.trim();
      if (findingForm.decision) payload.decision = findingForm.decision;
      if (findingForm.rating !== "") payload.rating = Number(findingForm.rating);
      if (findingForm.root_cause || findingForm.shared_entity.trim()) {
        payload.root_cause = { class: findingForm.root_cause || "unknown" };
        if (findingForm.shared_entity.trim()) payload.root_cause.shared_entity = findingForm.shared_entity.trim();
      }
      if (findingForm.tags.trim()) payload.tags = findingForm.tags.split(",").map((tag) => tag.trim()).filter(Boolean);
      const scope = {};
      if (findingForm.start_seconds !== "") scope.start_seconds = Number(findingForm.start_seconds);
      if (findingForm.end_seconds !== "") scope.end_seconds = Number(findingForm.end_seconds);
      if (findingForm.shot.trim()) scope.shot = findingForm.shot.trim();
      if (Object.keys(scope).length) {
        scope.type = "timeline";
        payload.scope = scope;
      }
      const result = await api("/api/v1/quality/findings", { method: "POST", body: JSON.stringify(payload) });
      setFindingResult(result);
      setFindingForm((previous) => ({
        ...previous, statement: "", desired_outcome: "", rating: "", shared_entity: "", tags: "",
        start_seconds: "", end_seconds: "", shot: "",
      }));
      setNotice(`Finding recorded${result.auto_flags ? ` · auto-flagged ${result.auto_flags} related target(s)` : ""}.`);
      await reloadAll();
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
  }

  async function syncSnapshots() {
    setBusy(true); setError(""); setNotice("");
    try {
      const result = await api("/api/v1/quality/sync", { method: "POST", body: JSON.stringify({ scope: "project" }) });
      setNotice(`Rebuilt ${result.count} project snapshot(s); ${result.changed} changed.`);
      await reloadAll();
    } catch (err) { setError(err.message); }
    finally { setBusy(false); }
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
    ["needs_revision", "Needs revision", counts.needs_revision ?? 0],
    ["needs_investigation", "Needs investigation", counts.needs_investigation ?? 0],
    ["rated", "Rated", (counts.rated ?? 0) + (counts.publish_ready ?? 0)],
  ];
  const stateClass = (value) => value === "needs_investigation" ? "bad" : value === "needs_revision" ? "warn" : value === "publish_ready" ? "good" : "";
  const recipe = snapshot?.recipe || {};
  const guidance = recipe.guidance || {};
  const setVsSeeded = recipe.set_vs_seeded || {};
  const evidence = snapshot?.evidence || {};
  const audit = evidence.audit || {};
  const production = snapshot?.production || {};
  const detailVersion = snapshot?.version || {};
  const openFindings = findings.filter((finding) => !["fixed", "verified", "accepted", "wontfix", "duplicate"].includes(finding.status));
  const facets = config?.facets || [{ id: "visuals", label: "Visuals" }];
  const kinds = config?.finding_kinds || [{ id: "defect", label: "Defect" }];
  const severities = config?.severities || [{ id: "high", label: "High" }];
  const decisions = config?.decisions || [{ id: "revise", label: "Revise" }];
  const rootCauses = config?.root_cause_classes || [];
  const thumbUrl = activeItem?.thumbnail_location_id ? `/api/v1/locations/${activeItem.thumbnail_location_id}/content` : "";
  const portrait = (activeItem?.height || activeVersion?.height || 0) > (activeItem?.width || activeVersion?.width || 0);
  const sharedEntities = (snapshot?.features?.shared_entities || []).filter((entity) => entity.includes(":"));

  return (
    <div className="review-room">
      <section className="quality-summary">
        <div>
          <h3 className="section-title" style={{ marginBottom: 4 }}>Review room</h3>
          <p>
            Watch the exact version, read its supply-chain dossier (posture, skills, what was set vs seeded, stage evidence and provenance),
            then leave an exact-version review and facet findings. High/blocker findings auto-flag related work so the same feedback is not repeated.
          </p>
        </div>
        <div className="quality-stats">
          <div className="stat"><div className="n">{queue?.count ?? "—"}</div><div className="l">showings</div></div>
          <div className="stat"><div className="n">{counts.unrated ?? 0}</div><div className="l">unrated</div></div>
          <div className="stat"><div className="n">{counts.needs_revision ?? 0}</div><div className="l">needs revision</div></div>
          <div className="stat"><div className="n">{counts.needs_investigation ?? 0}</div><div className="l">flagged</div></div>
          <button className="btn small secondary" disabled={busy} onClick={syncSnapshots}>Rebuild snapshots</button>
        </div>
      </section>

      {error && <div className="error-banner">{error}</div>}
      {notice && <div className="notice-banner">{notice}</div>}

      <div className="controls">
        <div className="field" style={{ flex: 1 }}>
          <label>Search title, id, category or lane</label>
          <input type="search" value={query} onChange={(e) => setQuery(e.target.value)} placeholder="e.g. launch, chicken, storefront, ad…" />
        </div>
        <div className="field">
          <label>Queue filter</label>
          <div className="quality-chips">
            {filters.map(([value, label, count]) => (
              <button key={value || "all"} type="button" className={`btn small ${status === value ? "" : "secondary"}`} onClick={() => setStatus(value)}>
                {label} ({count})
              </button>
            ))}
          </div>
        </div>
      </div>

      {!queue ? <div className="empty">Loading review room…</div> : queue.items.length === 0 ? (
        <div className="empty"><strong>No works in this queue filter.</strong></div>
      ) : (
        <div className="review-room-grid">
          <aside className="review-queue-list">
            {queue.items.map((item) => (
              <button
                type="button"
                key={item.work_id}
                className={`review-queue-row ${item.work_id === activeWorkId ? "active" : ""}`}
                onClick={() => setActiveWorkId(item.work_id)}
              >
                <div className="review-queue-thumb">
                  {item.thumbnail_location_id
                    ? <img loading="lazy" src={`/api/v1/locations/${item.thumbnail_location_id}/content`} alt="" />
                    : <span>{formatDuration(item.duration_seconds)}</span>}
                </div>
                <div className="review-queue-text">
                  <div className="review-queue-title">{item.work_title}</div>
                  <div className="quality-chips">
                    <span className={`pill ${stateClass(item.review_state)}`}>{item.review_state.replace(/_/g, " ")}</span>
                    {item.latest_rating !== null && item.latest_rating !== undefined && <span className="pill rating">{item.latest_rating}/10</span>}
                    {item.open_flag_count > 0 && <span className="pill bad">{item.open_flag_count} flag</span>}
                    {item.open_finding_count > 0 && <span className="pill warn">{item.open_finding_count} finding</span>}
                  </div>
                  <div className="muted mono review-queue-meta">{item.format_key || item.category || "unclassified"} · {formatDuration(item.duration_seconds)} · {shortId(item.version_id, 18)}</div>
                </div>
              </button>
            ))}
          </aside>

          <main className="review-cockpit">
            {!activeItem ? <div className="empty">Select a work to review.</div> : (
              <>
                <div className="review-hero">
                  <div className={`review-player-wrap ${portrait ? "portrait" : ""}`}>
                    <video key={activeItem.version_id} controls playsInline preload="metadata" src={activeItem.content_url} poster={thumbUrl || undefined} />
                  </div>
                  <div className="review-hero-info">
                    <div className="quality-chips" style={{ marginBottom: 6 }}>
                      <span className={`pill ${stateClass(activeItem.review_state)}`}>{activeItem.review_state.replace(/_/g, " ")}</span>
                      {activeItem.latest_rating !== null && activeItem.latest_rating !== undefined && <span className="pill rating">{activeItem.latest_rating}/10</span>}
                      {activeItem.latest_decision && <span className="pill">{activeItem.latest_decision}</span>}
                      {activeItem.open_flag_count > 0 && <span className="pill bad">{activeItem.open_flag_count} related flag(s)</span>}
                      {activeItem.open_finding_count > 0 && <span className="pill warn">{activeItem.open_finding_count} open finding(s)</span>}
                    </div>
                    <h2>{activeItem.work_title}</h2>
                    {activeItem.work_summary && <p className="muted">{activeItem.work_summary}</p>}
                    <dl className="kv review-meta">
                      <dt>Exact version</dt><dd className="mono">{activeItem.version_id}</dd>
                      <dt>Format / channel</dt><dd>{activeItem.format_key || "—"} · {activeItem.category || "—"} / {activeItem.lane || "—"}</dd>
                      <dt>Picture</dt><dd>{activeItem.width}×{activeItem.height} · {activeItem.fps ? `${activeItem.fps} fps` : "—"} · {formatDuration(activeItem.duration_seconds)} · {activeItem.has_audio ? "audio" : "silent"}</dd>
                      <dt>SHA-256</dt><dd className="mono review-hash">{activeItem.sha256 || "—"}</dd>
                      <dt>Playback</dt><dd><a href={activeItem.content_url} target="_blank" rel="noreferrer">Open exact file</a> · <a href={`${activeItem.content_url}?download=1`}>Download</a></dd>
                    </dl>
                  </div>
                </div>

                <div className="review-action-grid">
                  <section className="quality-card review-card">
                    <h4>Exact-version review</h4>
                    <div className="review-rating-row">
                      {[5, 6, 7, 8, 9, 10].map((value) => (
                        <button
                          type="button"
                          key={value}
                          className={`btn small ${Number(reviewForm.rating) === value ? "" : "secondary"}`}
                          onClick={() => setReviewForm((current) => ({ ...current, rating: String(value) }))}
                        >{value}</button>
                      ))}
                      <input type="number" min="0" max="10" step="0.1" style={{ width: 82 }} value={reviewForm.rating} onChange={(e) => setReviewForm((current) => ({ ...current, rating: e.target.value }))} placeholder="0–10" />
                    </div>
                    <div className="form-grid" style={{ marginTop: 8 }}>
                      <div className="field">
                        <label>Decision</label>
                        <select value={reviewForm.decision} onChange={(e) => setReviewForm((current) => ({ ...current, decision: e.target.value }))}>
                          <option value="">—</option>
                          <option value="publish_as_is">publish_as_is</option>
                          <option value="publishable">publishable</option>
                          <option value="revise">revise</option>
                          <option value="reject">reject</option>
                          <option value="baseline">baseline</option>
                        </select>
                      </div>
                      <div className="field" style={{ justifyContent: "end" }}>
                        <label>Record</label>
                        <div className="quality-chips">
                          <button className="btn" type="button" disabled={busy} onClick={() => submitReview(false)}>Save review</button>
                          <button className="btn secondary" type="button" disabled={busy} onClick={() => submitReview(true)}>Save &amp; next unrated</button>
                        </div>
                      </div>
                      <div className="field full">
                        <label>Feedback — what works, what blocks publish, what to change next</label>
                        <textarea value={reviewForm.feedback} onChange={(e) => setReviewForm((current) => ({ ...current, feedback: e.target.value }))} />
                      </div>
                    </div>
                    {(activeVersion?.reviews || []).length > 0 && (
                      <div className="review-history">
                        {activeVersion.reviews.map((entry) => (
                          <div className="review" key={entry.id}>
                            <span className="pill rating">{entry.rating ?? "—"}/{entry.scale || 10}</span>{" "}
                            {entry.decision && <span className="pill">{entry.decision}</span>}{" "}
                            <span className="muted">{entry.reviewer} · {entry.reviewed_at || entry.created_at}</span>
                            {entry.feedback && <div style={{ marginTop: 4 }}>{entry.feedback}</div>}
                          </div>
                        ))}
                      </div>
                    )}
                  </section>

                  <section className="quality-card review-card">
                    <h4>Facet feedback</h4>
                    <form className="form-grid" onSubmit={submitFinding}>
                      <div className="field"><label>Facet</label><select value={findingForm.facet} onChange={(e) => setFindingForm((c) => ({ ...c, facet: e.target.value }))}>{facets.map((item) => <option key={item.id} value={item.id}>{item.label || item.id}</option>)}</select></div>
                      <div className="field"><label>Kind · severity</label><div className="review-inline-fields">
                        <select value={findingForm.kind} onChange={(e) => setFindingForm((c) => ({ ...c, kind: e.target.value }))}>{kinds.map((item) => <option key={item.id} value={item.id}>{item.label || item.id}</option>)}</select>
                        <select value={findingForm.severity} onChange={(e) => setFindingForm((c) => ({ ...c, severity: e.target.value }))}>{severities.map((item) => <option key={item.id} value={item.id}>{item.label || item.id}</option>)}</select>
                      </div></div>
                      <div className="field"><label>Decision</label><select value={findingForm.decision} onChange={(e) => setFindingForm((c) => ({ ...c, decision: e.target.value }))}><option value="">—</option>{decisions.map((item) => <option key={item.id} value={item.id}>{item.label || item.id}</option>)}</select></div>
                      <div className="field"><label>Root cause</label><select value={findingForm.root_cause} onChange={(e) => setFindingForm((c) => ({ ...c, root_cause: e.target.value }))}>{rootCauses.map((item) => <option key={item.id} value={item.id}>{item.label || item.id}</option>)}</select></div>
                      <div className="field full"><label>Finding statement</label><textarea value={findingForm.statement} onChange={(e) => setFindingForm((c) => ({ ...c, statement: e.target.value }))} placeholder="What is wrong or what must change, with observable detail…" /></div>
                      <div className="field full"><label>Desired outcome</label><input value={findingForm.desired_outcome} onChange={(e) => setFindingForm((c) => ({ ...c, desired_outcome: e.target.value }))} placeholder="What a successful fix must achieve for the viewer" /></div>
                      <div className="field"><label>Start s</label><input type="number" min="0" step="0.1" value={findingForm.start_seconds} onChange={(e) => setFindingForm((c) => ({ ...c, start_seconds: e.target.value }))} /></div>
                      <div className="field"><label>End s</label><input type="number" min="0" step="0.1" value={findingForm.end_seconds} onChange={(e) => setFindingForm((c) => ({ ...c, end_seconds: e.target.value }))} /></div>
                      <div className="field full"><label>Shared entity (propagate to related work)</label>
                        <input list="review-shared-entities" value={findingForm.shared_entity} onChange={(e) => setFindingForm((c) => ({ ...c, shared_entity: e.target.value }))} placeholder="e.g. aesthetic:japanese-swiss, format:ui-launch-film" />
                        <datalist id="review-shared-entities">{sharedEntities.map((entity) => <option key={entity} value={entity} />)}</datalist>
                      </div>
                      <div className="field full"><label>Tags</label><input value={findingForm.tags} onChange={(e) => setFindingForm((c) => ({ ...c, tags: e.target.value }))} placeholder="capture, scale, hook" /></div>
                      <div className="full quality-chips" style={{ justifyContent: "space-between" }}>
                        <span className="muted" style={{ fontSize: 11 }}>High/blocker findings auto-flag related productions in review.</span>
                        <button className="btn" type="submit" disabled={busy}>Record finding</button>
                      </div>
                    </form>
                    {findingResult && (
                      <div className="review-result">
                        <strong>Finding {shortId(findingResult.finding_id, 10)} recorded.</strong>
                        {findingResult.auto_flags > 0 && <span> Auto-flagged {findingResult.auto_flags} related target(s).</span>}
                        {(findingResult.flags || []).map((flag) => (
                          <div key={flag.id} className="muted" style={{ fontSize: 11.5, marginTop: 4 }}>
                            → {flag.target_kind}:{flag.target_title || flag.target_id} · {flag.status} · score {flag.score}
                          </div>
                        ))}
                      </div>
                    )}
                  </section>
                </div>

                {(openFindings.length > 0 || (activeItem.open_flags || []).length > 0) && (
                  <section className="quality-card review-card">
                    <h4>Open feedback on this work ({openFindings.length + (activeItem.open_flags || []).length})</h4>
                    {openFindings.map((finding) => (
                      <div key={finding.id} className="review-finding-row">
                        <div className="quality-chips">
                          <span className="pill">{finding.facet}</span>
                          <span className={`pill ${finding.severity === "blocker" ? "bad" : finding.severity === "high" ? "warn" : ""}`}>{finding.severity}</span>
                          <span className="pill">{finding.status}</span>
                          <strong style={{ fontSize: 12.5 }}>{finding.title}</strong>
                        </div>
                        <div className="muted" style={{ fontSize: 12, marginTop: 4 }}>{finding.statement}</div>
                        <div className="location-actions">
                          <button className="btn small secondary" disabled={busy} onClick={() => updateFindingStatus(finding.id, { status: "investigating" })}>Investigating</button>
                          <button className="btn small secondary" disabled={busy} onClick={() => updateFindingStatus(finding.id, { status: "fixed", resolution_note: "Marked fixed pending exact-version verification." })}>Mark fixed</button>
                          <button className="btn small secondary" disabled={busy} onClick={() => updateFindingStatus(finding.id, { status: "wontfix" })}>Won't fix</button>
                        </div>
                      </div>
                    ))}
                    {(activeItem.open_flags || []).map((flag) => (
                      <div key={flag.id} className="review-finding-row">
                        <div className="quality-chips">
                          <span className="pill bad">related flag</span>
                          <span className="pill">{flag.facet} · {flag.severity}</span>
                          <span className="pill">{flag.status}</span>
                          <strong style={{ fontSize: 12.5 }}>{flag.finding_title}</strong>
                        </div>
                        <div className="muted" style={{ fontSize: 12, marginTop: 4 }}>{flag.why}</div>
                      </div>
                    ))}
                  </section>
                )}

                <section className="review-dossier">
                  <div className="section-head-row">
                    <div>
                      <h3 className="section-title" style={{ marginBottom: 2 }}>Supply chain dossier — this exact version</h3>
                      <div className="muted" style={{ fontSize: 11.5 }}>Snapshot {shortId(snapshot?.snapshot_id || activeItem.snapshot?.snapshot_id, 18)} · pinned when the version was produced; edits create new versions.</div>
                    </div>
                    <button className="btn small secondary" disabled={busy} onClick={async () => {
                      setBusy(true); setError(""); setNotice("");
                      try {
                        await api("/api/v1/quality/sync", { method: "POST", body: JSON.stringify({ version_id: activeItem.version_id }) });
                        setNotice("Refreshed the exact production snapshot for this version.");
                        await reloadAll();
                      } catch (err) { setError(err.message); } finally { setBusy(false); }
                    }}>Refresh snapshot</button>
                  </div>
                  {loadingDetail && !snapshot ? <div className="empty" style={{ marginTop: 0 }}>Loading dossier…</div> : !snapshot ? (
                    <div className="quality-card muted">No production snapshot is available for this exact version.</div>
                  ) : (
                    <>
                      <div className="dossier-chips quality-chips">
                        <span className={`pill ${guidance.posture === "open" ? "warn" : guidance.recorded ? "good" : "warn"}`}>posture {guidance.posture || "unrecorded"}</span>
                        <span className={`pill ${audit.passed ? "good" : "warn"}`}>audit {audit.passed ? "passed" : "unresolved"}</span>
                        <span className="pill">{detailVersion.role || "version"}</span>
                        {snapshot.unknowns?.length > 0 && <span className="pill warn">{snapshot.unknowns.length} honest unknown(s)</span>}
                        {production.stage && <span className="pill">stage {production.stage}</span>}
                      </div>
                      <details className="dossier-section" open>
                        <summary>Direction and configuration</summary>
                        <dl className="kv review-meta">
                          <dt>Production</dt><dd>{production.title || "—"} <span className="mono muted">{production.id || ""}</span> · {production.status || "—"} / {production.stage || "—"}</dd>
                          <dt>Objective</dt><dd>{production.objective || "—"}</dd>
                          <dt>Audience</dt><dd>{production.audience || "—"}</dd>
                          <dt>Offer</dt><dd>{production.offer || "—"}</dd>
                          <dt>Direction</dt><dd>{production.style_card?.direction_name || "—"} {production.style_card?.direction_role ? `· ${production.style_card.direction_role}` : ""}</dd>
                          <dt>Style key</dt><dd className="mono">{production.style_card?.style_key || "—"}</dd>
                          {production.style_card?.code_style && <><dt>Code-drawn style</dt><dd>{production.style_card.code_style.name || production.style_card.code_style.id} <span className="mono muted">({production.style_card.code_style.id})</span></dd></>}
                          <dt>Technologies</dt><dd>{(production.style_card?.technologies || []).join(", ") || "—"}</dd>
                          <dt>Created</dt><dd>{detailVersion.created_at || activeItem.created_at || "—"}</dd>
                        </dl>
                      </details>
                      <details className="dossier-section">
                        <summary>Guidance posture: {guidance.posture || "unrecorded"}{guidance.recorded === false ? " (historical/unrecorded)" : ""}</summary>
                        {guidance.directive && <p style={{ fontSize: 12.5, lineHeight: 1.55 }}>{guidance.directive}</p>}
                        {guidance.ambition && <p className="muted" style={{ fontSize: 12.5 }}><strong>Ambition:</strong> {guidance.ambition}</p>}
                        {(guidance.skills || []).length > 0 && (
                          <div style={{ marginTop: 8 }}>
                            <div className="muted" style={{ fontSize: 11, marginBottom: 4 }}>Recorded skills (with content digest when available)</div>
                            <div className="quality-chips">
                              {guidance.skills.map((skill) => <span className="pill" key={skill.id} title={skill.digest ? `digest ${skill.digest}` : ""}>{skill.id}{skill.source && skill.source !== "recorded" ? ` (${skill.source})` : ""}</span>)}
                            </div>
                          </div>
                        )}
                        {(guidance.inferred_skills || []).length > 0 && (
                          <div style={{ marginTop: 8 }}>
                            <div className="muted" style={{ fontSize: 11, marginBottom: 4 }}>Inferred launchpad skills (not recorded explicitly)</div>
                            <div className="quality-chips">{guidance.inferred_skills.map((skill) => <span className="pill warn" key={skill.id}>{skill.id}</span>)}</div>
                          </div>
                        )}
                        {(guidance.deviations || []).length > 0 && (
                          <div style={{ marginTop: 8 }}>
                            <div className="muted" style={{ fontSize: 11, marginBottom: 4 }}>Recorded departures and stronger alternatives</div>
                            {guidance.deviations.map((deviation, index) => (
                              <div className="muted" key={index} style={{ fontSize: 12, lineHeight: 1.5 }}>• {deviation.note}{deviation.why ? ` — ${deviation.why}` : ""}</div>
                            ))}
                          </div>
                        )}
                      </details>
                      <details className="dossier-section">
                        <summary>What was set vs seeded</summary>
                        {Object.keys(setVsSeeded).length === 0 ? <div className="muted" style={{ fontSize: 12 }}>No recorded style card; set-vs-seeded provenance unavailable.</div> : (
                          <>
                            <div className="quality-chips" style={{ marginBottom: 6 }}>
                              {Object.entries(setVsSeeded.sources || {}).map(([key, value]) => <span className={`pill ${value === "set" ? "good" : ""}`} key={key}>{key}: {value}</span>)}
                            </div>
                            <div className="muted" style={{ fontSize: 11.5, lineHeight: 1.5 }}>{setVsSeeded.note}</div>
                            <pre className="quality-pre">{JSON.stringify({ pins: setVsSeeded.pins, explicit: setVsSeeded.explicit, seeded: setVsSeeded.seeded, selected_direction: setVsSeeded.selected_direction }, null, 2)}</pre>
                          </>
                        )}
                      </details>
                      <details className="dossier-section">
                        <summary>Evidence, audit and stages ({(production.stages || []).length} stage(s))</summary>
                        <div className="muted" style={{ fontSize: 12, marginBottom: 6 }}>
                          Audit passed={String(audit.passed)} · reports {audit.report_count ?? 0} · rules {audit.rule_count ?? 0} · failed {(audit.failed_rules || []).join(", ") || "none"} · warned {(audit.warned_rules || []).join(", ") || "none"}
                        </div>
                        {(evidence.floor_reports || []).map((report, index) => (
                          <div className="muted" key={index} style={{ fontSize: 11.5, marginTop: 4 }}>
                            • <span className="mono">{report.path}</span> · {report.passed ? "pass" : "fail"} · {report.total} rules · failed {(report.failed_rules || []).join(", ") || "none"}
                          </div>
                        ))}
                        {(production.stages || []).map((stage) => (
                          <div className="stage-row" key={stage.stage}>
                            <span className={`pill ${stage.status === "passed" ? "good" : stage.status === "blocked" ? "bad" : ""}`}>{stage.status}</span>
                            <strong>{stage.stage}</strong>
                            <span className="muted">gate ok={String(stage.gate_ok)} · updated {stage.updated_at || "—"}</span>
                            <span className="muted mono" style={{ fontSize: 10.5 }}>artifact {shortId(stage.artifact_sha256, 16)} · keys {(stage.artifact_keys || []).join(", ")}</span>
                          </div>
                        ))}
                        {snapshot.unknowns?.length > 0 && (
                          <div style={{ marginTop: 8 }}>
                            <div className="muted" style={{ fontSize: 11, marginBottom: 4 }}>Honest unknowns</div>
                            {snapshot.unknowns.map((unknown) => <div className="muted" key={unknown} style={{ fontSize: 11.5 }}>• {unknown}</div>)}
                          </div>
                        )}
                      </details>
                      <details className="dossier-section">
                        <summary>Source provenance ({evidence.provenance?.artifact_count ?? 0} artifact(s))</summary>
                        {evidence.provenance ? (
                          <>
                            <div className="quality-chips" style={{ marginBottom: 6 }}>
                              {Object.entries(evidence.provenance.kinds || {}).map(([kind, count]) => <span className="pill" key={kind}>{kind}: {count}</span>)}
                              {evidence.provenance.truncated && <span className="pill warn">truncated inventory</span>}
                            </div>
                            <div className="muted" style={{ fontSize: 11.5, lineHeight: 1.5 }}>{evidence.provenance.note}</div>
                            <div className="muted mono" style={{ marginTop: 6, fontSize: 10.5 }}>roots: {(evidence.provenance.roots || []).join(", ") || "—"}</div>
                            <div style={{ maxHeight: 220, overflow: "auto", marginTop: 6 }}>
                              {(evidence.provenance.artifacts || []).slice(0, 80).map((artifact, index) => (
                                <div key={artifact.path || index} className="stage-row" style={{ alignItems: "baseline" }}>
                                  <span className="pill">{artifact.kind}</span>
                                  <span className="mono" style={{ fontSize: 10.5, wordBreak: "break-all" }}>{artifact.relative_path || artifact.path}</span>
                                  <span className="muted" style={{ fontSize: 10.5 }}>{artifact.size_bytes} B</span>
                                </div>
                              ))}
                            </div>
                          </>
                        ) : <div className="muted" style={{ fontSize: 12 }}>No provenance inventory was recorded.</div>}
                      </details>
                    </>
                  )}
                </section>
              </>
            )}
          </main>
        </div>
      )}
    </div>
  );
}

function App() {
  const initialParams = new URLSearchParams(window.location.search);
  const [tab, setTab] = useState(initialParams.get("tab") || "library");
  const [scope, setScope] = useState("project");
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
      const params = new URLSearchParams({ scope, sort, limit: "200" });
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
  }, [scope, category, lane, status, query, sort]);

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
          <h1>Video Studio</h1>
          <p>
            Canonical video library, location registry, exact-version reviews and format catalogue. Media can live in declared scenario storage,
            Asset Studio, external files or governed references; this workbench queries and manages them without copying everything into one folder.
          </p>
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
        <button className={`tab ${tab === "review" ? "active" : ""}`} onClick={() => setTab("review")}>Review room</button>
        <button className={`tab ${tab === "productions" ? "active" : ""}`} onClick={() => setTab("productions")}>Productions</button>
        <button className={`tab ${tab === "kits" ? "active" : ""}`} onClick={() => setTab("kits")}>Kits</button>
        <button className={`tab ${tab === "formats" ? "active" : ""}`} onClick={() => setTab("formats")}>Formats</button>
        <button className={`tab ${tab === "quality" ? "active" : ""}`} onClick={() => setTab("quality")}>Quality &amp; review</button>
        <button className={`tab ${tab === "collections" ? "active" : ""}`} onClick={() => setTab("collections")}>Collections</button>
      </nav>

      {tab === "library" && (
        <>
          <div className="controls">
            <div className="field">
              <label>Scope</label>
              <select value={scope} onChange={(e) => setScope(e.target.value)}>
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
                          <span className={`pill ${work.scope === "research" ? "warn" : ""}`}>{work.scope}</span>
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
      {tab === "productions" && <ProductionsPanel onChanged={() => { loadStats(); }} />}
      {tab === "kits" && <KitsPanel />}
      {tab === "formats" && <FormatsPanel />}
      {tab === "quality" && <QualityPanel />}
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
