import { studioUrl } from './interop.js';
import { versionRows, decisionSummary, primaryVersion, quickVersions, traceFor, tracePromptText } from './work-model.js';
/* Web Studio — operational design workspace UI. Reads and writes the Web Studio API. */
(function () {
  'use strict';

  /* ---------- helpers ---------- */
  const esc = (s) => String(s == null ? '' : s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  const $ = (s, root = document) => root.querySelector(s);
  const $$ = (s, root = document) => Array.from(root.querySelectorAll(s));
  const store = {
    get(k) { try { return localStorage.getItem(k); } catch (_) { return null; } },
    set(k, v) { try { localStorage.setItem(k, v); } catch (_) {} }
  };
  const clamp = (v, lo, hi) => Math.max(lo, Math.min(hi, v));

  const ICONS = {
    search: '<circle cx="11" cy="11" r="6.5"/><path d="m16 16 4.5 4.5"/>',
    plus: '<path d="M12 5v14M5 12h14"/>',
    close: '<path d="M6 6l12 12M18 6 6 18"/>',
    chevronRight: '<path d="m9 5 7 7-7 7"/>',
    chevronDown: '<path d="m6 9 6 6 6-6"/>',
    arrowLeft: '<path d="M19 12H5m6-6-6 6 6 6"/>',
    arrowRight: '<path d="M5 12h14m-6-6 6 6-6 6"/>',
    external: '<path d="M14 5h5v5M19 5l-8 8M11 5H5v14h14v-6"/>',
    refresh: '<path d="M20 11a8 8 0 0 0-14.3-4.7L4 8M4 4v4h4M4 13a8 8 0 0 0 14.3 4.7L20 16M20 20v-4h-4"/>',
    monitor: '<rect x="3" y="4.5" width="18" height="12" rx="2"/><path d="M8 20h8M12 16.5V20"/>',
    compare: '<path d="M4 5h6v14H4zM14 5h6v14h-6z"/><path d="M7 9v6M17 9v6"/>',
    capture: '<path d="M4 8h3l1.5-2h7L17 8h3v11H4z"/><circle cx="12" cy="13" r="3"/>',
    check: '<path d="m5 12.5 4.2 4.2L19 7"/>',
    checkCircle: '<circle cx="12" cy="12" r="8.5"/><path d="m8.5 12.2 2.4 2.4 4.6-4.8"/>',
    alert: '<path d="M12 4 2.8 19h18.4L12 4ZM12 10v4M12 16.5h.01"/>',
    xCircle: '<circle cx="12" cy="12" r="8.5"/><path d="m9 9 6 6M15 9l-6 6"/>',
    rotate: '<path d="M4 12a8 8 0 1 0 2.4-5.7L4 8.7M4 4v4.7h4.7"/>',
    folder: '<path d="M3.5 6.5h6l2 2h9v10h-17z"/>',
    layout: '<rect x="3.5" y="4.5" width="17" height="15" rx="2"/><path d="M3.5 9.5h17M9.5 9.5v10"/>',
    library: '<rect x="3.5" y="3.5" width="7" height="7" rx="1.5"/><rect x="13.5" y="3.5" width="7" height="7" rx="1.5"/><rect x="3.5" y="13.5" width="7" height="7" rx="1.5"/><rect x="13.5" y="13.5" width="7" height="7" rx="1.5"/>',
    queue: '<rect x="4" y="4" width="16" height="16" rx="2.5"/><path d="m8 12.2 2.6 2.6L16.2 9"/>',
    quality: '<path d="M4 19V5M4 19h16"/><path d="m7.5 15 3.2-3.8 2.8 1.9 4.5-5.6"/>',
    sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2.5v2M12 19.5v2M4.2 4.2l1.4 1.4M18.4 18.4l1.4 1.4M2.5 12h2M19.5 12h2M4.2 19.8l1.4-1.4M18.4 5.6l1.4-1.4"/>',
    moon: '<path d="M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5Z"/>',
    system: '<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>',
    copy: '<rect x="9" y="9" width="10" height="10" rx="1.5"/><path d="M5 15V5h10"/>',
    sliders: '<path d="M4 7h10M18 7h2M4 17h2M10 17h10M14 4v6M10 14v6"/>',
    code: '<path d="m8.5 8-4 4 4 4M15.5 8l4 4-4 4M13 5l-2 14"/>',
    menu: '<path d="M4 7h16M4 12h16M4 17h16"/>',
    swap: '<path d="M7 4 3.5 7.5 7 11M3.5 7.5h13M17 13l3.5 3.5L17 20M20.5 16.5h-13"/>',
    file: '<path d="M6 3.5h7l5 5v12H6z"/><path d="M13 3.5v5h5"/>',
    spark: '<path d="M12 3.5 13.6 9l5.4 1.6-5.4 1.6L12 17.5l-1.6-5.3L5 10.6 10.4 9Z"/>',
    paperclip: '<path d="M20 11.5 11.6 19.9a5 5 0 0 1-7.1-7.1l8.8-8.8a3.4 3.4 0 0 1 4.8 4.8l-8.6 8.6a1.8 1.8 0 0 1-2.5-2.5l7.9-7.9"/>',
    link: '<path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"/>',
    image: '<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="8.5" cy="9.5" r="1.5"/><path d="m21 15-5-5L5 20"/>',
    cursor: '<path d="m6 4 12 8-6 1.6L9.5 20z"/>',
    pin: '<path d="M12 21s6-5.2 6-10a6 6 0 1 0-12 0c0 4.8 6 10 6 10Z"/><circle cx="12" cy="11" r="2"/>',
    pen: '<path d="m4 20 4.2-1 10.4-10.4a2 2 0 0 0-2.8-2.8L5.4 16.2 4 20Z"/>',
    box: '<rect x="4.5" y="5.5" width="15" height="13" rx="2"/>',
    arrowAnnotate: '<path d="M5 19 19 5m-7 0h7v7"/>',
    arrowUp: '<path d="M12 19V5m-6 6 6-6 6 6"/>',
    trash: '<path d="M4 7h16M9 7V5h6v2M6 7l1 13h10l1-13M10 11v6M14 11v6"/>',
    archive: '<rect x="3.5" y="4.5" width="17" height="4" rx="1"/><path d="M5 8.5V19h14V8.5M9.5 12.5h5"/>'
  };
  const icon = (name, cls = '') => `<svg${cls ? ` class="${cls}"` : ''} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[name] || ICONS.layout}</svg>`;

  const riveSignal = (active = false) => `
    <span class="rive-wrap" aria-hidden="true" data-playing="false">
      <canvas class="rive-canvas" data-rive="signal" data-active="${active ? 'true' : 'false'}"></canvas>
      <img class="rive-fallback" src="rive/signal-poster.webp" alt="" />
    </span>`;

  const proofLens = () => `
    <div class="lens-video" aria-hidden="true">
      <video muted loop playsinline autoplay poster="img/proof-lens-poster.png" preload="metadata">
        <source src="img/proof-lens.webm" type="video/webm" />
        <source src="img/proof-lens.mp4" type="video/mp4" />
      </video>
    </div>`;

  /* ---------- server-backed data (loaded from /api/v1/overview) ---------- */
  let works = {};
  let projects = {};
  let projectOrder = [];
  let workOrder = [];
  let decisions = {};
  let decisionOrder = [];
  let decisionTemplates = [];
  let reviewsList = [];
  let serverInfo = {};

  function projectOf(w) { return projects[w.projectId] || projects[projectOrder[0]] || { id: 'general', name: 'General', description: '' }; }
  function isImageVersion(v) { return Boolean(v && v.media === 'image'); }
  function workFormat(w) { return w && w.formatKey ? w.formatKey : 'html'; }
  function workScope(w) { return w && w.scopeLabel ? w.scopeLabel : (w ? w.kind : 'Page'); }
  function filterKind(w) {
    if ((w.scopeKey || '').startsWith('component')) return 'component';
    return workFormat(w) === 'image' ? 'image' : 'html';
  }
  function decisionTemplate(id) {
    return decisionTemplates.find(t => t.id === id) || decisionTemplates[0] || { id: id || 'ux-redesign', label: 'UX redesign', source: 'experience-engineering', hint: '' };
  }
  function versionHref(d) {
    const w = works[d.workId];
    if (!w) return '#/works';
    const labels = w.versions.map(v => v.label);
    const label = labels.includes(d.versionLabel) ? d.versionLabel : labels[0];
    return `#/work/${w.id}/${label}`;
  }

  /* ---------- API client ---------- */
  const api = {
    async request(path, opts = {}) {
      const res = await fetch(studioUrl(path), {
        headers: opts.body && !(opts.body instanceof FormData) ? { 'Content-Type': 'application/json' } : {},
        ...opts,
        body: opts.body && !(opts.body instanceof FormData) ? JSON.stringify(opts.body) : opts.body
      });
      let data = null;
      const ct = res.headers.get('content-type') || '';
      if (ct.includes('application/json')) data = await res.json().catch(() => null);
      if (!res.ok) {
        const msg = (data && data.error && data.error.message) || `HTTP ${res.status}`;
        throw new Error(msg);
      }
      return data;
    },
    get(path) { return this.request(path); },
    post(path, body) { return this.request(path, { method: 'POST', body: body || {} }); },
    put(path, body) { return this.request(path, { method: 'PUT', body: body || {} }); },
    patch(path, body) { return this.request(path, { method: 'PATCH', body: body || {} }); },
    del(path) { return this.request(path, { method: 'DELETE' }); },
    upload(path, formData) { return this.request(path, { method: 'POST', body: formData }); }
  };

  async function loadOverview() {
    const data = await api.get('/api/v1/overview');
    works = data.works || {};
    for (const work of Object.values(works)) {
      if (work.thumb) work.thumb = studioUrl(work.thumb);
      for (const version of work.versions || []) {
        if (version.preview) version.preview = studioUrl(version.preview);
        if (version.thumb) version.thumb = studioUrl(version.thumb);
      }
    }
    projects = data.projects || {};
    projectOrder = data.projectOrder || [];
    workOrder = data.workOrder || [];
    decisions = data.decisions || {};
    decisionOrder = data.decisionOrder || [];
    decisionTemplates = data.decisionTemplates || [];
    reviewsList = data.reviews || [];
    serverInfo = data.server || {};
    state.quality = data.quality || { skills: [], facets: [], fixQueue: [] };
    return data;
  }

  async function refreshData() {
    await loadOverview();
    render();
  }

  function versionIdFor(w, v) { return `${w.id}--${v.label}`; }

  /* ---------- state ---------- */
  const state = {
    route: 'works', workId: null, versionLabel: null,
    workTab: 'versions', versionTab: 'results', findingFilter: 'open', findingOpen: null, metricChart: 'lcp',
    libraryFilter: 'all', libraryQuery: '', librarySort: 'recent', libraryProject: 'all',
    previewWidth: (() => { const s = Number(store.get('web-studio.preview.width.v2')); return s > 0 ? s : null; })(),
    preset: 'fit', mobilePane: 'detail',
    theme: store.get('web-studio.theme.v2') || 'light',
    compareWorkId: null, compareA: null, compareB: null,
    capture: { running: false, workId: null, versionLabel: null, step: 0, timer: null },
    modal: null, palette: { open: false, query: '', index: 0 },
    exportText: '', collapsedProjects: {}, inputBlock: null,
    drawTool: 'select', markupColor: '#ff5757',
    feedbackDraft: { body: '', verdict: '', decisionChoice: '', ratings: {}, markups: [], attachments: [], draftShape: null, ratingOpen: false, verdictOpen: false, highlightMarkup: null },
    railWidth: (() => { const s = Number(store.get('web-studio.rail.width.v2')); return s > 0 ? s : null; })(),
    draftKey: '',
    decisionId: null,
    reviewFilter: 'all', reviewQuery: '', reviewSelectedId: null,
    quality: { skills: [], facets: [], fixQueue: [] }, loading: true, loadError: null
  };

  /* ---------- derived data ---------- */
  function getWork(id) { return works[id] || null; }
  function getVersion(w, label) {
    if (!w) return null;
    return w.versions.find(v => v.label === label) || w.versions[0] || null;
  }
  function workEntryHref(w) {
    const v = primaryVersion(w);
    return v ? `#/work/${esc(w.id)}/${esc(v.label)}` : `#/work/${esc(w.id)}`;
  }
  function sortWorks(ids) {
    const arr = [...ids];
    if (state.librarySort === 'name') arr.sort((a, b) => String(works[a].title || '').localeCompare(String(works[b].title || '')));
    else if (state.librarySort === 'status') arr.sort((a, b) => workStatus(works[a]).label.localeCompare(workStatus(works[b]).label));
    // The API orders by update time. Relative display dates cannot be sorted as strings.
    return arr;
  }
  function workStatus(w) {
    if (w && w.archived) return { key: 'archived', label: 'Archived', chip: 'chip-muted' };
    const v = primaryVersion(w);
    if (!v) return { key: 'draft', label: 'Draft', chip: 'chip-muted' };
    if (v.status === 'in_review') return { key: 'in_review', label: 'In review', chip: 'chip-info' };
    if (v.status === 'draft') return { key: 'draft', label: 'Draft', chip: 'chip-muted' };
    if (v.feedback && v.feedback.recorded && v.feedback.verdict) {
      if (v.feedback.verdict === 'Approve') return { key: 'approved', label: 'Approved', chip: 'chip-success' };
      if (v.feedback.verdict === 'Needs work') return { key: 'needs_work', label: 'Needs work', chip: 'chip-warning' };
      return { key: 'promising', label: 'Promising', chip: 'chip-info' };
    }
    return { key: 'reviewed', label: 'Reviewed', chip: 'chip-muted' };
  }
  function verdictChip(verdict) {
    const cls = verdict === 'Approve' ? 'chip-success' : verdict === 'Promising' ? 'chip-info' : 'chip-warning';
    return `<span class="chip ${cls}"><span class="dot"></span>${esc(verdict)}</span>`;
  }
  function versionStatusChip(v) {
    if (v.status === 'in_review') return '<span class="chip chip-info"><span class="dot"></span>In review</span>';
    if (v.status === 'draft') return '<span class="chip chip-muted"><span class="dot"></span>Draft</span>';
    if (v.feedback && v.feedback.recorded) return verdictChip(v.feedback.verdict);
    return '<span class="chip chip-muted"><span class="dot"></span>Reviewed</span>';
  }
  function openFindings(v) { return (v.findings || []).filter(f => f.state !== 'resolved' && f.state !== 'dismissed'); }
  function sortedVersionsAsc(w) {
    return [...w.versions].sort((a, b) => parseInt(a.label.replace(/\D/g, ''), 10) - parseInt(b.label.replace(/\D/g, ''), 10));
  }
  function decisionForVersion(w, v) {
    if (!w || !v) return null;
    for (const id of decisionOrder) {
      const d = decisions[id];
      if (d && d.workId === w.id && d.versionLabel === v.label) return d;
    }
    return null;
  }
  function reviewVersion(r) {
    const w = getWork(r.workId);
    return w ? getVersion(w, r.versionLabel) : null;
  }
  function reviewDecision(r) {
    if (r.decisionId && decisions[r.decisionId]) return decisions[r.decisionId];
    return decisionForVersion(getWork(r.workId), reviewVersion(r));
  }
  function reviewCounts() {
    let needs = 0, queued = 0, decided = 0;
    reviewsList.forEach(r => {
      if (r.state === 'needs_answer') needs += 1;
      else if (r.state === 'in_review') queued += 1;
      else decided += 1;
    });
    return { all: reviewsList.length, needs, queued, decided };
  }
  function reviewMatches(r) {
    if (state.reviewFilter === 'needs' && r.state !== 'needs_answer') return false;
    if (state.reviewFilter === 'queued' && r.state !== 'in_review') return false;
    if (state.reviewFilter === 'decided' && !(r.state === 'answered' || r.state === 'reviewed')) return false;
    if (state.reviewQuery) {
      const w = getWork(r.workId), v = reviewVersion(r), d = reviewDecision(r);
      const hay = `${w ? w.title : ''} ${r.versionLabel} ${r.target || ''} ${r.question || ''} ${v ? v.notes || '' : ''} ${d ? d.question + ' ' + d.template : ''} ${r.formatLabel || ''}`.toLowerCase();
      if (!hay.includes(state.reviewQuery.trim().toLowerCase())) return false;
    }
    return true;
  }
  function filteredReviews() {
    return reviewsList.filter(reviewMatches);
  }
  function reviewStateChip(r) {
    const d = r.decisionId ? decisions[r.decisionId] : null;
    if (r.state === 'needs_answer') return d ? decisionStatusChip(d) : '<span class="chip chip-warning"><span class="dot"></span>Awaiting answer</span>';
    if (r.state === 'answered') return '<span class="chip chip-success"><span class="dot"></span>Answered</span>';
    if (r.state === 'in_review') return '<span class="chip chip-info"><span class="dot"></span>In review</span>';
    if (r.verdict) return verdictChip(r.verdict);
    return '<span class="chip chip-muted"><span class="dot"></span>Reviewed</span>';
  }
  function reviewKindChip(r) {
    if (r.decisionId) return '<span class="chip chip-primary"><span class="dot"></span>Decision ask</span>';
    if (r.state === 'in_review') return '<span class="chip chip-muted"><span class="dot"></span>Review</span>';
    return '<span class="chip chip-muted"><span class="dot"></span>Reviewed</span>';
  }
  function reviewLine(r) {
    if (r.decisionId && r.question) return r.question;
    const v = reviewVersion(r);
    if (r.state === 'in_review' && v && v.notes) return v.notes;
    return v && v.notes ? v.notes : (r.state === 'in_review' ? 'Needs a first look and capture' : 'Reviewed');
  }
  function reviewThumbHtml(r) {
    const v = reviewVersion(r);
    if (v && v.thumb) return `<img src="${esc(v.thumb)}" alt="" loading="lazy" />`;
    if (v && isImageVersion(v) && v.preview) return `<img src="${esc(v.preview)}" alt="" loading="lazy" />`;
    return `<span class="r-thumb-empty">${icon('layout')}</span>`;
  }
  function reviewMetaText(r) {
    const v = reviewVersion(r);
    const d = reviewDecision(r);
    if (d) {
      const t = decisionTemplate(d.template);
      return `${t.label} · ${d.status === 'answered' ? 'answered ' + (d.answeredAt || '') : 'open decision ask'}`;
    }
    if (!v) return '';
    if (v.metrics) {
      const open = r.openFindings || 0;
      const js = Number(v.metrics.jsKb) || 0;
      const lcpD = v.metrics.desktop && v.metrics.desktop.lcp != null ? Number(v.metrics.desktop.lcp).toFixed(1) + 's' : '—';
      return `LCP ${lcpD} · JS ${js >= 1024 ? (js / 1024).toFixed(1) + ' MB' : Math.round(js) + ' KiB'} · ${open} finding${open === 1 ? '' : 's'}`;
    }
    if (isImageVersion(v)) return `${v.imageDims || 'image'} · still asset · ${r.openFindings || 0} findings`;
    return `No capture yet · ${r.formatLabel || (r.media === 'image' ? 'Image' : 'HTML')} · ${r.openFindings || 0} findings`;
  }
  function decisionOptionsHtml(d) {
    return (d.options || []).map(o => {
      const chosen = d.status === 'answered' && d.answer === o.key;
      const disabled = d.status === 'answered' && d.answer !== o.key;
      return `<div class="hub-option ${chosen ? 'chosen' : ''}">
        <div><b>${esc(o.label)}</b><small>${esc(o.effect)}</small></div>
        <button type="button" class="hub-choose ${chosen ? 'chosen' : ''}" data-action="answer-decision" data-decision="${esc(d.id)}" data-answer="${esc(o.key)}" ${disabled ? 'disabled' : ''}>${chosen ? 'Chosen' : 'Choose this'}</button>
      </div>`;
    }).join('');
  }
  function checksFor(v) {
    return Array.isArray(v.checks) ? v.checks : [];
  }
  function budgetsFor(v) {
    if (!v.metrics) return [];
    const m = v.metrics;
    const d = m.desktop || {};
    const js = Number(m.jsKb) || 0;
    const css = Number(d.cssKb) || 0;
    const fonts = Number(d.fontKb) || 0;
    const images = Number(d.imageKb) || 0;
    const weight = Number(m.weightKb) || 0;
    const row = (label, value, kb, cap, unit) => {
      const pct = Math.min(100, Math.round((kb / cap) * 100));
      const status = kb > cap ? 'bad' : kb > cap * 0.8 ? 'warn' : 'ok';
      return { label, value: `${Math.round(kb)} ${unit} / ${cap} ${unit}`, pct: Math.max(2, pct), status };
    };
    return [
      row('JavaScript', '', js, 250, 'KiB'),
      row('CSS', '', css, 80, 'KiB'),
      row('Fonts', '', fonts, 300, 'KiB'),
      row('Images', '', images, 2048, 'KiB'),
      { label: 'Page weight', value: `${Math.round(weight)} KiB / 3072 KiB`, pct: Math.max(2, Math.min(100, Math.round((weight / 3072) * 100))), status: weight > 3072 ? 'bad' : weight > 2458 ? 'warn' : 'ok' }
    ];
  }
  function prettyFeedback(w, v) {
    const f = v.feedback;
    const open = openFindings(v).map(x => ({ id: x.id, facet: x.facet, severity: x.severity, skill: x.skill }));
    const round = n => Math.round(Number(n) || 0);
    const markups = (f.markups || []).map(m => ({
      type: m.type, note: m.note || '', color: m.color || '#ff5757',
      ...(m.type === 'arrow' ? { from: [round(m.x1), round(m.y1)], to: [round(m.x2), round(m.y2)] } : { x: round(m.x), y: round(m.y), w: round(m.w), h: round(m.h) })
    }));
    const attachments = (f.attachments || []).map(a => a.kind === 'link'
      ? { kind: 'link', name: a.name, url: a.url }
      : { kind: a.kind || 'file', name: a.name, bytes: a.size || 0 });
    const entries = (f.entries || []).map(e => ({
      id: e.id, author: e.author, role: e.role, body: e.body || '', verdict: e.verdict || undefined,
      ratings: e.ratings || undefined, markups: e.markups || [], attachments: e.attachments || [], createdAt: e.createdAt
    }));
    return JSON.stringify({
      work: w.id, version: v.label, verdict: f.verdict, scores: f.scores,
      notes: f.notes || '(none)', markups, attachments, entries,
      open_findings: open, posture: v.trace?.agent === 'web-studio import' ? undefined : v.trace?.posture, recorded: f.recorded
    }, null, 2);
  }

  const INPUT_KIND_LABEL = { policy: 'Studio policy', brief: 'Brief', direction: 'Direction', skills: 'Skills', facts: 'Grounding', refs: 'References', kit: 'Design kit', feedback: 'Feedback', config: 'Config' };

  /* ---------- theme ---------- */
  const mqDark = window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null;
  const mqReduce = window.matchMedia ? window.matchMedia('(prefers-reduced-motion: reduce)') : null;
  function applyTheme() {
    const resolved = state.theme === 'system' ? (mqDark && mqDark.matches ? 'dark' : 'light') : state.theme;
    document.documentElement.dataset.theme = resolved;
    document.documentElement.style.colorScheme = resolved;
    const shellFrame = document.querySelector("#detailBody iframe.shell-frame");
    if (shellFrame) WebStudioShell.mount(document.querySelector("#previewFrame").dataset.preview, shellOverrideCss());
    $$('.theme-btn').forEach(b => {
      const on = b.dataset.themeValue === state.theme;
      b.classList.toggle('active', on);
      b.setAttribute('aria-pressed', String(on));
    });
  }
  function prefersReducedMotion() { return Boolean(mqReduce && mqReduce.matches); }

  /* ---------- Rive (lazy, signal only) ---------- */
  let rivePromise = null;
  function loadScript(src) {
    return new Promise((resolve, reject) => {
      const s = document.createElement('script');
      s.src = src; s.onload = resolve; s.onerror = () => reject(new Error('failed ' + src));
      document.head.appendChild(s);
    });
  }
  function ensureRive() {
    if (window.__riveReady) return Promise.resolve();
    if (prefersReducedMotion()) { document.documentElement.classList.add('rive-off'); return Promise.resolve(); }
    if (!rivePromise) {
      rivePromise = loadScript('rive/runtime.js')
        .then(() => loadScript('rive/assets.js'))
        .then(() => loadScript('rive/init.js'))
        .then(() => { if (window.mountRive) window.mountRive(document); })
        .catch(err => { console.warn('[rive] unavailable; static fallback kept', err); document.documentElement.classList.add('rive-blocked'); });
    }
    return rivePromise;
  }
  function mountRiveNow() {
    if (window.__riveReady && window.mountRive) window.mountRive(document);
    if (window.__riveRefresh) window.__riveRefresh();
  }
  function riveSetActive(canvas, active) {
    if (!canvas) return;
    canvas.dataset.active = active ? 'true' : 'false';
    if (window.__riveSetOne) window.__riveSetOne(canvas, active);
  }

  /* ---------- capture (real API run) ---------- */
  const CAPTURE_STEPS = [
    ['Resolving exact version', 'Reading the snapshot hash and entry path…'],
    ['Rendering viewports', '1440×960 · 390×844 · 320×700 in headless Chromium'],
    ['Measuring Web Vitals & payload', 'LCP, FCP, CLS, long tasks, JS/CSS/font/image bytes…'],
    ['Checking geometry, content & motion', 'Overflow, tap targets, placeholders, reduced-motion, assets…'],
    ['Saving evidence', 'Binding capture, checks and screenshots to this exact version…']
  ];
  function updateCaptureButtons() {
    const running = state.capture.running;
    $$('[data-action="run-capture"]').forEach(btn => {
      btn.disabled = running;
      const label = btn.querySelector('[data-capture-label]');
      if (label) label.textContent = running ? 'Capturing…' : 'Run capture';
    });
  }
  function updateCaptureStrip() {
    const strip = $('#capture-strip');
    if (!strip) return;
    const c = state.capture;
    const matches = c.running && c.workId === state.workId && c.versionLabel === state.versionLabel;
    const complete = c.completeAt && c.workId === state.workId && c.versionLabel === state.versionLabel && !c.running;
    if (!matches && !complete) { strip.classList.add('hidden'); return; }
    strip.classList.remove('hidden');
    const step = matches ? Math.min(c.step, CAPTURE_STEPS.length - 1) : CAPTURE_STEPS.length - 1;
    const pct = matches ? Math.round((c.step / CAPTURE_STEPS.length) * 100) : 100;
    const txt = $('.cs-text', strip), detail = $('.cs-detail', strip), pctEl = $('.cs-pct', strip), fill = $('.cs-fill', strip);
    if (txt) txt.textContent = matches ? `Capturing ${state.versionLabel}` : 'Capture complete';
    if (detail) detail.textContent = matches ? CAPTURE_STEPS[step][1] : `Metrics and checks saved to ${state.versionLabel}`;
    if (pctEl) pctEl.textContent = pct + '%';
    if (fill) fill.style.width = pct + '%';
    const canvas = $('canvas.rive-canvas', strip);
    if (canvas) {
      riveSetActive(canvas, matches);
      if (matches) mountRiveNow();
    }
  }
  async function runCapture() {
    if (state.capture.running) return;
    const w = getWork(state.workId);
    const v = getVersion(w, state.versionLabel);
    if (!w || !v) return;
    const run = state.capture;
    run.running = true; run.workId = w.id; run.versionLabel = v.label; run.step = 0; run.completeAt = null;
    updateCaptureButtons();
    updateCaptureStrip();
    ensureRive().then(() => {
      const strip = $('#capture-strip');
      if (!strip) return;
      strip.classList.remove('hidden');
      mountRiveNow();
      const canvas = $('canvas.rive-canvas', strip);
      if (canvas) riveSetActive(canvas, true);
    });
    run.timer = setInterval(() => {
      if (!state.capture.running) return;
      run.step = Math.min(run.step + 1, CAPTURE_STEPS.length - 1);
      updateCaptureStrip();
    }, 1400);
    try {
      await api.post(`/api/v1/versions/${encodeURIComponent(versionIdFor(w, v))}/capture`, {});
      clearInterval(run.timer); run.timer = null;
      run.step = CAPTURE_STEPS.length;
      run.running = false; run.completeAt = Date.now();
      await loadOverview();
      render();
      updateCaptureButtons();
      updateCaptureStrip();
      toast(`Capture saved to ${w.title} ${v.label} · exact version evidence`);
      setTimeout(() => { run.completeAt = null; updateCaptureStrip(); }, 1500);
    } catch (err) {
      clearInterval(run.timer); run.timer = null;
      run.running = false; run.step = 0;
      updateCaptureButtons();
      updateCaptureStrip();
      toast(`Capture failed · ${err.message || err}`);
    }
  }

  /* ---------- charts ---------- */

  /* ---------- shared snippets ---------- */
  function breadcrumb(items) {
    return `<nav class="breadcrumb" aria-label="Breadcrumb">${items.map((it, i) => {
      const last = i === items.length - 1;
      const el = last ? `<span class="current">${esc(it.label)}</span>` : `<a href="${it.href}">${esc(it.label)}</a>`;
      return el + (last ? '' : '<span class="sep">/</span>');
    }).join('')}</nav>`;
  }
  function workStatusChip(w) {
    const s = workStatus(w);
    return `<span class="chip ${s.chip}"><span class="dot"></span>${esc(s.label)}</span>`;
  }
  const SEV_LABEL = { blocker: 'Blocker', high: 'High', medium: 'Medium', low: 'Low' };
  const SEV_ORDER = { blocker: 0, high: 1, medium: 2, low: 3 };
  const FEEDBACK_DIMS = [
    ['clarity', 'Clarity'],
    ['art', 'Art'],
    ['motion', 'Motion'],
    ['craft', 'Craft'],
    ['conversion', 'Conversion']
  ];
  const VERDICT_META = [
    ['Needs work', 'Blockers or high findings remain.'],
    ['Promising', 'Direction is right; specific fixes remain.'],
    ['Approve', 'Ready to ship as this exact version.']
  ];
  function findingsSummaryHtml(v) {
    const open = openFindings(v);
    if (!open.length) return '<span class="cell-empty">None open</span>';
    const counts = { blocker: 0, high: 0, medium: 0, low: 0 };
    open.forEach(f => { counts[f.severity] = (counts[f.severity] || 0) + 1; });
    const parts = [];
    if (counts.blocker) parts.push(`${counts.blocker} blocker${counts.blocker > 1 ? 's' : ''}`);
    if (counts.high) parts.push(`${counts.high} high`);
    if (!parts.length) {
      if (counts.medium) parts.push(`${counts.medium} medium`);
      else parts.push(`${open.length} low`);
    }
    return `<span class="find-main">${open.length} open</span><span class="find-sub">${esc(parts.join(' · '))}</span>`;
  }
  function perfBlock(metrics) {
    if (!metrics) return '<span class="cell-empty">Not captured</span>';
    const cls = n => n >= 90 ? 'good' : n >= 50 ? 'warn' : 'bad';
    const hasLh = metrics.desktop && metrics.mobile && metrics.desktop.perf != null && metrics.mobile.perf != null;
    if (hasLh) {
      return `<span class="perf-line"><span class="perf-k">Desktop</span><b class="perf-v ${cls(metrics.desktop.perf)}">${metrics.desktop.perf}</b></span>
      <span class="perf-line"><span class="perf-k">Mobile</span><b class="perf-v ${cls(metrics.mobile.perf)}">${metrics.mobile.perf}</b></span>`;
    }
    const lcpD = Number(metrics.desktop && metrics.desktop.lcp) || 0;
    const lcpM = Number(metrics.mobile && metrics.mobile.lcp) || 0;
    return `<span class="perf-line"><span class="perf-k">LCP d/m</span><b class="perf-v">${lcpD.toFixed(1)}s / ${lcpM.toFixed(1)}s</b></span>
      <span class="perf-line"><span class="perf-k">JS</span><b class="perf-v ${Number(metrics.jsKb) > 250 ? 'bad' : ''}">${Math.round(Number(metrics.jsKb) || 0)} KiB</b></span>`;
  }

  /* ---------- Library ---------- */
  function titleInitials(title) {
    const words = String(title || '').split(/[\s—–-]+/).filter(Boolean);
    if (!words.length) return '·';
    const letters = words.slice(0, 2).map(w => w[0]).join('').toUpperCase();
    return letters || '·';
  }
  function workCard(w, pending = []) {
    const primary = primaryVersion(w);
    const st = workStatus(w);
    const mainPage = primary && primary.entry ? primary.entry : '';
    const cover = primary?.thumb || w.thumb;
    const thumb = cover
      ? `<img src="${esc(cover)}" alt="" loading="lazy" />`
      : `<span class="wc-thumb-empty" aria-hidden="true"><span class="wc-mono">${esc(titleInitials(w.title))}</span></span>`;
    const search = `${w.title} ${w.target || ''} ${w.kind || ''} ${w.versions.map(v => v.label).join(' ')} ${workScope(w)} ${w.formatLabel || ''} ${st.label} ${mainPage} ${projectOf(w).name}`.toLowerCase();
    return `<article class="work-card" data-pending="${pending.length}" data-kind="${esc(filterKind(w))}" data-status="${esc(st.key)}" data-project="${esc(w.projectId)}" data-archived="${w.archived ? '1' : '0'}" data-search="${esc(search)}">
      <a class="wc-open" href="${workEntryHref(w)}"><div class="wc-cover">${thumb}</div>
      <div class="wc-body">
        <span class="w-title">${esc(w.title)}</span>
        <div class="wc-foot">
          <span class="wc-version">${primary ? `<span class="v-label">${esc(primary.label)}</span><span>${w.versions.length} version${w.versions.length === 1 ? '' : 's'}</span>` : 'No versions'}</span>
          ${workStatusChip(w)}
        </div>
      </div></a>
      ${pending.map(r => `<a class="wc-ask" href="#/work/${esc(w.id)}/${esc(r.versionLabel)}">Needs answer · ${esc(r.versionLabel)} ${icon('chevronRight')}</a>`).join('')}
    </article>`;
  }
  function applyLibraryFilters() {
    const q = state.libraryQuery.trim().toLowerCase();
    const f = state.libraryFilter;
    const p = state.libraryProject || 'all';
    let visible = 0;
    $$('.work-card').forEach(row => {
      const kind = row.dataset.kind;
      const status = row.dataset.status;
      const proj = row.dataset.project;
      const archived = row.dataset.archived === '1';
      const search = row.dataset.search || '';
      let ok = true;
      if (f === 'archived') {
        ok = archived;
      } else if (archived) {
        ok = false;
      } else if (f === 'needs') {
        ok = Number(row.dataset.pending) > 0;
      } else if (f !== 'all') {
        ok = status === f || kind === f;
      }
      if (ok && p !== 'all') ok = proj === p;
      if (ok && q) ok = search.includes(q);
      row.hidden = !ok;
      if (ok) visible += 1;
    });
    const empty = $('#libraryEmpty');
    if (empty) empty.hidden = visible > 0;
    const count = $('#libraryCount');
    if (count) {
      const total = workOrder.filter(id => Boolean(works[id].archived) === (f === 'archived')).length;
      count.textContent = `${visible} of ${total} ${f === 'archived' ? 'archived' : 'active'} works`;
    }
  }
  function workViews() {
    const needs = reviewCounts().needs;
    return `<nav class="tabs work-views" aria-label="Works view">
      <a class="tab-btn ${state.route === 'works' ? 'active' : ''}" href="#/works" ${state.route === 'works' ? 'aria-current="page"' : ''}>Gallery</a>
      <a class="tab-btn ${state.route === 'reviews' ? 'active' : ''}" href="#/reviews" ${state.route === 'reviews' ? 'aria-current="page"' : ''}>Reviews <span class="tab-count">${reviewsList.length}</span></a>
      ${needs ? `<a class="work-needs" href="#/reviews/needs">${needs} need${needs === 1 ? 's' : ''} an answer ${icon('chevronRight')}</a>` : ''}
    </nav>`;
  }
  function viewLibrary() {
    const filters = [
      ['all', 'All works'], ['needs', 'Needs answer'], ['in_review', 'In review'],
      ['needs_work', 'Needs work'], ['approved', 'Approved'], ['promising', 'Promising'],
      ['draft', 'Draft'], ['reviewed', 'Reviewed'], ['html', 'HTML'], ['image', 'Images'],
      ['component', 'Components'], ['archived', 'Archived']
    ];
    const pending = new Map();
    for (const review of reviewsList) {
      if (review.state !== 'needs_answer') continue;
      if (!pending.has(review.workId)) pending.set(review.workId, []);
      pending.get(review.workId).push(review);
    }
    const rows = sortWorks(workOrder).map(id => workCard(works[id], pending.get(id))).join('');
    return `<div class="page works-page">
      <header class="page-head">
        <div class="page-head-main">
          <h1 class="page-title">Works</h1>
        </div>
        <div class="page-actions">
          <button class="btn btn-sm" type="button" data-action="new-project">${icon('folder')} New project</button>
          <button class="btn btn-primary" type="button" data-action="new-work">${icon('plus')} New work</button>
        </div>
      </header>
      ${workViews()}
      <div class="page-toolbar">
        <label class="sort-field"><span class="sort-label">Show</span>
          <select id="libraryFilter">${filters.map(([id,label]) => `<option value="${id}"${state.libraryFilter === id ? ' selected' : ''}>${label}</option>`).join('')}</select>
        </label>
        <label class="search-field" aria-label="Filter works">
          ${icon('search')}
          <input id="librarySearch" type="search" placeholder="Filter by name, target or project…" value="${esc(state.libraryQuery)}" autocomplete="off" />
        </label>
        <label class="sort-field" aria-label="Filter by project">
          <span class="sort-label">Area</span>
          <select id="libraryProject">
            <option value="all"${(state.libraryProject || 'all') === 'all' ? ' selected' : ''}>All areas</option>
            ${projectOrder.map(pid => `<option value="${esc(pid)}"${state.libraryProject === pid ? ' selected' : ''}>${esc(projects[pid].name)}</option>`).join('')}
          </select>
        </label>
        <label class="sort-field" aria-label="Sort works">
          <span class="sort-label">Sort</span>
          <select id="librarySort">
            <option value="recent"${state.librarySort === 'recent' ? ' selected' : ''}>Recent</option>
            <option value="name"${state.librarySort === 'name' ? ' selected' : ''}>Name</option>
            <option value="status"${state.librarySort === 'status' ? ' selected' : ''}>Status</option>
          </select>
        </label>
      </div>
      <div class="works-grid works-grid-all" id="worksGrid">${rows}</div>
      <div class="empty-state" hidden id="libraryEmpty">
        ${icon('search')}
        <b>No works match these filters</b>
        <p>Clear the search or switch the filter to see more works.</p>
        <button class="btn btn-sm" type="button" data-action="clear-library-filters">Clear filters</button>
      </div>
      <p class="page-foot-note"><span id="libraryCount" aria-live="polite"></span></p>
    </div>`;
  }

  /* ---------- Work page ---------- */
  function versionRow(w, v, index) {
    const thumb = v.thumb
      ? `<div class="v-thumb"><img src="${esc(v.thumb)}" alt="" loading="lazy" /></div>`
      : `<div class="v-thumb empty">${icon('layout')}</div>`;
    const isPrimary = w.primaryLabel ? v.label === w.primaryLabel : index === 0;
    return `<a class="version-row ${isPrimary ? 'current' : ''}" href="#/work/${esc(w.id)}/${esc(v.label)}">
      ${thumb}
      <div class="v-body">
        <div class="v-title-line">
          <span class="v-label">${esc(v.label)}</span>
          ${isPrimary ? '<span class="chip chip-primary">Entry</span>' : (v.revises ? `<span class="chip chip-muted">Revises ${esc(v.revises)}</span>` : '')}
          ${versionStatusChip(v)}
        </div>
        <div class="v-notes">${esc(v.notes)}</div>
        <div class="v-meta"><span>${esc(v.date)} · ${esc(v.author)}</span>${v.metrics ? `<span class="dot-sep">·</span><span class="mono">LCP ${Number(v.metrics.desktop.lcp).toFixed(1)}s / ${Number(v.metrics.mobile.lcp).toFixed(1)}s</span>` : isImageVersion(v) ? `<span class="dot-sep">·</span><span class="mono">Image ${esc(v.imageDims || 'asset')}</span>` : ''}</div>
      </div>
      <div class="v-metrics">${v.metrics ? perfBlock(v.metrics) : isImageVersion(v) ? `<span class="cell-sub">Image · ${esc(v.imageDims || 'asset')}</span>` : perfBlock(v.metrics)}</div>
      <div class="v-findings">${findingsSummaryHtml(v)}</div>
      <span class="v-chevron" aria-hidden="true">${icon('chevronRight')}</span>
    </a>`;
  }
  function viewWork(w) {
    const latest = primaryVersion(w);
    const tab = state.workTab;
    let body = '';
    if (tab === 'versions') {
      if (!w.versions.length) {
        body = `<div class="empty-state" style="margin-top:14px">${icon('layout')}<b>No versions yet</b><p>Register an HTML entry or an image asset to get a preview, review findings and a version workspace.</p><button class="btn btn-primary btn-sm" type="button" data-action="new-version" data-work="${esc(w.id)}">${icon('plus')} Upload version</button></div>`;
      } else {
        body = `<div class="list-bar">
            <span class="list-count">${w.versions.length} ${w.versions.length === 1 ? 'version' : 'versions'} · by version label</span>
            ${w.versions.length > 1 ? `<a class="link-action" href="#/work/${esc(w.id)}/compare">Compare versions ${icon('compare')}</a>` : ''}
          </div>
          <div class="versions-list">
            <div class="versions-thead" aria-hidden="true"><span class="vt-main">Snapshot</span><span>Evidence</span><span>Findings</span><span></span></div>
            ${w.versions.map((v, i) => versionRow(w, v, i)).join('')}
          </div>
          <p class="page-foot-note">Each version keeps its own preview, capture metrics, findings and operator feedback.</p>`;
      }
    } else {
      const c = w.concept;
      if (!c) {
        body = `<div class="empty-state" style="margin-top:14px">${icon('file')}<b>Concept brief not captured yet</b><p>Add the visitor, offer, proof, boundary and next step before generating directions.</p></div>`;
      } else {
        body = `<div class="concept-grid">
          <div>
            <section class="section">
              <div class="section-title">Brief <small>claim evidence</small></div>
              <div class="flat-box">
                ${c.brief.map(([k, val, stateVal]) => `<div class="brief-row"><div class="brief-k"><span>${esc(k)}</span><span class="state-tag ${esc(stateVal)}">${esc(stateVal)}</span></div><div class="brief-v">${esc(val)}</div></div>`).join('')}
              </div>
            </section>
            <section class="section">
              <div class="section-title">Selected direction</div>
              <div class="flat-box direction-box">
                <div class="direction-top">
                  <div>
                    <div class="direction-name">${esc(c.direction.name)}</div>
                    <div class="direction-desc">${esc(c.direction.thesis)}</div>
                  </div>
                  ${c.direction.swatches ? `<div class="swatches" aria-label="Palette swatches">${c.direction.swatches.map(col => `<span class="swatch" style="background:${esc(col)}" title="${esc(col)}"></span>`).join('')}</div>` : ''}
                </div>
                <div class="attr-grid">
                  <div><div class="attr-k">Palette</div><div class="attr-v">${esc(c.direction.palette)}</div></div>
                  <div><div class="attr-k">Type</div><div class="attr-v">${esc(c.direction.type)}</div></div>
                  <div><div class="attr-k">Motion</div><div class="attr-v">${esc(c.direction.motion)}</div></div>
                  <div><div class="attr-k">Reference</div><div class="attr-v">${esc(c.direction.reference)}</div></div>
                </div>
              </div>
            </section>
          </div>
          <div>
            <section class="section" style="margin-top:0">
              <div class="section-title">Page sections <small>${c.sections.length} sections</small></div>
              <div class="flat-box">
                ${c.sections.map(([name, desc, meta], i) => `<div class="story-item"><span class="story-num">${String(i + 1).padStart(2, '0')}</span><span class="story-main"><b>${esc(name)}</b><small>${esc(desc)}</small></span><span class="story-meta">${esc(meta)}</span></div>`).join('')}
              </div>
            </section>
            <section class="section">
              <div class="section-title">Open decisions</div>
              <div class="flat-box">
                ${c.decisions.map(([label, meta]) => `<div class="decision-item"><span class="dot"></span><span>${esc(label)}<small>${esc(meta)}</small></span></div>`).join('')}
              </div>
            </section>
            <section class="section">
              <div class="section-title">Design posture</div>
              <p class="posture-desc">${esc(latest?.trace?.agent === 'web-studio import' ? 'Unknown for an imported snapshot' : latest?.trace?.posture || 'No posture recorded')}</p>
            </section>
          </div>
        </div>`;
      }
    }
    return `<div class="page work-page">
      <header class="page-head">
        <div class="page-head-main">
          ${breadcrumb([{ label: 'Works', href: '#/works' }, { label: projectOf(w).name }, { label: w.title }])}
          <div class="work-title-line"><h1 class="page-title">${esc(w.title)}</h1>${workStatusChip(w)}<span class="chip chip-muted">${esc(workScope(w))}</span><span class="chip chip-muted">${esc(w.formatLabel || 'HTML')}</span></div>
          <div class="meta-line"><span>${esc(projectOf(w).name)}</span>${latest && latest.entry ? `<span class="sep">·</span><span class="mono" title="Resolved main page">Main page · ${esc(latest.entry)}</span>` : ''}<span class="sep">·</span><span class="mono">${esc(w.target)}</span><span class="sep">·</span><span>${w.versions.length} ${w.versions.length === 1 ? 'version' : 'versions'}</span><span class="sep">·</span><span>${esc(w.updated)}</span></div>
        </div>
        <div class="page-actions">
          <a class="btn btn-primary btn-sm" href="#/commission/${esc(w.id)}${latest ? '/' + esc(latest.label) : ''}">${latest ? 'Request version' : 'Write brief'}</a>
          ${latest ? `<button class="btn btn-sm" type="button" data-action="new-decision" data-work="${esc(w.id)}" data-version="${esc(latest.label)}">${icon('spark')} Request decision</button>` : ''}
          <button class="btn btn-sm" type="button" data-action="new-version" data-work="${esc(w.id)}">${icon('plus')} Upload version</button>
          <button class="btn btn-sm" type="button" data-action="archive-work" data-work="${esc(w.id)}">${icon('archive')} ${w.archived ? 'Unarchive' : 'Archive'}</button>
          <button class="btn btn-sm" type="button" data-action="delete-work" data-work="${esc(w.id)}">${icon('trash')} Delete</button>
          ${latest ? `<a class="btn btn-primary btn-sm" href="#/work/${esc(w.id)}/${esc(latest.label)}">Open ${esc(latest.label)} ${icon('arrowRight')}</a>` : ''}
        </div>
      </header><div id="briefHistory" hidden></div>
      <div class="tabs" role="tablist" aria-label="Work sections">
        <button class="tab-btn ${tab === 'versions' ? 'active' : ''}" type="button" role="tab" aria-selected="${tab === 'versions'}" data-action="set-work-tab" data-tab="versions">Versions <span class="tab-count">${w.versions.length}</span></button>
        <button class="tab-btn ${tab === 'concept' ? 'active' : ''}" type="button" role="tab" aria-selected="${tab === 'concept'}" data-action="set-work-tab" data-tab="concept">Concept</button>
      </div>
      ${body}
    </div>`;
  }

  /* ---------- Version page ---------- */
  function findingItem(f, open) {
    const resolved = f.state === 'resolved';
    const sevKey = resolved ? 'resolved' : f.severity;
    return `<div class="finding-item sev-${esc(sevKey)} ${open ? 'open' : ''}">
      <button class="finding-head" type="button" data-action="toggle-finding" data-finding="${esc(f.id)}" aria-expanded="${open}">
        <span class="finding-dot"></span>
        <span class="finding-main">
          <span class="finding-title">${esc(f.title)}</span>
          <span class="finding-meta"><span class="mono">${esc(f.id)}</span><span class="dot-sep">·</span><span>${esc(f.facet)}</span><span class="dot-sep">·</span><span class="mono">${esc(f.skill)}</span></span>
        </span>
        <span class="sev-chip sev-${esc(sevKey)}">${resolved ? 'Resolved' : esc(SEV_LABEL[f.severity])}</span>
        <span class="finding-chevron" aria-hidden="true">${icon('chevronRight')}</span>
      </button>
      ${open ? `<div class="finding-detail">
        <p>${esc(f.detail)}</p>
        <div class="fd-grid">
          <div class="fd-row"><div class="fd-k">Evidence</div><div class="fd-v">${esc(f.evidence)}</div></div>
          <div class="fd-row"><div class="fd-k">Owner skill</div><div class="fd-v mono">${esc(f.skill)}</div></div>
          <div class="fd-row"><div class="fd-k">Fix direction</div><div class="fd-v">${esc(f.fix)}</div></div>
        </div>
        <div class="fd-actions">
          <button class="btn btn-sm ${resolved ? '' : 'btn-danger'}" type="button" data-action="resolve-finding" data-finding="${esc(f.id)}">${icon(resolved ? 'rotate' : 'check')} ${resolved ? 'Reopen finding' : 'Mark resolved'}</button>
        </div>
      </div>` : ''}
    </div>`;
  }
  function decisionPanel(trace, summary = decisionSummary(trace)) {
    if (!summary) return '';
    const policies = [
      ['Research', trace.research], ['Motion', trace.motion], ['Seed', summary.seed]
    ].filter(([,value]) => value != null).map(([name,value]) => name + ' · ' + esc(value));
    return `<details class="sys-source recorded-choices">
      <summary>Design choices · ${summary.count}</summary>
      <p>${policies.join(' &nbsp; / &nbsp; ')}</p>
      <small>These are the instructions for this version. Compare them with the result to verify execution.</small>
      ${Array.from(summary.groups, ([group, rows]) => `<h4>${esc(group)}</h4>
        ${rows.map(row => {
          const value = row.value;
          const label = value && typeof value === 'object' ? value.label ?? value.id : value;
          return `<details>
            <summary>${esc(row.label || row.id)} · ${esc(label ?? 'Details')} <small>${esc(row.origin)}</small></summary>
            ${row.guidance ? `<p>${esc(row.guidance)}</p>` : ''}
            ${row.source ? `<small>Source · ${esc(row.source)}</small>` : ''}
            <pre>${esc(JSON.stringify(value, null, 2))}</pre>
          </details>`;
        }).join('')}`).join('')}
    </details>`;
  }
  function inputsTab(w, v) {
    const trace = traceFor(w, v);
    if (!trace) {
      return `<div class="finding-empty inputs-empty">${icon('file')}<b>No generation trace for ${esc(v.label)}</b><p>This version was created without recorded generation inputs. Generated versions keep their assembled context stack here.</p></div>`;
    }
    const summary = decisionSummary(trace);
    const blocks = trace.blocks;
    const total = blocks.reduce((n, b) => n + b.tokens, 0);
    const active = blocks.find(b => b.id === state.inputBlock) || blocks.find(b => b.id === 'brief') || blocks[0];
    const linked = (active.linked || []).map(id => (v.findings || []).find(f => f.id === id)).filter(Boolean);
    return `<div class="inputs-wrap">
      <div class="inputs-head">
        <div>
          ${trace.requestId ? `<a class="btn btn-sm" href="#/brief/${esc(trace.requestId)}">Open saved brief</a>` : ''}
          <h3>${trace.imported ? 'Import record' : 'Design inputs'}</h3>
          <p>${trace.imported ? 'This records the snapshot only. The original design prompt is unknown.' : 'Select a source to inspect the recorded text and linked findings.'}</p>
        </div>
        <button class="btn btn-sm" type="button" data-action="copy-prompt">${icon('copy')} ${trace.prompt ? 'Copy prompt' : 'Copy record'}</button>
      </div>
      <div class="run-meta">
        <div class="run-meta-item"><span class="rm-k">Run</span><span class="rm-v mono">${esc(trace.runId || '—')}</span></div>
        <div class="run-meta-item"><span class="rm-k">Agent</span><span class="rm-v">${esc(trace.agent || '—')}</span></div>
        <div class="run-meta-item"><span class="rm-k">Posture</span><span class="rm-v">${esc(trace.imported ? '—' : trace.posture || '—')}</span></div>
        <div class="run-meta-item"><span class="rm-k">Seed</span><span class="rm-v mono">${esc(summary?.seed ?? trace.seed ?? '—')}</span></div>
        <div class="run-meta-item"><span class="rm-k">Derived from</span><span class="rm-v mono">${trace.derivedFrom ? esc(trace.derivedFrom) : '—'}</span></div>
        <div class="run-meta-item"><span class="rm-k">Context</span><span class="rm-v mono">≈ ${total.toLocaleString()} tokens</span></div>
      </div>
      ${decisionPanel(trace, summary)}
      <div class="context-card">
        <div class="context-card-head">
          <div><b>Context stack</b><span>${blocks.length} blocks · ≈ ${total.toLocaleString()} tokens</span></div>
          <span class="context-hint">Click a segment or row</span>
        </div>
        <div class="context-bar" role="group" aria-label="Context composition by block">
          ${blocks.map(b => `<button type="button" class="cb-seg kind-${esc(b.kind)} ${b.id === active.id ? 'active' : ''}" style="flex:${b.tokens}" data-action="select-input-block" data-block="${esc(b.id)}" title="${esc(b.title)} · ${b.tokens} tokens" aria-label="${esc(b.title)}: ${b.tokens} tokens"></button>`).join('')}
        </div>
        <div class="context-list">
          ${blocks.map((b, i) => `<button type="button" class="context-row ${b.id === active.id ? 'active' : ''}" data-action="select-input-block" data-block="${esc(b.id)}">
            <span class="cr-num">${String(i + 1).padStart(2, '0')}</span>
            <span class="cr-kind kind-${esc(b.kind)}" aria-hidden="true"></span>
            <span class="cr-main"><b>${esc(b.title)}</b><small class="mono">${esc(b.source)}</small></span>
            <span class="cr-tokens">${b.tokens.toLocaleString()}</span>
          </button>`).join('')}
        </div>
      </div>
      <div class="inspector-card">
        <div class="inspector-head">
          <div>
            <div class="inspector-meta"><span class="cr-kind kind-${esc(active.kind)}" aria-hidden="true"></span><span>${esc(INPUT_KIND_LABEL[active.kind] || active.kind)}</span><span class="dot-sep">·</span><span class="mono">${esc(active.source)}</span></div>
            <h3>${esc(active.title)}</h3>
          </div>
          <span class="token-chip">${active.tokens.toLocaleString()} tokens</span>
        </div>
        <div class="inspector-section">
          <div class="is-k">Source</div><p>${esc(active.contribution || active.source)}</p>
        </div>
        <div class="inspector-section">
          <div class="is-k">Recorded text</div>
          <pre class="prompt-pre">${esc(active.prompt)}</pre>
        </div>
        ${linked.length ? `<div class="inspector-section">
          <div class="is-k">Findings linked to this input</div>
          <div class="linked-findings">
            ${linked.map(f => `<button class="finding-link" type="button" data-action="open-linked-finding" data-finding="${esc(f.id)}"><span class="sev-dot sev-${f.state === 'resolved' ? 'resolved' : esc(f.severity)}"></span><span class="fl-id mono">${esc(f.id)}</span><span class="fl-title">${esc(f.title)}</span><span class="sev-mini sev-${f.state === 'resolved' ? 'resolved' : esc(f.severity)}">${f.state === 'resolved' ? 'Resolved' : esc(SEV_LABEL[f.severity])}</span></button>`).join('')}
          </div>
        </div>` : ''}
      </div>
      <div class="inputs-secondary">
        <div class="inputs-subcard">
          <div class="section-head"><h3>Lineage</h3><p>${trace.derivedFrom ? `Derived from ${esc(trace.derivedFrom)}` : 'No parent recorded'}</p></div>
          <ul class="lineage-list">
            ${(trace.changes || []).map(ch => `<li>${esc(ch)}</li>`).join('')}
          </ul>
        </div>
        <div class="inputs-subcard">
          <div class="section-head"><h3>Not provided / unresolved</h3><p>Excluded context that shaped risks</p></div>
          <ul class="excluded-list">
            ${(trace.excluded || []).map(([title, reason]) => `<li><b>${esc(title)}</b><small>${esc(reason)}</small></li>`).join('')}
          </ul>
        </div>
      </div>
    </div>`;
  }
  function formatBytes(n) {
    const v = Number(n) || 0;
    if (v < 1024) return `${v} B`;
    if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} KB`;
    return `${(v / (1024 * 1024)).toFixed(1)} MB`;
  }
  const MARKUP_COLORS = [['#ff5757', 'Red'], ['#ffb224', 'Amber'], ['#4f8dff', 'Blue'], ['#e8fbff', 'White']];
  const clamp01 = n => Math.max(0, Math.min(1, Number(n) || 0));
  function normalizeMarkup(m) {
    if (!m || typeof m !== 'object') return null;
    if (m.coord === 'viewport') {
      return { ...m, x: clamp01(m.x), y: clamp01(m.y), w: Number(m.w) || 0, h: Number(m.h) || 0 };
    }
    // Legacy screenshot markups were authored in a 640x400 coordinate space.
    if (m.type === 'arrow') {
      return {
        ...m, coord: 'viewport',
        x: Number(m.x1 || 0) / 640, y: Number(m.y1 || 0) / 400,
        w: (Number(m.x2 || 0) - Number(m.x1 || 0)) / 640,
        h: (Number(m.y2 || 0) - Number(m.y1 || 0)) / 400
      };
    }
    if (m.type === 'pen' && Array.isArray(m.points)) {
      return { ...m, coord: 'viewport', points: m.points.map(p => ({ x: clamp01(p.x), y: clamp01(p.y) })) };
    }
    return { ...m, coord: 'viewport', x: Number(m.x || 0) / 640, y: Number(m.y || 0) / 400, w: Number(m.w || 0) / 640, h: Number(m.h || 0) / 400 };
  }
  function markupTypeLabel(type) {
    if (type === 'pin') return 'pin';
    if (type === 'pen') return 'pen';
    if (type === 'box') return 'box';
    if (type === 'arrow') return 'arrow';
    return 'circle';
  }
  function markupNumberMap(v) {
    const map = new Map();
    let n = 0;
    (v && v.feedback && v.feedback.entries ? v.feedback.entries : []).forEach(entry => (entry.markups || []).forEach(m => {
      if (m && m.id) map.set(m.id, ++n);
    }));
    state.feedbackDraft.markups.forEach(m => { if (m && m.id) map.set(m.id, ++n); });
    return map;
  }
  function overlayShapeSvg(m, index, W, H) {
    const color = m.color || '#ff5757';
    const isLight = String(color).toLowerCase() === '#e8fbff';
    const active = state.feedbackDraft.highlightMarkup && m.id === state.feedbackDraft.highlightMarkup;
    const cls = `canvas-marker${m._draft ? ' draft' : ''}${m._preview ? ' preview' : ''}${active ? ' active' : ''}`;
    const dash = m._preview ? ' stroke-dasharray="6 4"' : '';
    const opacity = m._preview ? 0.82 : 1;
    let shape = '';
    let bx = 0, by = 0;
    if (m.type === 'circle') {
      const x = Math.min(m.x, m.x + m.w) * W, y = Math.min(m.y, m.y + m.h) * H;
      const w = Math.abs(m.w) * W, h = Math.abs(m.h) * H;
      shape = `<ellipse cx="${(x + w / 2).toFixed(1)}" cy="${(y + h / 2).toFixed(1)}" rx="${(w / 2).toFixed(1)}" ry="${(h / 2).toFixed(1)}" fill="none" stroke="${esc(color)}" stroke-width="2.4" opacity="${opacity}"${dash}/>`;
      bx = x + w; by = y + h;
    } else if (m.type === 'box') {
      const x = Math.min(m.x, m.x + m.w) * W, y = Math.min(m.y, m.y + m.h) * H;
      const w = Math.abs(m.w) * W, h = Math.abs(m.h) * H;
      shape = `<rect x="${x.toFixed(1)}" y="${y.toFixed(1)}" width="${w.toFixed(1)}" height="${h.toFixed(1)}" rx="4" fill="${esc(color)}" fill-opacity="0.06" stroke="${esc(color)}" stroke-width="2.4" opacity="${opacity}"${dash}/>`;
      bx = x + w; by = y + h;
    } else if (m.type === 'arrow') {
      const x1 = m.x * W, y1 = m.y * H, x2 = (m.x + m.w) * W, y2 = (m.y + m.h) * H;
      const a = Math.atan2(y2 - y1, x2 - x1), len = 11;
      const p1 = [x2 - len * Math.cos(a - Math.PI / 7), y2 - len * Math.sin(a - Math.PI / 7)];
      const p2 = [x2 - len * Math.cos(a + Math.PI / 7), y2 - len * Math.sin(a + Math.PI / 7)];
      shape = `<line x1="${x1.toFixed(1)}" y1="${y1.toFixed(1)}" x2="${x2.toFixed(1)}" y2="${y2.toFixed(1)}" stroke="${esc(color)}" stroke-width="2.4" stroke-linecap="round" opacity="${opacity}"${dash}/><path d="M${x2.toFixed(1)} ${y2.toFixed(1)} L${p1[0].toFixed(1)} ${p1[1].toFixed(1)} M${x2.toFixed(1)} ${y2.toFixed(1)} L${p2[0].toFixed(1)} ${p2[1].toFixed(1)}" fill="none" stroke="${esc(color)}" stroke-width="2.4" stroke-linecap="round" opacity="${opacity}"/>`;
      bx = x2; by = y2;
    } else if (m.type === 'pen') {
      const pts = (m.points || []).map(p => `${(p.x * W).toFixed(1)},${(p.y * H).toFixed(1)}`).join(' ');
      if (pts) shape = `<polyline points="${pts}" fill="none" stroke="${esc(color)}" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" opacity="${opacity}"${dash}/>`;
      const last = (m.points || [])[(m.points || []).length - 1] || { x: m.x, y: m.y };
      bx = (last.x || 0) * W; by = (last.y || 0) * H;
    } else if (m.type === 'pin') {
      const cx = m.x * W, cy = m.y * H;
      shape = `<circle cx="${cx.toFixed(1)}" cy="${cy.toFixed(1)}" r="13" fill="${esc(color)}" stroke="rgba(255,255,255,.94)" stroke-width="2"/><text x="${cx.toFixed(1)}" y="${(cy + 4).toFixed(1)}" text-anchor="middle" class="canvas-marker-num" fill="${isLight ? '#0b1220' : '#fff'}">${index + 1}</text>`;
      return `<g class="${cls}" data-markup-id="${esc(m.id || '')}">${shape}</g>`;
    }
    if (!shape) return '';
    const badge = m._preview ? '' : `<g transform="translate(${bx.toFixed(1)},${by.toFixed(1)})"><circle r="9.5" fill="${esc(color)}" stroke="rgba(255,255,255,.94)" stroke-width="1.5"/><text y="3.2" text-anchor="middle" class="canvas-marker-num" fill="${isLight ? '#0b1220' : '#fff'}">${index + 1}</text></g>`;
    return `<g class="${cls}" data-markup-id="${esc(m.id || '')}">${shape}${badge}</g>`;
  }
  function renderCanvasOverlay() {
    const overlay = $('#canvasOverlay');
    const svg = $('#canvasMarkerLayer');
    if (!overlay || !svg) return;
    const rect = overlay.getBoundingClientRect();
    const W = rect.width, H = rect.height;
    if (W < 2 || H < 2) return;
    const w = getWork(state.workId);
    const v = getVersion(w, state.versionLabel);
    if (!v) { svg.innerHTML = ''; return; }
    const list = [];
    (v.feedback.entries || []).forEach(entry => (entry.markups || []).forEach(m => {
      const n = normalizeMarkup(m);
      if (n) list.push({ ...n, _entry: entry.id });
    }));
    state.feedbackDraft.markups.forEach(m => {
      const n = normalizeMarkup(m);
      if (n) list.push({ ...n, _draft: true });
    });
    const ds = state.feedbackDraft.draftShape;
    if (ds) {
      const n = normalizeMarkup({ ...ds, coord: 'viewport', color: state.markupColor });
      if (n) list.push({ ...n, _draft: true, _preview: true });
    }
    svg.setAttribute('viewBox', `0 0 ${W} ${H}`);
    svg.innerHTML = list.map((m, i) => overlayShapeSvg(m, i, W, H)).join('');
  }
  function updateCanvasToolUI() {
    const overlay = $('#canvasOverlay');
    if (overlay) overlay.classList.toggle('is-drawing', state.drawTool !== 'select');
    const stage = $('#previewStage');
    if (stage) stage.dataset.tool = state.drawTool;
    $$('.tool-dock [data-tool]').forEach(btn => {
      const on = btn.dataset.tool === state.drawTool;
      btn.classList.toggle('active', on);
      btn.setAttribute('aria-pressed', String(on));
    });
    $$('.tool-dock [data-color]').forEach(btn => {
      const on = btn.dataset.color === state.markupColor;
      btn.classList.toggle('active', on);
      btn.setAttribute('aria-pressed', String(on));
    });
  }
  function commitCanvasMarkup(shape) {
    const id = 'm' + Date.now().toString(36) + Math.random().toString(36).slice(2, 5);
    state.feedbackDraft.markups.push({ ...shape, id, color: state.markupColor, coord: 'viewport' });
    state.feedbackDraft.draftShape = null;
    renderCanvasOverlay();
    updateComposerMeta();
    updateSendState();
  }
  function setupPreviewCanvas() {
    const overlay = $('#canvasOverlay');
    if (!overlay) return;
    renderCanvasOverlay();
    updateCanvasToolUI();
    if (overlay.dataset.bound === '1') return;
    overlay.dataset.bound = '1';
    if (window.ResizeObserver) {
      const ro = new ResizeObserver(() => renderCanvasOverlay());
      ro.observe(overlay);
    }
    let drawing = false;
    const pointFromEvent = (e) => {
      const rect = overlay.getBoundingClientRect();
      return { x: clamp01((e.clientX - rect.left) / rect.width), y: clamp01((e.clientY - rect.top) / rect.height) };
    };
    overlay.addEventListener('pointerdown', (e) => {
      if (state.drawTool === 'select') return;
      if (e.button !== undefined && e.button !== 0) return;
      e.preventDefault();
      try { overlay.setPointerCapture(e.pointerId); } catch (_) {}
      const p = pointFromEvent(e);
      const draft = state.feedbackDraft;
      if (state.drawTool === 'pin') { commitCanvasMarkup({ type: 'pin', x: p.x, y: p.y }); return; }
      drawing = true;
      if (state.drawTool === 'pen') draft.draftShape = { type: 'pen', points: [p] };
      else draft.draftShape = { type: state.drawTool, x: p.x, y: p.y, w: 0, h: 0 };
      renderCanvasOverlay();
    });
    overlay.addEventListener('pointermove', (e) => {
      if (!drawing || !state.feedbackDraft.draftShape) return;
      const p = pointFromEvent(e);
      const s = state.feedbackDraft.draftShape;
      if (s.type === 'pen') {
        const last = s.points[s.points.length - 1];
        if (Math.hypot(p.x - last.x, p.y - last.y) > 0.003) s.points.push(p);
      } else {
        s.w = p.x - s.x;
        s.h = p.y - s.y;
      }
      renderCanvasOverlay();
    });
    const finish = () => {
      if (!drawing) return;
      drawing = false;
      const s = state.feedbackDraft.draftShape;
      if (!s) return;
      if (s.type === 'pen') {
        if ((s.points || []).length > 1) commitCanvasMarkup(s);
        else { state.feedbackDraft.draftShape = null; renderCanvasOverlay(); }
      } else if (Math.abs(s.w) > 0.012 || Math.abs(s.h) > 0.012) {
        commitCanvasMarkup(s);
      } else {
        state.feedbackDraft.draftShape = null;
        renderCanvasOverlay();
      }
    };
    overlay.addEventListener('pointerup', finish);
    overlay.addEventListener('pointercancel', () => { drawing = false; state.feedbackDraft.draftShape = null; renderCanvasOverlay(); });
  }
  function resetDraftContent() {
    state.feedbackDraft = { body: '', verdict: '', decisionChoice: '', ratings: {}, markups: [], attachments: [], draftShape: null, ratingOpen: false, verdictOpen: false, highlightMarkup: null };
    state.drawTool = 'select';
  }
  function resetFeedbackDraft() {
    resetDraftContent();
    state.markupColor = '#ff5757';
  }
  function feedbackEntryTime(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    const now = new Date();
    if (d.toDateString() === now.toDateString()) return d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
    return d.toLocaleDateString([], { month: 'short', day: 'numeric' });
  }
  function initialsFor(name) {
    const parts = String(name || 'You').trim().split(/\s+/).filter(Boolean);
    if (!parts.length) return 'YO';
    if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
    return (parts[0][0] + parts[1][0]).toUpperCase();
  }
  function decisionOption(d, key) {
    return ((d && d.options) || []).find(o => o.key === key) || null;
  }
  function decisionChoiceLabel(d, key) {
    const o = decisionOption(d, key);
    return o ? o.label : (key || '');
  }
  function composerHasContent(draft, decisionOpen) {
    return Boolean((draft.body || '').trim() || draft.verdict || (decisionOpen && draft.decisionChoice) || Object.keys(draft.ratings || {}).length || draft.markups.length || draft.attachments.length);
  }
  function composerMetaHtml(draft, v) {
    const labels = markupNumberMap(v);
    const chips = [];
    const w = getWork(state.workId);
    const dec = w ? decisionForVersion(w, v) : null;
    if (dec && dec.status !== 'answered' && draft.decisionChoice) {
      chips.push(`<span class="draft-chip verdict-chip"><span>Answer: ${esc(decisionChoiceLabel(dec, draft.decisionChoice))}</span><button type="button" data-action="clear-draft-decision" aria-label="Clear answer">×</button></span>`);
    }
    draft.markups.forEach(m => {
      chips.push(`<span class="draft-chip"><span class="markup-dot" style="background:${esc(m.color || '#ff5757')}"></span>Annotation ${labels.get(m.id) || '?'}<button type="button" data-action="remove-draft-markup" data-id="${esc(m.id)}" aria-label="Remove annotation">×</button></span>`);
    });
    draft.attachments.forEach(a => {
      chips.push(`<span class="draft-chip"><span class="attach-dot"></span>${esc(a.name || 'file')}<button type="button" data-action="remove-draft-attachment" data-id="${esc(a.id)}" aria-label="Remove attachment">×</button></span>`);
    });
    if (draft.verdict) {
      chips.push(`<span class="draft-chip verdict-chip"><span>Verdict: ${esc(draft.verdict)}</span><button type="button" data-action="clear-draft-verdict" aria-label="Clear verdict">×</button></span>`);
    }
    const ratingCount = Object.keys(draft.ratings || {}).length;
    if (ratingCount) {
      chips.push(`<span class="draft-chip"><span>Ratings · ${ratingCount}</span><button type="button" data-action="clear-draft-ratings" aria-label="Clear ratings">×</button></span>`);
    }
    return chips.join('');
  }
  function ratingsPanelHtml(draft) {
    return `<div class="ratings-head"><div><b>Ratings</b><span>Optional · only touched scores are attached</span></div><button class="ratings-clear" type="button" data-action="clear-draft-ratings">Clear</button></div>
      <div class="rating-grid">${FEEDBACK_DIMS.map(([key, label]) => {
        const val = draft.ratings[key];
        const fill = val ? Math.round(((Number(val) - 1) / 9) * 100) + '%' : '0%';
        return `<label class="rating-row ${val ? 'has-value' : ''}" data-rating-row="${key}"><span>${esc(label)}</span><input type="range" min="1" max="10" step="1" value="${val || 5}" style="--fill:${fill}" data-draft-rating="${key}" aria-label="${esc(label)} rating" /><output data-draft-rating-output="${key}">${val || '–'}</output></label>`;
      }).join('')}</div>`;
  }
  function feedbackEntryHtml(w, v, entry, labels) {
    const verdict = entry.verdict ? `<span class="chip verdict-chip">${esc(entry.verdict)}</span>` : '';
    const markups = (entry.markups || []).map(m => {
      const n = labels.get(m.id);
      return `<button type="button" class="markup-chip ${state.feedbackDraft.highlightMarkup === m.id ? 'active' : ''}" data-action="highlight-markup" data-id="${esc(m.id)}"><span class="markup-dot" style="background:${esc(m.color || '#ff5757')}"></span>Annotation ${n || '?'} · ${esc(markupTypeLabel(m.type))}</button>`;
    }).join('');
    const ratings = (entry.ratings || {}) && Object.keys(entry.ratings || {}).length
      ? `<div class="entry-ratings">${FEEDBACK_DIMS.filter(([key]) => entry.ratings[key] != null).map(([key, label]) => `<span class="rating-chip"><span>${esc(label)}</span><b>${esc(entry.ratings[key])}</b></span>`).join('')}</div>`
      : '';
    const atts = (entry.attachments || []).map(a => {
      if (a.kind === 'link') return `<a class="attach-chip" href="${esc(a.url || '#')}" target="_blank" rel="noopener"><span class="attach-dot"></span>${esc(a.name || 'link')}</a>`;
      const href = studioUrl(`/api/v1/versions/${encodeURIComponent(versionIdFor(w, v))}/attachments/${encodeURIComponent(a.id || '')}`);
      return `<a class="attach-chip" href="${href}" target="_blank" rel="noopener"><span class="attach-dot"></span>${esc(a.name || 'file')}<small>${esc(formatBytes(a.size || 0))}</small></a>`;
    }).join('');
    return `<article class="feed-entry" data-entry-id="${esc(entry.id)}">
      <span class="avatar" aria-hidden="true">${esc(entry.initials || initialsFor(entry.author))}</span>
      <div class="entry-main">
        <div class="entry-meta"><b>${esc(entry.author || 'You')}</b><span>${esc(entry.role || 'Operator')}</span><time>${esc(feedbackEntryTime(entry.createdAt))}</time>${verdict}</div>
        ${entry.body ? `<p class="entry-body">${esc(entry.body)}</p>` : ''}
        ${markups || ratings ? `<div class="entry-markups">${markups}${ratings}</div>` : ''}
        ${atts ? `<div class="entry-attachments">${atts}</div>` : ''}
      </div>
    </article>`;
  }
  function updateComposerMeta() {
    const w = getWork(state.workId);
    const v = getVersion(w, state.versionLabel);
    const meta = $('#composerMeta');
    if (!w || !v || !meta) return;
    const html = composerMetaHtml(state.feedbackDraft, v);
    meta.innerHTML = html;
    meta.hidden = !html;
    const box = $('[data-composer]');
    if (box) box.classList.toggle('has-draft', Boolean(html));
  }
  function updateSendState() {
    const btn = $('[data-action="send-feedback-entry"]');
    if (!btn) return;
    const w = getWork(state.workId);
    const v = getVersion(w, state.versionLabel);
    const decision = w && v ? decisionForVersion(w, v) : null;
    const decisionOpen = Boolean(decision && decision.status !== 'answered');
    btn.disabled = !composerHasContent(state.feedbackDraft, decisionOpen);
  }
  function updateDecisionChoiceUI() {
    const w = getWork(state.workId);
    const v = getVersion(w, state.versionLabel);
    const decision = w && v ? decisionForVersion(w, v) : null;
    const draft = state.feedbackDraft;
    $$('.answer-pill').forEach(btn => {
      const on = btn.dataset.answer === draft.decisionChoice;
      btn.classList.toggle('active', on);
      btn.setAttribute('aria-pressed', String(on));
    });
    const foot = $('#composerFoot');
    if (foot && decision && decision.status !== 'answered') {
      const selected = decisionOption(decision, draft.decisionChoice);
      foot.textContent = selected ? selected.effect : `Choose an answer, or just leave a note. Saved to ${w.title} ${v.label}.`;
    }
    updateComposerMeta();
    updateSendState();
  }
  function updateVerdictUI() {
    const d = state.feedbackDraft;
    const menu = $('#verdictMenu');
    if (menu) {
      menu.hidden = !d.verdictOpen;
      menu.querySelectorAll('[data-action="set-draft-verdict"]').forEach(btn => {
        const on = btn.dataset.verdict === d.verdict;
        btn.classList.toggle('is-selected', on);
        btn.setAttribute('aria-pressed', String(on));
      });
    }
    const toggle = $('[data-action="toggle-verdict-menu"]');
    if (toggle) {
      toggle.innerHTML = d.verdict ? `Verdict <b>${esc(d.verdict)}</b>` : 'Verdict <small>optional</small>';
      toggle.setAttribute('aria-expanded', String(d.verdictOpen));
    }
    updateComposerMeta();
    updateSendState();
  }
  function updateRatingsUI() {
    const d = state.feedbackDraft;
    const panel = $('#ratingsPanel');
    const toggle = $('[data-action="toggle-ratings-panel"]');
    if (panel) {
      panel.hidden = !d.ratingOpen;
      if (panel.querySelector('.rating-grid')) panel.innerHTML = ratingsPanelHtml(d);
    }
    if (toggle) {
      const count = Object.keys(d.ratings || {}).length;
      toggle.classList.toggle('active', d.ratingOpen);
      toggle.setAttribute('aria-expanded', String(d.ratingOpen));
      toggle.innerHTML = `Ratings <small>${count ? `${count} set` : 'optional'}</small>`;
    }
    bindRatingInputs();
    updateComposerMeta();
    updateSendState();
  }
  function autoGrowComposer() {
    const input = $('#feedbackComposerInput');
    if (!input) return;
    input.style.height = 'auto';
    input.style.height = Math.min(130, Math.max(42, input.scrollHeight)) + 'px';
  }
  async function uploadFeedbackAttachments(files) {
    const w = getWork(state.workId);
    const v = getVersion(w, state.versionLabel);
    if (!w || !v || !files || !files.length) return;
    for (const file of Array.from(files)) {
      try {
        const fd = new FormData();
        fd.append('file', file, file.name || 'upload.bin');
        const att = await api.upload(`/api/v1/versions/${encodeURIComponent(versionIdFor(w, v))}/feedback/attachments`, fd);
        state.feedbackDraft.attachments.push(att);
        toast(`${file.name} attached`);
      } catch (err) {
        toast(`Upload failed for ${file.name}: ${err.message}`);
      }
    }
    updateComposerMeta();
    updateSendState();
  }
  async function sendFeedbackEntry() {
    const w = getWork(state.workId);
    const v = getVersion(w, state.versionLabel);
    if (!w || !v) return;
    const d = state.feedbackDraft;
    const decision = decisionForVersion(w, v);
    const decisionOpen = Boolean(decision && decision.status !== 'answered');
    const body = (d.body || '').trim();
    const ratings = { ...d.ratings };
    if (!composerHasContent(d, decisionOpen)) {
      const input = $('#feedbackComposerInput');
      if (input) input.focus();
      toast(decisionOpen ? 'Choose an answer or add a note, drawing, rating or file first' : 'Add a note, drawing, file, rating or verdict first');
      return;
    }
    const payload = { body, verdict: d.verdict, ratings };
    if (d.markups.length) payload.markups = d.markups.map(m => ({ ...m }));
    if (d.attachments.length) payload.attachments = d.attachments.map(a => ({ ...a }));
    try {
      if (decisionOpen && d.decisionChoice) {
        const choice = d.decisionChoice;
        await api.post(`/api/v1/decisions/${encodeURIComponent(decision.id)}/answer`, { ...payload, answer: choice });
        await loadOverview();
        resetDraftContent();
        state.versionTab = 'decision';
        refreshVersionDetail();
        syncHeaderStatus();
        updateNavState();
        toast(`${decisionChoiceLabel(decision, choice)} recorded on ${w.title} ${v.label}`);
        const feed = $('#feedbackFeed');
        if (feed) feed.scrollTop = feed.scrollHeight;
        return;
      }
      const res = await api.post(`/api/v1/versions/${encodeURIComponent(versionIdFor(w, v))}/feedback/entries`, payload);
      if (res && res.version) {
        const idx = w.versions.findIndex(x => x.label === v.label);
        if (idx >= 0) w.versions[idx] = res.version;
      }
      resetDraftContent();
      state.versionTab = decision ? 'decision' : 'feedback';
      refreshVersionDetail();
      syncHeaderStatus();
      renderSideWorks();
      updateNavState();
      toast(`Feedback saved to ${w.title} ${v.label}`);
      const feed = $('#feedbackFeed');
      if (feed) feed.scrollTop = feed.scrollHeight;
    } catch (err) {
      toast(`${decisionOpen && d.decisionChoice ? 'Answer' : 'Feedback'} failed: ${err.message}`);
    }
  }
  function railFindingsDisclosure(w, v) {
    const all = (v.findings || []).filter(f => f.state !== 'dismissed');
    const open = all.filter(f => f.state !== 'resolved');
    const resolved = all.filter(f => f.state === 'resolved').sort((a, b) => (SEV_ORDER[a.severity] ?? 9) - (SEV_ORDER[b.severity] ?? 9));
    const ordered = [...open, ...resolved];
    return `<details class="rail-findings" ${state.findingOpen ? 'open' : ''}>
      <summary>${icon('alert')} Findings <span class="tab-count">${open.length} open</span></summary>
      <div class="rail-findings-body">
        ${ordered.length ? `<div class="finding-list">${ordered.map(f => findingItem(f, state.findingOpen === f.id)).join('')}</div>` : `<p class="muted">No findings on this exact version.</p>`}
        <button class="btn btn-sm" type="button" data-action="add-finding" data-work="${esc(w.id)}" data-version="${esc(v.label)}">${icon('plus')} Add finding</button>
      </div>
    </details>`;
  }
  function deliveryDetailsHtml(d, v) {
    const t = decisionTemplate(d.template);
    const answered = d.status === 'answered';
    return `<details class="delivery-details">
      <summary>${icon('spark')} Delivery &amp; provenance <small>${esc(d.hubAsk ? 'Hub · ' + d.hubAsk : 'Not sent to Hub')}</small></summary>
      <div class="delivery-body">
        <dl class="dm-meta">
          <div><dt>Hub ask</dt><dd><span class="mono">${esc(d.hubAsk || 'not delivered')}</span>${d.sentAt ? ` · ${esc(d.sentAt)}` : ''}</dd></div>
          <div><dt>Hub state</dt><dd><span class="mono">${esc(d.hubState || (d.hubAsk ? 'unknown' : 'not delivered'))}</span></dd></div>
          <div><dt>Template</dt><dd>${esc(t.label)}</dd></div>
          <div><dt>Packet</dt><dd class="mono">${esc(d.packet || '—')}</dd></div>
          <div><dt>Fidelity</dt><dd>${esc(d.fidelity || '—')}</dd></div>
        </dl>
        <div class="delivery-actions">
          ${!answered && !d.hubAsk ? `<button class="btn btn-sm" type="button" data-action="send-decision" data-decision="${esc(d.id)}">${icon('spark')} Deliver through Hub</button>` : ''}
          ${!answered && d.hubAsk && d.hubAsk !== 'dry-run' ? `<button class="btn btn-sm" type="button" data-action="sync-decision" data-decision="${esc(d.id)}">${icon('refresh')} Sync answer</button>` : ''}
          <button class="btn btn-sm" type="button" data-action="open-decision-page" data-decision="${esc(d.id)}">${icon('image')} Hub page preview</button>
        </div>
        <p class="dm-note">Web Studio owns the ask and exact-version record. When used, Notification Hub handles delivery and receipts; answers write back to ${esc(v.label)} feedback and status.</p>
      </div>
    </details>`;
  }
  function askCardHtml(w, v, d) {
    const answered = d.status === 'answered';
    const t = decisionTemplate(d.template);
    const opt = answered ? decisionOption(d, d.answer) : null;
    return `<section class="ask-card" aria-label="Decision ask">
      <div class="ask-kicker">
        <span class="chip chip-primary"><span class="dot"></span>Decision ask</span>
        ${answered ? '<span class="chip chip-success"><span class="dot"></span>Answered</span>' : ''}
        <span class="ask-meta">${esc(t.label)}${d.compareLabel ? ' · vs ' + esc(d.compareLabel) : ''}</span>
      </div>
      <h3 class="ask-question">${esc(d.question)}</h3>
      <div class="ask-rec"><span>Recommendation</span><p>${esc(d.recommendation)}</p></div>
      ${d.rationale ? `<p class="ask-rationale">${esc(d.rationale)}</p>` : ''}
      ${answered ? `<div class="ask-answer"><span>Answer</span><b>${esc(opt ? opt.label : decisionAnswerLabel(d))}</b>${d.answeredAt ? `<small>${esc(d.answeredAt)}</small>` : ''}</div>` : ''}
      ${deliveryDetailsHtml(d, v)}
    </section>`;
  }
  function composerHtml(w, v, decision) {
    const draft = state.feedbackDraft;
    const answered = decision && decision.status === 'answered';
    const decisionOpen = Boolean(decision && !answered);
    const metaHtml = composerMetaHtml(draft, v);
    const canSend = composerHasContent(draft, decisionOpen);
    const verdictLabel = draft.verdict ? `Verdict <b>${esc(draft.verdict)}</b>` : 'Verdict <small>optional</small>';
    const ratingsCount = Object.keys(draft.ratings || {}).length;
    const selected = decisionOpen && draft.decisionChoice ? decisionOption(decision, draft.decisionChoice) : null;
    const answerRow = decisionOpen ? `<div class="answer-row" role="group" aria-label="Decision answer">
        <span class="answer-label">Answer</span>
        ${(decision.options || []).map(o => {
          const on = draft.decisionChoice === o.key;
          return `<button type="button" class="answer-pill ${on ? 'active' : ''}" data-action="set-draft-decision" data-answer="${esc(o.key)}" aria-pressed="${on}" title="${esc(o.effect)}">${esc(o.label)}</button>`;
        }).join('')}
      </div>` : '';
    const verdictControl = decisionOpen ? '' : `<div class="verdict-wrap">
        <button class="ca-btn verdict-btn" type="button" data-action="toggle-verdict-menu" aria-expanded="${draft.verdictOpen}">${verdictLabel}</button>
        <div class="verdict-menu" id="verdictMenu" ${draft.verdictOpen ? '' : 'hidden'}>
          ${VERDICT_META.map(([val]) => `<button type="button" class="${draft.verdict === val ? 'is-selected' : ''}" data-action="set-draft-verdict" data-verdict="${esc(val)}" aria-pressed="${draft.verdict === val}"><span class="vdot ${val === 'Approve' ? 'approve' : val === 'Promising' ? 'promising' : 'needs'}"></span>${esc(val)}</button>`).join('')}
        </div>
      </div>`;
    const placeholder = decisionOpen ? 'Write your answer, or draw on the preview…' : (decision ? 'Add a follow-up note…' : 'Write a note, or draw on the preview…');
    const footText = decisionOpen
      ? (selected ? selected.effect : `Choose an answer, or just leave a note. Saved to ${w.title} ${v.label}.`)
      : `Verdict and ratings are optional. Saved to ${w.title} ${v.label}.`;
    return `<div class="rail-composer" id="feedbackComposer">
        <div class="composer-meta" id="composerMeta" ${metaHtml ? '' : 'hidden'}>${metaHtml}</div>
        <div class="ratings-panel" id="ratingsPanel" ${draft.ratingOpen ? '' : 'hidden'}>${ratingsPanelHtml(draft)}</div>
        <div class="composer-box ${metaHtml ? 'has-draft' : ''}" data-composer>
          ${answerRow}
          <textarea id="feedbackComposerInput" rows="1" placeholder="${esc(placeholder)}" aria-label="Review message">${esc(draft.body || '')}</textarea>
          <div class="composer-actions">
            <div class="composer-left">
              <button class="ca-btn" type="button" data-action="pick-feedback-attachments" title="Attach a file" aria-label="Attach a file">${icon('paperclip')}</button>
              <input id="feedbackAttachInput" type="file" multiple hidden />
              ${verdictControl}
              <button class="ca-btn ratings-btn ${draft.ratingOpen ? 'active' : ''}" type="button" data-action="toggle-ratings-panel" aria-expanded="${draft.ratingOpen}">Ratings <small>${ratingsCount ? `${ratingsCount} set` : 'optional'}</small></button>
            </div>
            <div class="composer-right">
              <span class="send-hint">⏎</span>
              <button class="send-btn" type="button" data-action="send-feedback-entry" aria-label="${decisionOpen ? 'Send decision answer' : 'Send feedback'}" ${canSend ? '' : 'disabled'}>${icon('arrowUp')}</button>
            </div>
          </div>
        </div>
        <p class="composer-foot" id="composerFoot">${esc(footText)}</p>
      </div>`;
  }
  function reviewThreadPanel(w, v, decision) {
    const entries = (v.feedback && v.feedback.entries) || [];
    const labels = markupNumberMap(v);
    const image = isImageVersion(v);
    const showFindings = Boolean(decision || image);
    const empty = decision && decision.status !== 'answered'
      ? `${icon('spark')}<b>No feedback yet</b><p>Choose an answer above, or add a note, drawing, rating or file first.</p>`
      : `${icon('spark')}<b>No feedback yet</b><p>Write a note, draw on the preview, or attach a file. Any one of those is enough.</p>`;
    return `<div class="feedback-detail review-thread">
      <div class="rail-panel-head">
        <div><span class="rail-eyebrow">${decision ? 'Decision' : 'Feedback'}</span><h2>Review thread</h2></div>
        <div class="rail-head-actions">
          <span class="rail-meta">${entries.length} ${entries.length === 1 ? 'entry' : 'entries'}</span>
          <button class="icon-btn tiny" type="button" data-action="export-feedback" data-work="${esc(w.id)}" data-version="${esc(v.label)}" title="Export feedback JSON" aria-label="Export feedback JSON">${icon('code')}</button>
        </div>
      </div>
      ${decision ? askCardHtml(w, v, decision) : `<p class="rail-lede">A lightweight conversation attached to ${esc(v.label)}. Draw on the preview, add a note, or just leave a mark — verdict is optional.</p>`}
      ${showFindings ? railFindingsDisclosure(w, v) : ''}
      <div class="feed" id="feedbackFeed" aria-live="polite">
        ${entries.length ? entries.map(e => feedbackEntryHtml(w, v, e, labels)).join('') : `<div class="feed-empty">${empty}</div>`}
      </div>
      ${composerHtml(w, v, decision)}
    </div>`;
  }
  function feedbackTab(w, v) {
    return reviewThreadPanel(w, v, null);
  }
  function bindRatingInputs() {
    $$('[data-draft-rating]').forEach(input => {
      if (input.dataset.bound === '1') return;
      input.dataset.bound = '1';
      input.addEventListener('input', () => {
        const key = input.dataset.draftRating;
        const val = Number(input.value);
        state.feedbackDraft.ratings[key] = val;
        const out = $(`[data-draft-rating-output="${key}"]`);
        if (out) out.textContent = String(val);
        const row = input.closest('.rating-row');
        if (row) row.classList.add('has-value');
        input.style.setProperty('--fill', Math.round(((val - 1) / 9) * 100) + '%');
        const toggle = $('[data-action="toggle-ratings-panel"]');
        if (toggle) {
          const count = Object.keys(state.feedbackDraft.ratings).length;
          toggle.innerHTML = `Ratings <small>${count ? `${count} set` : 'optional'}</small>`;
        }
        updateComposerMeta();
        updateSendState();
      });
    });
  }
  function setupFeedbackTools() {
    setupPreviewCanvas();
    if (state.versionTab !== 'feedback' && state.versionTab !== 'decision') return;
    bindRatingInputs();
    const input = $('#feedbackComposerInput');
    if (input) {
      input.value = state.feedbackDraft.body || '';
      autoGrowComposer();
      input.addEventListener('input', () => {
        state.feedbackDraft.body = input.value;
        autoGrowComposer();
        updateSendState();
      });
      input.addEventListener('keydown', (e) => {
        if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); sendFeedbackEntry(); }
      });
    }
    const attach = $('#feedbackAttachInput');
    if (attach) attach.addEventListener('change', () => {
      if (attach.files && attach.files.length) uploadFeedbackAttachments(attach.files);
      attach.value = '';
    });
    updateSendState();
  }
  function formatKbValue(v) {
    const n = Number(v) || 0;
    if (n >= 1024) return (n / 1024).toFixed(1) + ' MB';
    return Math.round(n) + ' KiB';
  }
  function resultsMetricConfigs(w) {
    const asc = sortedVersionsAsc(w);
    const hasLh = asc.some(x => x.metrics && x.metrics.lighthouse && x.metrics.lighthouse.available && x.metrics.desktop && x.metrics.desktop.perf != null);
    const configs = {
      lcp: {
        key: 'lcp', label: 'LCP · desktop', sub: 'measured by Chromium capture',
        get: x => x.metrics && x.metrics.desktop ? Number(x.metrics.desktop.lcp) : null,
        format: v => Number(v).toFixed(2) + 's', axisMin: 2.5,
        status: v => v <= 2.5 ? { cls: 'good', text: 'Good' } : v <= 4 ? { cls: 'watch', text: 'Watch' } : { cls: 'bad', text: 'Poor' }
      },
      js: {
        key: 'js', label: 'JS payload', sub: 'Rive runtime + page scripts',
        get: x => x.metrics ? Number(x.metrics.jsKb) : null,
        format: formatKbValue, axisMin: 250,
        status: v => v <= 250 ? { cls: 'good', text: 'Good' } : v <= 1024 ? { cls: 'watch', text: 'Watch' } : { cls: 'bad', text: 'Over budget' }
      },
      weight: {
        key: 'weight', label: 'Page weight', sub: 'transfer size, desktop',
        get: x => x.metrics ? Number(x.metrics.weightKb) : null,
        format: formatKbValue, axisMin: 3072,
        status: v => v <= 3072 ? { cls: 'good', text: 'Good' } : v <= 5120 ? { cls: 'watch', text: 'Watch' } : { cls: 'bad', text: 'Over budget' }
      }
    };
    if (hasLh) {
      configs.perf = {
        key: 'perf', label: 'Lighthouse · desktop', sub: 'category score when Lighthouse is available',
        get: x => x.metrics && x.metrics.desktop && x.metrics.desktop.perf != null ? Number(x.metrics.desktop.perf) : null,
        format: v => String(Math.round(v)), axisMin: 100,
        status: v => v >= 90 ? { cls: 'good', text: 'Good' } : v >= 50 ? { cls: 'watch', text: 'Watch' } : { cls: 'bad', text: 'Poor' }
      };
    }
    return configs;
  }
  function resultsChartSvg(asc, v, cfg) {
    const points = asc.map(x => ({ label: x.label, val: cfg.get(x) })).filter(p => p.val != null && Number.isFinite(p.val));
    if (!points.length) return `<div class="finding-empty"><b>No ${esc(cfg.label)} data yet</b><p>Run capture on this version.</p></div>`;
    const vals = points.map(p => p.val);
    const max = Math.max(cfg.axisMin || 0, ...vals) * 1.15 || 1;
    const W = 600, H = 210, L = 44, R = 16, T = 18, B = 28;
    const xAt = i => points.length <= 1 ? L + (W - L - R) / 2 : L + (i * (W - L - R)) / (points.length - 1);
    const yAt = val => T + (H - T - B) * (1 - val / max);
    const grid = [0, 0.25, 0.5, 0.75, 1].map(t => {
      const y = T + (H - T - B) * t;
      const val = max - max * t;
      return `<line class="grid-line" x1="${L}" y1="${y.toFixed(1)}" x2="${W - R}" y2="${y.toFixed(1)}"/><text class="axis-label" x="${L - 8}" y="${(y + 3).toFixed(1)}" text-anchor="end">${esc(cfg.format(val))}</text>`;
    }).join('');
    const xlabels = points.map((p, i) => `<text class="axis-label ${p.label === v.label ? 'axis-current' : ''}" x="${xAt(i).toFixed(1)}" y="${H - 8}" text-anchor="middle">${esc(p.label)}</text>`).join('');
    const coords = points.map((p, i) => [xAt(i), yAt(p.val)]);
    const dLine = coords.map((pt, i) => `${i ? 'L' : 'M'}${pt[0].toFixed(1)} ${pt[1].toFixed(1)}`).join(' ');
    const dArea = `${dLine} L${coords[coords.length - 1][0].toFixed(1)} ${H - B} L${coords[0][0].toFixed(1)} ${H - B} Z`;
    const currentIdx = points.findIndex(p => p.label === v.label);
    const guide = currentIdx >= 0 ? `<line class="current-guide" x1="${coords[currentIdx][0].toFixed(1)}" y1="${T}" x2="${coords[currentIdx][0].toFixed(1)}" y2="${H - B}"/>` : '';
    const pointsHtml = points.map((p, i) => {
      const cur = i === currentIdx;
      return `<circle class="dot ${cur ? 'dot-current' : ''}" cx="${coords[i][0].toFixed(1)}" cy="${coords[i][1].toFixed(1)}" r="${cur ? 4.8 : 3.4}"><title>${esc(p.label)} · ${esc(cfg.label)} ${esc(cfg.format(p.val))}</title></circle>${cur ? `<text class="value-tag value-current" x="${coords[i][0].toFixed(1)}" y="${(coords[i][1] - 12).toFixed(1)}" text-anchor="middle">${esc(cfg.format(p.val))}</text>` : ''}`;
    }).join('');
    const desc = points.map(p => `${p.label}: ${cfg.format(p.val)}`).join('; ');
    return `<svg class="results-chart-svg animate" viewBox="0 0 ${W} ${H}" role="img" aria-label="${esc(cfg.label)} across versions. ${esc(desc)}">
      <defs><linearGradient id="resultsAreaGrad" x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stop-color="var(--primary)" stop-opacity=".24"/><stop offset="100%" stop-color="var(--primary)" stop-opacity="0"/></linearGradient></defs>
      ${grid}${xlabels}${guide}
      <path class="chart-area" d="${dArea}" fill="url(#resultsAreaGrad)"/>
      <path class="results-line" d="${dLine}" pathLength="1"/>
      ${pointsHtml}
    </svg>`;
  }
  function resultsFindingsHtml(w, v) {
    const all = (v.findings || []).filter(f => f.state !== 'dismissed');
    const open = all.filter(f => f.state !== 'resolved');
    const ordered = [...open, ...all.filter(f => f.state === 'resolved')];
    return `<section class="results-findings">
      <div class="results-findings-head">
        <div><span class="rail-eyebrow">Findings</span><h3>${open.length ? 'Open findings' : 'Findings'}</h3></div>
        <div class="rf-actions"><span class="rail-meta">${open.length} open</span><button class="btn btn-sm" type="button" data-action="add-finding" data-work="${esc(w.id)}" data-version="${esc(v.label)}">${icon('plus')} Add finding</button></div>
      </div>
      ${ordered.length ? `<div class="finding-list">${ordered.map(f => findingItem(f, state.findingOpen === f.id)).join('')}</div>` : `<div class="finding-empty">${icon('checkCircle')}<b>No findings yet</b><p>Capture evidence or add the first finding to start the review.</p></div>`}
    </section>`;
  }
  function resultsTab(w, v) {
    if (isImageVersion(v)) {
      return `<div class="results-panel">
        <div class="rail-panel-head"><div><span class="rail-eyebrow">Results</span><h2>Measured evidence</h2></div><span class="rail-meta">image asset</span></div>
        <div class="image-evidence-card">
          <span class="ie-icon" aria-hidden="true">${icon('image')}</span>
          <h3>Image asset evidence</h3>
          <p>${esc(v.label)} is a noninteractive image (${esc(v.imageDims || 'source asset')}). Browser capture — Lighthouse and DOM checks — does not apply. Findings, feedback markups, Inputs provenance and operator decisions still bind to this exact version.</p>
          <div class="ie-grid">
            <div><span>Asset</span><b class="mono">${esc(v.preview || '—')}</b></div>
            <div><span>Dimensions</span><b>${esc(v.imageDims || '—')}</b></div>
            <div><span>Browser capture</span><b>Not applicable</b></div>
            <div><span>Reviewable</span><b>Findings · markups · decisions</b></div>
          </div>
          <div class="ie-actions">
            <button class="btn btn-sm" type="button" data-action="new-version" data-work="${esc(w.id)}">${icon('plus')} Upload image</button>
            <button class="btn btn-sm" type="button" data-action="new-decision" data-work="${esc(w.id)}" data-version="${esc(v.label)}">${icon('spark')} Request decision</button>
          </div>
        </div>
        ${resultsFindingsHtml(w, v)}
      </div>`;
    }
    if (!v.metrics) {
      return `<div class="results-panel">
        <div class="rail-panel-head"><div><span class="rail-eyebrow">Results</span><h2>Capture evidence for ${esc(v.label)}</h2></div></div>
        <div class="metrics-empty">
          <div class="metrics-empty-visual">${proofLens()}</div>
          <div class="metrics-empty-copy">
            <p>One run binds measured Web Vitals, payload budgets, geometry/content checks and a screenshot to this exact version snapshot.</p>
            <ul class="capture-list">
              <li>${icon('check')} Desktop, mobile and narrow viewports in headless Chromium</li>
              <li>${icon('check')} LCP, FCP, CLS, long tasks, JS/CSS/font/image bytes</li>
              <li>${icon('check')} Overflow, tap targets, placeholder copy, reduced-motion, assets</li>
            </ul>
            <button class="btn btn-primary" type="button" data-action="run-capture" data-work="${esc(w.id)}" data-version="${esc(v.label)}" ${state.capture.running ? 'disabled' : ''}>${icon('capture')}<span data-capture-label>${state.capture.running ? 'Capturing…' : 'Run capture'}</span></button>
          </div>
        </div>
        ${resultsFindingsHtml(w, v)}
      </div>`;
    }
    const asc = sortedVersionsAsc(w);
    const configs = resultsMetricConfigs(w);
    const metricKey = configs[state.metricChart] ? state.metricChart : 'lcp';
    const cfg = configs[metricKey];
    const cur = cfg.get(v);
    const status = cur == null ? { cls: 'watch', text: 'Not measured' } : cfg.status(cur);
    const checks = checksFor(v);
    const overflowCheck = checks.find(c => /overflow/i.test(c.label));
    const overflowText = !overflowCheck ? '—' : overflowCheck.status === 'pass' ? 'none' : overflowCheck.note || 'check';
    const lh = v.metrics.lighthouse || {};
    const budgets = budgetsFor(v);
    const checksHtml = checks.length ? checks.map(c => `<div class="check-row"><span>${esc(c.label)}</span><b class="${c.status === 'pass' ? 'ok' : c.status === 'info' ? 'muted' : c.status === 'bad' ? 'bad' : 'warn'}">${esc(c.note)}</b></div>`).join('') : '<p class="muted">No checks recorded.</p>';
    const budgetsHtml = budgets.map(b => `<div class="budget-row"><div class="budget-top"><span>${esc(b.label)}</span><span class="mono">${esc(b.value)}</span></div><div class="budget-track"><span class="budget-fill ${b.status === 'bad' ? 'bad' : b.status === 'warn' ? 'warn' : ''}" style="width:${b.pct}%"></span></div></div>`).join('');
    const tabs = Object.values(configs).map(c => `<button type="button" class="${c.key === metricKey ? 'active' : ''}" data-action="set-metric-chart" data-metric="${c.key}" aria-pressed="${c.key === metricKey}">${esc(c.key === 'weight' ? 'Weight' : c.key === 'perf' ? 'Perf' : c.key.toUpperCase())}</button>`).join('');
    return `<div class="results-panel">
      <div class="rail-panel-head">
        <div><span class="rail-eyebrow">Results</span><h2>Measured evidence</h2></div>
        <span class="rail-meta">captured ${esc(v.capture ? v.capture.ranAt : 'just now')}</span>
      </div>
      <div class="results-hero">
        <div>
          <div class="results-stat-label">${esc(cfg.label)}</div>
          <div class="results-stat-value">${cur == null ? '—' : esc(cfg.format(cur))}</div>
          <div class="results-stat-sub"><span class="status-dot ${status.cls}"></span>${esc(status.text)} · <span>${esc(cfg.sub)}</span></div>
        </div>
        <div class="results-rive" aria-hidden="true">${riveSignal(true)}<span>capture signal</span></div>
      </div>
      <div class="results-chart-card">
        <div class="results-chart-head">
          <div><b>Across versions</b><small>Exact snapshots of ${esc(w.title)}</small></div>
          <div class="seg metric-seg" role="group" aria-label="Metric">${tabs}</div>
        </div>
        ${resultsChartSvg(asc, v, cfg)}
      </div>
      <div class="results-strip">
        <div><span>Mobile LCP</span><b>${Number(v.metrics.mobile.lcp).toFixed(2)}s</b></div>
        <div><span>JS payload</span><b class="${v.metrics.jsKb > 250 ? 'watch' : ''}">${esc(formatKbValue(v.metrics.jsKb))}</b></div>
        <div><span>Overflow</span><b>${esc(overflowText)}</b></div>
      </div>
      <details class="results-disclosure">
        <summary><span>Evidence details</span><small>${checks.length} checks · budgets · ${lh.available ? 'Lighthouse available' : 'Lighthouse unavailable'}</small></summary>
        <div class="results-disclosure-body">
          <div class="results-checks">${checksHtml}</div>
          <div class="results-budgets">${budgetsHtml}</div>
          <p class="results-note">${icon('spark')} ${esc(lh.available ? (v.metrics.measuredBy || 'Lighthouse scores available.') : (lh.reason || 'Lighthouse scores unavailable; measured Web Vitals above are from the browser capture.'))}</p>
        </div>
      </details>
      ${resultsFindingsHtml(w, v)}
    </div>`;
  }
  function decisionTab(w, v, d) {
    return reviewThreadPanel(w, v, d);
  }
  function shellTabLabel(v) {
    const regions = shellRegions(v);
    return regions.includes('sidebar') ? 'What changed' : 'Shell';
  }
  function shellTab(w, v) {
    const regions = shellRegions(v);
    return `<div class="shell-tab">
      ${regions.map(r => {
        const h = r === 'topbar' || r === 'nav' ? 132 : 380;
        return `<section class="shell-region" data-region="${esc(r)}">
          <div class="shell-region-body"><iframe class="shell-frame" data-shell-region="${esc(r)}" sandbox="allow-scripts" referrerpolicy="no-referrer" style="height:${h}px" title="${esc(`${w.title} ${v.label} ${r} layer`)}"></iframe></div>
        </section>`;
      }).join('')}
    </div>`;
  }
  function detailTabsHtml(w, v) {
    const decision = decisionForVersion(w, v);
    const image = isImageVersion(v);
    const shell = !image && hasShell(v) ? `<button class="tab-btn ${state.versionTab === 'shell' ? 'active' : ''}" type="button" role="tab" aria-selected="${state.versionTab === 'shell'}" data-action="set-version-tab" data-tab="shell">${shellTabLabel(v)}</button>` : '';
    const tab = (id, label, badge) => `<button class="tab-btn ${state.versionTab === id ? 'active' : ''}" type="button" role="tab" aria-selected="${state.versionTab === id}" data-action="set-version-tab" data-tab="${id}">${label}${badge || ''}</button>`;
    if (decision) {
      return `<div class="detail-tabs" id="detailTabs" role="tablist" aria-label="Decision views">
        ${tab('input', 'Input')}
        ${tab('decision', 'Decision')}
        ${shell}
      </div>`;
    }
    const entries = (v.feedback.entries || []).length;
    if (image) {
      return `<div class="detail-tabs" id="detailTabs" role="tablist" aria-label="Version views">
        ${tab('input', 'Input')}
        ${tab('feedback', 'Feedback', entries ? `<span class="tab-count">${entries}</span>` : '')}
      </div>`;
    }
    const open = openFindings(v).length;
    return `<div class="detail-tabs" id="detailTabs" role="tablist" aria-label="Version views">
      ${tab('input', 'Input')}
      ${tab('results', 'Results', open ? '<span class="tab-dot"></span>' : '')}
      ${tab('feedback', 'Feedback', entries ? `<span class="tab-count">${entries}</span>` : '')}
      ${shell}
    </div>`;
  }
  function detailBodyHtml(w, v) {
    const decision = decisionForVersion(w, v);
    if (state.versionTab === 'shell' && hasShell(v)) return shellTab(w, v);
    if (decision) {
      return state.versionTab === 'input' ? inputsTab(w, v) : decisionTab(w, v, decision);
    }
    if (state.versionTab === 'input') return inputsTab(w, v);
    if (isImageVersion(v)) return feedbackTab(w, v);
    if (state.versionTab === 'feedback') return feedbackTab(w, v);
    return resultsTab(w, v);
  }
  function previewEmptyHtml(v) {
    return `<div class="preview-empty">
      <span class="preview-empty-icon" aria-hidden="true">${icon('layout')}</span>
      <b>No live preview for ${esc(v.label)}</b>
      <p>Register a served HTML entry to inspect this version here. Capture and review still attach to the exact version.</p>
    </div>`;
  }
  function appliedRailWidth() {
    const defaultW = state.versionTab === 'results' ? 452 : state.versionTab === 'decision' ? 412 : 390;
    const max = Math.max(320, window.innerWidth - 360);
    return clamp(state.railWidth || defaultW, 320, Math.min(620, max));
  }
  function applyRailWidthLive() {
    const ws = $('#versionWs');
    if (!ws) return;
    if (state.railWidth) ws.style.setProperty('--rail-w', clamp(state.railWidth, 320, Math.min(620, Math.max(320, window.innerWidth - 360))) + 'px');
    else ws.style.removeProperty('--rail-w');
    renderCanvasOverlay();
  }
  function toolDockHtml() {
    const tool = (id, iconName, title) => `<button class="tool-btn ${state.drawTool === id ? 'active' : ''}" type="button" data-action="set-draw-tool" data-tool="${id}" aria-pressed="${state.drawTool === id}" title="${title}">${icon(iconName)}</button>`;
    return `<div class="tool-dock" role="toolbar" aria-label="Annotation tools">
      ${tool('select', 'cursor', 'Interact with preview')}
      ${tool('pin', 'pin', 'Comment pin')}
      ${tool('pen', 'pen', 'Draw freehand')}
      ${tool('box', 'box', 'Box an area')}
      ${tool('arrow', 'arrowAnnotate', 'Arrow')}
      <span class="dock-sep"></span>
      <div class="colors" role="group" aria-label="Annotation color">
        ${MARKUP_COLORS.map(([c, label]) => `<button class="color-dot ${state.markupColor === c ? 'active' : ''}" type="button" data-action="set-markup-color" data-color="${c}" style="--c:${c}" aria-label="${label} annotation" aria-pressed="${state.markupColor === c}"></button>`).join('')}
      </div>
      <span class="dock-sep"></span>
      <button class="tool-btn" type="button" data-action="undo-draft-markup" title="Undo draft annotation">${icon('rotate')}</button>
      <button class="tool-btn" type="button" data-action="clear-draft-markups" title="Clear draft annotations">${icon('close')}</button>
    </div>`;
  }
  function previewCanvasHtml(w, v) {
    const preset = state.preset;
    const image = isImageVersion(v);
    const path = v.preview || 'No entry path';
    const canShow = Boolean(v.preview);
    const openHref = canShow ? (image ? v.preview : `preview-view.html?path=${encodeURIComponent(v.preview)}&title=${encodeURIComponent(`${w.title} ${v.label}`)}`) : '';
    const toolsHtml = `<div class="seg" role="group" aria-label="Preview viewport width">
        ${[['fit', 'Fit'], ['390', '390'], ['768', '768'], ['1280', '1280']].map(([val, label]) => `<button type="button" class="${preset === val ? 'active' : ''}" data-action="set-preset" data-preset="${val}" ${canShow ? '' : 'disabled'}>${label}</button>`).join('')}
      </div>
      ${image ? '' : `<button class="icon-btn" type="button" data-action="preview-reload" aria-label="Reload preview" title="Reload preview" ${canShow ? '' : 'disabled'}>${icon('refresh')}</button>`}
      ${canShow ? `<a class="icon-btn" href="${esc(openHref)}" target="_blank" rel="noopener" aria-label="Open preview in new tab" title="Open ${image ? 'image' : 'preview'} in new tab">${icon('external')}</a>` : `<span class="icon-btn" aria-hidden="true" style="opacity:.35">${icon('external')}</span>`}`;
    const stageInner = `${canShow && !image ? '<div class="preview-loader active" id="previewLoader" aria-hidden="true"></div>' : ''}
        <div class="preview-inner ${image ? 'preview-inner-image' : ''}">
          ${canShow
            ? image
              ? `<div class="preview-frame preview-frame-image board"><img id="previewImage" class="preview-image" src="${esc(v.preview)}" alt="${esc(`${w.title} ${v.label} image asset`)}" /><div class="canvas-overlay" id="canvasOverlay"><svg id="canvasMarkerLayer" aria-hidden="true"></svg></div></div>`
              : `<div class="preview-frame board"><iframe id="previewFrame" data-preview="${esc(v.preview)}" title="${esc(`${w.title} ${v.label} live HTML preview`)}" sandbox="allow-scripts" referrerpolicy="no-referrer"></iframe><div class="canvas-overlay" id="canvasOverlay"><svg id="canvasMarkerLayer" aria-hidden="true"></svg></div></div>`
            : previewEmptyHtml(v)}
        </div>
        ${canShow ? toolDockHtml() : ''}
        ${canShow ? '<div class="canvas-hint" id="canvasHint">Draw directly on the preview. Switch to the pointer to interact with the page.</div>' : ''}`;
    const footLeft = image ? `Image asset · noninteractive${v.imageDims ? ' · ' + esc(v.imageDims) : ''}` : (canShow ? 'Sandboxed HTML · scripts + WASM' : 'No served entry');
    return `<section class="canvas-panel" aria-label="${image ? 'Image preview' : 'Live preview'} and annotation canvas">
      <div class="canvas-toolbar preview-toolbar">
        <div class="preview-id">
          ${icon(image ? 'image' : 'monitor')}
          <span class="preview-label">${image ? 'Image' : 'Preview'}</span>
          <span class="preview-path mono">${esc(path)}</span>
        </div>
        <div class="preview-tools">${toolsHtml}</div>
      </div>
      <div class="canvas-stage preview-stage" id="previewStage" data-preset="${esc(preset)}" data-tool="${esc(state.drawTool)}">${stageInner}</div>
      <div class="preview-foot"><span>${footLeft}</span><span id="previewViewport">—</span></div>
    </section>`;
  }
  function viewVersion(w, v) {
    const railW = appliedRailWidth();
    const decision = decisionForVersion(w, v);
    const captureRunningHere = state.capture.running && state.capture.workId === w.id && state.capture.versionLabel === v.label;
    const captureCompleteHere = state.capture.completeAt && !state.capture.running && state.capture.workId === w.id && state.capture.versionLabel === v.label;
    const stripVisible = captureRunningHere || captureCompleteHere;
    const captureLabel = state.capture.running ? 'Capturing…' : 'Run capture';
    return `<div class="version-page canvas-desk" data-tab="${esc(state.versionTab)}">
      <header class="vhead">
        <div class="vhead-top">
          ${breadcrumb([{ label: 'Reviews', href: '#/reviews' }, { label: w.title, href: `#/work/${w.id}` }, { label: v.label }])}
          <div class="vhead-actions">
            <a class="btn btn-sm" href="#/commission/${esc(w.id)}/${esc(v.label)}">Request version</a>
            ${decision
              ? `${w.versions.length > 1 ? `<a class="btn btn-sm" href="#/work/${esc(w.id)}/compare">${icon('compare')} Compare</a>` : ''}`
              : `<button class="btn btn-sm" type="button" data-action="new-decision" data-work="${esc(w.id)}" data-version="${esc(v.label)}">${icon('spark')} Request decision</button>
                 ${w.versions.length > 1 ? `<a class="btn btn-sm" href="#/work/${esc(w.id)}/compare">${icon('compare')} Compare</a>` : ''}
                 ${isImageVersion(v)
                   ? `<button class="btn btn-primary btn-sm" type="button" data-action="new-version" data-work="${esc(w.id)}">${icon('plus')} Upload image</button>`
                   : `<button class="btn btn-primary btn-sm" type="button" data-action="run-capture" data-work="${esc(w.id)}" data-version="${esc(v.label)}" ${state.capture.running ? 'disabled' : ''}>${icon('capture')}<span data-capture-label>${captureLabel}</span></button>`}`}
          </div>
        </div>
        <div class="vhead-main">
          <div class="vhead-title-wrap">
            <div class="vhead-title">
              <h1>${esc(w.title)}</h1>
              <span class="chip chip-muted mono">${esc(v.label)}</span>
              <span id="vhead-status">${decision ? decisionStatusChip(decision) : versionStatusChip(v)}</span>
            </div>
            <div class="meta-line">
              <span>${esc(workScope(w))}</span><span class="sep">·</span><span>${esc(w.formatLabel || 'HTML')}</span><span class="sep">·</span><span class="mono">${esc(w.target)}</span><span class="sep">·</span><span>${esc(v.date)} · ${esc(v.author)}</span>${isImageVersion(v) ? `<span class="sep">·</span><span class="mono">${esc(v.imageDims || 'image asset')}</span>` : ''}
            </div>
            <div class="vhead-notes">${esc(v.notes)}</div>
          </div>
          <div class="vhead-controls">
            <div class="version-switch" role="group" aria-label="Versions">
              ${quickVersions(w,v).map(x => `<a class="version-thumb ${x.label === v.label ? 'active' : ''}" href="#/work/${esc(w.id)}/${esc(x.label)}" ${x.label === v.label ? 'aria-current="page"' : ''} title="${esc(x.label)} · ${esc(x.notes)}">
                <span class="vt-image">${x.thumb ? `<img src="${esc(x.thumb)}" alt="" loading="lazy" />` : `<span class="vt-placeholder">${icon('layout')}</span>`}</span>
                <span class="vt-label">${esc(x.label)}</span>
              </a>`).join('')}
            </div>
            ${w.versions.length > 1 ? `<button type="button" class="btn btn-sm" data-action="find-version">${icon('search')} All ${w.versions.length} versions</button>` : ''}
            ${detailTabsHtml(w, v)}
          </div>
        </div>
        <div class="vhead-tabs">
          <div class="seg pane-switch" role="group" aria-label="Workspace pane">
            <button type="button" class="${state.mobilePane === 'detail' ? 'active' : ''}" data-action="set-mobile-pane" data-pane="detail">Details</button>
            <button type="button" class="${state.mobilePane === 'preview' ? 'active' : ''}" data-action="set-mobile-pane" data-pane="preview">Preview</button>
          </div>
        </div>
      </header>
      ${decision ? '' : `<div class="capture-strip ${stripVisible ? '' : 'hidden'}" id="capture-strip" role="status" aria-live="polite">
        ${riveSignal(captureRunningHere)}
        <span class="cs-text">${captureRunningHere ? `Capturing ${esc(v.label)}` : 'Capture complete'}</span>
        <span class="cs-detail">${captureRunningHere ? CAPTURE_STEPS[Math.min(state.capture.step, CAPTURE_STEPS.length - 1)][1] : `Metrics and checks saved to ${esc(v.label)}`}</span>
        <span class="cs-track"><span class="cs-fill" style="width:${captureRunningHere ? Math.round((state.capture.step / CAPTURE_STEPS.length) * 100) : 100}%"></span></span>
        <span class="cs-pct">${captureRunningHere ? Math.round((state.capture.step / CAPTURE_STEPS.length) * 100) : 100}%</span>
      </div>`}
      <div class="version-ws" id="versionWs" data-mobile-pane="${esc(state.mobilePane)}" style="${state.railWidth ? `--rail-w:${railW}px` : ''}">
        ${previewCanvasHtml(w, v)}
        <div class="resize-handle" id="resizeHandle" role="separator" aria-orientation="vertical" aria-label="Resize review panel" aria-valuemin="320" aria-valuemax="620" aria-valuenow="${railW}" tabindex="0" title="Drag to resize review panel · double-click to reset"></div>
        <aside class="review-rail detail-pane" aria-label="Version review">
          <div class="rail-scroll detail-body" id="detailBody" role="tabpanel">${detailBodyHtml(w, v)}</div>
        </aside>
      </div>
    </div>`;
  }
  function refreshVersionDetail() {
    const w = getWork(state.workId);
    const v = getVersion(w, state.versionLabel);
    if (!w || !v) return;
    const page = $('.version-page');
    if (page) page.dataset.tab = state.versionTab;
    const tabs = $('#detailTabs');
    if (tabs) tabs.outerHTML = detailTabsHtml(w, v);
    const body = $('#detailBody');
    if (body) body.innerHTML = detailBodyHtml(w, v);
    applyRailWidthLive();
    afterDetailRender();
  }
  function syncHeaderStatus() {
    const w = getWork(state.workId);
    const v = getVersion(w, state.versionLabel);
    const el = $('#vhead-status');
    if (!w || !v || !el) return;
    const decision = decisionForVersion(w, v);
    el.innerHTML = decision ? decisionStatusChip(decision) : versionStatusChip(v);
  }
  function afterDetailRender() {
    const w = getWork(state.workId);
    const v = getVersion(w, state.versionLabel);
    if (!w || !v) return;
    if (state.versionTab === 'results') {
      const root = $('#detailBody');
      const hasCanvas = root && root.querySelector('canvas.rive-canvas');
      if (hasCanvas) ensureRive().then(mountRiveNow);
    }
    setupPreviewCanvas();
    if (hasShell(v)) WebStudioShell.mount(v.preview, shellOverrideCss());
    if (state.versionTab === 'feedback' || state.versionTab === 'decision') setupFeedbackTools();
    $$('#detailBody video, .preview-empty video').forEach(vid => {
      if (prefersReducedMotion()) { try { vid.pause(); } catch (_) {} }
      else { try { const p = vid.play(); if (p && p.catch) p.catch(() => {}); } catch (_) {} }
    });
  }

  /* ---------- Sandboxed HTML preview loading (file-viewer pattern) ---------- */
  const previewCache = new Map();
  function previewDocumentHtml(html, path) {
    return window.WebStudioPreview.documentHtml(html, path);
  }
  async function fetchPreviewHtml(path, force = false) {
    let html = force ? null : previewCache.get(path);
    if (html == null) {
      const res = await fetch(path, { cache: 'no-store' });
      if (!res.ok) throw new Error('HTTP ' + res.status);
      html = await res.text();
      previewCache.set(path, html);
    }
    return html;
  }
  async function mountPreviewFrame(frame, path, force = false) {
    if (!frame || !path) return;
    frame.dataset.preview = path;
    const stage = frame.closest('.preview-stage');
    const loader = stage ? stage.querySelector('#previewLoader') : null;
    if (loader) loader.classList.add('active');
    const finish = () => {
      if (loader) loader.classList.remove('active');
      if (frame.id === 'previewFrame') syncPreviewViewportReadout();
    };
    try {
      const html = await fetchPreviewHtml(path, force);
      const liveShell = frame.id === 'previewFrame' && hasShell(getVersion(getWork(state.workId), state.versionLabel));
      frame.onload = () => {
        finish();
        if (liveShell && frame.isConnected) WebStudioShell.reconnect();
      };
      frame.srcdoc = previewDocumentHtml(liveShell ? WebStudioShell.inject(html) : html, path);
      setTimeout(finish, 3200);
    } catch (error) {
      console.warn('[preview] failed to load', path, error);
      finish();
      const foot = frame.closest('.canvas-panel') ? frame.closest('.canvas-panel').querySelector('.preview-foot span') : null;
      if (foot) foot.textContent = 'Preview could not be loaded';
    }
  }
  function mountComparePreviews(root = document) {
    root.querySelectorAll('.compare-pane iframe[data-preview]').forEach(frame => {
      if (frame.dataset.previewLoaded === '1') return;
      frame.dataset.previewLoaded = '1';
      mountPreviewFrame(frame, frame.dataset.preview);
    });
  }

  /* ---------- Review shell: render the agent's own layers, override only colors/typography ---------- */
  // A version's entry HTML may declare its own chrome with data-ws-region="topbar|sidebar|stage". Web
  // Studio keeps that HTML as the source of truth and shows the non-stage layers in a "Shell" tab,
  // overriding only colors and typography to fit its theme — never re-implementing the chrome.
  function shellRegions(v) {
    const list = (v && v.regions) || [];
    return list.filter(r => r && r !== 'stage');
  }
  function hasShell(v) { return Boolean(v?.preview && shellRegions(v).length); }
  function shellOverrideCss() {
    const cs = getComputedStyle(document.documentElement);
    const read = (name, fallback) => (cs.getPropertyValue(name) || '').trim() || fallback;
    const map = {
      '--ws-bg': read('--bg', '#f3f4f7'),
      '--ws-surface': read('--surface', '#ffffff'),
      '--ws-surface-muted': read('--surface-muted', '#f1f3f6'),
      '--ws-line': read('--border', '#e2e5eb'),
      '--ws-ink': read('--fg', '#0b1220'),
      '--ws-muted': read('--fg-muted', '#586579'),
      '--ws-accent': read('--primary', '#2c46e0'),
      '--ws-accent-soft': read('--primary-soft', '#edf0ff'),
      '--ws-font': read('--font-sans', 'Inter, system-ui, sans-serif'),
      '--ws-radius': read('--radius', '6px'),
    };
    const vars = Object.entries(map).map(([k, val]) => `${k}:${val};`).join('');
    // Carry Web Studio's own web font into the sandbox so the typography override is faithful even
    // though @font-face declared in the parent document does not cross into an iframe.
    const font = `@font-face{font-family:"Inter";src:url('${new URL('fonts/InterVariable.woff2', document.baseURI).href}') format('woff2');font-weight:100 900;font-style:normal;font-display:swap;}`;
    return `${font}:root{${vars}}html,body{background:var(--ws-bg);color:var(--ws-ink);font-family:var(--ws-font);margin:0;}`;
  }

  /* ---------- Preview interactions ---------- */
  function syncPreviewViewportReadout() {
    const el = $('#previewViewport');
    if (!el) return;
    const img = $('#previewImage');
    if (img) {
      const shown = Math.round(img.clientWidth);
      const nat = img.naturalWidth && img.naturalHeight ? ` · asset ${img.naturalWidth} × ${img.naturalHeight}` : '';
      el.textContent = `image ${shown}px wide${nat}`;
      return;
    }
    const frame = $('#previewFrame');
    if (!frame) { el.textContent = 'No preview'; return; }
    const w = Math.round(frame.clientWidth);
    const h = Math.round(frame.clientHeight);
    el.textContent = `viewport ${w} × ${h}px`;
  }
  function applyPreviewRailWidthLive() {
    applyRailWidthLive();
    const handle = $('#resizeHandle');
    if (handle) handle.setAttribute('aria-valuenow', String(Math.round(appliedRailWidth())));
    syncPreviewViewportReadout();
  }
  function onWindowResize() {
    if (state.route === 'version' && state.workId && state.versionLabel) {
      applyPreviewRailWidthLive();
      renderCanvasOverlay();
    }
  }
  function setupResize() {
    const handle = $('#resizeHandle');
    const ws = $('#versionWs');
    const rail = $('.review-rail');
    if (!handle || !ws || !rail) return;
    syncPreviewViewportReadout();
    const previewImg = $('#previewImage');
    if (previewImg && !previewImg.complete) previewImg.addEventListener('load', () => { syncPreviewViewportReadout(); renderCanvasOverlay(); }, { once: true });
    let dragging = false;
    const bounds = () => ({ min: 320, max: Math.min(620, Math.max(320, window.innerWidth - 360)) });
    const commit = (width) => {
      const { min, max } = bounds();
      const next = clamp(Math.round(width), min, max);
      state.railWidth = next;
      store.set('web-studio.rail.width.v2', String(next));
      ws.style.setProperty('--rail-w', next + 'px');
      handle.setAttribute('aria-valuenow', String(next));
      renderCanvasOverlay();
    };
    handle.addEventListener('pointerdown', (e) => {
      if (e.button !== 0 || window.innerWidth <= 1024) return;
      dragging = true;
      handle.classList.add('dragging');
      try { handle.setPointerCapture(e.pointerId); } catch (_) {}
      e.preventDefault();
    });
    handle.addEventListener('pointermove', (e) => {
      if (!dragging) return;
      const rect = ws.getBoundingClientRect();
      const { min, max } = bounds();
      const next = clamp(rect.right - e.clientX, min, max);
      ws.style.setProperty('--rail-w', Math.round(next) + 'px');
      handle.setAttribute('aria-valuenow', String(Math.round(next)));
      syncPreviewViewportReadout();
      renderCanvasOverlay();
    });
    const stop = (e) => {
      if (!dragging) return;
      dragging = false;
      handle.classList.remove('dragging');
      try { handle.releasePointerCapture(e.pointerId); } catch (_) {}
      commit(rail.getBoundingClientRect().width);
    };
    handle.addEventListener('pointerup', stop);
    handle.addEventListener('pointercancel', stop);
    handle.addEventListener('keydown', (e) => {
      const cur = appliedRailWidth();
      const step = e.shiftKey ? 64 : 16;
      if (e.key === 'ArrowLeft') { e.preventDefault(); commit(cur + step); } // larger rail -> drag left
      else if (e.key === 'ArrowRight') { e.preventDefault(); commit(cur - step); }
      else if (e.key === 'Home') { e.preventDefault(); commit(390); }
      else if (e.key === 'End') { e.preventDefault(); const b = bounds(); commit(b.max); }
      else if (e.key === 'Enter') { e.preventDefault(); commit(390); }
    });
    handle.addEventListener('dblclick', () => {
      state.railWidth = null;
      store.set('web-studio.rail.width.v2', '');
      ws.style.removeProperty('--rail-w');
      handle.setAttribute('aria-valuenow', String(appliedRailWidth()));
      renderCanvasOverlay();
    });
    const v = getVersion(getWork(state.workId), state.versionLabel);
    if (v && v.preview && !isImageVersion(v)) {
      const frame = $('#previewFrame');
      if (frame && frame.dataset.previewLoaded !== '1') {
        frame.dataset.previewLoaded = '1';
        mountPreviewFrame(frame, v.preview);
      }
    }
  }

  /* ---------- Compare page ---------- */
  function compareDefaults(w) {
    const labels = w.versions.map(v => v.label);
    if (state.compareWorkId !== w.id || !labels.includes(state.compareA) || !labels.includes(state.compareB)) {
      state.compareWorkId = w.id;
      const entry = primaryVersion(w);
      state.compareB = entry?.label || null;
      state.compareA = entry?.revises || labels.find(l => l !== state.compareB) || state.compareB;
    }
  }
  function compareDeltasHtml(w, a, b) {
    if (!a || !b) return '';
    const items = [];
    const add = (label, va, vb, { lower = false, unit = '', decimals = 0 } = {}) => {
      if (va == null || vb == null) return;
      const d = vb - va;
      const good = d === 0 ? null : lower ? d < 0 : d > 0;
      const cls = good == null ? '' : good ? 'good' : 'bad';
      const fmt = (n) => decimals ? n.toFixed(decimals) : Math.round(n);
      const num = d === 0 ? '—' : `${d > 0 ? '+' : ''}${fmt(d)}${unit}`;
      items.push(`<div class="delta-item ${cls}"><span class="delta-k">${esc(label)}</span><span class="delta-vals"><b>${fmt(va)}${unit}</b><span class="delta-arrow">→</span><b>${fmt(vb)}${unit}</b></span><span class="delta-num">${esc(num)}</span></div>`);
    };
    const am = a.metrics, bm = b.metrics;
    if (am && bm) {
      add('Perf desktop', am.desktop.perf, bm.desktop.perf);
      add('Perf mobile', am.mobile.perf, bm.mobile.perf);
      add('LCP desktop', am.desktop.lcp, bm.desktop.lcp, { lower: true, unit: 's', decimals: 1 });
      add('LCP mobile', am.mobile.lcp, bm.mobile.lcp, { lower: true, unit: 's', decimals: 1 });
      add('JS bundle', am.jsKb, bm.jsKb, { lower: true, unit: ' KiB' });
    } else if (!am && bm) {
      items.push('<span class="delta-note">Base has no capture</span>');
    } else if (am && !bm) {
      items.push('<span class="delta-note">Compare has no capture</span>');
    }
    add('Open findings', openFindings(a).length, openFindings(b).length, { lower: true });
    return items.join('');
  }
  function comparePaneBodyHtml(w, v, side) {
    if (!v.preview) return `<div class="empty-state" style="height:100%">${icon('layout')}<b>No preview for ${esc(v.label)}</b><p>This version has no snapshot entry.</p></div>`;
    if (isImageVersion(v)) return `<img class="compare-image" src="${esc(v.preview)}" alt="${esc(`${w.title} ${v.label} image asset`)}" />`;
    return `<iframe id="compareFrame-${side}" data-preview="${esc(v.preview)}" title="${esc(`${w.title} ${v.label} preview`)}" sandbox="allow-scripts" referrerpolicy="no-referrer"></iframe>`;
  }
  function comparePaneHtml(w, v, side, label) {
    return `<div class="compare-pane" data-side="${side}">
      <div class="compare-pane-head"><span class="pane-role">${label}</span><span class="v-label">${esc(v.label)}</span>${isImageVersion(v) ? '<span class="chip chip-muted">Image</span>' : ''}<span class="pane-notes">${esc(v.notes)}</span></div>
      <div class="compare-pane-body">${comparePaneBodyHtml(w, v, side)}</div>
    </div>`;
  }
  function viewCompare(w) {
    if (w.versions.length < 2) return viewWork(w);
    compareDefaults(w);
    const a = getVersion(w, state.compareA);
    const b = getVersion(w, state.compareB);
    const opts = (sel) => w.versions.map(v => `<option value="${esc(v.label)}" ${sel === v.label ? 'selected' : ''}>${esc(v.label)}${v === primaryVersion(w) ? ' (entry)' : ''}</option>`).join('');
    return `<div class="compare-page">
      <header class="compare-head">
        <div class="compare-top">
          ${breadcrumb([{ label: 'Works', href: '#/works' }, { label: w.title, href: `#/work/${w.id}` }, { label: 'Compare' }])}
          <div class="compare-top-actions">
            <button class="btn btn-sm" type="button" data-action="new-decision" data-work="${esc(w.id)}" data-version="${esc(b.label)}">${icon('spark')} Request decision</button>
            <a class="btn btn-sm" id="compareOpen" href="#/work/${esc(w.id)}/${esc(b.label)}">Open ${esc(b.label)} ${icon('arrowRight')}</a>
          </div>
        </div>
        <div class="compare-bar">
          <div class="compare-heading"><h1>Compare versions</h1><p class="page-sub">Selected snapshots of ${esc(w.title)} side by side, with deltas from base to compare.</p></div>
          <div class="compare-controls">
            <label class="compare-select-wrap"><span>Base</span><select class="select" data-compare-select="a" aria-label="Base version">${opts(a.label)}</select></label>
            <button class="icon-btn bordered" type="button" data-action="compare-swap" aria-label="Swap versions" title="Swap versions">${icon('swap')}</button>
            <label class="compare-select-wrap"><span>Compare</span><select class="select" data-compare-select="b" aria-label="Compare version">${opts(b.label)}</select></label>
          </div>
        </div>
        <div class="compare-deltas" id="compareDeltas">${compareDeltasHtml(w, a, b)}</div>
      </header>
      <div class="compare-grid" id="compareGrid">
        ${comparePaneHtml(w, a, 'a', 'Base')}
        ${comparePaneHtml(w, b, 'b', 'Compare')}
      </div>
    </div>`;
  }

  /* ---------- Decisions (Notification Hub delivery) ---------- */
  function versionOptions(w, selected) {
    if (!w) return '';
    return w.versions.map(v => `<option value="${esc(v.label)}" ${v.label === selected ? 'selected' : ''}>${esc(v.label)} · ${esc(v.status === 'in_review' ? 'In review' : v.feedback && v.feedback.recorded ? v.feedback.verdict : 'Draft')}${isImageVersion(v) ? ' · image' : ''}</option>`).join('');
  }
  function decisionStatusChip(d) {
    if (d.status === 'answered') return '<span class="chip chip-success"><span class="dot"></span>Answered</span>';
    if (d.status === 'draft') return '<span class="chip chip-muted"><span class="dot"></span>Draft</span>';
    return '<span class="chip chip-warning"><span class="dot"></span>Awaiting answer</span>';
  }
  function decisionAnswerLabel(d) {
    const opt = (d.options || []).find(o => o.key === d.answer);
    return opt ? opt.label : (d.answer || 'Answered');
  }
  function decisionPhoneHtml(d, w, v, cv) {
    const t = decisionTemplate(d.template);
    const thumbA = v && v.thumb ? v.thumb : '';
    const thumbB = cv && cv.thumb ? cv.thumb : '';
    const showCompare = Boolean(thumbA && thumbB && (d.template === 'ux-redesign' || d.template === 'compare-before-after' || d.template === 'choose-drafts'));
    const visuals = showCompare
      ? `<div class="hub-compare">
          <figure><img src="${esc(thumbB)}" alt="${esc(`${w ? w.title : ''} ${cv ? cv.label : ''}`)}" /><figcaption><span>${esc(w ? w.title : '')} ${esc(cv ? cv.label : '')}</span><span class="fidelity-chip">${esc(d.fidelity)}</span></figcaption></figure>
          <figure><img src="${esc(thumbA)}" alt="${esc(`${w ? w.title : ''} ${v ? v.label : ''}`)}" /><figcaption><span>${esc(w ? w.title : '')} ${esc(v ? v.label : '')}</span><span class="fidelity-chip">${esc(d.fidelity)}</span></figcaption></figure>
        </div>`
      : thumbA ? `<div class="hub-single"><img src="${esc(thumbA)}" alt="" /><span class="fidelity-chip">${esc(d.fidelity)}</span></div>` : '';
    const options = decisionOptionsHtml(d);
    return `<div class="hub-page">
      <div class="hub-kicker"><span>${esc(w ? w.title : 'Decision')}${v ? ' · ' + esc(v.label) : ''}</span><span>${esc(t.source.split(' · ')[0])}</span></div>
      <h3>${esc(d.question)}</h3>
      <p class="hub-lead">${esc(d.rationale)}</p>
      <div class="hub-recommend"><span>Recommendation</span><b>${esc(d.recommendation)}</b></div>
      ${visuals}
      <div class="hub-options">${options}</div>
      <div class="hub-what"><b>What happens when you approve</b><p>${esc(d.approveEffect || 'The selected version is approved and the packet is handed to the owner.')}</p></div>
      <p class="hub-how">Tap Choose, then send.</p>
      <details class="hub-details"><summary>Where these pictures come from</summary><p>Fidelity: <b>${esc(d.fidelity)}</b>. Template: <span class="mono">${esc(t.source)}</span>. Versions: ${esc(w ? w.title : '')} ${esc(v ? v.label : '')}${cv ? ' and ' + esc(cv.label) : ''}. Packet: <span class="mono">${esc(d.packet)}</span>.</p></details>
    </div>`;
  }
  /* ---------- Unified Reviews (Review queue + Decisions) ---------- */
  function reviewFocusStageHtml(r, v, d) {
    const w = getWork(r.workId);
    if (!v.preview) return `<div class="rf-empty">${icon('layout')}<b>No preview for ${esc(v.label)}</b><p>Register a served entry or image asset to inspect this exact version.</p></div>`;
    if (isImageVersion(v)) {
      const cv = d && d.compareLabel ? getVersion(w, d.compareLabel) : null;
      if (cv && cv.preview && isImageVersion(cv)) {
        return `<div class="rf-frame compare">
          <figure><img src="${esc(cv.preview)}" alt="${esc(`${w.title} ${cv.label}`)}" /><figcaption>${esc(cv.label)} · baseline</figcaption></figure>
          <figure><img src="${esc(v.preview)}" alt="${esc(`${w.title} ${v.label}`)}" /><figcaption>${esc(v.label)} · proposed</figcaption></figure>
          <span class="rf-stage-tag">Image compare</span>
        </div>`;
      }
      return `<div class="rf-frame"><img src="${esc(v.preview)}" alt="${esc(`${w.title} ${v.label} image asset`)}" /><span class="rf-stage-tag"><span class="dot"></span>Image asset${v.imageDims ? ' · ' + esc(v.imageDims) : ''}</span></div>`;
    }
    return `<div class="rf-frame"><iframe id="reviewFocusFrame" data-preview="${esc(v.preview)}" title="${esc(`${w.title} ${v.label} live preview`)}" sandbox="allow-scripts" referrerpolicy="no-referrer"></iframe><span class="rf-stage-tag"><span class="dot"></span>Live preview</span></div>`;
  }
  function reviewEvidenceHtml(r, v, d) {
    if (d) {
      const entries = (v.feedback && v.feedback.entries) || [];
      return `<div class="rf-evidence">
        <div><span>Findings</span><b>${r.openFindings || 0} open</b></div>
        <div><span>Thread</span><b>${entries.length} ${entries.length === 1 ? 'entry' : 'entries'}</b></div>
        <div><span>Compare</span><b>${d.compareLabel ? 'vs ' + esc(d.compareLabel) : 'single version'}</b></div>
      </div>`;
    }
    if (isImageVersion(v)) {
      return `<div class="rf-evidence">
        <div><span>Asset</span><b>${esc(v.imageDims || 'image')}</b></div>
        <div><span>Format</span><b>Still image</b></div>
        <div><span>Findings</span><b>${r.openFindings || 0} open</b></div>
      </div>`;
    }
    if (v.metrics) {
      const m = v.metrics;
      const js = Number(m.jsKb) || 0;
      const weight = Number(m.weightKb) || 0;
      const lcpD = m.desktop && m.desktop.lcp != null ? Number(m.desktop.lcp) : null;
      return `<div class="rf-evidence">
        <div><span>LCP desktop</span><b class="${lcpD != null && lcpD <= 2.5 ? 'good' : 'warn'}">${lcpD != null ? lcpD.toFixed(2) + 's' : '—'}</b></div>
        <div><span>JS payload</span><b class="${js > 250 ? 'warn' : 'good'}">${js >= 1024 ? (js / 1024).toFixed(1) + ' MB' : Math.round(js) + ' KiB'}</b></div>
        <div><span>Page weight</span><b class="${weight > 3072 ? 'warn' : 'good'}">${weight >= 1024 ? (weight / 1024).toFixed(1) + ' MB' : Math.round(weight) + ' KiB'}</b></div>
      </div>`;
    }
    return `<div class="rf-evidence">
      <div><span>Capture</span><b class="warn">Not yet</b></div>
      <div><span>Findings</span><b>${r.openFindings || 0} open</b></div>
      <div><span>Format</span><b>${esc(r.formatLabel || (r.media === 'image' ? 'Image' : 'HTML'))}</b></div>
    </div>`;
  }
  function renderReviewRowsHtml() {
    const visible = filteredReviews();
    if (!visible.length) {
      return `<div class="empty-state" style="border:0;box-shadow:none;border-radius:0">${icon('search')}<b>No reviews match</b><p>Clear the search or switch the filter to see the full stream.</p><button class="btn btn-sm" type="button" data-action="clear-review-filters">Clear filters</button></div>`;
    }
    return visible.map(r => {
      const w = getWork(r.workId), v = reviewVersion(r);
      if (!w || !v) return '';
      const active = r.id === state.reviewSelectedId;
      const kind = r.decisionId ? 'ask' : (r.state === 'in_review' ? 'review' : 'decided');
      return `<button class="review-row ${active ? 'active' : ''}" type="button" data-action="select-review" data-review-id="${esc(r.id)}" data-kind="${kind}" ${active ? 'aria-current="true"' : ''}>
        <span class="r-thumb">${reviewThumbHtml(r)}<span class="r-kind">${kind}</span></span>
        <span class="r-body">
          <span class="r-title-line"><span class="r-work">${esc(w.title)}</span><span class="v-label">${esc(v.label)}</span>${reviewStateChip(r)}</span>
          <span class="r-line">${esc(reviewLine(r))}</span>
          <span class="r-sub">${esc(reviewMetaText(r))}</span>
        </span>
        <span class="r-chevron">${icon('chevronRight')}</span>
      </button>`;
    }).join('');
  }
  function renderReviewFocusHtml() {
    const r = reviewsList.find(x => x.id === state.reviewSelectedId);
    if (!r) {
      return `<div class="rf-empty">${icon('layout')}<b>Select a review</b><p>Choose a review from the stream to see its preview, ask and evidence.</p></div>`;
    }
    const w = getWork(r.workId);
    const v = reviewVersion(r);
    if (!w || !v) return `<div class="rf-empty">${icon('layout')}<b>Review unavailable</b><p>This exact version is missing from the store.</p></div>`;
    const d = reviewDecision(r);
    const answered = d && d.status === 'answered';
    const latest = v.feedback && v.feedback.entries && v.feedback.entries.length ? v.feedback.entries[v.feedback.entries.length - 1] : null;
    const actions = d
      ? `<a class="btn btn-sm btn-primary" href="${versionHref(d)}">Open review ${icon('arrowRight')}</a>`
      : `<button class="btn btn-sm" type="button" data-action="new-decision" data-work="${esc(w.id)}" data-version="${esc(v.label)}">${icon('spark')} Request decision</button>
         <a class="btn btn-sm btn-primary" href="#/work/${esc(w.id)}/${esc(v.label)}">Open review ${icon('arrowRight')}</a>`;
    let body = '';
    if (d) {
      body = `<div class="rf-question">${esc(d.question)}</div>
        <div class="dc-rec"><span>Recommendation</span><p>${esc(d.recommendation)}</p></div>
        ${d.rationale ? `<p class="rf-rationale">${esc(d.rationale)}</p>` : ''}
        ${answered
          ? `<div class="dc-answer"><span>Operator answer</span><b>${esc(decisionAnswerLabel(d))}</b><small>${esc(d.answeredAt || '')} · written to ${esc(w.title)} ${esc(v.label)} feedback and status</small></div>`
          : `<div class="rf-answer-options" role="group" aria-label="Answer decision">
               ${(d.options || []).map(o => `<button class="answer-pill" type="button" data-action="answer-decision" data-decision="${esc(d.id)}" data-answer="${esc(o.key)}" title="${esc(o.effect)}">${esc(o.label)}</button>`).join('')}
             </div>
             <p class="rf-answer-hint">Select an answer, or open the review to add a note, drawing or ratings.</p>`}
        ${reviewEvidenceHtml(r, v, d)}`;
    } else {
      body = `<p class="rf-rationale">${esc(v.notes || 'No notes recorded for this version.')}</p>
        ${latest ? `<div class="rf-note"><span><b>${esc(latest.author || 'Operator')} · ${esc(latest.time || '')}:</b> ${esc(latest.body || '')}</span></div>` : ''}
        <div class="rf-note">${icon('spark')}<span>${r.state === 'in_review'
          ? '<b>No decision ask packaged yet.</b> This version sits in the same stream as decision requests. Package a question, recommendation and exact evidence when an operator taste call is needed.'
          : `<b>Reviewed${r.verdict ? ' · ' + esc(r.verdict) : ''}.</b> Verdict and thread live on this exact version; a decision ask can still be packaged here later.`}</span></div>
        ${reviewEvidenceHtml(r, v, d)}`;
    }
    return `<div class="rf-head">
        <div class="rf-head-main">
          <div class="rf-title-line"><h2>${esc(w.title)}</h2><span class="v-label">${esc(v.label)}</span>${reviewStateChip(r)}${reviewKindChip(r)}<span class="format-chip fmt-${r.media === 'image' ? 'image' : 'html'}">${esc(r.formatLabel || (r.media === 'image' ? 'Image' : 'HTML'))}</span></div>
          <div class="rf-sub"><span class="mono">${esc(w.target)}</span><span class="dot-sep">·</span><span>${esc(w.scopeLabel || workScope(w))}</span><span class="dot-sep">·</span><span>${esc(w.formatLabel || 'HTML')}</span>${d && d.compareLabel ? `<span class="dot-sep">·</span><span>vs ${esc(d.compareLabel)}</span>` : ''}${d && d.answeredAt ? `<span class="dot-sep">·</span><span>answered ${esc(d.answeredAt)}</span>` : ''}</div>
        </div>
        <div class="rf-head-actions">${actions}</div>
      </div>
      <div class="rf-body">
        <div class="rf-stage">${reviewFocusStageHtml(r, v, d)}</div>
        ${body}
      </div>`;
  }
  // Narrow layouts open the exact version directly instead of mounting a hidden preview.
  const reviewListOnly = window.matchMedia('(max-width: 1024px)');
  function renderReviewFocus() {
    const focus = $('#reviewFocus');
    if (!focus) return;
    focus.innerHTML = reviewListOnly.matches ? '' : renderReviewFocusHtml();
    const frame = $('#reviewFocusFrame');
    if (frame) mountPreviewFrame(frame, frame.dataset.preview);
  }
  reviewListOnly.addEventListener('change', renderReviewFocus);
  function refreshReviewStream() {
    const visible = filteredReviews();
    if (!visible.some(r => r.id === state.reviewSelectedId)) {
      state.reviewSelectedId = visible[0] ? visible[0].id : null;
    }
    const list = $('#reviewList');
    if (list) list.innerHTML = renderReviewRowsHtml();
    const count = $('#reviewListCount');
    if (count) count.textContent = `${visible.length} shown`;
    renderReviewFocus();
  }
  function viewReviews() {
    const c = reviewCounts();
    const visible = filteredReviews();
    if (!visible.some(r => r.id === state.reviewSelectedId)) {
      state.reviewSelectedId = visible[0] ? visible[0].id : null;
    }
    const defs = [['all', 'All'], ['needs', 'Needs answer'], ['queued', 'In review'], ['decided', 'Decided']];
    return `<div class="page review-page">
      <header class="page-head">
        <div class="page-head-main">
          <h1 class="page-title">Works</h1>
        </div>
        <div class="page-actions">
          <button class="btn btn-primary" type="button" data-action="new-decision">${icon('spark')} Request decision</button>
        </div>
      </header>
      ${workViews()}
      <div class="page-toolbar">
        <div class="seg" role="group" aria-label="Filter reviews">
          ${defs.map(([key, label]) => `<button type="button" class="${state.reviewFilter === key ? 'active' : ''}" data-action="set-review-filter" data-filter="${key}">${label} <span class="seg-count">${c[key]}</span></button>`).join('')}
        </div>
        <label class="search-field" aria-label="Filter reviews">
          ${icon('search')}
          <input id="reviewSearch" type="search" placeholder="Filter by work, ask or target…" value="${esc(state.reviewQuery)}" autocomplete="off" />
        </label>
      </div>
      <div class="review-desk">
        <section class="review-list" aria-label="Review stream">
          <div class="review-list-head"><span>Unified review stream</span><span id="reviewListCount">${visible.length} shown</span></div>
          <div id="reviewList">${renderReviewRowsHtml()}</div>
          <div class="review-list-foot">Rows are reviews on exact versions. Asking for a decision attaches the ask to the review — it never leaves this stream.</div>
        </section>
        <aside class="review-focus" id="reviewFocus" aria-label="Selected review"></aside>
      </div>
      <p class="page-foot-note"><span>${reviewsList.length} ${reviewsList.length === 1 ? 'review' : 'reviews'} · owned by Web Studio</span><span class="foot-sep">·</span><span>Answers write back to exact-version feedback and status · Hub handoff optional</span></p>
    </div>`;
  }

  /* ---------- Quality ---------- */
  function viewQuality() {
    const q = state.quality || { skills: [], facets: [], fixQueue: [] };
    const patterns = (q.patterns || []).map(p => `<details class="sys-source">
      <summary>${esc(p.title)} · ${p.examples.length} works</summary>
      <small>${esc(p.facet)} · ${esc(p.skill || 'No owner assigned')}</small>
      ${p.examples.map(ex=>`<a class="fix-item" href="#/work/${esc(ex.workId)}/${esc(ex.label)}">${esc(works[ex.workId]?.title || ex.workId)} · ${esc(ex.label)}</a>`).join('')}
    </details>`).join('') || '<p class="empty-state">No matching open findings across different works.</p>';
    const maxFacet = Math.max(1, ...(q.facets || []).map(f => f.count || 0));
    const skillsHtml = (q.skills || []).map(sk => {
      const trusted = Boolean(sk.trusted);
      const evidence = [
        `${sk.reviews} review${sk.reviews === 1 ? '' : 's'}`,
        sk.findingsOpen ? `${sk.findingsOpen} open` : (sk.findingsResolved ? `${sk.findingsResolved} resolved` : null)
      ].filter(Boolean).join(' · ');
      return `<div class="ledger-row">
        <div class="ledger-name">${esc(sk.name)}<small>${esc(sk.note || 'Attributed by exact-version evidence')}</small></div>
        <div class="ledger-trust"><span class="ledger-score">${trusted ? Number(sk.score).toFixed(1) : '—'}</span><span class="trust-track" aria-hidden="true"><span style="width:${trusted ? Math.round(Number(sk.score) * 10) : 0}%"></span></span></div>
        <div class="ledger-evidence">${esc(evidence)}</div>
        <div class="ledger-note">${esc(sk.signal)}</div>
      </div>`;
    }).join('') || `<div class="empty-state">No skill evidence recorded yet. Add an owner skill to a finding or record a generation trace with its skills.</div>`;
    const facetsHtml = (q.facets || []).map(f => `<div class="facet-row">
      <span class="facet-label">${esc(f.label)}</span>
      <span class="facet-track" title="${esc(`${f.count || 0} finding(s), ${f.open || 0} open`)}"><span class="facet-fill" style="width:${Math.round(((f.count || 0) / maxFacet) * 100)}%"></span></span>
      <span class="facet-count" title="${esc(`${f.open || 0} open of ${f.count || 0}`)}">${f.open || 0}/${f.count || 0}</span>
    </div>`).join('') || `<div class="empty-state">No findings recorded yet.</div>`;
    const fixesHtml = (q.fixQueue || []).map(f => `<a class="fix-item" href="#/work/${esc(f.workId)}/${esc(f.versionLabel)}"><b>${esc(f.title)}</b><small><span class="mono">${esc(f.skill)}</span> · ${esc(f.where)}${f.severity ? ' · ' + esc(f.severity) : ''}</small></a>`).join('') || `<div class="empty-state">No open findings in the fix queue.</div>`;
    return `<div class="page quality-page">
      <header class="page-head">
        <div class="page-head-main">
          <h1 class="page-title">Quality</h1>
          <p class="page-sub">See which issues repeat across projects and which skills have recorded verdicts.</p>
        </div>
      </header>
      <div class="quality-grid">
        <div>
          <section class="section" style="margin-top:0">
            <div class="section-title">Repeated findings <small>one example per active work</small></div>
            <div class="surface-card fix-card-list">${patterns}</div>
            <p class="page-foot-note">Compare the examples before changing a shared skill or template. Related briefs include these matches. Inherited copies do not count again.</p>
          </section>
          <section class="section">
            <div class="section-title">Skill ledger <small>current findings and recorded verdicts</small></div>
            <div class="ledger">
              <div class="ledger-head"><span>Skill</span><span>Trust</span><span>Evidence</span><span>Recurring signal</span></div>
              ${skillsHtml}
            </div>
          </section>
        </div>
        <div>
          <section class="section" style="margin-top:0">
            <div class="section-title">Findings by facet <small>exact-version findings</small></div>
            <div class="surface-card facet-card">${facetsHtml}</div>
          </section>
          <section class="section">
            <div class="section-title">Fix queue <small>highest severity open findings by revision branch</small></div>
            <div class="surface-card fix-card-list">${fixesHtml}</div>
          </section>
        </div>
      </div>
      <p class="page-foot-note"><span>Trust = mean recorded verdict (Approve 10 · Promising 6 · Needs work 2) minus open attributed findings (blocker −2.5 · high −1.5 · medium −0.75 · low −0.25).</span></p>
    </div>`;
  }

  /* ---------- How it works ---------- */
  function systemEvidence() {
    const active = workOrder.filter(id => !works[id].archived);
    const records = active.flatMap(id => works[id].versions.map(v => ({ w: works[id], v, t: traceFor(works[id], v) })));
    const generated = records.filter(({t}) => t && !t.imported && t.prompt.trim());
    const count = test => records.filter(test).length;
    const findings = records.flatMap(({v}) => v.findings || []);
    const carried = findings.filter(f => f.carriedFrom);
    const captured = count(({v}) => v.capture?.ranAt);
    const reviewed = count(({v}) => v.feedback?.recorded || v.feedback?.entries?.length);
    const stages = [
      ['Compose', generated.length, 'prompts', 'Combine the brief, design constraints and sources with web-studio inputs compose.'],
      ['Ground', count(({t}) => t && !t.imported && t.blocks.some(b => b.kind === 'facts' && b.prompt.trim())), 'with grounding', 'Document the current experience and what should change or stay familiar.'],
      ['Snapshot', count(({v}) => v.sourceHash), 'with source hash', 'Sync the managed folder. The presentation opens first and each option can have its own history.'],
      ['Measure', captured, 'captures', 'Capture a browser preview. Failed checks become findings. Static images need visual review.'],
      ['Review', reviewed, 'with feedback', 'Record comments, drawings and ratings on the exact version.'],
      ['Decide', count(({w,v}) => decisionForVersion(w,v)?.answer), 'with answers', 'Ask for an operator choice when the next step depends on it.'],
      ['Revise', count(({v}) => v.revises), 'linked revisions', 'Use web-studio brief to bring review evidence into the next prompt. Recheck inherited findings.']
    ];
    return {active, records, generated, stages, carried, findings};
  }
  function systemTrace(record) {
    if (!record) return '<p class="sys-compose-note">No assembled prompts recorded. Run web-studio inputs compose before designing, then sync the folder.</p>';
    const {w,v,t} = record;
    return `${decisionPanel(t)}<div class="sys-blocks">${t.blocks.map((b,i) => `<details class="sys-source"><summary><span class="mono">${i+1}</span> ${esc(b.title)}</summary><small>${esc(b.source)}</small><pre>${esc(b.prompt)}</pre></details>`).join('')}</div>
      <details class="sys-source"><summary>Assembled prompt</summary><pre>${esc(t.prompt)}</pre></details>
      <a class="btn btn-sm" href="#/work/${esc(w.id)}/${esc(v.label)}/input">Inspect version inputs ${icon('arrowRight')}</a>`;
  }
  const SYS_OWNERS = [
    ['Projects · works · exact versions · findings · feedback · inputs · decisions', 'web-studio'],
    ['Ask delivery, device pushes, expiry, receipts, answer transport', 'notification-hub'],
    ['UX decision presentation contract and fidelity labels', 'experience-engineering research topic'],
    ['Capture evidence (browser checks, screenshots, optional Lighthouse)', 'capture adapters; performance-health / Device Control own fleet audits'],
    ['Production pages, catalog, Stripe', 'target scenarios (LPBS, system-monitor, prompt-manager, web-console)']
  ];
  document.addEventListener('change', e => {
    if (e.target.id === 'sys-version') document.getElementById('sys-trace').innerHTML = systemTrace(systemEvidence().generated[e.target.value]);
  });
  function viewEvidence() {
    const q = state.quality || { skills: [], facets: [], fixQueue: [] };
    const cap = (serverInfo.capture && serverInfo.capture.adapters) || {};
    const trusted = (q.skills || []).filter(s => s.trusted).length;
    const rc = reviewCounts();
    const {active, records, generated, stages: steps, carried, findings} = systemEvidence();
    const totalVersions = records.length;
    const stages = steps.map(([name,n,unit,description],i) => `<article class="sys-stage">
      <div class="sys-stage-top"><span class="sys-num">0${i+1}</span><span>${n} ${unit}</span></div>
      <h3>${name}</h3><p>${description}</p>
      <meter min="0" max="${totalVersions || 1}" value="${n}" aria-label="${esc(unit)}"></meter></article>`).join('');
    const maturity = [
      ['Prompt coverage', generated.length, totalVersions, `${records.filter(r => r.t?.imported).length} versions have import metadata only. A recorded prompt documents the request. Execution still needs review.`],
      ['Capture findings', findings.filter(f=>f.checkKey && f.state === 'resolved').length, findings.filter(f=>f.checkKey).length, 'Resolved findings from automated checks. Earlier captures may predate automatic findings.'],
      ['Follow-through', carried.filter(f=>f.state === 'resolved').length, carried.length, 'Inherited findings marked resolved on a later version. Review subjective fixes by hand.']
    ].map(([title,n,total,ev]) => `<div class="sys-mrow sys-${!total ? 'boundary' : n===total ? 'proven' : n ? 'partial' : 'gap'}"><span class="sys-mtag">${total ? n+' / '+total : 'No data'}</span><div><b>${title}</b><p>${ev}</p></div></div>`).join('');
    const owners = SYS_OWNERS.map(([concern, owner]) => `<div class="sys-own-row"><span>${esc(concern)}</span><span class="mono">${esc(owner)}</span></div>`).join('');
    const adapters = Object.entries(cap).map(([name, a]) => `<span class="chip ${a.available ? 'chip-success' : 'chip-muted'}" title="${esc(a.reason || a.role || '')}"><span class="dot"></span>${esc(name.replace(/_/g, ' '))}${a.available ? '' : ' · off'}</span>`).join('') || '<span class="cell-empty">Adapter capability not reported.</span>';
    return `<div class="page system-page">
      <header class="page-head">
        <div class="page-head-main">
          <h1 class="page-title">Workspace evidence</h1>
          <p class="page-sub">Follow a proposal from its original brief to the next revision. Counts show which steps have evidence across the catalog. Some steps are optional.</p>
        </div>
        <div class="page-actions">
          <a class="btn btn-sm" href="#/system">Back to Fieldwork</a>
          <a class="btn btn-sm" href="#/quality">${icon('quality')} Quality ledger</a>
          <a class="btn btn-primary btn-sm" href="#/works">All works ${icon('arrowRight')}</a>
        </div>
      </header>

      <section class="sys-stats" aria-label="Live state">
        <div class="sys-stat"><b>${active.length}</b><span>active works</span></div>
        <div class="sys-stat"><b>${totalVersions}</b><span>exact versions</span></div>
        <div class="sys-stat"><b>${rc.all}</b><span>review items</span><small>${rc.needs} awaiting an answer</small></div>
        <div class="sys-stat"><b>${trusted}</b><span>trusted skills</span><small>of ${(q.skills || []).length} attributed</small></div>
      </section>

      <section class="section" style="margin-top:18px">
        <div class="section-title">The loop <small>what happens to one piece of work, in order</small></div>
        <div class="sys-flow">${stages}</div>
      </section>

      <section class="section">
        <div class="section-title">Recorded prompts <small>inspect the sources in assembly order</small></div>
        <div class="surface-card sys-compose">
          ${generated.length ? `<select id="sys-version" aria-label="Recorded prompt">${generated.map(({w,v},i)=>`<option value="${i}">${esc(w.title)} · ${esc(v.label)}</option>`).join('')}</select>` : ''}
          <div id="sys-trace">${systemTrace(generated[0])}</div>
        </div>
      </section>
      <div class="sys-two">
        <section class="section" style="margin-top:0">
          <div class="section-title">Where it stands <small>recorded evidence</small></div>
          <div class="surface-card sys-maturity">${maturity}</div>
        </section>
        <section class="section" style="margin-top:0">
          <div class="section-title">Who owns what <small>clean boundaries, so a fix routes to the right owner</small></div>
          <div class="surface-card sys-ownership">${owners}</div>
          <div class="section-title" style="margin-top:16px">Capture adapters <small>reported live</small></div>
          <div class="surface-card sys-adapters">${adapters}</div>
        </section>
      </div>
      <p class="page-foot-note"><span>Coverage measures record keeping. The quality ledger connects verdicts and findings to the skills credited on each version.</span></p>
    </div>`;
  }

  /* ---------- sidebar ---------- */
  function renderSideWorks() {
    const root = $('#side-works');
    if (!root) return;
    root.innerHTML = sortWorks(workOrder.filter(id => !works[id].archived)).map(id => {
      const w = works[id];
      const st = workStatus(w);
      const active = state.workId === w.id && (state.route === 'work' || state.route === 'version' || state.route === 'compare');
      return `<a title="${esc(w.title)}" class="side-work ${active ? 'active' : ''}" href="${workEntryHref(w)}" ${active ? 'aria-current="page"' : ''}>
        <span class="dot ${esc(st.key)}"></span><span class="name">${esc(w.title)}</span>
      </a>`;
    }).join('');
    const rc = reviewCounts();
    const badge = $('#review-count');
    if (badge) { badge.textContent = String(rc.needs); badge.hidden = rc.needs === 0; }
  }
  function updateNavState() {
    const routeNav = ['works', 'reviews', 'commission'].includes(state.route) ? 'works' : state.route === 'quality' ? 'quality' : state.route === 'system' ? 'system' : state.route === 'library' ? 'library' : '';
    $$('.nav-item').forEach(a => {
      const on = a.dataset.nav === routeNav;
      a.classList.toggle('active', on);
      if (on) a.setAttribute('aria-current', 'page'); else a.removeAttribute('aria-current');
    });
    let title = 'Works';
    if (state.route === 'reviews') title = 'Reviews';
    else if (state.route === 'quality') title = 'Quality';
    else if (state.route === 'commission') title = 'Creative brief';
    else if (state.route === 'library') title = 'Design library';
    else if (state.route === 'system') title = state.showEvidence ? 'Workspace evidence' : 'How it works';
    else if (state.route === 'work' || state.route === 'version' || state.route === 'compare') {
      const w = getWork(state.workId);
      title = w ? w.title : 'Works';
      if (state.route === 'compare') title += ' · Compare';
      else if (state.route === 'version') title += ` · ${state.versionLabel}`;
    }
    const mt = $('#mobile-title');
    if (mt) mt.textContent = title;
    renderSideWorks();
  }

  // Only the two first-party design tools can contribute to a draft.
  let pendingInspiration;
  let returnToDraft;
  window.addEventListener('message', event => {
    if (event.origin !== location.origin) return;
    const id = { 'brief-seed': 'fieldwork', 'brief-library': 'library' }[event.data?.type];
    if (!id || event.source !== document.getElementById(id)?.contentWindow) return;
    pendingInspiration = event.data;
    navigate(returnToDraft || '#/commission');
  });
  async function openBrief(frame) {
    const [, route, id, label] = frame.dataset.route.split('/');
    try {
      const record = route === 'brief' ? await api.get('/api/v1/briefs/' + encodeURIComponent(id)) : null;
      const work = works[record?.workId || id];
      if (id && !work) throw Error('This work is unavailable.');
      if (!frame.isConnected) return;
      const catalog = Object.keys(works).flatMap(workId => {
        const w = works[workId];
        return [...w.versions].sort((a,b) => b.sequence - a.sequence).map(v => ({
          workId, id: workId + '--' + v.label, label: v.label, entry: v.entry,
          hash: v.sourceHash, title: w.title, project: projectOf(w).name, img: v.thumb,
          target: w.target, size: w.scopeKey, format: workFormat(w)
        }));
      });
      if (label && !catalog.some(v => v.workId === id && v.label === label)) throw Error('This version is unavailable.');
      frame.contentWindow.startBrief({
        record, catalog, projects: projectOrder.map(pid => projects[pid].name),
        work: work && {workId: work.id, title:work.title, project:projectOf(work).name,
          target:work.target, size:work.scopeKey, format:workFormat(work)},
        label, inspiration: pendingInspiration,
        browse(hash) { returnToDraft = frame.dataset.route; navigate(hash); },
        async submit(request) {
          const result = await api.post('/api/v1/briefs', request);
          returnToDraft = null;
          try { await loadOverview(); } catch { toast('Brief saved. Refresh to update works.'); }
          return result;
        },
        navigate
      });
      pendingInspiration = null;
      returnToDraft = null;
    } catch (error) {
      if (frame.isConnected) frame.contentDocument.querySelector('main').textContent = error.message;
    }
  }

  /* ---------- routing / rendering ---------- */
  function parseRoute() {
    const raw = (location.hash || '#/works').replace(/^#\/?/, '');
    const parts = raw.split('/').filter(Boolean);
    const prevWork = state.workId;
    const prevVersion = state.versionLabel;
    const prevRoute = state.route;
    state.workId = null; state.versionLabel = null;
    if (parts[0] === 'work' && parts[1] && works[parts[1]]) {
      state.workId = parts[1];
      const w = works[parts[1]];
      if (parts[2] === 'compare') {
        state.route = 'compare';
      } else if (parts[2]) {
        const v = w.versions.find(x => x.label === parts[2]);
        if (v) {
          state.route = 'version'; state.versionLabel = v.label;
        } else {
          state.route = 'work';
        }
      } else {
        state.route = 'work';
      }
    } else if (parts[0] === 'reviews' || parts[0] === 'ratings') {
      state.route = 'reviews';
      const f = parts[1];
      if (f === 'needs') state.reviewQuery = '';
      state.reviewFilter = ['all', 'needs', 'queued', 'decided'].includes(f) ? f : 'all';
    } else if (parts[0] === 'review-queue') {
      state.route = 'reviews';
      state.reviewFilter = 'queued';
      try { history.replaceState(null, '', '#/reviews/queued'); } catch (_) {}
    } else if (parts[0] === 'decisions') {
      state.route = 'reviews';
      state.reviewFilter = 'needs';
      try { history.replaceState(null, '', '#/reviews/needs'); } catch (_) {}
    } else if (parts[0] === 'quality') state.route = 'quality';
    else if (['commission', 'brief'].includes(parts[0])) state.route = 'commission';
    else if (parts[0] === 'library') state.route = 'library';
    else if (parts[0] === 'system') {
      state.studioTarget = parts[1] === 'studio' ? 'studio/' + (parts[2] || '') : '';
      state.route = 'system';
      state.showEvidence = parts[1] === 'evidence';
    }
    else state.route = 'works';

    if (state.route === 'version') {
      const w = getWork(state.workId);
      const v = getVersion(w, state.versionLabel);
      const decision = decisionForVersion(w, v);
      const image = isImageVersion(v);
      const shellTabs = (!image && hasShell(v)) ? ['shell'] : [];
      const allowed = decision ? ['input', 'decision', ...shellTabs] : image ? ['input', 'feedback'] : ['input', 'results', 'feedback', ...shellTabs];
      const key = state.workId + '--' + state.versionLabel;
      if (state.draftKey !== key) { resetFeedbackDraft(); state.draftKey = key; }
      const entered = prevRoute !== 'version' || prevWork !== state.workId || prevVersion !== state.versionLabel;
      if (entered) {
        resetFeedbackDraft();
        state.findingOpen = null;
        state.mobilePane = 'detail';
      }
      if (entered || !allowed.includes(state.versionTab)) {
        state.versionTab = decision ? 'decision' : image ? 'feedback' : 'results';
      }
      if (parts[3] === 'input') state.versionTab = 'input';
    } else if (state.route === 'reviews') {
      state.findingOpen = null;
    }
    if (!['commission', 'library', 'system'].includes(state.route)) returnToDraft = null;
    if (state.route === 'works') state.workId = null;
  }
  function navigate(hash) {
    if (location.hash === hash) { parseRoute(); closeModal(); closePalette(); render(); }
    else location.hash = hash;
  }
  window.addEventListener('hashchange', () => {
    parseRoute();
    closeModal(false);
    closePalette();
    document.body.classList.remove('sidebar-open');
    render();
    const view = $('#view');
    if (view) view.scrollTop = 0;
  });

  function render() {
    const view = $('#view');
    if (!view) return;
    document.body.classList.toggle('route-version', state.route === 'version');
    closePalette(false);
    applyTheme();
    // Keep the interactive guide mounted across data refreshes and evidence visits.
    // Its controls and type styles are isolated from the surrounding workspace.
    const inStudio = state.route === 'system' && !state.showEvidence;
    const inLibrary = state.route === 'library';
    const commissioning = state.route === 'commission' && !state.loading && !state.loadError;
    for (const [id, visible, title] of [
      ['fieldwork', inStudio, 'How Web Studio works · Fieldwork'],
      ['library', inLibrary, 'Design library'],
      ['commission', commissioning, 'Creative brief'],
    ]) {
      let frame = document.getElementById(id);
      if (!visible) {
        if (id !== 'commission' && frame && (inLibrary || commissioning || state.route === 'system') && !(id==='fieldwork' && commissioning && frame.dataset.target.startsWith('studio/seed-'))) frame.hidden = true;
        else frame?.remove();
        continue;
      }
      const target = id === 'fieldwork' ? state.studioTarget : '';
      if (id === 'commission' && frame && frame.dataset.route !== location.hash) {
        frame.remove();
        frame = null;
      }
      if (!frame) {
        frame = document.createElement('iframe');
        if (id === 'commission') {
          frame.dataset.route = location.hash;
          frame.onload = () => openBrief(frame);
        }
        frame.id = id;
        frame.title = title;
        frame.dataset.target = target;
        frame.src = id + '/index.html' + (target ? '#' + target : '');
        view.before(frame);
      } else if (frame.hidden && target && frame.dataset.target === target) {
        frame.contentWindow.dispatchEvent(new Event("hashchange"));
      } else if (frame.dataset.target !== target) {
        frame.dataset.target = target;
        frame.contentWindow.location.replace(new URL(id + '/index.html#' + target, document.baseURI).href);
      }
      frame.hidden = false;
    }
    view.hidden = inStudio || inLibrary || commissioning;
    if (view.hidden) {
      view.replaceChildren();
      updateNavState();
      return;
    }
    if (state.loading && !workOrder.length) {
      view.className = 'view';
      view.innerHTML = `<div class="page"><div class="empty-state" style="margin-top:48px">${icon('refresh')}<b>Loading works…</b><p>Reading projects, versions, captures and reviews from the Web Studio API.</p></div></div>`;
      return;
    }
    if (state.loadError && !workOrder.length) {
      view.className = 'view';
      view.innerHTML = `<div class="page"><div class="empty-state" style="margin-top:48px">${icon('close')}<b>Web Studio API could not be reached</b><p>${esc(state.loadError)}</p></div></div>`;
      updateNavState();
      return;
    }
    let html = '';
    let fit = false;
    if (state.route === 'version' && state.workId) {
      const w = getWork(state.workId);
      const v = getVersion(w, state.versionLabel);
      html = viewVersion(w, v);
      fit = true;
    } else if (state.route === 'compare' && state.workId) {
      html = viewCompare(getWork(state.workId));
      fit = false;
    } else if (state.route === 'work' && state.workId) {
      html = viewWork(getWork(state.workId));
    } else if (state.route === 'reviews') {
      html = viewReviews();
    } else if (state.route === 'quality') {
      html = viewQuality();
    } else if (state.route === 'system') {
      html = viewEvidence();
    } else {
      html = viewLibrary();
    }
    view.className = 'view' + (fit ? ' is-fit' : '');
    view.innerHTML = html;
    const history = $('#briefHistory');
    if (history) {
      api.get('/api/v1/briefs?workId=' + encodeURIComponent(state.workId)).then(({ briefs }) => {
        if (!briefs?.length) return;
        history.hidden = false;
        history.innerHTML = '<details><summary>Saved briefs · ' + briefs.length + '</summary>' +
          briefs.map(b => `<a class="btn btn-sm" href="#/brief/${esc(b.id)}">${esc(b.title)} · ${esc(b.parentLabel || 'Original')} · ${esc(new Date(b.createdAt).toLocaleString())}</a>`).join('') + '</details>';
      }).catch(() => { history.hidden = false; history.textContent = 'Saved briefs could not be loaded.'; });
    }
    updateNavState();
    updateCaptureButtons();
    if (state.route === 'works') {
      applyLibraryFilters();
      for (const key of ['libraryProject', 'libraryFilter']) {
        $('#' + key).addEventListener('change', e => { state[key] = e.target.value; applyLibraryFilters(); });
      }
    }
    if (state.route === 'reviews') {
      renderReviewFocus();
    }
    if (state.route === 'compare') {
      mountComparePreviews();
    }
    if (state.route === 'version') {
      setupResize();
      afterDetailRender();
      updateCaptureStrip();
      if (state.capture.running && state.capture.workId === state.workId && state.capture.versionLabel === state.versionLabel) {
        ensureRive().then(() => { mountRiveNow(); updateCaptureStrip(); });
      }
      const vid = $('.preview-empty video');
      if (vid) {
        if (prefersReducedMotion()) { try { vid.pause(); } catch (_) {} }
        else { try { const p = vid.play(); if (p && p.catch) p.catch(() => {}); } catch (_) {} }
      }
    }
  }

  /* ---------- modal / palette / toast ---------- */
  const modalRoot = $('#modal-root');
  function openModal(spec) { state.modal = spec; renderModal(); }
  function closeModal(rerender = true) {
    if (!state.modal && modalRoot.hidden) return;
    state.modal = null;
    if (modalRoot) { modalRoot.hidden = true; modalRoot.innerHTML = ''; }
    if (rerender) render();
  }
  function modalShell(title, desc, bodyHtml, wide = false) {
    return `<div class="modal-backdrop" data-action="close-modal"></div>
      <div class="modal ${wide ? 'modal-wide' : ''}" role="dialog" aria-modal="true" aria-labelledby="modalTitle">
        <div class="modal-head"><div><h2 id="modalTitle">${title}</h2><p>${desc}</p></div><button class="icon-btn" type="button" data-action="close-modal" aria-label="Close">${icon('close')}</button></div>
        <div class="modal-body">${bodyHtml}</div>
      </div>`;
  }
  function renderModal() {
    if (!modalRoot) return;
    const m = state.modal;
    if (!m) { modalRoot.hidden = true; modalRoot.innerHTML = ''; return; }
    modalRoot.hidden = false;
    if (m.type === 'new-version') {
      const w = getWork(m.workId);
      const nextLabel = w && w.versions.length ? `v${Math.max(...w.versions.map(v => Number(/^v?(\d+)(?:\.|$)/i.exec(v.label)?.[1]) || 0)) + 1}` : 'v1';
      const isImageWork = w && workFormat(w) === 'image';
      modalRoot.innerHTML = modalShell(`New version · ${esc(w ? w.title : '')}`, isImageWork ? 'Each image version is an exact still asset with its own findings, inputs, markups and decisions.' : 'Each version is an exact snapshot with its own preview, capture metrics, findings and feedback.', `
        <div class="form-row">
          <div class="form-field"><label for="nv-label">Version label</label><input id="nv-label" value="${esc(nextLabel)}" autocomplete="off" /></div>
          <div class="form-field"><label for="nv-notes">What changed</label><input id="nv-notes" placeholder="One line describing this version…" autocomplete="off" /></div>
        </div>
        <div class="form-field">
          <label for="nv-file">Upload ${isImageWork ? 'image or screenshot' : '.zip archive or single HTML file'}</label>
          <input id="nv-file" type="file" accept="${isImageWork ? 'image/*' : '.zip,.html,.htm,image/*'}" />
        </div>
        <p class="form-hint">Recommended: zip the folder so HTML, CSS, fonts and images stay together (up to 512 MiB). The archive is safely extracted, hashed and snapshotted into the version store.${isImageWork ? ' Images show as still assets; browser capture does not apply.' : ''}</p>
        <div class="form-field">
          <label for="nv-entry">${isImageWork ? 'Or host path to an image' : 'Or host path to a folder or HTML file'} <span class="form-optional">optional when uploading</span></label>
          <input id="nv-entry" placeholder="${isImageWork ? '/path/to/hero-v5.webp' : '/path/to/folder or /path/to/index.html'}" autocomplete="off" />
        </div>
        <div class="form-field">
          <label for="nv-archive-entry">Entry inside archive <span class="form-optional">optional</span></label>
          <input id="nv-archive-entry" placeholder="index.html (auto-detected when omitted)" autocomplete="off" />
        </div>
        <div class="modal-actions"><button class="btn" type="button" data-action="close-modal">Cancel</button><button class="btn btn-primary" type="button" data-action="create-version" data-work="${esc(m.workId)}">${icon('plus')} Add version</button></div>
        <p class="form-error hidden" id="modalError" role="alert"></p>`);
    } else if (m.type === 'confirm-delete-work') {
      const w = getWork(m.workId);
      modalRoot.innerHTML = modalShell('Delete work?', 'This permanently removes the work, its versions, captures and feedback. Prefer Archive to hide it without losing the record.', `
        <p class="form-hint"><b>${esc(w ? w.title : m.workId)}</b> — ${w ? w.versions.length : 0} version(s) will be deleted. This cannot be undone.</p>
        <div class="modal-actions"><button class="btn" type="button" data-action="close-modal">Cancel</button><button class="btn btn-danger" type="button" data-action="confirm-delete-work" data-work="${esc(m.workId)}">${icon('trash')} Delete permanently</button></div>`);
    } else if (m.type === 'add-finding') {
      const w = getWork(m.workId);
      modalRoot.innerHTML = modalShell(`Add finding · ${esc(w ? w.title : '')} ${esc(m.versionLabel)}`, 'Findings attach to this exact version and route to the owning skill.', `
        <div class="form-field"><label for="af-title">Title</label><input id="af-title" placeholder="What is wrong, in one line" autocomplete="off" /></div>
        <div class="form-row">
          <div class="form-field"><label for="af-severity">Severity</label><select id="af-severity"><option value="high">High</option><option value="blocker">Blocker</option><option value="medium">Medium</option><option value="low">Low</option></select></div>
          <div class="form-field"><label for="af-facet">Facet</label><select id="af-facet"><option>Offer clarity</option><option>Truth &amp; placeholders</option><option>Conversion</option><option>Composition</option><option>Motion &amp; Rive</option><option>Responsive</option><option>Performance</option><option>Copy</option><option>App fidelity</option></select></div>
        </div>
        <div class="form-field"><label for="af-skill">Owner skill</label><select id="af-skill"><option>web-experience-design</option><option>web-motion-design</option><option>polish</option><option>performance</option><option>pricing-comp-capture</option><option>typography</option></select></div>
        <div class="form-field"><label for="af-detail">Detail</label><textarea id="af-detail" placeholder="What you saw, where, and why it matters…"></textarea></div>
        <div class="form-row">
          <div class="form-field"><label for="af-evidence">Evidence</label><input id="af-evidence" placeholder="Capture, section or selector" autocomplete="off" /></div>
          <div class="form-field"><label for="af-fix">Fix direction</label><input id="af-fix" placeholder="One concrete change" autocomplete="off" /></div>
        </div>
        <div class="modal-actions"><button class="btn" type="button" data-action="close-modal">Cancel</button><button class="btn btn-primary" type="button" data-action="create-finding" data-work="${esc(m.workId)}" data-version="${esc(m.versionLabel)}">${icon('plus')} Add finding</button></div>
        <p class="form-error hidden" id="modalError" role="alert"></p>`);
    } else if (m.type === 'new-project') {
      modalRoot.innerHTML = modalShell('New project', 'Projects group related design works — for example a product suite and its app pages.', `
        <div class="form-field"><label for="np-name">Project name</label><input id="np-name" placeholder="e.g. Vrooli Docs" autocomplete="off" /></div>
        <div class="form-field"><label for="np-desc">Description <span class="form-optional">optional</span></label><textarea id="np-desc" placeholder="What belongs in this project?"></textarea></div>
        <p class="form-hint">The project groups related works and versions.</p>
        <div class="modal-actions"><button class="btn" type="button" data-action="close-modal">Cancel</button><button class="btn btn-primary" type="button" data-action="create-project">${icon('plus')} Create project</button></div>
        <p class="form-error hidden" id="modalError" role="alert"></p>`);
    } else if (m.type === 'decision-compose') {
      const defaultWorkId = (m.workId && works[m.workId]) ? m.workId : workOrder[0];
      const dw = works[defaultWorkId];
      const defaultLabel = m.versionLabel && dw.versions.some(v => v.label === m.versionLabel) ? m.versionLabel : (dw.versions[0] ? dw.versions[0].label : '');
      modalRoot.innerHTML = modalShell('Request decision', 'Compose one operator decision from exact versions and deliver it through Notification Hub. Web Studio owns the decision record and the exact versions; Hub owns delivery and the answer.', `
        <div class="form-row">
          <div class="form-field"><label for="dc-work">Work</label><select id="dc-work">${workOrder.filter(id => works[id].versions.length).map(id => `<option value="${esc(id)}" ${id === defaultWorkId ? 'selected' : ''}>${esc(works[id].title)}</option>`).join('')}</select></div>
          <div class="form-field"><label for="dc-version">Exact version</label><select id="dc-version">${versionOptions(dw, defaultLabel)}</select></div>
        </div>
        <div class="form-field"><label for="dc-template">Template</label><select id="dc-template">${decisionTemplates.map(t => `<option value="${esc(t.id)}" ${m.template === t.id ? 'selected' : ''}>${esc(t.label)}</option>`).join('')}</select></div>
        <div class="form-field"><label for="dc-question">Question the operator answers</label><input id="dc-question" placeholder="e.g. Carry this direction into the app pages?" autocomplete="off" /></div>
        <div class="form-field"><label for="dc-rec">Recommendation</label><input id="dc-rec" placeholder="One sentence: what you recommend" autocomplete="off" /></div>
        <div class="form-field"><label for="dc-ratio">Why (one or two lines)</label><textarea id="dc-ratio" placeholder="The evidence that makes the choice clear…"></textarea></div>
        <div class="form-row">
          <div class="form-field"><label for="dc-fidelity">Fidelity label</label><select id="dc-fidelity"><option value="captured">captured</option><option value="composited">composited</option><option value="rendered">rendered</option><option value="sketch">sketch</option></select></div>
          <div class="form-field"><label for="dc-packet">Packet</label><input id="dc-packet" value="work/${esc(defaultWorkId)}/${esc(defaultLabel || 'v1')}/BRIEF.md" autocomplete="off" /></div>
        </div>
        <label class="form-hint" style="display:flex;align-items:flex-start;gap:8px;cursor:pointer"><input type="checkbox" id="dc-send" style="margin-top:2px" /> <span>Deliver through Notification Hub now. Leave unchecked to record the decision as awaiting delivery; Notification Hub owns pushes, expiry and receipts.</span></label>
        <p class="form-hint">UX redesigns follow the experience-engineering <span class="mono">present-ux-decisions</span> contract; other templates reuse Notification Hub page patterns. Answers write back to the exact version's feedback and status.</p>
        <div class="modal-actions"><button class="btn" type="button" data-action="close-modal">Cancel</button><button class="btn btn-primary" type="button" data-action="create-decision">${icon('spark')} Record decision</button></div>
        <p class="form-error hidden" id="modalError" role="alert"></p>`, true);
    } else if (m.type === 'decision-page') {
      const d = decisions[m.decisionId];
      if (!d) { modalRoot.innerHTML = ''; modalRoot.hidden = true; return; }
      const w = works[d.workId];
      const v = w ? getVersion(w, d.versionLabel) : null;
      const cv = w && d.compareLabel ? getVersion(w, d.compareLabel) : null;
      const t = decisionTemplate(d.template);
      modalRoot.innerHTML = `<div class="modal-backdrop" data-action="close-modal"></div>
        <div class="modal modal-decision" role="dialog" aria-modal="true" aria-labelledby="modalTitle">
          <div class="modal-head"><div><h2 id="modalTitle">Decision page · ${esc(w ? w.title : '')} ${esc(v ? v.label : '')}</h2><p>${esc(t.label)} · ${d.hubAsk ? 'delivered through Notification Hub as ' + esc(d.hubAsk) : 'recorded in Web Studio, awaiting delivery'} · answerable cold on a phone, light or dark.</p></div><button class="icon-btn" type="button" data-action="close-modal" aria-label="Close">${icon('close')}</button></div>
          <div class="modal-body">
            <div class="decision-modal-grid">
              <div class="hub-phone" aria-label="Composed Notification Hub decision page, phone width">
                <div class="hub-phone-bar"><span class="mono">Notification Hub</span><span class="fidelity-chip">${esc(d.fidelity)}</span></div>
                ${decisionPhoneHtml(d, w, v, cv)}
              </div>
              <aside class="decision-modal-side">
                <div class="dm-side-block">
                  <h4>Delivery</h4>
                  <dl class="dm-meta">
                    <div><dt>Channel</dt><dd>Notification Hub · <span class="mono">${esc(d.hubAsk || 'not delivered')}</span></dd></div>
                    <div><dt>Status</dt><dd>${decisionStatusChip(d)}</dd></div>
                    <div><dt>Hub state</dt><dd><span class="mono">${esc(d.hubState || (d.hubAsk ? 'unknown' : 'not delivered'))}</span></dd></div>
                    <div><dt>Template</dt><dd>${esc(t.label)}</dd></div>
                    <div><dt>Source</dt><dd class="mono">${esc(t.source)}</dd></div>
                    <div><dt>Packet</dt><dd class="mono">${esc(d.packet)}</dd></div>
                    <div><dt>${d.hubAsk ? 'Sent' : 'Recorded'}</dt><dd>${esc(d.sentAt)}</dd></div>
                    <div><dt>Version</dt><dd><a class="link-action" href="${versionHref(d)}">${esc(w ? w.title : '')} ${esc(v ? v.label : '')}</a></dd></div>
                  </dl>
                </div>
                <div class="dm-side-block">
                  <h4>Boundary</h4>
                  <p class="dm-note">Notification Hub owns delivery, pushes, expiry and receipts. Web Studio owns this decision record, the exact versions and the feedback the answer writes back to.</p>
                </div>
                ${!d.hubAsk && d.status !== 'answered' ? `<div class="dm-side-block"><h4>Send through Hub</h4><p class="dm-note">Not delivered yet. Send the composed page through Notification Hub to collect the operator's answer.</p><button class="btn btn-sm" type="button" data-action="send-decision" data-decision="${esc(d.id)}">${icon('spark')} Deliver through Hub</button></div>` : ''}
                ${d.hubAsk && d.hubAsk !== 'dry-run' && d.status !== 'answered' ? `<div class="dm-side-block"><h4>Answer sync</h4><p class="dm-note">Pull the latest operator answer from Notification Hub. Hub owns delivery and answer transport; Web Studio writes it back to the exact version.</p><button class="btn btn-sm" type="button" data-action="sync-decision" data-decision="${esc(d.id)}">${icon('refresh')} Sync answer from Hub</button></div>` : ''}
                ${d.answer ? `<div class="dm-side-block"><h4>Recorded answer</h4><p class="dm-answer-line"><b>${esc(decisionAnswerLabel(d))}</b><small>${esc(d.answeredAt || '')} · written to ${esc(v ? v.label : 'version')} feedback</small></p>${d.answerSummary ? `<p class="dm-note">${esc(d.answerSummary)}</p>` : ''}<a class="btn btn-sm" href="${versionHref(d)}">Open ${esc(v ? v.label : 'version')} ${icon('arrowRight')}</a></div>` : ''}
              </aside>
            </div>
          </div>
        </div>`;
    } else if (m.type === 'export') {
      modalRoot.innerHTML = modalShell(`Feedback record · ${esc(m.workId)} ${esc(m.versionLabel)}`, 'Exact-version JSON exported from the Web Studio API.', `
        <pre id="exportJson">${esc(state.exportText)}</pre>
        <div class="modal-actions"><button class="btn" type="button" data-action="close-modal">Close</button><button class="btn btn-primary" type="button" data-action="copy-feedback">${icon('copy')} Copy JSON</button></div>`);
    }
    focusModal();
  }
  function focusModal() {
    if (!modalRoot || modalRoot.hidden) return;
    const target = modalRoot.querySelector('input, select, textarea, button.btn-primary');
    if (target) { try { target.focus(); if (target.select && target.tagName === 'INPUT') target.select(); } catch (_) {} }
  }
  function showModalError(msg) {
    const el = $('#modalError');
    if (el) { el.textContent = msg; el.classList.remove('hidden'); }
  }
  function openPalette(workId = null) {
    state.palette.workId = workId;
    state.palette.mode = 'recent';
    state.palette.trigger = document.activeElement;
    state.palette.open = true; state.palette.query = ''; state.palette.index = 0; state.modal = null;
    renderPalette();
  }
  function closePalette(rerenderModal = false) {
    if (!state.palette.open) return;
    state.palette.open = false; state.palette.query = ''; state.palette.index = 0;
    if (modalRoot) { modalRoot.hidden = true; modalRoot.innerHTML = ''; }
    state.palette.trigger?.focus?.({preventScroll:true});
    if (rerenderModal) render();
  }
  function paletteItems() {
    const q = state.palette.query.trim().toLowerCase();
    if (state.palette.workId) {
      const w = works[state.palette.workId];
      const newest = versionRows(w.versions);
      const latest = newest[0]?.version;
      const terms = q.split(/\s+/).filter(Boolean);
      const rows = state.palette.mode === 'branches' ? versionRows(w.versions, true) : newest;
      return rows.filter(({version:v}) => {
        const text = [v.label,v.notes,v.entry,v.revises,v.date,v.author].join(' ').toLowerCase();
        return terms.every(term => text.includes(term));
      }).map(({version,depth}) => ({
        version, depth: q ? 0 : depth, latest: version === latest, hash: `#/work/${w.id}/${version.label}`
      }));
    }
    const items = [
      { group: 'Go to', icon: 'library', title: 'Works', sub: 'All design works', hash: '#/works' },
      { group: 'Go to', icon: 'queue', title: 'Reviews', sub: `${reviewCounts().needs} need answer · ${reviewsList.length} total`, hash: '#/reviews' },
      { group: 'Go to', icon: 'quality', title: 'Quality', sub: 'Skills', hash: '#/quality' },
      { group: 'Go to', icon: 'library', title: 'Design library', sub: 'Design styles, skills and references', hash: '#/library' },
      { group: 'Go to', icon: 'system', title: 'How it works', sub: 'Explore a design in Fieldwork', hash: '#/system' },
      { group: 'Go to', icon: 'system', title: 'Workspace evidence', sub: 'Recorded prompts, captures and revisions', hash: '#/system/evidence' }
    ];
    workOrder.forEach(id => {
      const w = works[id];
      if (w.archived) return;
      items.push({ group: 'Works', icon: 'folder', title: w.title, sub: w.target, hash: workEntryHref(w) });
      w.versions.forEach(v => {
        items.push({
          group: 'Versions', icon: 'layout', title: `${w.title} ${v.label}`,
          sub: v === primaryVersion(w) ? 'Entry' : v.revises ? 'Revises ' + v.revises : v.notes || v.entry, hash: `#/work/${id}/${v.label}`,
          keywords: `${w.title} ${w.target} ${w.kind} ${w.formatLabel || ''} ${v.label} ${v.notes} metrics captures lighthouse performance findings feedback preview review decision`
        });
      });
    });
    items.push({ group: 'Actions', icon: 'spark', title: 'Request decision', sub: 'Notification Hub', action: 'new-decision' });
    items.push({ group: 'Actions', icon: 'plus', title: 'New work', sub: 'Write a creative brief', action: 'new-work' });
    items.push({ group: 'Actions', icon: 'moon', title: 'Toggle light / dark theme', sub: 'Appearance', action: 'toggle-theme' });
    if (!q) return items;
    const tokens = q.split(/\s+/).filter(Boolean);
    return items.filter(it => {
      const hay = `${it.title} ${it.sub} ${it.group} ${it.keywords || ''}`.toLowerCase();
      return tokens.every(tok => hay.includes(tok));
    });
  }
  const versionTime = new Intl.DateTimeFormat(undefined, {
    month: 'short', day: 'numeric', year: 'numeric', hour: 'numeric', minute: '2-digit'
  });
  function versionPickerItem(it, i) {
    const v = it.version;
    const stamp = Date.parse(v.createdAt);
    const date = Number.isFinite(stamp) ? versionTime.format(stamp) : v.date;
    const active = state.versionLabel === v.label;
    const image = v.thumb || (v.media === 'image' && v.preview);
    return `<button type="button" class="palette-item version-result" data-action="palette-pick" data-index="${i}"
      style="--depth:${Math.min(it.depth, 5)}" ${active ? 'aria-current="page"' : ''}>
      ${it.depth ? '<i aria-hidden="true">↳</i>' : ''}
      <span class="pick-thumb">${image ? `<img alt="" src="${esc(image)}" loading="lazy">` : icon('layout')}</span>
      <span class="pick-info"><b>${esc(v.label)}</b>
        <time title="${esc(v.createdAt)}">${v.sequence ? '#' + esc(v.sequence) + ' · ' : ''}${esc(date)}</time>
        ${v.revises ? `<em>From ${esc(v.revises)}</em>` : ''}
      </span>
      ${active ? '<small>Viewing</small>' : it.latest ? '<small>Newest</small>' : ''}
    </button>`;
  }
  function focusPaletteItem() {
    const list = $('#paletteList');
    list.querySelector('.focus')?.classList.remove('focus');
    const row = list.querySelector(`[data-index="${state.palette.index}"]`);
    if (row) {
      row.classList.add('focus');
      row.scrollIntoView({block:'nearest'});
    }
  }
  function renderPalette() {
    if (!state.palette.open || !modalRoot) return;
    const scoped = Boolean(state.palette.workId);
    const items = paletteItems();
    state.palette.index = clamp(state.palette.index, 0, Math.max(0, items.length - 1));
    if (!$('#paletteList')) {
      modalRoot.hidden = false;
      modalRoot.innerHTML = `<div class="modal-backdrop" data-action="close-palette"></div>
        <div class="palette ${scoped ? 'versions-palette' : ''}" role="dialog" aria-modal="true" aria-label="${scoped ? 'All versions' : 'Search and jump'}">
          <div class="palette-input">${icon('search')}<input id="paletteInput" type="text" placeholder="${scoped ? 'Search versions…' : 'Search works, versions and actions…'}" autocomplete="off" aria-label="Search" />
          <button type="button" class="icon-btn" data-action="close-palette" aria-label="Close search">${icon('close')}</button></div>
          ${scoped ? '<div class="pick-modes"><button data-action="pick-mode" data-mode="recent">Newest first</button><button data-action="pick-mode" data-mode="branches">Branches</button><small role="status"></small></div>' : ''}
          <div class="palette-list" id="paletteList"></div>
        </div>`;
      $('#paletteInput').focus();
    }
    let last = '', html = '';
    items.forEach((it, i) => {
      if (it.version) { html += versionPickerItem(it,i); return; }
      if (it.group !== last) { html += `<div class="palette-group">${esc(it.group)}</div>`; last = it.group; }
      html += `<button class="palette-item" type="button" data-action="palette-pick" data-index="${i}">${icon(it.icon)}<span>${esc(it.title)}</span><small>${esc(it.sub)}</small></button>`;
    });
    if (scoped) {
      $$('.pick-modes button').forEach(b=>b.setAttribute('aria-pressed',String(state.palette.mode===b.dataset.mode)));
      $('.pick-modes small').textContent = items.length + ' of ' + works[state.palette.workId].versions.length;
    }
    $('#paletteList').innerHTML = html || '<div class="palette-empty">No matches.</div>';
    $('#paletteList').scrollTop = 0;
    focusPaletteItem();
  }
  function runPaletteItem(index) {
    const it = paletteItems()[index];
    if (!it) return;
    state.palette.open = false; state.palette.query = ''; state.palette.index = 0;
    if (modalRoot) { modalRoot.hidden = true; modalRoot.innerHTML = ''; }
    if (it.action) handleAction(it.action, null, null);
    else if (it.hash) navigate(it.hash);
  }
  let toastTimer = null;
  function toast(msg) {
    const root = $('#toast-root');
    if (!root) return;
    root.innerHTML = `<div class="toast"><i></i><span>${esc(msg)}</span><button class="toast-close" type="button" data-action="dismiss-toast" aria-label="Dismiss">×</button></div>`;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => { if (root) root.innerHTML = ''; }, 3600);
  }

  /* ---------- actions ---------- */
  async function handleAction(action, el) {
    switch (action) {
      case 'open-sidebar': document.body.classList.add('sidebar-open'); break;
      case 'close-sidebar': document.body.classList.remove('sidebar-open'); break;
      case 'find-version': openPalette(state.workId); break;
      case 'open-palette': openPalette(); break;
      case 'close-palette': closePalette(); break;
      case 'close-modal': closeModal(); break;
      case 'dismiss-toast': { const r = $('#toast-root'); if (r) r.innerHTML = ''; break; }
      case 'set-theme': {
        const val = el.dataset.themeValue;
        state.theme = val; store.set('web-studio.theme.v2', val); applyTheme();
        break;
      }
      case 'toggle-theme': {
        const cur = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark';
        state.theme = cur; store.set('web-studio.theme.v2', cur); applyTheme();
        toast(`Theme: ${cur}`);
        break;
      }
      case 'new-work': navigate('#/commission'); break;
      case 'new-project': openModal({ type: 'new-project' }); break;
      case 'toggle-project': {
        const pid = el.dataset.project;
        const body = document.querySelector(`[data-project-body="${pid}"]`);
        if (!body) break;
        const collapsed = !body.classList.toggle('hidden');
        state.collapsedProjects[pid] = collapsed;
        el.classList.toggle('collapsed', collapsed);
        el.setAttribute('aria-expanded', String(!collapsed));
        el.setAttribute('aria-label', `${collapsed ? 'Expand' : 'Collapse'} ${projects[pid] ? projects[pid].name : ''}`);
        break;
      }
      case 'new-version': openModal({ type: 'new-version', workId: el.dataset.work || state.workId }); break;
      case 'archive-work': {
        const id = el.dataset.work || state.workId;
        const w = getWork(id);
        if (!w) break;
        try {
          await api.patch('/api/v1/works/' + encodeURIComponent(id), { archived: !w.archived });
          toast(w.archived ? 'Unarchived' : 'Archived');
          await refreshData();
        } catch (err) { toast('Archive failed: ' + err.message); }
        break;
      }
      case 'delete-work': openModal({ type: 'confirm-delete-work', workId: el.dataset.work || state.workId }); break;
      case 'confirm-delete-work': {
        const id = el.dataset.work;
        try {
          await api.del('/api/v1/works/' + encodeURIComponent(id));
          closeModal(false);
          toast('Work deleted');
          state.workId = null;
          if (location.hash === '#/works') { await refreshData(); } else { location.hash = '#/works'; }
        } catch (err) { toast('Delete failed: ' + err.message); }
        break;
      }
      case 'new-decision': openModal({ type: 'decision-compose', workId: el.dataset.work || null, versionLabel: el.dataset.version || null }); break;
      case 'open-decision-page': openModal({ type: 'decision-page', decisionId: el.dataset.decision }); break;
      case 'create-decision': {
        const w = getWork(($('#dc-work') || {}).value);
        if (!w) { showModalError('Choose a work.'); break; }
        const v = getVersion(w, ($('#dc-version') || {}).value);
        if (!v) { showModalError('Choose an exact version.'); break; }
        const question = (($('#dc-question') || {}).value || '').trim();
        const recommendation = (($('#dc-rec') || {}).value || '').trim();
        if (!question) { showModalError('Enter the question the operator answers.'); break; }
        if (!recommendation) { showModalError('Enter your recommendation.'); break; }
        const tpl = ($('#dc-template') || {}).value || 'ux-redesign';
        const sendNow = Boolean($('#dc-send') && $('#dc-send').checked);
        try {
          const created = await api.post('/api/v1/decisions', {
            workId: w.id, versionLabel: v.label, template: tpl, question, recommendation,
            rationale: (($('#dc-ratio') || {}).value || '').trim(),
            fidelity: ($('#dc-fidelity') || {}).value || 'captured',
            packet: (($('#dc-packet') || {}).value || '').trim(),
            send: sendNow, dryRun: false
          });
          closeModal(false);
          await loadOverview();
          navigate(`#/work/${w.id}/${v.label}`);
          toast(sendNow ? `Decision delivered through Notification Hub · ${created.hubAsk || created.id}` : `Decision recorded as awaiting answer · ${created.id}`);
        } catch (err) {
          showModalError(err.message || String(err));
        }
        break;
      }
      case 'send-decision': {
        const id = el.dataset.decision;
        try {
          const out = await api.post(`/api/v1/decisions/${encodeURIComponent(id)}/send`, { dryRun: false });
          closeModal(false);
          await loadOverview();
          render();
          toast(`Delivered through Notification Hub · ${out.askId || id}`);
        } catch (err) {
          toast(`Delivery failed: ${err.message}`);
        }
        break;
      }
      case 'sync-decision': {
        const id = el.dataset.decision;
        try {
          const out = await api.post(`/api/v1/decisions/${encodeURIComponent(id)}/sync`, {});
          await loadOverview();
          if (state.modal && state.modal.type === 'decision-page' && state.modal.decisionId === id) renderModal();
          else render();
          if (out.changed && out.decision) {
            toast(`Answer synced from Notification Hub · ${out.decision.answer}`);
          } else {
            toast(`No answer yet${out.hubState ? ' · Hub state: ' + out.hubState : ''}`);
          }
        } catch (err) {
          toast(`Sync failed: ${err.message}`);
        }
        break;
      }
      case 'answer-decision': {
        const d = decisions[el.dataset.decision];
        if (!d) break;
        const answer = el.dataset.answer;
        try {
          await api.post(`/api/v1/decisions/${encodeURIComponent(d.id)}/answer`, { answer });
          const w = works[d.workId];
          const v = w ? getVersion(w, d.versionLabel) : null;
          const verdict = answer === 'approve' ? 'Approve' : answer === 'promising' ? 'Promising' : 'Needs work';
          closeModal(false);
          await loadOverview();
          render();
          toast(w && v ? `Answer recorded · ${w.title} ${v.label} → ${verdict}` : 'Answer recorded');
        } catch (err) {
          toast(`Answer failed: ${err.message}`);
        }
        break;
      }
      case 'add-finding': openModal({ type: 'add-finding', workId: el.dataset.work, versionLabel: el.dataset.version }); break;
      case 'clear-library-filters': {
        state.libraryFilter = 'all'; state.libraryQuery = ''; state.libraryProject = 'all';
        render();
        break;
      }
      case 'set-work-tab': state.workTab = el.dataset.tab; render(); break;
      case 'set-review-filter': {
        state.reviewFilter = el.dataset.filter || 'all';
        const visible = filteredReviews();
        if (!visible.some(r => r.id === state.reviewSelectedId)) state.reviewSelectedId = visible[0] ? visible[0].id : null;
        try { history.replaceState(null, '', '#/reviews' + (state.reviewFilter === 'all' ? '' : '/' + state.reviewFilter)); } catch (_) {}
        render();
        break;
      }
      case 'clear-review-filters': {
        state.reviewFilter = 'all'; state.reviewQuery = '';
        try { history.replaceState(null, '', '#/reviews'); } catch (_) {}
        render();
        break;
      }
      case 'select-review': {
        const r = reviewsList.find(x => x.id === el.dataset.reviewId);
        const w = r ? getWork(r.workId) : null;
        const v = r ? reviewVersion(r) : null;
        if (!r || !w || !v) break;
        if (reviewListOnly.matches) { navigate(`#/work/${w.id}/${v.label}`); break; }
        state.reviewSelectedId = r.id;
        const list = $('#reviewList');
        if (list) list.innerHTML = renderReviewRowsHtml();
        renderReviewFocus();
        break;
      }
      case 'set-version-tab': {
        state.versionTab = el.dataset.tab; state.findingOpen = null;
        const page = $('.version-page');
        if (page) page.dataset.tab = state.versionTab;
        refreshVersionDetail();
        break;
      }
      case 'set-finding-filter': state.findingFilter = el.dataset.filter; refreshVersionDetail(); break;
      case 'set-metric-chart': {
        state.metricChart = el.dataset.metric;
        refreshVersionDetail();
        break;
      }
      case 'select-input-block': {
        state.inputBlock = el.dataset.block;
        refreshVersionDetail();
        break;
      }
      case 'copy-prompt': {
        const w = getWork(state.workId);
        const v = getVersion(w, state.versionLabel);
        const trace = traceFor(w, v);
        if (!trace) break;
        const text = tracePromptText(trace);
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(text).then(() => toast('Copied')).catch(() => toast('Clipboard unavailable — inspect blocks individually'));
        } else toast('Clipboard unavailable — inspect blocks individually');
        break;
      }
      case 'open-linked-finding': {
        const w = getWork(state.workId);
        const v = getVersion(w, state.versionLabel);
        const decision = w && v ? decisionForVersion(w, v) : null;
        state.versionTab = decision ? 'decision' : (v && isImageVersion(v)) ? 'feedback' : 'results';
        state.findingFilter = 'all';
        state.findingOpen = el.dataset.finding;
        refreshVersionDetail();
        const detail = $('.rail-findings');
        if (detail) detail.open = true;
        const body = $('#detailBody');
        if (body) body.scrollTop = 0;
        break;
      }
      case 'toggle-finding': {
        const id = el.dataset.finding;
        state.findingOpen = state.findingOpen === id ? null : id;
        refreshVersionDetail();
        break;
      }
      case 'resolve-finding': {
        const w = getWork(state.workId);
        const v = getVersion(w, state.versionLabel);
        const f = v && (v.findings || []).find(x => x.id === el.dataset.finding);
        if (!w || !v || !f) break;
        const nextState = f.state === 'resolved' ? 'open' : 'resolved';
        try {
          await api.patch(`/api/v1/versions/${encodeURIComponent(versionIdFor(w, v))}/findings/${encodeURIComponent(f.id)}`, { state: nextState });
          f.state = nextState;
          state.findingOpen = f.id;
          refreshVersionDetail();
          updateNavState();
          toast(`${f.id} ${nextState === 'resolved' ? 'marked resolved' : 'reopened'}`);
        } catch (err) {
          toast(`Finding update failed: ${err.message}`);
        }
        break;
      }
      case 'set-markup-tool': {
        state.drawTool = el.dataset.tool;
        updateCanvasToolUI();
        break;
      }
      case 'set-draw-tool': {
        state.drawTool = el.dataset.tool || 'select';
        updateCanvasToolUI();
        if (state.drawTool === 'select') state.feedbackDraft.draftShape = null;
        renderCanvasOverlay();
        break;
      }
      case 'set-markup-color': {
        state.markupColor = el.dataset.color;
        updateCanvasToolUI();
        break;
      }
      case 'undo-draft-markup': {
        state.feedbackDraft.markups.pop();
        state.feedbackDraft.draftShape = null;
        renderCanvasOverlay();
        updateComposerMeta();
        updateSendState();
        break;
      }
      case 'clear-draft-markups': {
        state.feedbackDraft.markups = [];
        state.feedbackDraft.draftShape = null;
        renderCanvasOverlay();
        updateComposerMeta();
        updateSendState();
        break;
      }
      case 'remove-draft-markup': {
        state.feedbackDraft.markups = state.feedbackDraft.markups.filter(m => m.id !== el.dataset.id);
        renderCanvasOverlay();
        updateComposerMeta();
        updateSendState();
        break;
      }
      case 'highlight-markup': {
        const id = el.dataset.id;
        state.feedbackDraft.highlightMarkup = state.feedbackDraft.highlightMarkup === id ? null : id;
        $$('.markup-chip').forEach(chip => chip.classList.toggle('active', chip.dataset.id === state.feedbackDraft.highlightMarkup));
        renderCanvasOverlay();
        break;
      }
      case 'pick-feedback-attachments': {
        const input = $('#feedbackAttachInput');
        if (input) input.click();
        break;
      }
      case 'remove-draft-attachment': {
        const id = el.dataset.id;
        state.feedbackDraft.attachments = state.feedbackDraft.attachments.filter(a => a.id !== id);
        const w = getWork(state.workId);
        const v = getVersion(w, state.versionLabel);
        if (w && v && id) api.del(`/api/v1/versions/${encodeURIComponent(versionIdFor(w, v))}/attachments/${encodeURIComponent(id)}`).catch(() => {});
        updateComposerMeta();
        updateSendState();
        break;
      }
      case 'toggle-verdict-menu': {
        state.feedbackDraft.verdictOpen = !state.feedbackDraft.verdictOpen;
        updateVerdictUI();
        break;
      }
      case 'set-draft-decision': {
        const key = el.dataset.answer;
        state.feedbackDraft.decisionChoice = state.feedbackDraft.decisionChoice === key ? '' : key;
        updateDecisionChoiceUI();
        break;
      }
      case 'clear-draft-decision': {
        state.feedbackDraft.decisionChoice = '';
        updateDecisionChoiceUI();
        break;
      }
      case 'set-draft-verdict': {
        const val = el.dataset.verdict;
        state.feedbackDraft.verdict = state.feedbackDraft.verdict === val ? '' : val;
        state.feedbackDraft.verdictOpen = false;
        updateVerdictUI();
        break;
      }
      case 'clear-draft-verdict': {
        state.feedbackDraft.verdict = '';
        updateVerdictUI();
        break;
      }
      case 'toggle-ratings-panel': {
        state.feedbackDraft.ratingOpen = !state.feedbackDraft.ratingOpen;
        updateRatingsUI();
        break;
      }
      case 'clear-draft-ratings': {
        state.feedbackDraft.ratings = {};
        const panel = $('#ratingsPanel');
        if (panel) panel.innerHTML = ratingsPanelHtml(state.feedbackDraft);
        updateRatingsUI();
        break;
      }
      case 'send-feedback-entry': {
        await sendFeedbackEntry();
        break;
      }
      case 'markup-undo': {
        const w = getWork(state.workId);
        const v = getVersion(w, state.versionLabel);
        if (v && v.feedback.markups && v.feedback.markups.length) {
          v.feedback.markups.pop();
          state.selectedMarkup = null;
          refreshVersionDetail();
          updateFeedbackPreview();
          await persistFeedback(w, v);
        }
        break;
      }
      case 'markup-clear': {
        const w = getWork(state.workId);
        const v = getVersion(w, state.versionLabel);
        if (w && v) {
          v.feedback.markups = [];
          state.selectedMarkup = null;
          refreshVersionDetail();
          updateFeedbackPreview();
          await persistFeedback(w, v);
          toast('Visual markups cleared');
        }
        break;
      }
      case 'markup-remove': {
        const w = getWork(state.workId);
        const v = getVersion(w, state.versionLabel);
        if (w && v) {
          v.feedback.markups = (v.feedback.markups || []).filter(m => m.id !== el.dataset.id);
          state.selectedMarkup = null;
          refreshVersionDetail();
          updateFeedbackPreview();
          await persistFeedback(w, v);
        }
        break;
      }
      case 'pick-attachments': {
        const input = $('#attachInput');
        if (input) input.click();
        break;
      }
      case 'add-attachment-link': {
        const w = getWork(state.workId);
        const v = getVersion(w, state.versionLabel);
        if (!w || !v) break;
        const nameEl = $('#attachLinkName');
        const urlEl = $('#attachLinkUrl');
        const url = urlEl ? urlEl.value.trim() : '';
        if (!url) { if (urlEl) urlEl.focus(); toast('Enter a reference URL first'); break; }
        const name = (nameEl && nameEl.value.trim()) || url.replace(/^https?:\/\//, '').replace(/\/.*$/, '');
        v.feedback.attachments = v.feedback.attachments || [];
        v.feedback.attachments.push({ id: 'att' + Date.now(), kind: 'link', name, url });
        try {
          await persistFeedback(w, v);
          refreshVersionDetail();
          updateFeedbackPreview();
          toast('Reference link attached');
        } catch (err) { toast('Link save failed: ' + err.message); }
        break;
      }
      case 'remove-attachment': {
        const w = getWork(state.workId);
        const v = getVersion(w, state.versionLabel);
        if (w && v) {
          v.feedback.attachments = (v.feedback.attachments || []).filter(a => a.id !== el.dataset.id);
          refreshVersionDetail();
          updateFeedbackPreview();
          await persistFeedback(w, v);
        }
        break;
      }
      case 'set-verdict': {
        const w = getWork(state.workId);
        const v = getVersion(w, state.versionLabel);
        if (!v) break;
        v.feedback.verdict = el.dataset.verdict;
        refreshVersionDetail();
        break;
      }
      case 'save-feedback': {
        const w = getWork(el.dataset.work);
        const v = getVersion(w, el.dataset.version);
        if (!w || !v) break;
        try {
          await persistFeedback(w, v, { recorded: true });
          await loadOverview();
          render();
          toast(`Review saved for ${w.title} ${v.label} · ${v.feedback.verdict}`);
        } catch (err) {
          toast(`Save failed: ${err.message}`);
        }
        break;
      }
      case 'export-feedback': {
        const w = getWork(el.dataset.work);
        const v = getVersion(w, el.dataset.version);
        if (!w || !v) break;
        state.exportText = prettyFeedback(w, v);
        openModal({ type: 'export', workId: w.id, versionLabel: v.label });
        break;
      }
      case 'copy-feedback': {
        const text = state.exportText || '';
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(text).then(() => toast('Feedback JSON copied')).catch(() => toast('Clipboard unavailable — select the JSON manually'));
        } else toast('Clipboard unavailable — select the JSON manually');
        break;
      }
      case 'create-project': {
        const name = (($('#np-name') || {}).value || '').trim();
        if (!name) { showModalError('Enter a project name.'); break; }
        try {
          const created = await api.post('/api/v1/projects', { name, description: (($('#np-desc') || {}).value || '').trim() });
          state.collapsedProjects[created.id] = false;
          closeModal(false);
          await loadOverview();
          navigate('#/works');
          toast(`Project “${name}” created`);
        } catch (err) { showModalError(err.message || String(err)); }
        break;
      }
      case 'create-version': {
        const w = getWork(el.dataset.work);
        if (!w) break;
        let label = (($('#nv-label') || {}).value || '').trim();
        const notes = (($('#nv-notes') || {}).value || '').trim();
        const hostPath = (($('#nv-entry') || {}).value || '').trim();
        const archiveEntry = (($('#nv-archive-entry') || {}).value || '').trim();
        const fileInput = $('#nv-file');
        const uploadFile = fileInput && fileInput.files && fileInput.files[0] ? fileInput.files[0] : null;
        if (!label) { showModalError('Enter a version label.'); break; }
        if (!/^v?\d+$/.test(label)) { showModalError('Use a version label like v5 or 5.'); break; }
        if (!label.startsWith('v')) label = 'v' + label;
        if (w.versions.some(v => v.label === label)) { showModalError(`${label} already exists on this work.`); break; }
        if (!uploadFile && !hostPath) { showModalError('Choose an archive/file to upload or enter a host path.'); break; }
        try {
          if (uploadFile) {
            const fd = new FormData();
            fd.append('file', uploadFile);
            fd.append('label', label);
            fd.append('notes', notes);
            if (archiveEntry) fd.append('entry', archiveEntry);
            await api.upload(`/api/v1/works/${encodeURIComponent(w.id)}/versions/upload`, fd);
          } else {
            await api.post(`/api/v1/works/${encodeURIComponent(w.id)}/versions`, { path: hostPath, entry: archiveEntry, label, notes });
          }
          state.findingOpen = null; state.versionTab = 'results'; state.findingFilter = 'open';
          closeModal(false);
          await loadOverview();
          navigate(`#/work/${w.id}/${label}`);
          toast(`${uploadFile ? 'Uploaded snapshot' : 'Snapshot added'} · ${w.title} ${label}`);
        } catch (err) { showModalError(err.message || String(err)); }
        break;
      }
      case 'create-finding': {
        const w = getWork(el.dataset.work);
        const v = getVersion(w, el.dataset.version);
        if (!w || !v) break;
        const title = (($('#af-title') || {}).value || '').trim();
        if (!title) { showModalError('Enter a title for the finding.'); break; }
        const body = {
          severity: $('#af-severity').value,
          facet: $('#af-facet').value,
          skill: $('#af-skill').value,
          title,
          detail: ($('#af-detail') || {}).value || 'No detail provided.',
          evidence: ($('#af-evidence') || {}).value || 'Manual review',
          fix: ($('#af-fix') || {}).value || 'Define a concrete fix.'
        };
        try {
          const created = await api.post(`/api/v1/versions/${encodeURIComponent(versionIdFor(w, v))}/findings`, body);
          const decision = decisionForVersion(w, v);
          state.versionTab = decision ? 'decision' : isImageVersion(v) ? 'feedback' : 'results';
          state.findingFilter = 'all'; state.findingOpen = created.id;
          closeModal(false);
          await loadOverview();
          render();
          const findings = $('.rail-findings');
          if (findings) findings.open = true;
          toast(`${created.id} added to ${w.title} ${v.label}`);
        } catch (err) { showModalError(err.message || String(err)); }
        break;
      }
      case 'run-capture': runCapture(); break;
      case 'set-preset': {
        const preset = el.dataset.preset;
        state.preset = preset;
        const stage = $('#previewStage');
        if (stage) stage.dataset.preset = preset;
        $$('.preview-tools .seg button').forEach(b => b.classList.toggle('active', b === el));
        setTimeout(() => { syncPreviewViewportReadout(); renderCanvasOverlay(); }, 30);
        break;
      }
      case 'preview-reload': {
        const frame = $('#previewFrame');
        if (frame) {
          mountPreviewFrame(frame, frame.dataset.preview || (getVersion(getWork(state.workId), state.versionLabel) || {}).preview, true);
        }
        break;
      }
      case 'set-mobile-pane': {
        state.mobilePane = el.dataset.pane;
        const ws = $('#versionWs');
        if (ws) ws.dataset.mobilePane = state.mobilePane;
        $$('.pane-switch button').forEach(b => b.classList.toggle('active', b === el));
        setTimeout(() => { syncPreviewViewportReadout(); renderCanvasOverlay(); }, 30);
        break;
      }
      case 'compare-swap': {
        const w = getWork(state.workId);
        if (!w) break;
        const tmp = state.compareA; state.compareA = state.compareB; state.compareB = tmp;
        render();
        break;
      }
      case 'pick-mode':
        state.palette.mode = el.dataset.mode;
        state.palette.index = 0;
        renderPalette();
        break;
      case 'palette-pick': runPaletteItem(Number(el.dataset.index)); break;
      default: break;
    }
  }

  async function persistFeedback(w, v, extra = {}) {
    const f = v.feedback || {};
    return api.put(`/api/v1/versions/${encodeURIComponent(versionIdFor(w, v))}/feedback`, {
      verdict: f.verdict || 'Needs work',
      scores: f.scores || {},
      notes: f.notes || '',
      recorded: extra.recorded === undefined ? Boolean(f.recorded) : extra.recorded,
      markups: f.markups || [],
      attachments: f.attachments || []
    });
  }

  document.addEventListener('click', (e) => {
    if (state.feedbackDraft.verdictOpen && !e.target.closest('.verdict-wrap')) {
      state.feedbackDraft.verdictOpen = false;
      updateVerdictUI();
    }
  });

  /* ---------- input handling ---------- */
  function updateFeedbackPreview() {
    const w = getWork(state.workId);
    const v = getVersion(w, state.versionLabel);
    if (!w || !v) return;
    const pre = $('#feedbackJson');
    if (pre) pre.textContent = prettyFeedback(w, v);
  }
  document.addEventListener('click', (e) => {
    const actionEl = e.target.closest('[data-action]');
    if (!actionEl) return;
    const action = actionEl.dataset.action;
    if (actionEl.tagName === 'A' && actionEl.getAttribute('href')) return;
    if (actionEl.tagName !== 'A' || action !== 'close-modal' && action !== 'close-palette') e.preventDefault();
    if (action === 'resolve-finding' || action === 'save-feedback' || action === 'toggle-finding') {
      // allow event through
    }
    handleAction(action, actionEl, e);
  });
  document.addEventListener('input', (e) => {
    const t = e.target;
    if (!t) return;
    if (t.id === 'librarySearch') { state.libraryQuery = t.value; applyLibraryFilters(); return; }
    if (t.id === 'reviewSearch') { state.reviewQuery = t.value; refreshReviewStream(); return; }
    if (t.id === 'paletteInput') { state.palette.query = t.value; state.palette.index = 0; renderPalette(); return; }
    if (t.matches && t.matches('[data-feedback-score]')) {
      const w = getWork(state.workId);
      const v = getVersion(w, state.versionLabel);
      if (!w || !v) return;
      const key = t.dataset.feedbackScore;
      v.feedback.scores[key] = Number(t.value);
      const val = document.querySelector(`[data-score-val="${key}"]`);
      if (val) val.textContent = t.value;
      t.style.setProperty('--fill', Math.round(((Number(t.value) - 1) / 9) * 100) + '%');
      updateFeedbackPreview();
      return;
    }
    if (t.id === 'fb-notes') {
      const w = getWork(state.workId);
      const v = getVersion(w, state.versionLabel);
      if (v) { v.feedback.notes = t.value; updateFeedbackPreview(); }
      return;
    }
    if (t.id === 'markupNote') {
      const w = getWork(state.workId);
      const v = getVersion(w, state.versionLabel);
      if (v) {
        const m = (v.feedback.markups || []).find(x => x.id === state.selectedMarkup);
        if (m) { m.note = t.value; updateFeedbackPreview(); }
      }
    }
  });
  document.addEventListener('change', (e) => {
    const t = e.target;
    if (t && t.id === 'librarySort') { state.librarySort = t.value; render(); return; }
    if (t && t.id === 'dc-work') {
      const w = getWork(t.value);
      const sel = $('#dc-version');
      if (w && sel) sel.innerHTML = versionOptions(w, w.versions[0] ? w.versions[0].label : '');
      const packet = $('#dc-packet');
      if (w && packet) packet.value = `work/${w.id}/${w.versions[0] ? w.versions[0].label : 'v1'}/BRIEF.md`;
      return;
    }
    if (t && t.id === 'feedbackAttachInput') {
      if (t.files && t.files.length) uploadFeedbackAttachments(t.files);
      t.value = '';
      return;
    }
    if (!t || !t.matches || !t.matches('[data-compare-select]')) return;
    const w = getWork(state.workId);
    if (!w) return;
    const side = t.dataset.compareSelect;
    if (side === 'a') state.compareA = t.value; else state.compareB = t.value;
    // keep selects in sync if same version chosen? allow same; just update iframe + heads + deltas
    const a = getVersion(w, state.compareA);
    const b = getVersion(w, state.compareB);
    const paneA = $('.compare-pane[data-side="a"]');
    const paneB = $('.compare-pane[data-side="b"]');
    const updatePane = (pane, v, label) => {
      if (!pane || !v) return;
      const head = $('.compare-pane-head', pane);
      if (head) head.innerHTML = `<span class="pane-role">${label}</span><span class="v-label">${esc(v.label)}</span>${isImageVersion(v) ? '<span class="chip chip-muted">Image</span>' : ''}<span class="pane-notes">${esc(v.notes)}</span>`;
      const body = $('.compare-pane-body', pane);
      if (body) {
        body.innerHTML = comparePaneBodyHtml(w, v, pane.dataset.side || 'a');
        const fresh = body.querySelector('iframe[data-preview]');
        if (fresh) mountPreviewFrame(fresh, fresh.dataset.preview);
      }
    };
    updatePane(paneA, a, 'Base');
    updatePane(paneB, b, 'Compare');
    const deltas = $('#compareDeltas');
    if (deltas) deltas.innerHTML = compareDeltasHtml(w, a, b);
    const openLink = $('#compareOpen');
    if (openLink) { openLink.setAttribute('href', `#/work/${w.id}/${b.label}`); openLink.innerHTML = `Open ${esc(b.label)} ${icon('arrowRight')}`; }
  });
  document.addEventListener('keydown', (e) => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      if (state.palette.open) closePalette(); else openPalette();
      return;
    }
    if (e.key === 'Escape') {
      if (state.palette.open) { closePalette(); return; }
      if (state.modal) { closeModal(); return; }
      document.body.classList.remove('sidebar-open');
      return;
    }
    if (state.palette.open) {
      if (e.target.id !== 'paletteInput' || e.isComposing) return;
      const items = paletteItems();
      if (!items.length) return;
      if (e.key === 'ArrowDown') { e.preventDefault(); state.palette.index = Math.min(items.length - 1, state.palette.index + 1); focusPaletteItem(); }
      else if (e.key === 'ArrowUp') { e.preventDefault(); state.palette.index = Math.max(0, state.palette.index - 1); focusPaletteItem(); }
      else if (e.key === 'Enter') { e.preventDefault(); runPaletteItem(state.palette.index); }
      return;
    }
    if (e.key === 'n' && !e.metaKey && !e.ctrlKey && !e.altKey) {
      const tag = (e.target.tagName || '').toLowerCase();
      if (tag !== 'input' && tag !== 'textarea' && tag !== 'select' && !state.modal) {
        e.preventDefault(); navigate('#/commission');
      }
    }
  });
  window.addEventListener('resize', onWindowResize);
  if (mqDark) {
    const handler = () => { if (state.theme === 'system') applyTheme(); };
    if (mqDark.addEventListener) mqDark.addEventListener('change', handler);
    else if (mqDark.addListener) mqDark.addListener(handler);
  }
  if (mqReduce) {
    const handler = () => {
      if (prefersReducedMotion()) {
        document.documentElement.classList.add('rive-off');
        $$('video').forEach(v => { try { v.pause(); } catch (_) {} });
        if (window.__riveSetPaused) window.__riveSetPaused(true);
      }
    };
    if (mqReduce.addEventListener) mqReduce.addEventListener('change', handler);
    else if (mqReduce.addListener) mqReduce.addListener(handler);
  }

  /* ---------- boot ---------- */
  applyTheme();
  parseRoute();
  render();
  loadOverview().then(() => {
    state.loading = false;
    parseRoute();
    render();
  }).catch((err) => {
    state.loading = false;
    state.loadError = err && err.message ? err.message : String(err);
    render();
  });
})();
