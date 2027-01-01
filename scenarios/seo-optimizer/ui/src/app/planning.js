import { icon, spot } from "./art.js";
import { cable, relayArt } from "./planning-art.js";

const kinds = [
  "Improve a page",
  "New page",
  "Internal link",
  "Backlink",
  "AI answer",
  "Risk check",
];
const arr = (n) => Array.from({ length: n }, (_, i) => i);
const date = (d) => new Date(d + "T12:00:00Z");
const offset = (d, n) =>
  new Date(+date(d) + 86400000 * n).toISOString().slice(0, 10);
const diff = (a, b) => (date(a) - date(b)) / 86400000;
const when = (d) =>
  date(d).toLocaleDateString("en-US", {
    timeZone: "UTC",
    month: "short",
    day: "numeric",
  });
const brief = (t) =>
  JSON.stringify([t.title, t.path, t.question, t.proof, t.src, t.after, t.to]);
const load = (rows) => rows.reduce((n, t) => n + (t.receipt ? 0 : t.min), 0);
const id = () =>
  Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) =>
    b.toString(16).padStart(2, "0"),
  ).join("");
const state = new Map();
export function arrange(tasks, task) {
  const prior = tasks.find((t) => t.id === task.id);
  const rows = tasks.filter((t) => t.id !== task.id).concat(task);
  const shifted = new Set([task.id]);
  const delay = prior ? diff(task.day, prior.day) : 0;
  if (delay > 0) {
    for (let i = 0; i < rows.length; i++) {
      const next = rows.filter(
        (t) => shifted.has(t.after) && !shifted.has(t.id),
      );
      if (!next.length) break;
      next.forEach((t) => shifted.add(t.id));
    }
  }
  return rows
    .map((t) => {
      if (t.id === task.id || !shifted.has(t.id)) return t;
      if (t.receipt)
        throw new Error(
          "Reopen completed reviews before moving their prerequisites.",
        );
      return {
        ...t,
        day: offset(t.day, delay),
        target: t.target ? offset(t.target, delay) : "",
      };
    })
    .sort((a, b) => a.day.localeCompare(b.day));
}

