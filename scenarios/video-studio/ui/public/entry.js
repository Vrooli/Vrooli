window.Entry = (() => {
  const types = ["Kits", "Formats", "Skills", "Studies"];
  let data = { targets: [], formats: {}, skills: {} };
  async function load() {
    try {
      const res = await fetch("/api/v1/library");
      if (!res.ok) throw Error();
      data = await res.json();
    } catch {
      data.unavailable = true;
    }
  }
  function summary(slug) {
    return (
      data.formats[slug]
        ?.replace(/^---[\s\S]*?\n---/, "")
        .split("\n")
        .map((x) => x.trim())
        .find((x) => x.length > 28 && !x.startsWith("#"))
        ?.slice(0, 160) || slug.replaceAll("-", " ")
    );
  }
  const id = (k, row) =>
    k === "Studies" ? works[row[3]].cuts[row[4]].id : row[0];
  const key = (k, row) => k + "/" + id(k, row);
  const path = (k, row) =>
    "library/" + k + "/" + encodeURIComponent(id(k, row));
  function restore(k, encoded, tab) {
    const selected = decodeURIComponent(location.hash.split("/")[4] || "");
    if (!types.includes(k) && !["Styles", "Captions"].includes(k)) return;
    VL.filter(k);
    if (!encoded || !types.includes(k)) return;
    const j = EV.items(k).findIndex(
      (r) => id(k, r) === decodeURIComponent(encoded),
    );
    if (j < 0) return toast("Library item unavailable");
    open(k, j, tab, selected);
  }
  function targets(keys) {
    const entries = [
      ...data.targets.filter((t) => t.items.some((x) => keys.includes(x))),
      ...keys.flatMap((x) => store["refs:" + x] || []),
    ];
    return [
      ...new Map(
        entries
          .filter((t) => /^https?:\/\//i.test(t.url))
          .map((t) => [t.url, t]),
      ).values(),
    ];
  }
  function brief(g, f, skills, cuts, mode) {
    const keys = [
      ...(g ? ["Kits/" + g.name] : []),
      ...(f ? ["Formats/" + f[0]] : []),
      ...skills.map((s) => "Skills/" + s),
      ...cuts.map((c) => "Studies/" + c.id),
    ];
    return [
      f &&
        "Read the format guide with prompt-manager skill read video-format-" +
          f[1],
      g &&
        "Run prompt-manager skill read " +
          g.skill +
          ". Check game footage in the native client. Keep any substitute labeled as previsualization.",
      g && "Earlier baseline · " + g.context,
      mode === "Research first" &&
        targets(keys)
          .map(
            (t) => "Study only · " + JSON.stringify([t.title, t.url, t.note]),
          )
          .join("\n"),
    ].filter(Boolean);
  }
  function related(k, row, g) {
    const slug =
      k === "Formats" ? row[1] : k === "Studies" ? works[row[3]].kind : null;
    const kits = gameKits.filter(
      (a) =>
        a === g ||
        a.formats.includes(slug) ||
        (k === "Skills" && [a.skill, ...a.skills].includes(row[0])),
    );
    const slugs = slug ? [slug] : kits.flatMap((a) => a.formats);
    const links = [];
    function add(type, keep) {
      EV.items(type).forEach((r, i) => {
        if (!keep(r) || key(type, r) === key(k, row)) return;
        links.push(
          `<a href="#${esc(path(type, r))}"><small>${type}</small>${esc(r[0])}${type === "Studies" ? " · " + esc(r[1]) : ""} ${icon("ArrowUpRight", 14)}</a>`,
        );
      });
    }
    add("Kits", (r) => kits.some((a) => a.name === r[0]));
    add("Formats", (r) => slugs.includes(r[1]));
    add("Skills", (r) => kits.some((a) => a.skills.includes(r[0])));
    if (k !== "Skills") add("Studies", (r) => slugs.includes(works[r[3]].kind));
    return links.length
      ? `<section class="entryLinks"><h2>Related in Library</h2>${links.join("")}</section>`
      : "";
  }
  function guide(text) {
    if (!text) return "<p>No guide attached.</p>";
    return text
      .replace(/^---[\s\S]*?\n---/, "")
      .trim()
      .split(/\n\s*\n/)
      .map((line) => {
        const html = esc(line)
          .replace(/\*\*([^*]+)\*\*/g, "<b>$1</b>")
          .replace(/\x60([^\x60]+)\x60/g, "<code>$1</code>");
        if (line.startsWith("|") && line.includes("|---")) {
          return (
            "<dl>" +
            html
              .split("\n")
              .slice(2)
              .map((row) => {
                const cells = row.split("|").slice(1, -1);
                return (
                  "<dt>" +
                  cells.shift() +
                  "</dt><dd>" +
                  cells.join("|") +
                  "</dd>"
                );
              })
              .join("") +
            "</dl>"
          );
        }
        if (line.startsWith("- "))
          return (
            "<ul>" +
            html
              .slice(2)
              .split("\n- ")
              .map((x) => "<li>" + x + "</li>")
              .join("") +
            "</ul>"
          );
        return /^#+ /.test(line)
          ? "<h3>" + html.replace(/^#+ /, "") + "</h3>"
          : "<p>" + html + "</p>";
      })
      .join("");
  }
  function sampleTitle(work, clip) {
    if (work.cuts.length === 1 || clip.label === work.title) return work.title;
    return clip.label.startsWith(work.title + " · ")
      ? clip.label
      : work.title + " · " + clip.label;
  }

  function open(k, j, tab = "Overview", selected) {
    const row = EV.items(k, selected)[j],
      [name, desc, , i, v] = row,
      work = works[i],
      clip = work?.cuts[v],
      g = k === "Kits" ? gameKits[j] : null;
    const vote = EV.lookup(k, j, selected),
      item = key(k, row),
      refs = targets([item]),
      local = "refs:" + item;
    const manual = g
      ? data.skills[g.skill]
      : k === "Skills"
        ? data.skills[name]
        : k === "Formats"
          ? data.formats[desc]
          : null;
    const tabs = [
      "Overview",
      ...(clip ? ["Review"] : []),
      "References",
      ...(g ? ["Skill"] : []),
    ];
    if (!tabs.includes(tab)) tab = "Overview";
    const ids = g ? EV.samples(g) : [];
    if (selected && !ids.includes(selected))
      return toast("This sample is unavailable.");
    selected = g ? clip?.id : undefined;
    const arg = selected ? JSON.stringify(selected) : "undefined";
    const picker =
      ids.length > 1
        ? `<div class="row clips">${ids
            .map((id, index) => {
              const [, , , a, b] = EV.items(k, id)[j],
                w = works[a],
                rating = EV.lookup(k, j, id);
              return `<a class="${id === selected ? "current" : ""}" href="#${esc(path(k, row))}/${tab}/${esc(encodeURIComponent(id))}">${esc(sampleTitle(w, w.cuts[b]))}<small>${index === 0 ? "Latest" : "Earlier"} · ${rating ? rating.score + "/5" : "Unrated"}</small></a>`;
            })
            .join("")}</div>`
        : "";
    navigate(
      path(k, row) +
        "/" +
        tab +
        (selected ? "/" + encodeURIComponent(selected) : ""),
    );
    const use = `VL.pick('${k}',${j},${i ?? -1},${v ?? 0})`;
    const review = `Entry.open('${k}',${j},'Review',${esc(arg)})`;
    const meta = clip
      ? `<div class="entryMeta">${esc(sampleTitle(work, clip))} · ${time(clip.d)} · ${clip.size.join(" × ")}</div>`
      : "";
    const player = clip
      ? `<div class="entryFilm"><video controls playsinline preload="metadata" src="${esc(catalogMedia(clip.version, "screening") || clip.file)}" ></video>${meta}</div>`
      : "";
    const feedback = vote
      ? `<blockquote><strong>${vote.score}/5 · ${["Rebuild", "Major changes", "Promising", "Refine", "Ready to reuse"][vote.score - 1]}</strong><p>${esc(vote.note)}</p><small>Library review · ${esc(vote.sha)}${vote.at != null ? " · " + time(vote.at) : ""}</small></blockquote>`
      : "";
    const overview = clip
      ? `${player}<div><h2>${g ? "Production kit" : "Study notes"}</h2><p>${esc(g?.description || work.summary || desc)}</p>${g ? `<p>${esc(clip.id === g.example ? g.context : work.summary)}</p>` : ""}${feedback}<div class=row><button class=active onclick="${review}">${vote ? "Edit review" : "Review sample"}</button><button class=ghost onclick="openCut(${i},${v})">Open editor ↗</button></div>${g ? `<h3>Tools</h3>${g.tools.map((t) => `<code>${esc(t)}</code> `).join("")}` : ""}<details><summary>Source details</summary><p>${esc(clip.id)}<br>${esc(clip.version.sha256)}<br>${esc(clip.version.created_at)}</p>${g ? g.references.map((t) => `<code>${esc(t)}</code><br>`).join("") : ""}</details></div>`
      : `<article>${guide(manual)}</article>`;
    const references = `<article><h2>Target videos</h2>${refs.map((t) => `<section><a href="${esc(t.url)}" target="_blank" rel="noopener noreferrer">${esc(t.title)} ↗</a><p>${esc(t.note)}</p>${store[local]?.includes(t) ? `<button class=ghost data-remove="${store[local].indexOf(t)}">Remove</button>` : ""}</section>`).join("") || "<p>No targets attached yet.</p>"}</article><form id="addTarget"><h2>Add a reference</h2><p>Research-first briefs include these links and notes.</p><label>Title<input required name=title maxlength=150></label><label>Video URL<input type=url required name=url placeholder="https://" maxlength=2000></label><label>What should we study?<textarea required name=note rows=3 maxlength=1200></textarea></label><button class=active>Add reference</button></form>`;
    $("app").innerHTML =
      `<div class="vl entry"><div class=row><button class=ghost onclick="VL.filter('${k}')">${icon("ArrowLeft")} ${k}</button><button class="push primary" onclick="${use}">${icon("Plus")}${k === "Studies" ? "Plan comparison" : "Use in brief"}</button></div><h1>${esc(name)}</h1><div class="row vlbar">${tabs.map((t) => `<button class="${t === tab ? "active" : "ghost"}" onclick="Entry.open('${k}',${j},'${t}',${esc(arg)})">${t}${t === "References" ? " · " + refs.length : ""}</button>`).join("")}</div>${["Overview", "Review"].includes(tab) ? picker : ""}${data.unavailable ? "<p>Research guides unavailable. Reload to retry.</p>" : ""}<div id=entryContent class="${tab === "Review" ? "ev" : "entryLayout"}">${tab === "Review" ? "" : tab === "References" ? references : tab === "Skill" ? `<article>${guide(manual)}</article>` : overview}${tab === "Skill" || (tab === "Overview" && !clip) ? related(k, row, g) : ""}</div>${tab === "Overview" && clip ? related(k, row, g) : ""}</div>`;
    if (tab === "Review") EV.study(k, j, $("entryContent"), selected);
    if (tab === "References") {
      function update(next) {
        store[local] = next;
        save(local);
        open(k, j, tab, selected);
      }
      $("addTarget").onsubmit = (e) => {
        e.preventDefault();
        const t = Object.fromEntries(new FormData(e.target));
        if (!/^https?:\/\//i.test(t.url) || !t.title.trim() || !t.note.trim())
          return toast("Enter a title, full HTTP or HTTPS link and notes");
        if (refs.some((r) => r.url === t.url)) return toast("Already attached");
        update([...(store[local] || []), t]);
      };
      document
        .querySelectorAll("[data-remove]")
        .forEach(
          (el) =>
            (el.onclick = () =>
              update(
                store[local].filter((_, i) => i !== Number(el.dataset.remove)),
              )),
        );
    }
    const picked = document.querySelector(".entry .clips .current");
    if (picked)
      picked.parentNode.scrollLeft =
        picked.offsetLeft - picked.parentNode.offsetLeft;
    const preview = document.querySelector(".entryFilm video");
    if (preview)
      preview.onloadedmetadata = () => {
        if (!preview.currentTime && preview.paused)
          preview.currentTime = Math.min(0.6, preview.duration / 3);
      };
    scrollTo(0, 0);
  }
  return {
    load,
    restore,
    open,
    summary,
    brief,
    references: (k, j) => targets([key(k, EV.items(k)[j])]),
  };
})();
