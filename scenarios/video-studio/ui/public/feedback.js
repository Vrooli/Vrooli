// Reviews are immutable. Findings carry timeline evidence and resolution state.
const feedbackAPI = (() => {
  const findings = "/api/v1/quality/findings";
  const versions = (cut) => "/api/v1/versions/" + encodeURIComponent(cut.id);
  const decisions = new Map([
    ["Needs review", "needs_review"],
    ["In revision", "revise"],
    ["Preferred", "preferred"],
    ["On hold", "hold"],
  ]);
  const labels = new Map([...decisions].map(([label, id]) => [id, label]));
  const tools = new Map([
    ["pin", "Pin"],
    ["rect", "Box"],
    ["pen", "Pen"],
    ["arrow", "Arrow"],
  ]);

  async function request(url, method = "GET", body) {
    const response = await fetch(url, {
      method,
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
    const data = await response.json();
    if (!response.ok)
      throw new Error(
        data?.error?.message ||
          "Review request failed (" + response.status + ")",
      );
    return data;
  }

  function evidence(mark) {
    const { kind, t, color, pts, end } = mark;
    if (kind === "Range")
      return { type: "time-range", start_seconds: t, end_seconds: end, color };
    if (kind === "Frame") return { type: "frame", at_seconds: t, color };
    const [x, y] = pts[0],
      [u, v] = pts.at(-1);
    const shape =
      kind === "Box"
        ? {
            x: Math.min(x, u),
            y: Math.min(y, v),
            w: Math.abs(x - u),
            h: Math.abs(y - v),
          }
        : kind === "Pin"
          ? { x, y }
          : { points: pts.map(([x, y]) => ({ x, y })) };
    return {
      type: "video-markup",
      at_seconds: t,
      color,
      tool: kind === "Box" ? "rect" : kind.toLowerCase(),
      shape,
    };
  }

  function annotation(item) {
    const color = /^#[a-f0-9]{6}$/i.test(item.color) ? item.color : "#ff676f";
    const t = item.type === "time-range" ? item.start_seconds : item.at_seconds;
    if (!Number.isFinite(t) || t < 0) return;
    if (item.type === "frame") return { kind: "Frame", t, color };
    if (
      item.type === "time-range" &&
      Number.isFinite(item.end_seconds) &&
      item.end_seconds >= t
    )
      return { kind: "Range", t, end: item.end_seconds, color };
    const kind = tools.get(item.tool);
    if (item.type !== "video-markup" || !kind || !item.shape) return;
    const { x, y, w, h, points } = item.shape;
    const pts =
      kind === "Pin"
        ? [[x, y]]
        : kind === "Box"
          ? [
              [x, y],
              [x + w, y + h],
            ]
          : Array.isArray(points) && points.map((p) => [p?.x, p?.y]);
    if (pts?.length && pts.every((pair) => pair.every(Number.isFinite)))
      return { kind, t, color, pts };
  }

  function finding(row) {
    const marks = [],
      scores = {};
    for (const item of row.evidence || []) {
      if (!item) continue;
      const mark = annotation(item);
      if (mark) marks.push(mark);
      if (item.type === "aspect_ratings") {
        for (const [key, value] of Object.entries(item.scores || {}))
          if (Number.isFinite(value))
            scores[key.charAt(0).toUpperCase() + key.slice(1)] = value;
      }
    }
    if (row.rating != null) scores.Overall = row.rating;
    if (!marks.length && Number.isFinite(row.scope?.start_seconds)) {
      const mark = annotation({
        ...row.scope,
        type: row.scope.end_seconds == null ? "frame" : "time-range",
      });
      if (mark) marks.push(mark);
    }
    const done = [
      "fixed",
      "verified",
      "accepted",
      "wontfix",
      "duplicate",
    ].includes(row.status);
    return {
      type: "finding",
      id: row.id,
      created: Date.parse(row.created_at),
      text: row.statement,
      status: row.status,
      done,
      marks,
      scores,
    };
  }

  function reviewEntry(row) {
    const scores =
      row.rating == null
        ? {}
        : { Overall: (row.rating * 10) / (row.scale || 10) };
    return {
      type: "review",
      current: row.current_operator_review === true,
      reviewer: row.reviewer,
      id: row.id,
      created: Date.parse(row.reviewed_at || row.created_at),
      text: row.feedback,
      status: labels.get(row.decision) || row.decision || "Review",
      done: true,
      marks: [],
      scores,
    };
  }

  function update(cut, entries) {
    // Only drafts go into the editing workspace. The API owns submitted feedback.
    Object.defineProperty(rec(cut), "feedback", {
      configurable: true,
      writable: true,
      enumerable: false,
      value: entries.sort((a, b) => b.created - a.created),
    });
    const current = entries.find((entry) => entry.current);
    const value = decisions.has(current?.status) ? current.status : "Needs review";
    if ((current || rec(cut).status) && value !== rec(cut).status) {
      rec(cut).status = value;
      if (c === cut && $("verdict")) $("verdict").outerHTML = verdict();
    }
    if (c === cut) window.refreshFeedback?.();
  }

  async function loadAll() {
    const cuts = works.flatMap((work) => work.cuts);
    for (const cut of cuts) update(cut, (cut.reviews || []).map(reviewEntry));
    try {
      const data = await request(findings);
      const grouped = new Map(
        cuts.map((cut) => [cut.id, rec(cut).feedback.slice()]),
      );
      for (const row of data.findings || [])
        grouped.get(row.version_id)?.push(finding(row));
      for (const cut of cuts) update(cut, grouped.get(cut.id));
    } catch (error) {
      toast("Could not load findings. " + error.message);
    }
  }

  async function load(cut) {
    const previous = rec(cut).feedback;
    try {
      const [version, data] = await Promise.all([
        request(versions(cut)),
        request(findings + "?version_id=" + encodeURIComponent(cut.id)),
      ]);
      if (previous !== rec(cut).feedback) return;
      cut.reviews = version.reviews || [];
      update(cut, [
        ...cut.reviews.map(reviewEntry),
        ...(data.findings || []).map(finding),
      ]);
    } catch (error) {
      toast("Could not refresh feedback. " + error.message);
    }
  }

  async function submitReview(cut, fields) {
    await request(versions(cut) + "/reviews", "POST", {
      reviewer: "operator",
      scale: 10,
      ...fields,
    });
    // Re-read the server decision. A concurrent reviewer may have acted since
    // this response was created. Never promote a client-side guess.
    await load(cut);
  }

  async function status(cut, value) {
    if (value === rec(cut).status) return;
    try {
      await submitReview(cut, { decision: decisions.get(value) });
      toast("Cut marked " + value.toLowerCase());
    } catch (error) {
      toast("Status unchanged. " + error.message);
    }
  }

  async function submit(cut, draft) {
    const { Overall, ...aspects } = draft.scores;
    const evidenceList = draft.marks.map(evidence);
    if (Object.keys(aspects).length)
      evidenceList.push({ type: "aspect_ratings", scores: aspects });
    if (draft.text.trim() || evidenceList.length) {
      const payload = {
        version_id: cut.id,
        facet: "other",
        kind: "preference",
        statement: draft.text.trim() || "Review evidence",
        evidence: evidenceList,
      };
      if (draft.marks.length)
        payload.scope = {
          type: "timeline",
          start_seconds: Math.min(...draft.marks.map((m) => m.t)),
          end_seconds: Math.max(...draft.marks.map((m) => m.end ?? m.t)),
        };
      const result = await request(findings, "POST", payload);
      update(cut, [finding(result.finding), ...(rec(cut).feedback || [])]);
      draft.text = "";
      draft.marks = [];
      draft.scores = Overall == null ? {} : { Overall };
      save(cut.id);
    }
    if (Overall != null) await submitReview(cut, { rating: Overall });
  }

  async function resolve(cut, item) {
    const row = await request(
      findings + "/" + encodeURIComponent(item.id),
      "PATCH",
      { status: item.done ? "open" : "fixed" },
    );
    update(
      cut,
      rec(cut).feedback.map((entry) => (entry === item ? finding(row) : entry)),
    );
  }
  return { loadAll, load, status, submit, resolve };
})();
const {
  loadAll: loadAllFeedback,
  load: loadFeedback,
  status: setReviewStatus,
} = feedbackAPI;