function download(data) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(
    new Blob([JSON.stringify(data, null, 2)], { type: "application/json" }),
  );
  a.download = "search-plan.json";
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 500);
}
function view(ctx) {
  const { project, esc: e, action, modal, close, render, go, toast } = ctx;
  const board = ctx.get("planning", "board") || { limit: 120, tasks: [] };
  const { tasks, limit } = board;
  const pages = tasks.filter((t) => t.type <= 1);
  const today = new Date().toLocaleDateString("sv-SE");
  const first = offset(today, -(date(today).getUTCDay() + 6) % 7);
  const weekOf = (d) => Math.floor(diff(d, first) / 7);
  const monday = (i) => offset(first, i * 7);
  const week = (i) => tasks.filter((t) => weekOf(t.day) === i);
  const s = state.get(project.id) || { wk: 0, start: 0, tab: 0 };
  state.set(project.id, s);
  const { wk, start, tab } = s;
  const button = (html, fn, cls = "btn", label = "") =>
    `<button type="button" class="${cls}" data-action="${action(fn)}" ${label ? `aria-label="${e(label)}"` : ""}>${html}</button>`;
  const link = (text, fn) => button(text, fn, "link");
  const ic = (name, label, fn) => button(icon(name), fn, "icon", label);
  const card = (html) => `<section class="box pad stack">${html}</section>`;
  const hint = (text) => `<small class="muted">${e(text)}</small>`;
  const pick = (text, desc, fn, name = "arrow-right") =>
    button(
      `${icon(name)}<span class="grow"><b>${e(text)}</b><small>${e(desc)}</small></span>`,
      fn,
      "pick",
    );
  const field = (label, name, val = "", type = "text", attrs = "") =>
    `<label>${e(label)}<input name="${name}" type="${type}" value="${e(val)}" ${attrs}></label>`;
  const area = (label, name, val = "", rows = 3) =>
    `<label>${e(label)}<textarea rows="${rows}" name="${name}">${e(val)}</textarea></label>`;
  const select = (label, name, value, items) =>
    `<label>${e(label)}<select name="${name}">${items.map(([k, v]) => `<option value="${e(k)}" ${k === value ? "selected" : ""}>${e(v)}</option>`).join("")}</select></label>`;

  const form = (title, html, cta, fn) =>
    modal(
      title,
      `<div class="stack planFields">${html}<div role="alert" class="bad"></div>${button(
        cta,
        async (_, el) => {
          const parent = el.closest(".planFields");
          const fields = [...parent.querySelectorAll("input,textarea,select")];
          if (fields.some((x) => !x.reportValidity())) return;
          try {
            await fn(
              Object.fromEntries(fields.map((x) => [x.name, x.value.trim()])),
            );
          } catch (error) {
            parent.querySelector("[role=alert]").textContent = error.message;
          }
        },
        "primary",
      )}</div>`,
    );
  const find = (key) => tasks.find((t) => t.id === key);
  const active = week(wk);
  const selected = active.find((t) => t.id === s.selected) || active[0];
  const suggestDay = wk === 0 ? today : monday(wk);
  function jump(day, key) {
    s.wk = weekOf(day);
    s.selected = key;
    if (s.wk < start || s.wk >= start + 6) s.start = s.wk;
  }
  const visit = (t) => {
    jump(t.day, t.id);
    close();
    go("Planner");
  };
  const story = (t, i = 0) => {
    s.story = t.id;
    s.tab = i;
    close();
    go("Editorial");
  };
  const save = async (rows, change, newLimit = limit) => {
    await ctx.save("planning", "board", {
      limit: newLimit,
      tasks: rows,
      history: [
        { change, at: new Date().toISOString() },
        ...(board.history || []),
      ].slice(0, 60),
    });
    close();
    render();
  };
  const replace = (t, change) =>
    save(
      tasks.map((x) => (x.id === t.id ? t : x)),
      change,
    );
  const exported = (t) =>
    download({
      project: project.name,
      goal: project.goal,
      scope: "Private review only. No publication, spending or outreach.",
      ...(t ? { brief: t, prerequisite: find(t.after) } : { board }),
    });
  function preview(t) {
    if (!t.title || !t.proof)
      throw new Error("Give the work a name and a way to verify it.");
    if (t.type <= 1 && (!t.question || !t.path))
      throw new Error("Add a question and page path.");
    if (t.after && find(t.after)?.day > t.day)
      throw new Error("Choose a date after the prerequisite.");
    if (t.target && t.target < t.day)
      throw new Error("Choose a publication target on or after review.");
    const rows = arrange(tasks, t);
    const affected = rows.filter(
      (x) => x.id === t.id || find(x.id)?.day !== x.day,
    );
    const totals = [...new Set(affected.map((x) => weekOf(x.day)))].map((i) => [
      monday(i),
      load(rows.filter((x) => weekOf(x.day) === i)),
    ]);
    const apply = async () => {
      jump(t.day, t.id);
      if (t.type <= 1) s.story = t.id;
      await save(rows, (find(t.id) ? "Updated " : "Added ") + t.title);
      if (ctx.route === "Topics" || (ctx.route === "Editorial" && t.type > 1))
        go("Planner");
    };
    if (affected.length === 1 && !totals.some(([, n]) => n > limit))
      return apply();
    modal(
      "Review dates",
      `<div class="stack">${affected.map((x) => `<div class="between dates7"><b>${e(x.title)}</b>${when(x.day)}</div>`).join("")}${totals.map(([day, n]) => `<p class="${n > limit ? "bad" : ""}">Week of ${when(day)} · ${n} / ${limit} minutes</p>`).join("")}${hint("Existing owner reminders stay at their original dates until you update them.")}${button("Save together", apply, "primary")}${link("Adjust dates", () => edit(t))}</div>`,
    );
  }
  function edit(t) {
    const page = t.type <= 1;
    const prior = find(t.id);
    form(
      prior ? "Edit brief" : kinds[t.type],
      field(
        "What should happen?",
        "title",
        t.title,
        "text",
        'required maxlength="140"',
      ) +
        field(
          "Customer question",
          "question",
          t.question,
          "text",
          page ? "required" : "",
        ) +
        (page
          ? field(
              "Page path",
              "path",
              t.path,
              "text",
              'required placeholder="/guides/compare"',
            ) +
            field("Link to next", "to", t.to, "text", 'placeholder="/pricing"')
          : "") +
        area("What would count as proof?", "proof", t.proof) +
        `<div class="planPair">${field("Review by", "day", t.day, "date", "required")}${field("Minutes", "min", t.min, "number", 'min="1" max="480" required')}</div>` +
        (page
          ? field("Tentative publication", "target", t.target, "date")
          : "") +
        select("Do this first", "after", t.after || "", [
          ["", "No prerequisite"],
          ...tasks.filter((x) => x.id !== t.id).map((x) => [x.id, x.title]),
        ]) +
        field("Reviewer", "owner", t.owner || "Me") +
        field("Source or firsthand evidence", "src", t.src),
      "Save brief",
      (values) => {
        const next = {
          ...t,
          ...values,
          id: t.id || id(),
          min: Number(values.min),
        };
        if (prior && brief(next) !== brief(prior)) next.receipt = "";
        return preview(next);
      },
    );
  }
  const create = (day = suggestDay) =>
    modal(
      "Add to plan",
      `<div class="choices">${pick("Help me decide", "Start from a visitor problem", decide, "compass")}${kinds.map((label, type) => pick(label, ["Answer a question on an existing page", "Give a new question its own home", "Help people reach their next step", "Check a relevant source or mention", "Verify a claim against primary evidence", "Try the journey as a first-time visitor"][type], () => edit({ type, day, min: 30, path: type === 0 ? new URL(project.url).pathname : "" }), ["file-pen-line", "file-plus-2", "link", "globe", "messages-square", "shield-check"][type])).join("")}</div>`,
    );
  function decide() {
    const failed = ctx.capture?.checks?.find((c) => c.status === "fail");
    modal(
      "Where do visitors get stuck?",
      `<div class="stack">${spot("edit", 120)}${pick("They can’t finish", failed?.label || "Check the journey from the landing page", () => edit({ type: 5, day: suggestDay, min: 30, title: failed?.label || "Try the customer journey", proof: failed?.detail || "Complete the next action in a clean browser and keep the result.", src: ctx.capture?.url }), "shield-check")}${pick(
        "They need an answer",
        "Compare a new page with the pages you have.",
        () => {
          close();
          go("Topics");
        },
        "files",
      )}${pick(
        "They can’t find us",
        "Investigate where they look for alternatives.",
        () => {
          close();
          go("Links");
        },
        "link",
      )}</div>`,
    );
  }

  function settings() {
    modal(
      "Plan settings",
      pick("Weekly review time", limit + " minutes", capacity, "clock-3") +
        pick("All planned work", tasks.length + " briefs", () =>
          modal(
            "All planned work",
            tasks.map((t) => pick(t.title, t.day, () => visit(t))).join("") ||
              hint("No work planned."),
          ),
        ) +
        pick("History", "Recent plan changes", () =>
          modal(
            "Plan history",
            (board.history || [])
              .map((x) => `<div>${e(x.change)}${hint(x.at)}</div>`)
              .join("") || hint("No changes yet."),
          ),
        ) +
        pick("Workspace settings", "Permissions and connections", () => {
          close();
          go("Settings");
        }),
    );
  }
  function capacity() {
    form(
      "Weekly review time",
      field(
        "Minutes per week",
        "limit",
        limit,
        "number",
        'required min="1" max="10080"',
      ),
      "Save budget",
      (data) => save(tasks, "Changed weekly budget", +data.limit),
    );
  }
  function move(t, day = t.day) {
    form(
      "Move review",
      hint(t.title) +
        field("New review date", "day", day, "date", "required") +
        hint(
          "Moving later will also move dependent reviews. Adjust any fixed reminders separately.",
        ),
      "Review dates",
      (v) =>
        preview({
          ...t,
          day: v.day,
          target: t.target ? offset(t.target, diff(v.day, t.day)) : "",
        }),
    );
  }
  const pending = (t) => t.after && !find(t.after)?.receipt;
  function status(t) {
    if (pending(t)) return visit(find(t.after));
    if (t.receipt)
      return modal(
        "Review evidence",
        `<p class="break">${e(t.receipt)}</p>` +
          button("Reopen review", () =>
            replace({ ...t, receipt: "" }, "Reopened " + t.title),
          ),
      );
    form(
      "Keep the review evidence",
      hint(t.proof) +
        field(
          "What did you verify and where?",
          "receipt",
          "",
          "text",
          "required",
        ),
      "Save internal check",
      (v) => {
        if (!v.receipt) throw Error("Add evidence first.");
        return replace({ ...t, ...v }, "Checked " + t.title);
      },
    );
  }
  function detail(t) {
    const dep = find(t.after);
    const now = async () => {
      if (pending(t)) return visit(dep);
      await ctx.addTask({
        id: "plan-" + t.id,
        title: t.title,
        description:
          [t.question, t.path, t.to && "Next link " + t.to, t.src]
            .filter(Boolean)
            .join(" · ") || t.title,
        check: t.proof,
        source: "Planner",
      });
      close();
      go("Now");
    };
    const remove = () =>
      modal(
        "Remove this brief?",
        hint(
          "Remove the private plan entry and its draft. Withdraw active owner requests first. Other apps keep their own copies.",
        ) +
          button(
            "Remove from plan",
            () => {
              if (tasks.some((x) => x.after === t.id))
                throw Error("Move dependent reviews first.");
              if (
                (t.review && t.review.State !== "withdrawn") ||
                t.posts?.some((p) => p.st === "Scheduled")
              )
                throw Error("Cancel reminders and withdraw the review first.");
              return save(
                tasks.filter((x) => x !== t),
                "Removed " + t.title,
              );
            },
            "btn bad",
          ),
      );
    return `<div class="between wrap"><span class="muted">${kinds[t.type]} · ${when(t.day)}</span>${button((t.receipt ? "Checked" : pending(t) ? "Waiting" : "Mark checked") + icon("chevron-down", 15), () => status(t), "phase7")}</div>
   <h2 class="break">${e(t.question || t.title)}</h2><p class="break">${e(t.proof)}</p>
   ${dep ? link((pending(t) ? "Needs · " : "Checked · ") + e(dep.title), () => visit(dep)) : ""}
   <div class="wrap">${button(icon("bot") + (pending(t) ? "Open prerequisite" : "Work on this now"), now, "primary")}${button(icon("file-pen-line") + "Edit brief", () => edit(t))}${button(icon("calendar-clock") + "Move", () => move(t))}${link("Handoff" + icon("arrow-up-right", 16), () => exported(t))}</div>
   ${t.type <= 1 ? link(icon("notebook-pen") + "Open editorial workspace", () => story(t)) : ""}
   ${link(icon("calendar-days") + "Personal Planner", () => modal("Review time", review(t)))}
   <details class="fold"><summary>Evidence and owner</summary><div class="stack break">${e(t.src || "Source needed")}${hint([t.owner, t.path, t.target, t.receipt].filter(Boolean).join(" · "))}${link("Remove from plan", remove)}</div></details>`;
  }
  function choose(t) {
    s.selected = t.id;
    render();
    if (window.matchMedia?.("(max-width:740px)").matches)
      modal(t.title, detail(t));
  }
  function show(i) {
    const old = document.querySelector(".car")?.getBoundingClientRect();
    s.wk = i;
    s.selected = null;
    render();
    const car = document.querySelector(".car");
    if (
      old &&
      car?.animate &&
      !window.matchMedia?.("(prefers-reduced-motion: reduce)").matches
    ) {
      const next = car.getBoundingClientRect();
      car.animate(
        [
          { transform: `translate(${old.x - next.x}px,${old.y - next.y}px)` },
          { transform: "translate(0,0)" },
        ],
        { duration: 410, easing: "ease-out" },
      );
    }
  }
  function calendar() {
    const targets = () =>
      form(
        "Tentative publication dates",
        pages
          .map((t) => field(t.title, t.id, t.target, "date", `min="${t.day}"`))
          .join("") || hint("Plan a page to add a publication date."),
        "Save dates",
        (data) =>
          save(
            tasks.map((t) => (t.type <= 1 ? { ...t, target: data[t.id] } : t)),
            "Updated publication dates",
          ),
      );
    return `<div class="between wrap goalDates"><small>Reviews · Outlined flags are tentative</small>${link(icon("flag", 16) + "Plan publication dates", targets)}</div><section class="box calendar7"><div class="dow">${["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"].map((d) => "<small>" + d + "</small>").join("")}</div>${arr(
      6,
    )
      .map(
        (j) =>
          `<div class="weekRow ${start + j === wk ? "marked7" : ""}">${arr(7)
            .map((n) => {
              const d = offset(monday(start + j), n);
              const rows = tasks.filter((t) => t.day === d || t.target === d);
              const onDay = () => {
                jump(d, rows[0]?.id);
                render();
                if (!rows.length) return create(d);
                modal(
                  when(d),
                  rows
                    .map((t) =>
                      pick(
                        t.title,
                        t.target === d ? "Publication target" : "Review",
                        () => visit(t),
                      ),
                    )
                    .join("") + button("Add work", () => create(d)),
                );
              };
              return button(
                `<span>${n === 0 || d.endsWith("01") ? when(d) : +d.slice(-2)}</span><div>${rows.map((t) => `<span class="chip7 ${t.target === d ? "pub7" : ""}">${t.target === d ? icon("flag", 13) : `<i class="puck t${t.type}"></i>`}<span>${e(t.title)}</span></span>`).join("")}</div>`,
                onDay,
                "date7",
                when(d) + " " + rows.map((t) => t.title).join(", "),
              );
            })
            .join("")}</div>`,
      )
      .join("")}</section>`;
  }
  function schedule() {
    const rail = () =>
      `<section class="box rail7">${cable(wk, start, when, monday, action, show)}<div class="weekStrip">${arr(
        6,
      )
        .map((j) => {
          const i = start + j,
            rows = week(i),
            mins = load(rows);
          return button(
            `<span class="weekDate">${when(monday(i))}</span><div class="meter" aria-hidden="true">${rows
              .filter((t) => !t.receipt)
              .map(
                (t) =>
                  `<i style="width:${(t.min * 100) / Math.max(limit, mins)}%" class="t${t.type}"></i>`,
              )
              .join(
                "",
              )}</div><small class="${mins > limit ? "bad" : ""}">${mins ? mins + " min" : "Free"}<span class="wide7">${mins > limit ? " · Over" : rows.length ? " · " + rows.length + (rows.length === 1 ? " task" : " tasks") : ""}</span></small>`,
            () => show(i),
            wk === i ? "thisWeek" : "",
          );
        })
        .join("")}</div></section>`;
    const mins = load(active);
    const shift = (n) => {
      s.start += n;
      show(s.start);
    };
    const balance = () => {
      const t = active.filter((x) => !x.receipt).at(-1);
      const target = arr(52)
        .map((i) => wk + i + 1)
        .find((i) => load(week(i)) + t.min <= limit);
      if (target === undefined) return capacity();
      move(t, monday(target));
    };
    const row = (t) =>
      `<div class="task7 ${selected === t ? "highlight" : ""}">${button(`<div class="calDate"><small>${date(t.day).toLocaleDateString("en-US", { weekday: "short", timeZone: "UTC" })}</small><b>${+t.day.slice(-2)}</b></div><span class="grow"><b>${e(t.title)}</b><small><i class="puck t${t.type}"></i>${kinds[t.type]} · ${t.min} min${t.receipt ? " · Checked" : pending(t) ? " · Waiting" : ""}</small></span>`, () => choose(t), "taskName")}${ic("calendar-clock", "Move " + t.title, () => move(t))}</div>`;
    return (
      (ctx.route === "Calendar" ? calendar() : rail()) +
      `<div class="between weeksTop">${ic("chevron-left", "Previous six weeks", () => shift(-6))}<b>${when(monday(start))} – ${when(offset(monday(start), 41))}, ${offset(monday(start), 41).slice(0, 4)}</b>${ic("chevron-right", "Next six weeks", () => shift(6))}</div>
  <div class="cols even weekCols space"><section class="box listbox"><div class="between wrap boxHead"><h2>${when(monday(wk))} – ${when(offset(monday(wk), 6))}</h2>${link(icon("clock-3", 15) + mins + " / " + limit + " min", capacity)}</div>
  ${mins > limit ? `<div class="callout between wrap"><b>${mins - limit} min over budget</b>${button("Rebalance", balance)}</div>` : ""}
  ${active.map(row).join("") || "<p>This week is open. Pick a reader question or schedule a check.</p>"}${link(icon("plus", 16) + "Plan this week", () => create())}</section>
  <section class="box pad stack taskDetail">${selected ? detail(selected) : hint("Start with one customer question and the evidence you need to answer it.") + button("Help me decide", decide, "primary")}</section></div>`
    );
  }

  function topics() {
    const path = new URL(project.url).pathname;
    const ideas = (ctx.capture?.links || [])
      .filter((x) => x.label && x.href)
      .flatMap((x) => {
        try {
          const u = new URL(x.href, project.url);
          return u.origin === new URL(project.url).origin && u.pathname !== path
            ? [{ title: x.label, path: u.pathname, src: ctx.capture.url }]
            : [];
        } catch {
          return [];
        }
      });
    const existing = [
      { title: ctx.capture?.title || project.name, path, src: project.url },
      ...ideas,
    ];
    const overlaps = (t) =>
      pages.filter(
        (x) =>
          x !== t &&
          (x.path === t.path ||
            x.question.toLowerCase() === t.question.toLowerCase()),
      );
    return `<div class="cols even">${card(
      "<h2>Page map</h2>" +
        pages
          .map((t) =>
            pick(
              t.question,
              [
                t.path,
                t.to ? "→ " + t.to : "",
                overlaps(t).length
                  ? "Check overlap with " +
                    overlaps(t)
                      .map((x) => x.title)
                      .join(", ")
                  : "",
              ]
                .filter(Boolean)
                .join(" "),
              () => story(t),
              "files",
            ),
          )
          .join("") +
        button(
          "Plan a page",
          () => edit({ type: 1, day: suggestDay, min: 45 }),
          "primary",
        ),
    )}${card(
      "<h2>Start from an existing page</h2>" +
        hint("Compare the customer question before adding a second answer.") +
        existing
          .filter((t, i) => i === existing.findIndex((x) => x.path === t.path))
          .map((t) =>
            pick(
              t.title,
              t.path,
              () =>
                edit({
                  ...t,
                  type: 0,
                  day: suggestDay,
                  min: 30,
                  proof:
                    "Try the next step from " +
                    t.path +
                    " in a clean browser. Record whether a new visitor can " +
                    (project.goal || "complete it") +
                    ".",
                }),
              "file-pen-line",
            ),
          )
          .join(""),
    )}</div>`;
  }
  const dispatch = (t, action, extra = {}) =>
    ctx.api("/api/v1/planning", {
      method: "POST",
      body: {
        project: project.id,
        task: t.id,
        revision: ctx.list("planning").find((x) => x.key === "board")?.revision,
        action,
        ...extra,
      },
    });
  function review(t) {
    const v = t.review;
    const update = async (op) => {
      const result = await dispatch(t, op);
      await replace(
        {
          ...t,
          review: result,
          requested: op === "reserve" ? [t.title, t.day, t.min] : t.requested,
        },
        "Planner · " + result.State,
      );
      toast(result.State.replaceAll("_", " "));
    };
    const ask = () =>
      modal(
        "Reserve review time",
        hint(
          "Personal Planner receives the title, minutes, due date and a return link. Your placement policy decides when it fits.",
        ) +
          `<h2>${e(t.title)}</h2><p>${t.min} min · Due ${when(t.day)}</p>` +
          button("Ask Personal Planner", () => update("reserve"), "primary"),
      );
    const changed =
      v &&
      JSON.stringify(t.requested) !== JSON.stringify([t.title, t.day, t.min]);
    const clock = (n) =>
      [Math.floor(n / 60), n % 60]
        .map((x) => String(x).padStart(2, "0"))
        .join(":");
    return (
      hint("Personal Planner · Flexible time") +
      `<h2>${v ? "Last reported · " + e(v.State.replaceAll("_", " ")) : "Plan a review"}</h2><p>${t.min} min · Due ${when(t.day)}</p>` +
      (v?.Placements || [])
        .map((p) =>
          hint(
            `${p.LocalDate} · ${clock(p.StartMinute)} · ${p.Minutes} minutes`,
          ),
        )
        .join("") +
      (changed
        ? '<p class="bad">The brief changed. Update your request to match.</p>'
        : "") +
      (v?.UnfitReason ? hint(v.UnfitReason) : "") +
      `<div class="wrap">${button(v ? "Update request" : "Reserve review time", ask, "primary")}${v ? link("Refresh status", () => update("review")) + link("Withdraw", () => update("withdraw")) : ""}</div>`
    );
  }
  function channels(t) {
    const inspect = async () => {
      const info = await dispatch(t, "channels");
      const options = info.accounts.map((a, i) => [
        i,
        [a.p, a.h, a.mode].join(" · "),
      ]);
      const send = async (op, values) => {
        const p = await dispatch(t, op, {
          version: info.revision,
          ...values,
          account: Number(values.account),
        });
        const posts = [...(info.posts || []).filter((x) => x.a !== p.a), p];
        await replace(
          { ...t, posts, zone: info.zone },
          "Channel Manager · " + p.st,
        );
        toast("Channel Manager · " + p.st);
      };
      function prepare(op) {
        form(
          "Channel Manager",
          hint(info.campaign + " · " + (info.zone || "Campaign time")) +
            `<p class="break">${e(t.title)} · ${e(t.target)}<br>${e(new URL(t.path, project.url).href)}</p>` +
            select("Destination", "account", 0, options) +
            area("Caption", "caption", t.question) +
            field("Time", "time", "10:00", "time", "required") +
            hint(
              "This sends the title, caption, link and date to Channel Manager. Only Channel Manager can reserve or publish it.",
            ),
          op === "prepare" ? "Create private post" : "Send for private review",
          (v) => send(op, v),
        );
      }
      modal(
        "Channel Manager",
        hint(info.campaign + " · " + (info.zone || "Campaign time")) +
          (info.posts || [])
            .map(
              (p) =>
                `<p>${e(options[p.a]?.[1])} · ${e(p.st)} · ${e(p.d)} ${e(p.t)}</p>${!p.releaseId && ["Draft","Review"].includes(p.st) ? link("Cancel proposal", () => modal("Cancel proposal?", hint(p.name + " · " + p.d + " " + p.t) + button("Confirm cancellation", () => send("cancel", { account: p.a }), "btn bad"))) : ""}`,
            )
            .join("") +
          (t.target
            ? button("Prepare a post", () => prepare("prepare")) +
              button("Propose a date", () => prepare("propose"), "primary")
            : button("Add publication target", () => edit(t), "primary")) +
          link("Save current status", () =>
            replace(
              { ...t, posts: info.posts || [], zone: info.zone },
              "Refreshed Channel Manager",
            ),
          ),
      );
    };
    return `<div class="cols">${card(hint("Channel Manager · Private") + "<h2>Where will people find this?</h2>" + `<p class="break">${e(t.path)} · ${e(t.target || "No target date")}</p>` + button("Check campaign", inspect, "primary") + link("Edit brief", () => edit(t)))}${card("<h2>Distribution</h2>" + postList(t) + hint("Proposed dates stay tentative. Review the exact release in Channel Manager to reserve a slot.") + link("Release checks", () => go("Checks")))}</div>`;
  }
  function postList(t) {
    return (
      (t.posts || [])
        .map((p) =>
          hint(
            `Last reported · ${p.st} · ${p.d} ${p.t} ${t.zone || ""}${p.d !== t.target ? " · Date differs from target" : ""}`,
          ),
        )
        .join("") || hint("No saved posts.")
    );
  }
  function editorial() {
    const t = pages.find((x) => x.id === s.story) || pages[0];
    const planned = () => edit({ type: 1, day: suggestDay, min: 45 });
    if (!t)
      return (
        "<h1>Editorial</h1>" +
        card(
          spot("edit") +
            "<h2>Start with a page</h2><p>Choose a reader question and what they should be able to do after reading.</p>" +
            button("Plan a page", planned, "primary") +
            link("Compare existing pages", () => go("Topics")),
        )
      );
    const choosePage = () =>
      modal(
        "Choose a page",
        pages
          .map((x) =>
            pick(x.title, when(x.day) + " · " + x.path, () => story(x)),
          )
          .join("") + button("Plan another page", planned),
      );
    const changed = t.body && brief(t) !== t.base;
    function write() {
      form(
        "Private draft",
        hint(t.question) + hint(t.proof) + area("Article", "body", t.body, 10),
        "Save revision",
        (v) => {
          if (!v.body) throw Error("Add the article first.");
          return replace(
            { ...t, ...v, base: brief(t), draftRev: (t.draftRev || 0) + 1 },
            "Revised " + t.title,
          );
        },
      );
    }
    const desk = () =>
      modal(
        "Send to Content Desk?",
        hint(
          "This creates a private, one-off copy of this revision. Changes in either workspace stay separate.",
        ) +
          `<p class="break">${e(t.body)}</p>` +
          button(
            "Create private draft",
            async () => {
              const draft = await dispatch(t, "draft");
              await replace(
                { ...t, desk: { ...draft, revision: t.draftRev } },
                "Content Desk · " + draft.id,
              );
            },
            "primary",
          ),
      );
    const top = `<div class="between wrap edHeading8"><div class="grow stack tight">${hint(project.name + " · Editorial")}<h1 class="break">${e(t.title)}</h1></div>${button(icon("files") + "Change page", choosePage)}</div>`;
    const art = `<section class="box route8">${relayArt(tab)}<div class="routeTabs8">${[
      "Story",
      "Channels",
      "Calendar",
    ]
      .map((title, i) =>
        button(
          `<span class="dot8">${i + 1}</span><span class="grow"><b>${title}</b><small>${e([t.body ? "Draft " + t.draftRev : "Shape the brief", "Choose a route", t.review?.State || "Review your week"][i])}</small></span>`,
          () => {
            s.tab = i;
            render();
          },
          i === tab ? "now8" : "",
        ),
      )
      .join("")}</div></section>`;
    const content = `<div class="cols">${card(hint("Reader question") + `<h2 class="break">${e(t.question)}</h2><p class="break">${e(t.proof)}</p><div class="next8">${icon("flag")}<div class="grow"><small>Next action</small><b>${e(project.goal || t.to || "Confirm the next step")}</b></div></div>` + button(t.body ? "Review draft" : "Prepare article", write, "primary") + link("Edit brief", () => edit(t)))}${card(t.body ? `<h2>Private draft</h2><p class="break planDraft">${e(t.body)}</p>` + (t.desk ? hint(`Content Desk · Revision ${t.desk.revision} · ${t.desk.id}`) : "") + (!changed && t.draftRev !== t.desk?.revision ? button("Send to Content Desk", desk) : "") : "<h2>Before you write</h2>" + pick("Does this need a new page?", "Compare existing answers.", () => go("Topics"), "files") + pick("What proves the claim?", t.src || "Add a source before review.", () => edit(t), "book-open") + pick("Who will review it?", `${t.owner || "Reviewer needed"} · ${when(t.day)} · ${t.min} minutes`, () => story(t, 2), "calendar-days"))}</div>`;
    const agenda = `<div class="cols">${card(review(t))}${card(hint("Calendar sources") + "<h2>Your agenda</h2>" + hint(`Tentative publication · ${t.target || "No date"}`) + postList(t) + link("Review channel dates", () => story(t, 1)) + link("Six-week calendar", () => go("Calendar")))}</div>`;
    return (
      top +
      art +
      (changed
        ? '<div class="callout stale8">The brief changed. Review and save your draft again.</div>'
        : "") +
      [content, channels(t), agenda][tab] +
      `<div class="between wrap foot7">${link(icon("arrow-left") + "Six-week plan", () => visit(t))}${link(icon("download") + "Export handoff", () => exported(t))}</div>`
    );
  }
  if (ctx.route === "Editorial") return editorial();
  const tabs = ["Planner", "Topics", "Links", "AI answers", "Risks"];
  const nav = tabs
    .map((route, i) =>
      button(
        icon(
          ["calendar-days", "files", "link", "messages-square", "shield-check"][
            i
          ],
          17,
        ) + ["Schedule", "Pages", "Links", "AI answers", "Risks"][i],
        () => go(route),
        (ctx.route === "Calendar" ? "Planner" : ctx.route) === route
          ? "here"
          : "",
      ),
    )
    .join("");
  const segment = `<div class="wrap planViews8">${link(icon("notebook-pen", 16) + "Editorial", () => go("Editorial"))}<div class="seg">${button(icon("cable-car", 17) + "Weeks", () => go("Planner"), ctx.route === "Planner" ? "on" : "")}${button(icon("calendar-days", 17) + "Calendar", () => go("Calendar"), ctx.route === "Calendar" ? "on" : "")}</div></div>`;
  return `<div class="between phead"><div class="grow"><h1 class="break">${e(project.name)}</h1><div class="aim">${icon("flag", 15)}${e(project.goal)}</div></div><div class="row">${ic("settings-2", "Plan settings", settings)}${button(icon("plus") + "Add to plan", () => create(), "primary")}</div></div>
 <div class="between subbar"><div class="tabs7">${nav}</div>${ctx.route === "Topics" ? "" : segment}</div>
 ${ctx.route === "Topics" ? topics() : schedule()}
 <div class="between wrap foot7">${link(icon("scan-line") + "Release checks", () => go("Checks"))}<small>Private plan · No automatic publishing</small>${link(icon("download") + "Export plan", () => exported())}</div>`;
}
export const views = {
  Planner: view,
  Calendar: view,
  Topics: view,
  Editorial: view,
};
