/* global commission */
window.startBrief = function ({
  record,
  work,
  label,
  catalog,
  projects,
  inspiration,
  browse,
  submit,
  navigate,
}) {
  const $ = (s) => document.querySelector(s),
    modal = $("dialog"),
    esc = (x) =>
      String(x ?? "")
        .replaceAll("&", "&amp;")
        .replaceAll("<", "&lt;")
        .replaceAll('"', "&quot;");
  const initial = () => ({
    title: "",
    project: "",
    target: "",
    resources: [],
    size: "page",
    format: "html",
    source: "",
    base: "New idea",
    goal: "",
    output: "Interactive prototype",
    mode: "Agent’s choice",
    research: "Research first",
    strategy: "Balance evidence and exploration",
    scope: "Review related screens",
    choices: {},
    refs: [],
    seed: 731,
    draw: 314,
    id: Array.from(crypto.getRandomValues(new Uint8Array(8)), (n) =>
      n.toString(16).padStart(2, "0"),
    ).join(""),
  });

  const key = "web-studio:brief-v1:" + JSON.stringify([work?.workId, label]);
  function fresh() {
    const state = Object.assign(initial(), work);
    if (label) {
      state.base = "Previous version";
      state.source = work.workId + "--" + label;
    }
    if (state.format === "image") state.output = "Still image";
    return state;
  }
  let s = { ...fresh(), ...record?.brief },
    saved = false,
    review = !!record,
    term = "";
  if (!record)
    try {
      s = { ...s, ...JSON.parse(localStorage.getItem(key)) };
      saved = true;
    } catch {}
  // API clients may save a prompt with only a subset of the optional controls.
  if (!Array.isArray(s.refs)) s.refs = [];
  if (!Array.isArray(s.resources)) s.resources = [];
  if (!s.choices) s.choices = {};
  function save() {
    if (record) return;
    try {
      localStorage.setItem(key, JSON.stringify(s));
      saved = true;
    } catch {
      saved = false;
    }
  }
  function request() {
    const parent =
      s.base === "Previous version" && catalog.find((r) => r.id === s.source);
    const meta = {
      id: s.id,
      workId: parent?.workId || work?.workId,
      parentLabel: parent?.label,
      project: s.project.trim() || "General",
      title:
        s.title.trim() ||
        s.goal.trim().slice(0, 65) ||
        s.project.trim() ||
        "Design study",
      target: s.target.trim() || "unassigned",
    };
    return {
      ...meta,
      brief: s,
      prompt: window.report(s, catalog, meta, modes[s.mode]),
    };
  }
  const sizes = {
    page: "Page",
    pageset: "Set of pages",
    full: "Full product",
    component: "Component",
    componentset: "Set of components",
    oneoff: "One-off",
  };
  const formats = {
    html: "Interactive HTML or presentation",
    component: "HTML component",
    image: "Still image",
  };
  function select(key, title, options) {
    return (
      '<label for="' +
      key +
      '">' +
      title +
      '</label><select id="' +
      key +
      '">' +
      Object.entries(options)
        .map(
          ([id, name]) =>
            '<option value="' +
            id +
            '" ' +
            (s[key] === id ? "selected" : "") +
            ">" +
            name +
            "</option>",
        )
        .join("") +
      "</select>"
    );
  }
  const modes = {
    "Agent’s choice":
      "Choose the direction that best serves the task. Explain the choice.",
    "Match existing":
      "Use the target’s visual language and controls. Verify identity separately from usability.",
    Evolve: "Keep recognizable identity and improve the weakest interactions.",
    Reimagine: "Develop a new visual and interaction model around the task.",
    Explore: "Compare two materially different approaches to the same task.",
  };
  const groups = commission.map((g) => g.name);
  // Catalog fields that also travel as a compose flag on the saved request.
  const policies = { motionPolicy: "motion", ambition: "ambition" };
  const presets = new Map(
    commission.flatMap((group) =>
      group.fields.map((field) => [group.name + " / " + field.label, field]),
    ),
  );
  const choiceLabel = (key) =>
    presets.get(key)?.options?.find((opt) => opt.value === s.choices[key])
      ?.label ||
    s.choices[key] ||
    "Agent’s choice";
  const btn = (a, t, c = "") =>
      '<button class="' + c + '" data-a="' + a + '">' + t + "</button>",
    row = (a, t, v) => btn(a, t + "<span>" + esc(v) + "</span>", "row");
  const field = (k, t, opts) =>
    '<label for="' +
    k +
    '">' +
    t +
    "</label>" +
    (opts
      ? '<select id="' +
        k +
        '">' +
        opts
          .map(
            (o) =>
              "<option " +
              (s[k] === o ? "selected" : "") +
              ">" +
              esc(o) +
              "</option>",
          )
          .join("") +
        "</select>"
      : '<input id="' +
        k +
        '" value="' +
        esc(s[k]) +
        '" ' +
        (k === "project" ? 'list="projects"' : "") +
        ">");
  const frame = (n, decisions) =>
    '<div class="frame"><iframe tabindex="-1" title="Fieldwork seed ' +
    n +
    '" src="../fieldwork/index.html?preview=' +
    n +
    (decisions
      ? "&amp;decisions=" +
        encodeURIComponent(
          JSON.stringify(
            decisions.fields?.find((field) => field.id === "replay")?.value ||
              decisions,
          ),
        )
      : "") +
    '"></iframe></div>';
  const observer = new ResizeObserver((entries) =>
    entries.forEach(
      (e) =>
        (e.target.firstChild.style.transform =
          "scale(" + e.contentRect.width / 900 + ")"),
    ),
  );
  function fit() {
    observer.disconnect();
    document.querySelectorAll(".frame").forEach((el) => observer.observe(el));
  }
  const image = (r) =>
    r.img
      ? '<img class="thumb" loading="lazy" src="' + esc(r.img) + '" alt="">'
      : '<span class="thumb">No capture available</span>';
  const name = (r) =>
    r.seed != null ? "Fieldwork · Seed " + r.seed : r.title + " · " + r.label;
  function references() {
    return (
      '<div class="between"><h3>Visual references</h3><small>' +
      (s.refs.length || "Optional") +
      "</small></div>" +
      (s.refs.length
        ? s.refs
            .map(
              (r, i) =>
                '<section class="ref"><div class="between"><b>' +
                esc(r.key + "　" + name(r)) +
                "</b>" +
                btn("remove:" + i, "Remove", "inline") +
                "</div>" +
                (r.seed != null ? frame(r.seed, r.decisions) : image(r)) +
                '<label for="note' +
                i +
                '">What should we borrow from ' +
                r.key +
                '?</label><textarea rows="2" id="note' +
                i +
                '" placeholder="e.g. Only the type and spacing">' +
                esc(r.note) +
                '</textarea><div class="chips">' +
                ["Palette", "Typography", "Layout", "Motion"]
                  .map((t) => btn("chip:" + i + ":" + t, "+ " + t))
                  .join("") +
                "</div></section>",
            )
            .join("") +
          '<div class="between">' +
          btn("works", "+ Add from work", "inline") +
          btn("seed", "Try a seed ↻", "inline") +
          "</div>"
        : '<div class="empty"><div class="swatch" aria-hidden="true"><i></i><i></i><i>Aa</i></div><h3>Have a look in mind?</h3><p>Mix details from past work or try a new Fieldwork seed. Leave this empty for an open brief.</p>' +
          btn("works", "Choose from work →", "go") +
          btn("seed", "Shuffle a Fieldwork seed ↻", "inline") +
          "</div>")
    );
  }
  function summary() {
    const details = [
      ["Starting point", [s.base, s.source].filter(Boolean).join(" · ")],
      ["Deliverable", [s.output, sizes[s.size]].filter(Boolean).join(" · ")],
      ["Direction", [s.mode, s.research].join(" · ")],
      ["Resource selection", s.strategy],
      ["Product impact", s.scope],
      ...Object.keys(s.choices).map((k) => [k, choiceLabel(k)]),
      ...s.resources.map((item) => [item.kind, [item.title, item.specimenId, item.revision?.slice(0,12), item.recommendation].filter(Boolean).join(" · ")]),
      ...s.refs.map((ref) => [
        ref.key,
        [name(ref), ref.note].filter(Boolean).join(" · "),
      ]),
    ];
    return (
      "<dl>" +
      details
        .map(
          ([label, value]) =>
            "<dt>" + esc(label) + "</dt><dd>" + esc(value) + "</dd>",
        )
        .join("") +
      "</dl>"
    );
  }
  function render() {
    const n = Object.keys(s.choices).length + s.resources.length;
    $("header").innerHTML =
      btn("exit", "← " + (record || work ? "Back to work" : "Works")) +
      "<strong>Creative brief</strong>" +
      (record ? "" : btn("reset", "Start over"));

    $("main").innerHTML = review
      ? '<div class="summary"><div class="tag">' +
        (record ? "Saved brief" : "Review") +
        "　 /　 " +
        esc(s.project || "Independent") +
        "</div><h1>" +
        esc(record?.title || request().title) +
        "</h1><p>" +
        esc(
          s.goal ||
            s.source ||
            "Develop a concept from the selected constraints.",
        ) +
        '</p><div class="paper">' +
        summary() +
        "</div><h2>Instructions for the agent</h2><p>" +
        (record
          ? "Saved on this work. Copy the assignment into a Vrooli agent session to start."
          : "Save this brief to get the complete assignment. Saving does not start an agent.") +
        '</p><textarea readonly aria-label="Agent instructions" id="prompt">' +
        esc(record?.prompt || request().prompt) +
        '</textarea><div id="message" role="status"></div></div>'
      : '<div class="split"><section><div class="tag">' +
        (s.base === "Previous version" ? "Revision" : "New work") +
        "　 /　 " +
        esc(s.project || "Independent") +
        '</div><h1>' +
        (label && work ? "New version of<br>" + esc(work.title) : "What are we<br>designing?") +
        '</h1>' + (label && work ? '<p class="revision-origin">From ' + esc(label) + (s.source === work.workId + "--" + label && s.base === "Previous version" ? " · Starting point" : " · Starting point changed") + '</p>' : "") +
        '<label for="goal">Describe the idea, choose settings below, or both.</label><textarea aria-label="Design idea" rows="4" id="goal" placeholder="A weekly planner that makes a crowded day feel manageable…">' +
        esc(s.goal) +
        '</textarea><div class="links">' +
        row("project", "Project", s.project || "Independent") +
        row(
          "project",
          "Starting point",
          s.base === "Previous version" ? s.source || "Select version" : s.base,
        ) +
        row("project", "Deliverable", s.output) +
        row("mode", "Creative freedom", s.mode) +
        row(
          "decisions",
          "Design decisions",
          n ? n + " specified" : "Agent’s choice",
        ) +
        s.resources
          .map((r, i) => row("detach:" + i,
            (/^[0-9a-f]{64}$/.test(r.specimenRevision) ? '<img alt="" width="40" height="50" src="../library/specimens/' + r.specimenRevision + '.svg">' : '') + esc(r.title), "Remove ×"))
          .join("") +
        row("strategy", "Resource selection", s.strategy) +
        row("research", "Research", s.research) +
        row("impact", "Product impact", s.scope) +
        '</div></section><section class="aside">' +
        references() +
        "</section></div>";
    $("footer").innerHTML = record
      ? btn("exit", "Open work") + btn("copy", "Copy agent instructions", "go")
      : review
        ? btn("home", "← Edit brief") + btn("submit", "Save brief →", "go")
        : '<span class="hint">' +
          (saved ? "Local" : "Session") +
          " draft · " +
          s.refs.length +
          " references</span>" +
          btn("review", "Review brief →", "go");
    fit();
  }
  function show(title, body, action = "close", label = "Done", wide = false) {
    modal.classList.toggle("wide", wide);
    modal.innerHTML =
      '<div class="between"><h2 id="heading">' +
      esc(title) +
      "</h2>" +
      btn("close", "Close ×") +
      "</div>" +
      body +
      (action ? btn(action, label, "go") : "");
    if ($("#base")) {
      const bound = Boolean(work || s.base === "Previous version");
      $("#project").disabled = bound;
      $("#format").disabled = bound;
      $("#source").readOnly = s.base === "Previous version";
      if (label) $("#base").disabled = true;
    }
    $("#policy")?.dispatchEvent(new Event("input", { bubbles: true }));
    if (!modal.open) modal.showModal();
    modal.scrollTop = 0;
    fit();
  }
  function results() {
    const rows = catalog
      .map((r, i) => ({ r, i }))
      .filter(
        ({ r }) =>
          modal.dataset.parent !== "yes" || !work || r.workId === work.workId,
      )
      .filter(({ r }) =>
        term
          .toLowerCase()
          .split(/\s+/)
          .every((t) =>
            (r.project + " " + r.title + " " + r.id).toLowerCase().includes(t),
          ),
      );
    $("#results").innerHTML =
      rows
        .map(
          ({ r, i }) =>
            '<button data-a="' +
            (modal.dataset.parent === "yes" ? "parent" : "add") +
            ":" +
            i +
            '">' +
            image(r) +
            "<b>" +
            esc(r.title) +
            "</b><span>" +
            esc(r.project + " · " + r.label) +
            (s.refs.some((x) => x.id === r.id) ? " ✓" : "") +
            "</span></button>",
        )
        .join("") || "<p>No matches. Try a shorter name.</p>";
  }
  function add(r) {
    if (!s.refs.some((x) => x.id === r.id))
      s.refs.push({ ...r, key: "R" + (s.next = (s.next || 0) + 1), note: "" });
    review = false;
    save();
    if (modal.open) {
      modal.dataset.refresh = "no";
      modal.close();
    }
    render();
    $(".ref:last-child")?.scrollIntoView({ block: "nearest" });
  }
  function seed() {
    show(
      "From How it works",
      '<p>Try any Fieldwork seed. Only designs you add will enter the brief.</p><div class="seedbar"><label for="seed">Seed</label><input id="seed" type="number" min="0" max="999999" value="' +
        s.seed +
        '">' +
        btn("shuffle", "Shuffle ↻", "inline") +
        '</div><div id="sample">' +
        frame(s.seed) +
        "</div>" +
        btn("studio", "Customize in Studio →", "inline"),
      "include",
      "Add this seed",
      true,
    );
  }
  document.addEventListener("input", (e) => {
    let { id, value } = e.target;
    if (id === "policy") {
      $("#value").parentElement.querySelector("label[for=value]").hidden = $(
        "#value",
      ).hidden = !["Exclude", "Specify"].includes(value);
      $("#draw").hidden = $("label[for=draw]").hidden = value !== "Randomize";
      return;
    }
    if (id === "search") {
      term = value;
      results();
      return;
    }
    if (id === "seed") {
      if (value !== "" && e.target.validity.valid) {
        s.seed = Number(value);
        $("#sample").innerHTML = frame(s.seed);
        fit();
      }
      return;
    }
    if (
      id === "format" &&
      ["Still image", "Interactive prototype"].includes(s.output)
    )
      s.output = $("#output").value =
        value === "image" ? "Still image" : "Interactive prototype";
    if (id === "base") {
      s.source = "";
      $("#source").value = "";
      $("#pickParent").hidden = value !== "Previous version";
      $("#project").disabled = $("#format").disabled = Boolean(
        work || value === "Previous version",
      );
      $("#source").readOnly = value === "Previous version";
    }
    if (id.startsWith("note")) s.refs[Number(id.slice(4))].note = value;
    else if (
      [
        "title",
        "project",
        "goal",
        "source",
        "base",
        "output",
        "research",
        "strategy",
        "scope",
        "draw",
        "format",
        "size",
        "target",
      ].includes(id)
    )
      s[id] = value;
    save();
  });
  modal.onclose = () => {
    if (!modal.open && modal.dataset.refresh !== "no") render();
    delete modal.dataset.refresh;
  };
  document.addEventListener("click", async (e) => {
    let a = e.target.closest("[data-a]")?.dataset.a;
    if (!a) return;
    let [act, num, t] = a.split(":"),
      i = Number(num);
    if (act === "exit")
      return navigate(
        record || work ? "#/work/" + (record || work).workId +
          (label || record?.parentLabel ? "/" + (label || record.parentLabel) : "") : "#/works",
      );
    if (act === "studio" && (!$("#seed").reportValidity() || !$("#seed").value))
      return;
    if (act === "proven" || act === "explore") {
      save();
      return browse("#/library/" + act);
    }
    if (act === "library" || act === "studio") {
      save();
      return browse(
        act === "library" ? "#/library" : "#/system/studio/seed-" + s.seed,
      );
    }
    if (act === "detach") {
      s.resources.splice(i, 1);
      save();
      return render();
    }
    if (act === "submit") {
      const button = e.target.closest("button");
      button.disabled = true;
      try {
        const result = await submit(request());
        try {
          localStorage.removeItem(key);
        } catch {}
        navigate("#/brief/" + result.id);
      } catch (error) {
        $("#message").textContent = "Could not save. " + error.message;
        button.disabled = false;
      }
      return;
    }
    if (act === "close") return modal.close();
    if (act === "review" && !s.output.trim())
      return show(
        "Choose a deliverable",
        "<p>Specify a format or describe what the agent should deliver.</p>",
        "project",
        "Open request details",
      );
    if (act === "review" || act === "home") {
      if (
        act === "review" &&
        s.base === "Previous version" &&
        !catalog.some((r) => r.id === s.source)
      )
        return show(
          "Choose a parent",
          "<p>Select the exact work and version to revise.</p>",
          "parents",
          "Choose version",
        );
      if (
        act === "review" &&
        ![
          s.title,
          s.project,
          s.goal,
          s.source,
          ...Object.values(s.choices),
        ].some((x) => x.trim()) &&
        !s.target &&
        !s.refs.length &&
        !s.resources.length &&
        s.mode === "Agent’s choice" &&
        s.output === initial().output
      )
        return show(
          "What should we make?",
          "<p>Add an idea, choose a starting point or specify a design decision.</p>",
        );
      review = act === "review";
      render();
      scrollTo(0, 0);
      return;
    }
    if (act === "copy") {
      let el = $("#prompt");
      el.focus();
      el.select();
      let ok = false;
      try {
        ok = document.execCommand("copy");
      } catch {}
      $("#message").textContent = ok
        ? "Copied the complete assignment."
        : "Text selected. Use your device’s Copy command.";
      return;
    }
    if (act === "reset")
      return show(
        "Start over?",
        "<p>Clear this draft and its references.</p>",
        "confirm",
        "Clear draft",
      );
    if (act === "confirm") {
      s = fresh();
      review = false;
      save();
      modal.close();
      return;
    }
    if (act === "works" || act === "parents") {
      term = "";
      modal.dataset.parent = act === "parents" ? "yes" : "no";
      show(
        act === "parents" ? "Revise a version" : "Choose a reference",
        "<p>Search " +
          catalog.length +
          ' saved versions. Search by project, title or version.</p><input type="search" id="search" aria-label="Search versions" placeholder="Search work or version…"><div id="results" class="results"></div>',
        null,
        "",
        true,
      );
      results();
      $("#search").focus();
      return;
    }
    if (act === "parent") {
      const p = catalog[i];
      Object.assign(s, {
        source: p.id,
        project: p.project,
        target: p.target || "",
        title: p.title,
        size: p.size || "page",
        format: p.format,
      });
      if (p.format === "image") s.output = "Still image";
      else if (s.output === "Still image") s.output = "Interactive prototype";
      save();
      modal.close();
      return;
    }
    if (act === "add") return add(catalog[i]);
    if (act === "remove") {
      s.refs.splice(i, 1);
      save();
      render();
      return;
    }
    if (act === "chip") {
      const r = s.refs[i];
      r.note = [r.note, t].filter(Boolean).join(", ");
      $("#note" + i).value = r.note;
      save();
      return;
    }
    if (act === "shuffle" || act === "seed") {
      s.seed = Math.floor(Math.random() * 1000000);
      seed();
      return;
    }
    if (act === "include") {
      if (!$("#seed").reportValidity() || !$("#seed").value) return;
      return add({ id: "seed:" + s.seed, seed: s.seed });
    }
    if (act === "project")
      return show(
        "Request details",
        field("title", "Work title") +
          field("project", "Project · type a new name or leave blank") +
          '<datalist id="projects">' +
          projects.map((p) => "<option>" + esc(p) + "</option>").join("") +
          "</datalist>" +
          field("target", "Target scenario or product · optional") +
          field("base", "Starting point", [
            "New idea",
            "Existing application",
            "Previous version",
            "Site or repository",
            "Reference material",
          ]) +
          '<div id="pickParent" ' +
          (s.base === "Previous version" ? "" : "hidden") +
          ">" +
          btn("parents", "Select a version →", "inline") +
          "</div>" +
          field("source", "Source, URL or version ID") +
          field("output", "Deliverable · any format or framework") +
          select("size", "Scope", sizes) +
          select("format", "Review format", formats),
      );
    if (act === "mode")
      return show(
        "Creative freedom",
        Object.entries(modes)
          .map(([k, v], j) =>
            btn(
              "choose:" + j,
              "<strong>" + k + "</strong><p>" + v + "</p>",
              "option " + (s.mode === k ? "active" : ""),
            ),
          )
          .join(""),
      );
    if (act === "choose") {
      s.mode = Object.keys(modes)[i];
      save();
      return modal.close();
    }
    if (act === "strategy")
      return show(
        "Resource selection",
        field("strategy", "For choices left open", [
          "Balance evidence and exploration",
          "Prefer proven resources",
          "Explore new resources",
        ]) +
          "<p>Proven choices need repeated success on similar tasks. Exploration tests a less familiar option against a baseline. Showcase votes describe appearance only.</p>" +
          btn("proven","Browse repeated task successes","row") +
          btn("explore","Explore unrated resources","row"),
      );
    if (act === "research")
      return show(
        "Research",
        field("research", "Before designing", [
          "Research first",
          "Local references only",
          "No research",
        ]) +
          "<p>Research first allows online sources. Local research stays on this host. Record what you tried and what changed. Keep private details local.</p>",
      );
    if (act === "impact")
      return show(
        "Product impact",
        field("scope", "Related screens", [
          "Review related screens",
          "Keep changes within scope",
          "Propose a product-wide rollout",
        ]) +
          "<p>Identify where the new design affects the rest of the product. A rollout proposal leaves implementation for a separate decision.</p>",
      );
    const keys = [
      ...new Set([
        ...groups,
        ...Object.keys(s.choices).filter((k) => !presets.has(k)),
      ]),
    ];
    if (act === "decisions")
      return show(
        "Design decisions",
        "<p>Set only what matters. Leave the rest to the designer.</p>" +
          keys
            .map((k, j) =>
              row(
                (j < groups.length ? "sub:" : "pick:") + j,
                esc(k),
                groups.includes(k) &&
                  !s.choices[k] &&
                  Object.keys(s.choices).some((key) =>
                    key.startsWith(k + " / "),
                  )
                  ? Object.keys(s.choices).filter((key) =>
                      key.startsWith(k + " / "),
                    ).length + " specified"
                  : choiceLabel(k),
              ),
            )
            .join("") +
          btn("pick:" + keys.length, "+ Add a decision", "inline") +
          btn("library", "Browse design library →", "inline"),
      );
    if (act === "sub") {
      const group = commission[i];
      const names = group.fields.map(
        (field) => group.name + " / " + field.label,
      );
      return show(
        group.name,
        btn("pick:" + i, "Set direction for the group →", "inline") +
          names
            .map((name, index) =>
              row(
                "field:" + i + ":" + index,
                esc(group.fields[index].label),
                choiceLabel(name),
              ),
            )
            .join("") +
          btn("field:" + i + ":new", "+ Add a decision", "inline"),
      );
    }
    if (act === "pick" || act === "field") {
      let k =
          act === "field"
            ? groups[i] + " / " + (commission[i].fields[Number(t)]?.label || "")
            : keys[i] || "",
        v = s.choices[k] || "",
        preset = presets.get(k),
        m = [
          "Agent’s choice",
          "Preserve",
          "Explore",
          "Randomize",
          "Specify",
          "Exclude",
        ];
      return show(
        k || "Custom decision",
        (preset?.options
          ? "<p>" +
            esc(preset.guidance) +
            "</p>" +
            preset.options
              .map((o, index) =>
                btn(
                  "preset:" + index,
                  "<strong>" +
                    esc(o.label) +
                    "</strong><p>" +
                    esc(o.value) +
                    "</p>",
                  "option " + (v === o.value ? "active" : ""),
                ),
              )
              .join("")
          : "") +
          '<label for="custom">Decision or group / decision</label><input id="custom" placeholder="Accessibility / one-handed use" value="' +
          esc(k) +
          '" ' +
          (k && t !== "new" ? "readonly" : "") +
          '><label for="policy">Approach</label><select id="policy">' +
          m
            .map(
              (t) =>
                "<option " +
                (t ===
                (!v
                  ? "Agent’s choice"
                  : m.includes(v)
                    ? v
                    : v.startsWith("Exclude: ")
                      ? "Exclude"
                      : "Specify")
                  ? "selected"
                  : "") +
                ">" +
                t +
                "</option>",
            )
            .join("") +
          '</select><label for="value">Instruction for Specify or Exclude</label><textarea id="value">' +
          esc(m.includes(v) ? "" : v.replace(/^Exclude: /, "")) +
          "</textarea>" +
          field("draw", "Shared seed for randomized choices"),
        "apply",
        "Save decision",
      );
    }
    if (act === "preset") {
      const key = $("#custom").value;
      const field = presets.get(key);
      const option = field.options[i];
      s.choices[key] = option.value;
      if (policies[field.id]) s[policies[field.id]] = option.id;
      save();
      return modal.close();
    }
    if (act === "apply") {
      let k = $("#custom").value.trim(),
        v = $("#policy").value,
        t = $("#value").value.trim();
      if (!k || k.endsWith(" /") || Object.hasOwn(Object.prototype, k))
        return $("#custom").focus();
      if (["Specify", "Exclude"].includes(v) && !t) return $("#value").focus();
      const policy = policies[presets.get(k)?.id];
      if (policy) delete s[policy];
      if (v === "Agent’s choice") delete s.choices[k];
      else
        s.choices[k] =
          v === "Specify" ? t : v === "Exclude" ? "Exclude: " + t : v;
      save();
      return modal.close();
    }
  });
  if (inspiration?.type === "brief-library") {
    for (const item of inspiration.items || [inspiration.item]) {
      if (!item?.id || !item.kind) continue;
      const index = s.resources.findIndex(
        (r) => r.id === item.id && r.kind === item.kind,
      );
      if (index < 0) s.resources.push(item);
      else s.resources[index] = item;
    }
    save();
  }
  if (inspiration?.type === "brief-seed") {
    const { seed, decisions } = inspiration;
    add({ id: "custom:" + s.id + ":" + (s.next || 0), seed, decisions });
  } else render();
};
