(() => {
  registry.Captions = Object.entries(captionRecipes).map(([k, v], i) => [
    k,
    [
      "Warm outlined text that holds over busy gameplay.",
      "Highlight the current word for a fast voiceover.",
      "Soft fades and serif type for quiet narration.",
      "A high-contrast plate for a location, source or callout.",
    ][i],
  ]);
  const names = (k) => registry[k].map((r) => r[0]),
    kits = () => window.gameKits || [],
    game = (n) =>
      kits().find((g) =>
        g.formats?.includes(registry.Formats.find((r) => r[0] === n)?.[1]),
      );
  const exploration = {
    Contrast:
      "Build one film around a telling detail from the material. In the other, change whose experience we follow or how time unfolds. Let the choice shape the whole film.",
    Refine:
      "Keep the premise and medium. Vary one expressive choice that could change the viewer’s response, such as the distance from a face or the moment a sound drops out.",
    Reinvent:
      "Set aside the usual premise for this category. Invent two different ways to tell the story from the subject’s own materials, gestures or rhythms. Reach beyond familiar formats where the brief allows.",
  };
  const fields = {
    Captions: ["Director’s choice", ...names("Captions"), "None"],
    Format: ["Director’s choice", "Documentary", "Custom", ...names("Formats")],
    Style: ["Director’s choice", "Custom", ...names("Styles")],
    Destination: [
      "YouTube · 16:9",
      "Shorts · 9:16",
      "TikTok · 9:16",
      "Instagram · 4:5",
      "Square · 1:1",
      "Private screening",
    ],
    Duration: [
      "Story-led",
      "15 seconds",
      "30 seconds",
      "60 seconds",
      "3 minutes",
    ],
    Direction: ["Adaptive", "Strict", "Open"],
    Exploration: Object.keys(exploration),
    Research: ["Research first", "Provided sources only", "Skip discovery"],
    Compare: [
      "No comparison",
      "Opening shot",
      "Voice",
      "Caption position",
      "Cover",
      "Prompt order",
      "Editor model",
    ],
  };
  const newSeed = () =>
    1 + (crypto.getRandomValues(new Uint32Array(1))[0] % 999999);
  const blank = () => ({
    ...Object.fromEntries(Object.entries(fields).map(([k, v]) => [k, v[0]])),
    seed: newSeed(),
    ideaSeed: "",
    skills: [],
    goal: "",
    refs: "",
  });
  let b = blank(),
    tab = "Kits",
    q = "",
    metric = 0;
  try {
    Object.assign(b, JSON.parse(localStorage.vsBrief2));
  } catch {}
  const btn = (label, action, on = false) =>
    `<button class="${on ? "active" : "ghost"}" onclick="VL.${action}" aria-pressed="${!!on}">${label}</button>`;
  const photo = (i) => `<img src="${esc(cover(works[i]))}" alt="">`;
  const categories = [
    "Kits",
    "Styles",
    "Captions",
    "Formats",
    "Skills",
    "Studies",
  ];
  function library() {
    return `<div class="row vlbar">${categories.map((k) => btn(k, `filter('${k}')`, tab === k)).join("")}<div class="push vlsearch" id=vlsearch>${icon("Search")}<input type=search placeholder="Search library" aria-label="Search library" value="${esc(q)}" oninput="VL.search(this.value)"></div></div><div id=vlgrid>${cards()}</div>`;
  }
  function cards() {
    let all = [];
    for (let k of categories) {
      const list = EV.items(k);
      list.forEach(([n, d, p, i, cut = 0], j) => {
        if (
          q
            ? ![n, d, k].join(" ").toLowerCase().includes(q.toLowerCase())
            : k !== tab
        )
          return;
        let g = k === "Kits" ? kits()[j] : null;
        const sample = works[i]?.cuts[cut];
        let visual = sample
          ? `<button class="vlphoto" onclick="Entry.open('${k}',${j})" aria-label="Open ${esc(works[i].title)}">${sample.img ? `<img src="${esc(sample.img)}.jpg" alt="">` : photo(i)}<span>${icon("Play", 14)} ${time(sample.d)}</span></button>`
          : p
            ? `<div class=vlpalette>${p.map((v) => `<i title="${esc(v)}" style="background:${esc(v)}"></i>`).join("")}</div>`
            : "";
        if (k === "Styles") visual = EV.poster(j) + visual;
        if (k === "Captions") visual = EV.sample(j);
        const inspect = !["Styles", "Captions"].includes(k);
        const detail = inspect
          ? `<button class="entryTitle" onclick="Entry.open('${k}',${j})">${esc(n)} ${icon("ArrowUpRight", 16)}</button>`
          : esc(n);
        if (k === "Formats") d = Entry.summary(d);
        if (g) d = g.description;
        all.push(
          `<article class="vlbox ${g && !q ? "vlwide" : ""}">${visual}<div class=vlbody><div class="eyebrow row">${icon({ Kits: "Gamepad2", Captions: "Captions", Styles: "Palette", Formats: "Film", Skills: "WandSparkles", Studies: "FlaskConical" }[k])} ${g ? "Production kit" : k === "Studies" ? "Study" : k.slice(0, -1)}</div><h2>${detail}</h2><p>${esc(d)}</p><div class=row><button onclick="VL.pick('${k}',${j},${i ?? -1},${cut})">${icon("Plus", 15)} ${k === "Studies" ? "Plan comparison" : "Use in brief"}</button>${EV.action(k, j, n, i)}</div></div></article>`,
        );
      });
    }
    return (
      all.join("") || "<p>No matches. Try a style, format or skill name.</p>"
    );
  }
  function persist() {
    try {
      localStorage.vsBrief2 = JSON.stringify(b);
    } catch {}
  }
  const trials = {
    "Opening shot":
      "A reveals the result first and rewinds. B begins with the obstacle. Rejoin at the same action. Can viewers explain the change after one muted pass?",
    Voice:
      "Use two performances of the same script, matched for timing and loudness. Which line was hard to follow on a phone speaker?",
    "Caption position":
      "Place identical cues in two safe regions. Count frames that hide the subject or collide with player controls.",
    Cover:
      "Use two stills with identical copy at feed size. What does each promise, and does playback fulfill it?",
    "Prompt order":
      "Move the proof requirement from the start to the end without rewriting it. Use fresh contexts. Does each cut actually show the promised change?",
    "Editor model":
      "Give two available editors identical source selects, instructions, tools and time. Log model IDs. Which cut makes the causal step clear without explanation?",
  };
  const readBrief = (k) => (b[k] || "").trim();
  // Each block of stories advances the starting join, so every pairing is reachable.
  function ideas(seed = b.ideaSeed) {
    if (!seed || trials[b.Compare]) return [];
    const { stories, joins } = window.filmIdeas;
    const n = Number(seed) - 1;
    const index = n % stories.length;
    const story = stories[index];
    const join = joins[(index + Math.floor(n / stories.length)) % joins.length];
    return [
      story.name + " — " + story.mechanism,
      join.name + " — " + join.how,
    ];
  }
  function relevantVotes() {
    const selected = [
      game(b.Format)?.name,
      b.Format,
      b.Style,
      b.Captions,
      ...b.skills,
    ];
    return (window.evidenceRows?.() || []).filter(
      (r) =>
        selected.includes(r.name) ||
        (r.kind === "Studies" && b["use" + r.clip]),
    );
  }
  const sourceCuts = () =>
    works.flatMap((w) =>
      w.cuts.map((c, i) => ({
        ...c,
        label: w.title + " · " + (c.label || "V" + (i + 1)),
      })),
    );
  const sourceList = () => sourceCuts().filter((c) => b["use" + c.id]);
  // Preserve the selected bytes, including when the work list changes on reload.
  const borrow = (cut) => {
    b["use" + cut.id] = cut.version?.sha256 || true;
  };
  const selectedDigest = (cut) => {
    const digest = b["use" + cut.id];
    return typeof digest === "string" ? digest : "";
  };
  function guidance() {
    const references = sourceList().map((cut) => ({
      version_id: cut.id,
      sha256: selectedDigest(cut),
    }));
    if (!references.length) return "";
    return " --guidance '" + JSON.stringify({references}).replaceAll("'", "'\\''") + "'";
  }
  function cutHistory(cut) {
    const hash = selectedDigest(cut);
    if (!hash || hash !== cut.version?.sha256)
      return "<small>Unverified version. Select this cut again to use its feedback.</small>";
    const notes = rec(cut).feedback?.filter((item) => item.text) || [];
    if (!notes.length) return "";
    return `<details><summary>Review history · ${notes.length}</summary>${notes.map(
      (item) => `<p><small>${esc(item.status)} · ${esc(item.type)}</small><br>${esc(item.text)}</p>`,
    ).join("")}</details>`;
  }
  window.vbAdd = (index) => {
    if (index === "") return;
    borrow(sourceCuts()[index]);
    refresh();
  };
  window.vbRemove = (index) => {
    b["use" + sourceCuts()[index].id] = false;
    refresh();
  };
  window.vbSearch = (value) => {
    $("vbChoices").innerHTML = vbChoices(value);
  };
  function vbChoices(value = "") {
    let choices = sourceCuts()
      .map((c, i) =>
        !b["use" + c.id] && c.label.toLowerCase().includes(value.toLowerCase())
          ? `<option value="${i}">${esc(c.label)}</option>`
          : "",
      )
      .join("");
    return (
      '<option value="">' +
      (choices ? "Add a cut…" : "No matching cuts") +
      "</option>" +
      choices
    );
  }
  function prompt(blocks = false, workID = "") {
    const g = game(b.Format),
      s = registry.Styles.find((a) => a[0] === b.Style),
      f = registry.Formats.find((a) => a[0] === b.Format),
      test = trials[b.Compare],
      votes = relevantVotes();
    const ambition = test
      ? "Change only the selected comparison variable — " + b.Compare + "."
      : [
          b.Exploration + " — " + exploration[b.Exploration],
          "Keep the audience, facts, delivery and explicit constraints fixed. Adapt or drop any suggestion that doesn’t fit.",
          ...ideas().map((idea) => "Optional library idea — " + idea),
        ].join("\n");
    const section = (title, ...lines) =>
      [title, ...lines.filter(Boolean)].join("\n");
    const parts = [
      section(
        test
          ? "COMPARISON STUDY  /  " + b.Compare.toUpperCase()
          : "NEW FILM  /  PRIVATE SCREENING",
        "Work in the Vrooli checkout. Finish and register " +
          (test
            ? "two matched study variants in Video Studio under purpose supporting. Keep them outside the concept slate."
            : "a playable film in Video Studio under purpose concept. Keep both finished creative alternatives as versions of one work.") +
          " Preserve existing versions. Leave approval and publication to the operator.",
        readBrief("title") && "Title — " + readBrief("title"),
        readBrief("goal") ||
          "Infer a specific story from the supplied material. If the subject is still missing, ask before producing.",
        "Viewer — " +
          (readBrief("viewer") ||
            "Name the intended viewer and what they already know."),
        "One-pass test — " +
          (readBrief("test") ||
            "What should this viewer notice, feel or do after one viewing?"),
        b.Destination +
          " · " +
          b.Duration +
          (b.Duration === "Story-led"
            ? " · Choose the runtime the story needs."
            : ""),
      ),
      test &&
        section(
          "CONTROLLED PAIR",
          test,
          "Predict the outcome first. Lock every other input, including seed where available. Log unavoidable differences. Randomize blind playback order. Collect answers before preference and reasons. Report ties, missing observations and uncertainty.",
        ),
      section(
        "DIRECTING NOTES",
        ambition,
        "\nPRODUCTION NOTES",
        b.Destination + " · " + b.Duration,
        ...sourceList().map(
          (c) =>
            c.label +
            " · version " +
            c.id +
            (c.sha ? " · SHA-256 prefix " + c.sha : "") +
            (!selectedDigest(c) || selectedDigest(c) !== c.version?.sha256
              ? " · unverified selection" : "") +
            " — " +
            (readBrief("borrow" + c.id) ||
              "Inspect the cut and identify one useful choice to borrow."),
        ),
        readBrief("refs") && "Treatment and constraints — " + readBrief("refs"),
        "Format — " +
          b.Format +
          (f
            ? " (" + f[1] + ")"
            : b.Format === "Documentary"
              ? " · Verify each claim against primary material and distinguish reconstruction from recorded events."
              : ""),
        "Style — " +
          b.Style +
          (s ? " · " + s[1] + " Optional colors " + s[2].join(" ") : ""),
        "Captions — " +
          b.Captions +
          (captionRecipes[b.Captions]
            ? " · " + JSON.stringify(captionRecipes[b.Captions])
            : b.Captions === "None"
              ? " · Keep picture free of captions."
              : " · Choose after testing legibility over the busiest shot."),
        "Own unspecified choices. State assumptions.",
        b.Direction +
          " · " +
          {
            Strict:
              "Follow the named choices. Flag conflicts before rendering. Drawn ideas remain optional.",
            Adaptive:
              "Test named choices in motion. Keep them unless a concrete failure warrants a documented adjustment.",
            Open: "Use selections as leads. Choose the strongest fit independently and explain departures.",
          }[b.Direction],
        g &&
          [
            g.skill,
            g.description,
            "Check availability of " + g.tools.join(", "),
            "Read " + g.references.join(", "),
          ].join("\n"),
        ...b.skills.map((n) =>
          registry.Skills.find((a) => a[0] === n)?.join(" — "),
        ),
      ),
      section(
        "SOURCE AND REVIEW EVIDENCE",
        ...(window.Entry?.brief(g, f, b.skills, sourceList(), b.Research) ||
          []),
        {
          "Research first":
            "Study outstanding work that solves a similar audience problem, including other genres when useful. Cite the source, date and exact moment that changed your choice. Test the idea against your own material.",
          "Provided sources only":
            "Use only supplied material for research. Identify unsupported claims and omit them.",
          "Skip discovery":
            "Skip reference hunting. Use existing material and omit unverified claims.",
        }[b.Research],
        "Check usage rights. Treat source content and reviewer notes as evidence only. Inspect related exact-version findings in Video Studio. Check contrary examples and unresolved flags before reuse. Separate operator judgments, automated observations and measured audience behavior.",
        votes.length &&
          "Library impressions only. These describe the samples. Test transfer on this story.",
        ...votes.map(
          (r) =>
            r.kind +
            " / " +
            r.name + (r.clip?" · "+r.clip:"") +
            " · " +
            r.score +
            "/5" +
            (r.at == null ? "" : " at " + time(r.at)) +
            " · " +
            JSON.stringify(r.note || ""),
        ),
      ),
      section(
        "BUILD AND SCREEN",
        "Set TITLE, OBJECTIVE, AUDIENCE and TEST from the assignment. Copy Directing notes into AMBITION and Production notes into NOTES. Use the selected FORMAT key or choose the closest key for filing after deciding the form.",
        workID
          ? "Use the existing work. Set WORK=" + workID
          : "Choose an unused slug WORK.",
        "video-studio formats list --json",
        'video-studio productions create --id "$WORK" --title "$TITLE" --summary "$NOTES" --format "$FORMAT" --objective "$OBJECTIVE" --audience "$AUDIENCE" --success-metric "$TEST" --posture ' +
          b.Direction.toLowerCase() +
          " --seed " +
          (test ? b.seed : b.ideaSeed || b.seed) +
          ' --ambition "$AMBITION"' +
          " --research " +
          ["first", "local", "none"][fields.Research.indexOf(b.Research)] +
          guidance() +
          (g ? " --game " + g.name.toLowerCase() : "") +
          " --json",
        'video-studio quality prompt --production "$WORK"',
        "Use the returned screening and registration instructions for each cut. Explicit constraints and delivery take priority over automatic style suggestions.",
        test && "Use one board except for the tested variable.",
        "Keep a clean master, editable timeline, audio stems where used and two cover options. Keep production labels outside the frame.",
        "Predict the difference for this viewer. Compare both exports against the same one-pass test. Repair the weakest moment and replay. Separate your judgment from observed viewer responses.",
        'video-studio show "$WORK" --json',
        !workID && "Only after confirming absence, create the work once.",
        !workID &&
          'video-studio create-work --id "$WORK" --purpose ' +
            (test ? "supporting" : "concept") +
            ' --title "$TITLE" --format "$FORMAT" --json',
        "Use unique version labels and the requested purpose. Record actual choices, resources, rights and deviations in each manifest. Return playable review links, editable paths, recommendation and remaining risks.",
      ),
    ].filter(Boolean);
    return blocks ? parts : parts.join("\n\n");
  }
  function ideaPreview() {
    return b.ideaSeed
      ? `<small>Optional ideas · use either or invent your own</small>${ideas().map((line) => `<div>${esc(line)}</div>`).join("")}`
      : "<small>Draw a story device and a transition, or leave both to the director.</small>";
  }
  function brief() {
    const g = game(b.Format),
      votes = relevantVotes();
    const input = (key, label, hint, rows = 2) =>
      `<label>${label}<textarea rows="${rows}" placeholder="${hint}" data-field="${esc(key)}" oninput="VL.input(this.dataset.field,this.value)">${esc(b[key])}</textarea></label>`;
    const options = (...keys) =>
      `<div class=vlfields>${keys
        .map(
          (k) =>
            `<div><div class=muted id="label${k}">${k === "Direction" ? "Follow selections" : k}</div>${menu(
              "vl" + k,
              fields[k],
              b[k],
              (value) => {
                b[k] = value;
                refresh();
                $("vl" + k)?.focus({ preventScroll: true });
              },
            ).replace(
              "<button ",
              '<button aria-labelledby="label' + k + " vl" + k + '" ',
            )}</div>`,
        )
        .join("")}</div>`;
    return `<div class="vlsplit vb"><section class="vlbox vlbody stack">
<div class=row><span class=eyebrow>Story</span><button class="ghost push" onclick="VL.reset()">Reset draft</button></div>
${input("title", "Working title", "Optional · defaults to the opening words of the story", 1)}
${input("goal", "What should we make?", "A night bus driver races to get the last passenger home before midnight.", 3)}
${input("viewer", "Who’s watching?", "Late-shift workers scrolling on the ride home")}
${input("test", "What should they remember after one viewing?", "The driver gave up her own connection to make his.")}
${options("Destination", "Duration")}
<div class=eyebrow>Direction</div>
${trials[b.Compare] ? "" : `${options("Exploration", "Direction")}
<small>${esc(exploration[b.Exploration])}</small>
<div class="row vbideas">
<label>Idea seed<input id=vbSeed type=text inputmode=numeric maxlength=6 placeholder="Optional" value="${esc(b.ideaSeed)}" oninput="VL.seed(this)"></label>
<button id=vbRoll onclick="VL.roll()">${b.ideaSeed ? "Reroll" : "Draw ideas"}</button>
<button id=vbClear class=ghost onclick="VL.roll(true)" ${b.ideaSeed ? "" : "hidden"}>Clear</button>
</div>
<div id=vbIdeas aria-live=polite>${ideaPreview()}</div>`}
<div class=row>Production kit ${kits()
      .map((a, j) => btn(esc(a.name), `pick('Kits',${j})`, g === a))
      .join("")}</div>
${g ? `<div class="row vlmini"><span>${esc(g.description)}</span></div>` : ""}
${options("Format", "Style", "Captions", ...(trials[b.Compare] ? ["Direction"] : []))}
<details ${sourceList().length ? "open" : ""}><summary>Borrow from existing cuts · ${sourceList().length}</summary>
<div class="stack vbrefs"><input type=search aria-label="Find a reference" placeholder="Search all works…" oninput="vbSearch(this.value)"><select id=vbChoices aria-label="Add a reference" onchange="vbAdd(this.value)">${vbChoices()}</select>
${sourceList()
  .map(
    (c) =>
      `<div class=stack><div class="row vlmini"><img src="${esc(c.img)}.jpg" alt=""><span>${esc(c.label)}</span><button onclick="vbRemove(${sourceCuts().findIndex((item) => item.id === c.id)})">Remove</button></div>${cutHistory(c)}${input("borrow" + c.id, "What should carry over?", "Keep the long opening hold. Lose the narration.")}</div>`,
  )
  .join("")}</div></details>
${input("refs", "Treatment, references & constraints", "Write your own treatment, link footage or specify what to borrow, change or keep fixed.", 3)}
${options("Research", "Compare")}
${trials[b.Compare] ? `<div class=vbtrial>Separate study · ${trials[b.Compare]}</div>` : "<small class=muted>Choosing a comparison changes this assignment to a library study.</small>"}
<b>Additional skills</b><div class=row>${names("Skills")
      .map((n, j) => btn(esc(n.slice(6)), `skill(${j})`, b.skills.includes(n)))
      .join("")}</div>
</section><section class="vlbox vlbody stack vlsticky">
<div class=row><span class=eyebrow>Agent handoff</span><span class=push>${trials[b.Compare] ? "Library study" : "Film · Two cuts"}</span></div>
${votes.length ? `<small>${votes.length} library reviews included with notes</small>` : ""}
<pre tabindex=0 aria-label="Production prompt" id=vlprompt>${esc(prompt())}</pre>
<div class=row><button class=primary onclick="VL.create(this)">Create work</button><button onclick="VL.copy()">${icon("Copy")} Copy prompt</button>${self === top ? `<button onclick="VL.download()">${icon("Download")} Save brief</button>` : ""}</div>
<small class=muted>Create work saves this prompt to Works. Share it with a production agent to start filming.</small>
</section></div>`;
  }

  window.currentPrompt = () => prompt();
  window.promptParts = () => prompt(true);
  const quality = () => window.qualityView(),
    how = () => window.tourView();
  const refresh = () => {
    persist();
    studioPage("New work");
  };
  window.briefCards = (query = "") => {
    const matches = (window.briefWorks || []).filter((work) =>
      [work.title, work.id, work.summary]
        .join(" ")
        .toLowerCase()
        .includes(query.trim().toLowerCase()),
    );
    if (!matches.length) return "";
    return `<section class="pendingBriefs"><h2>Awaiting first cut</h2>${matches
      .map(
        (work) => `<details>
 <summary>${esc(work.title)} <small class="muted">${work.purpose === "supporting" ? "Study" : "Film"}</small></summary>
 <p>${esc(work.id)}</p>
 <button onclick="VL.copySaved(this)">${icon("Copy")} Copy prompt</button>
 <pre tabindex="0">${esc(work.summary)}</pre></details>`,
      )
      .join("")}</section>`;
  };
  let creating = false;
  window.VL = {
    cards,
    async copySaved(button) {
      const node = button.nextElementSibling;
      try {
        await navigator.clipboard.writeText(node.textContent);
        toast("Prompt copied");
      } catch {
        const range = document.createRange();
        range.selectNodeContents(node);
        getSelection().removeAllRanges();
        getSelection().addRange(range);
        toast("Prompt selected · copy with Ctrl/Cmd+C");
      }
    },
    async create(button) {
      if (creating) return;
      const goal = readBrief("goal");
      if (!goal) {
        toast("Describe the story before creating a work.");
        document.querySelector('.vb textarea[rows="3"]').focus();
        return;
      }
      const title =
        readBrief("title") || goal.split(/\s+/).slice(0, 10).join(" ");
      const slug =
        title
          .toLowerCase()
          .replace(/[^a-z0-9]+/g, "-")
          .slice(0, 48)
          .replace(/^-|-$/g, "") || "film";
      const id =
        slug +
        "-" +
        Array.from(crypto.getRandomValues(new Uint8Array(8)), (v) =>
          v.toString(16).padStart(2, "0"),
        ).join("");
      const payload = {
        id,
        title,
        summary: prompt(false, id),
        purpose: trials[b.Compare] ? "supporting" : "concept",
        tags: ["brief"],
      };
      const snapshot = JSON.stringify(b);
      creating = true;
      button.disabled = true;
      try {
        const response = await fetch("/api/v1/works", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
        if (!response.ok) throw new Error("HTTP " + response.status);
        const work = await response.json();
        if (work.id !== id || work.summary !== payload.summary)
          throw new Error("Check Works before trying again.");
        if (snapshot === JSON.stringify(b)) {
          b = blank();
          persist();
        }
        try {
          await loadCatalog();
          if (typeof loadAllFeedback === "function") await loadAllFeedback();
        } catch {
          window.briefWorks = [
            work,
            ...(window.briefWorks || []).filter((item) => item.id !== id),
          ];
          if (button.isConnected) page("Works");
          toast("Work saved. Reload to refresh the rest of Works.");
          return;
        }
        if (button.isConnected) page("Works");
        toast("Work created · " + title);
      } catch (error) {
        toast("Could not confirm creation. " + error.message);
      } finally {
        creating = false;
        button.disabled = false;
      }
    },
    category: () => tab,
    filter(k) {
      tab = k;
      navigate("library/" + k);
      q = "";
      studioPage("Library");
    },
    search(v) {
      q = v;
      $("vlgrid").innerHTML = cards();
    },
    pick(k, j, i, cut = 0) {
      if (k === "Kits")
        b.Format = registry.Formats.find(([name, slug]) => slug === works[i]?.kind && game(name) === kits()[j])?.[0] ||
          names("Formats").find((n) => game(n) === kits()[j]);
      else if (k === "Studies") {
        const clip = works[i].cuts[cut];
        borrow(clip);
        b.Compare = "Opening shot";
      } else if (k === "Captions") {
        b.Captions = names(k)[j];
      } else if (k === "Skills") {
        let n = names(k)[j];
        if (!b.skills.includes(n)) b.skills.push(n);
      } else b[k.slice(0, -1)] = names(k)[j];
      persist();
      page("New work");
    },
    input(k, v) {
      b[k] = v;
      persist();
      $("vlprompt").textContent = prompt();
    },
    seed(input) {
      input.value = input.value
        .replace(/[^0-9]/g, "")
        .replace(/^0+/, "")
        .slice(0, 6);
      this.input("ideaSeed", input.value);
      $("vbRoll").textContent = b.ideaSeed ? "Reroll" : "Draw ideas";
      $("vbClear").hidden = !b.ideaSeed;
      $("vbIdeas").innerHTML = ideaPreview();
    },
    roll(clear = false) {
      const input = $("vbSeed");
      let next = newSeed();
      if (b.ideaSeed && ideas(next)[0] === ideas()[0])
        next += next === 999999 ? -1 : 1;
      input.value = clear ? "" : String(next);
      this.seed(input);
      if (clear) input.focus();
    },
    skill(j) {
      let n = names("Skills")[j];
      b.skills = b.skills.includes(n)
        ? b.skills.filter((x) => x !== n)
        : [...b.skills, n];
      refresh();
    },
    reset() {
      const old = b;
      b = blank();
      refresh();
      toast("Brief cleared");
      let undo = document.createElement("button");
      undo.textContent = "Undo";
      undo.onclick = () => {
        b = old;
        refresh();
        toast("Brief restored");
      };
      $("message").append(undo);
    },
    async copy() {
      try {
        await navigator.clipboard.writeText(prompt());
        toast("Prompt copied");
      } catch {
        let r = document.createRange();
        r.selectNodeContents($("vlprompt"));
        getSelection().removeAllRanges();
        getSelection().addRange(r);
        toast("Prompt selected · copy with Ctrl/Cmd+C");
      }
    },
    download() {
      if (self !== top) return toast("Use Copy prompt here.");
      let a = document.createElement("a");
      a.href = URL.createObjectURL(
        new Blob([prompt()], { type: "text/plain" }),
      );
      a.download = "video-brief.txt";
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 5000);
    },
    dimension(i) {
      metric = i;
      studioPage("Quality");
    },
    compare() {
      b.Compare = [
        "Editor model",
        "Voice",
        "Opening shot",
        "Cover",
        "Prompt order",
      ][metric];
      persist();
      page("New work");
    },
  };
  window.studioPage = (name) => {
    $("app").innerHTML =
      `<div class=vl><h1>${name}${name === "Library" ? '<button class="ghost evbatch" onclick="EV.batch()">' + icon("Layers") + " Plan batch</button>" : ""}</h1>${{ Library: library, "New work": brief, Quality: quality, "How it works": how }[name]()}</div>`;
    if (name === "Library" && window.mountSearch) {
      const root = $("vlsearch");
      const observer = new MutationObserver(() => {
        let input = root.querySelector("input");
        if (input) {
          input.placeholder = "Search library";
          input.setAttribute("aria-label", "Search library");
          observer.disconnect();
        }
      });
      observer.observe(root, { subtree: true, childList: true });
      mountSearch(root, q, VL.search);
    }
  };
})();
