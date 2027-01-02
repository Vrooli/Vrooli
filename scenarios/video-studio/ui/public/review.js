(() => {
  const tools = {
    Select: "MousePointer2",
    Pin: "MapPin",
    Pen: "Pencil",
    Box: "Square",
    Arrow: "MoveUpRight",
    Frame: "Camera",
  };
  const colors = [
    "#ff676f",
    "#ffbf46",
    "#ccfa70",
    "#45dbfa",
    "#b999ff",
    "#ffffff",
  ];
  const aspects = [
    "Overall",
    "Story",
    "Script",
    "Visuals",
    "Motion",
    "Sound",
    "Packaging",
  ];
  let tool = "Select",
    color = colors[0],
    visible = true,
    drag,
    observer,
    activeCut;
  const draft = () =>
    (rec(c).reviewDraft ??= { marks: [], scores: {}, text: "" });
  const history = () => rec(c).feedback || [];
  const pending = new WeakSet();
  window.refreshFeedback = () => {
    if ($("rv")) refresh();
    else markers();
  };
  const now = () => Math.min(c.d, $("vid").currentTime || 0);
  const clock = (t) => time(Math.floor(t)) + "." + (Math.floor(t * 10) % 10);
  const label = (m) =>
    m.kind + " · " + clock(m.t) + (m.end != null ? " – " + clock(m.end) : "");
  const all = () => [
    ...history()
      .filter((x) => !x.done)
      .flatMap((x) => x.marks),
    ...draft().marks,
  ];
  function jump(t) {
    $("vid").pause();
    seek(t);
    reviewTick();
  }
  window.markers = () => {
    const rail = $("markers");
    if (!rail) return;
    rail.replaceChildren();
    const rows = [];
    for (const m of all().sort((a, b) => a.t - b.t)) {
      const btn = document.createElement("button");
      const left = (m.t / c.d) * 100;
      let row = rows.findIndex((x) => x < left);
      if (row === -1) row = rows.length % 3;
      rows[row] = left + 1100 / (rail.clientWidth || 500);
      btn.className = "rvMark";
      btn.title = label(m);
      btn.setAttribute("aria-label", btn.title);
      btn.style.cssText =
        "left:" +
        left +
        "%;--hue:" +
        m.color +
        ";--rise:" +
        row * 6 +
        "px;width:" +
        (((m.end ?? m.t) - m.t) / c.d) * 100 +
        "%";
      btn.onclick = (e) => {
        e.stopPropagation();
        jump(m.t);
        if (!$("rv")) panel("Feedback");
      };
      btn.onpointerdown = (e) => e.stopPropagation();
      rail.append(btn);
    }
  };
  window.reviewTick = () => {
    const canvas = $("rvCanvas");
    if (!canvas) return;
    $("rvTime").textContent = clock(now());
    const { width: W, height: H } = canvas.getBoundingClientRect();
    if (!W || !H) return;
    const dpr = devicePixelRatio;
    if (
      canvas.width !== Math.round(W * dpr) ||
      canvas.height !== Math.round(H * dpr)
    ) {
      canvas.width = Math.round(W * dpr);
      canvas.height = Math.round(H * dpr);
    }
    const ctx = canvas.getContext("2d");
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, W, H);
    if (!visible) return;
    const r = crop();
    let pin = 0;
    for (const m of [...all(), drag]) {
      if (!m?.pts) continue;
      const points = m.pts.map(([x, y]) => [
        ((x - r.x) * W) / r.w,
        ((y - r.y) * H) / r.h,
      ]);
      const [x, y] = points[0],
        [u, v] = points.at(-1);
      ctx.save();
      ctx.globalAlpha = Math.max(
        0.21,
        Math.min(1, 1 - (Math.abs(now() - m.t) - 1.5) * 0.8),
      );
      ctx.strokeStyle = ctx.fillStyle = m.color;
      ctx.lineWidth = 3;
      ctx.shadowBlur = 4;
      ctx.shadowColor = "#000a";
      ctx.lineJoin = ctx.lineCap = "round";
      ctx.beginPath();
      if (m.kind === "Pin") {
        ctx.arc(x, y, 12, 0, Math.PI * 2);
        ctx.fill();
        ctx.shadowBlur = 0;
        ctx.fillStyle = "#111";
        ctx.font = "bold 12px system-ui";
        ctx.textAlign = "center";
        ctx.fillText(++pin, x, y + 4);
      } else {
        if (m.kind === "Box") ctx.rect(x, y, u - x, v - y);
        else {
          points.forEach((p) => ctx.lineTo(...p));
          if (m.kind === "Arrow") {
            const a = Math.atan2(v - y, u - x);
            for (const b of [a + 0.5, a - 0.5]) {
              ctx.moveTo(u, v);
              ctx.lineTo(u - 15 * Math.cos(b), v - 15 * Math.sin(b));
            }
          }
        }
        ctx.stroke();
      }
      ctx.restore();
    }
  };
  function bindCanvas() {
    const el = $("rvCanvas");
    observer?.disconnect();
    observer = new ResizeObserver(() => {
      if (el.isConnected) reviewTick();
      else observer.disconnect();
    });
    observer.observe(el);
    function point(e) {
      const b = el.getBoundingClientRect(),
        r = crop();
      const clamp = (x) => Math.max(0, Math.min(1, x));
      return [
        r.x + r.w * clamp((e.clientX - b.left) / b.width),
        r.y + r.h * clamp((e.clientY - b.top) / b.height),
      ];
    }
    el.onpointerdown = (e) => {
      if (pending.has(draft()) || !e.isPrimary || e.button !== 0) return;
      e.stopPropagation();
      $("vid").pause();
      el.setPointerCapture(e.pointerId);
      drag = { kind: tool, color, t: now(), pts: [point(e)] };
      reviewTick();
    };
    el.onpointermove = (e) => {
      if (!drag || !el.hasPointerCapture(e.pointerId)) return;
      if (tool === "Pin") drag.pts[0] = point(e);
      else drag.pts[tool === "Pen" ? drag.pts.length : 1] = point(e);
      reviewTick();
    };
    el.onpointercancel = () => {
      drag = null;
      reviewTick();
    };
    el.onpointerup = (e) => {
      if (!drag || !el.hasPointerCapture(e.pointerId)) return;
      el.onpointermove(e);
      if (
        tool !== "Pin" &&
        drag.pts.every(
          (p) =>
            Math.hypot(p[0] - drag.pts[0][0], p[1] - drag.pts[0][1]) < 0.003,
        )
      )
        drag.kind = "Pin";
      draft().marks.push(drag);
      drag = null;
      save();
      refresh();
    };
    el.onclick = (e) => e.stopPropagation();
  }
  function refresh() {
    markers();
    reviewTick();
    const d = draft();
    $("rvUndo").disabled = !d.marks.length;
    $("rvSave").disabled =
      !d.text.trim() && !d.marks.length && !Object.keys(d.scores).length;
    $("rvRange").innerHTML =
      icon("ScanLine", 15) +
      (d.start == null ? "Mark range" : "End from " + clock(d.start));
    $("rvCancel").hidden = d.start == null;
    const chips = (items, remove) =>
      items
        .map(
          (m, i) =>
            '<span class="rvChip" style="--hue:' +
            m.color +
            '"><button data-at="' +
            m.t +
            '">' +
            icon(tools[m.kind] || "ScanLine", 13) +
            label(m) +
            "</button>" +
            (remove
              ? '<button title="Remove mark" data-remove="' +
                i +
                '">' +
                icon("X", 13) +
                "</button>"
              : "") +
            "</span>",
        )
        .join("");
    $("rvChips").innerHTML = chips(d.marks, true);
    $("rvPast").innerHTML = history()
      .map(
        (item, i) =>
          '<article class="' +
          (item.done && item.type === "finding" ? "rvDone" : "") +
          '"><div class="row"><strong>' +
          esc(item.status) +
          "</strong>" +
          (item.type === "review"
            ? ""
            : '<button class="ghost push" data-done="' +
              i +
              '">' +
              icon(item.done ? "RotateCcw" : "CircleCheck", 15) +
              (item.done ? "Reopen" : "Resolve") +
              "</button>") +
          '</div><div class="rvText">' +
          esc(item.text) +
          '</div><div class="row">' +
          chips(item.marks, false) +
          Object.entries(item.scores)
            .map(([k, v]) => "<small>" + esc(k) + " " + v + "/10</small>")
            .join("") +
          "</div></article>",
      )
      .join("");
    $("rvCount").textContent =
      history().filter((x) => !x.done).length + " open";
  }
  window.review = () => {
    if (activeCut !== c) {
      activeCut = c;
      tool = "Select";
      visible = true;
    }
    drag = null;
    const d = draft(),
      state = rec(c);
    $("ink").innerHTML = '<canvas id="rvCanvas"></canvas>';
    $("pane").innerHTML = `<section id="rv" class="stack">
 <div class="rvCard">
 <div class="row"><strong>Annotate</strong><span id="rvTime" class="push"></span><button class="ghost" id="rvEye"></button></div>
 <div class="rvTools">${Object.entries(tools)
   .map(
     ([k, v]) =>
       '<button data-tool="' +
       k +
       '" title="' +
       (k === "Frame" ? "Attach current frame" : k) +
       '">' +
       icon(v, 18) +
       "</button>",
   )
   .join(
     "",
   )}<button class="ghost" id="rvUndo" title="Undo last mark">${icon("Undo2")}</button></div>
 <div class="row rvColors">${colors.map((v) => '<button style="--hue:' + v + '" data-color="' + v + '" title="Use ' + v + '"></button>').join("")}<button class="push ghost" id="rvRange"></button><button class="ghost" id="rvCancel" title="Cancel range">${icon("X", 14)}</button></div>
 <div class="muted" id="rvHint"></div>
 <div class="row" id="rvChips"></div>
 <textarea id="rvBody" rows="3" aria-label="Feedback" placeholder="What should change in this cut?"></textarea>
 <div class="row"><strong>Overall</strong><button class="push ghost" id="rvMore">Score details ${icon("ChevronDown", 14)}</button></div>
 ${aspects.map((a, i) => '<div class="rvScale" ' + (i ? "hidden" : "") + ">" + (i ? "<span>" + a + "</span>" : "") + Array.from({ length: 10 }, (_, j) => '<button title="' + a + " " + (j + 1) + '/10" data-key="' + a + '" data-n="' + (j + 1) + '" aria-pressed="' + (d.scores[a] === j + 1) + '">' + (j + 1) + "</button>").join("") + "</div>").join("")}
 <button id="rvSave" class="primary">${icon("MessageSquarePlus")} Save feedback</button>
 </div>
 <div class="row"><strong>Feedback history</strong><span class="push muted" id="rvCount"></span></div><div id="rvPast"></div></section>`;
    bindCanvas();
    function sync() {
      $("rv")
        .querySelectorAll("[data-tool],[data-color]")
        .forEach((b) =>
          b.setAttribute(
            "aria-pressed",
            b.dataset.tool === tool || b.dataset.color === color,
          ),
        );
      $("rvEye").innerHTML = icon(visible ? "Eye" : "EyeOff");
      $("rvEye").title = visible ? "Hide annotations" : "Show annotations";
      $("rvCanvas").style.pointerEvents = tool === "Select" ? "none" : "auto";
      $("rvHint").textContent = !visible
        ? "Annotations hidden"
        : tool === "Select"
          ? "Choose a tool to mark the video."
          : tool === "Pin"
            ? "Click the video to drop a pin."
            : "Drag on the video to draw. Marks fade after 1.5s.";
      reviewTick();
    }
    $("rvBody").value = d.text;
    $("rvBody").oninput = (e) => {
      d.text = e.target.value;
      save();
      $("rvSave").disabled =
        !d.text.trim() && !d.marks.length && !Object.keys(d.scores).length;
    };
    $("rv").inert = pending.has(d);
    $("rv").onclick = async (e) => {
      const b = e.target.closest("button");
      if (!b) return;
      const p = b.dataset;
      if (p.tool === "Frame") {
        d.marks.push({ kind: "Frame", t: now(), color });
      } else if (p.tool || p.color) {
        tool = p.tool || tool;
        color = p.color || color;
        visible = true;
        return sync();
      } else if (b.id === "rvEye") {
        visible = !visible;
        if (!visible) tool = "Select";
        return sync();
      } else if (b.id === "rvUndo") d.marks.pop();
      else if (b.id === "rvCancel") delete d.start;
      else if (b.id === "rvRange") {
        if (d.start == null) {
          d.start = now();
          toast("Seek to the other end, then finish the range");
        } else if (Math.abs(now() - d.start) < 0.01)
          return toast("Move the playhead to finish the range");
        else {
          d.marks.push({
            kind: "Range",
            t: Math.min(now(), d.start),
            end: Math.max(now(), d.start),
            color,
          });
          delete d.start;
        }
      } else if (p.remove != null) d.marks.splice(+p.remove, 1);
      else if (p.at != null) return jump(+p.at);
      else if (p.done != null) {
        b.disabled = true;
        try {
          await feedbackAPI.resolve(c, history()[+p.done]);
        } catch (error) {
          toast(error.message);
          b.disabled = false;
        }
        return;
      } else if (b.id === "rvMore") {
        const scales = [...$("rv").querySelectorAll(".rvScale")].slice(1);
        scales.forEach((el) => (el.hidden = !el.hidden));
        b.setAttribute("aria-expanded", !scales[0].hidden);
        return;
      } else if (p.key) {
        if (d.scores[p.key] === +p.n) delete d.scores[p.key];
        else d.scores[p.key] = +p.n;
        b.parentNode
          .querySelectorAll("button")
          .forEach((x) =>
            x.setAttribute("aria-pressed", d.scores[p.key] === +x.dataset.n),
          );
      } else if (b.id === "rvSave") {
        if (d.start != null) return toast("Finish or cancel the range first");
        const cut = c;
        pending.add(d);
        $("rv").inert = true;
        $("rvCanvas").inert = true;
        try {
          await feedbackAPI.submit(cut, d);
          delete state.reviewDraft;
          save(cut.id);
          if (c === cut) tool = "Select";
          toast("Feedback saved");
        } catch (error) {
          toast("Unsaved feedback remains in the draft. " + error.message);
        } finally {
          pending.delete(d);
          if (c === cut && $("rv")) review();
        }
        return;
      } else return;
      save();
      refresh();
    };
    sync();
    refresh();
  };
})();
