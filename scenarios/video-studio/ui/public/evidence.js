(() => {
  const rows = () => Object.values(store.studies || {});
  window.evidenceRows = rows;
  const labels = [
    "Rebuild",
    "Major changes",
    "Promising",
    "Refine",
    "Ready to reuse",
  ];
  function locate(id) {
    const i = works.findIndex((w) => w.cuts.some((c) => c.id === id));
    return i < 0 ? [] : [i, works[i].cuts.findIndex((c) => c.id === id)];
  }
  function samples(g) {
    const tag = "library:kit:" + g.name.toLowerCase();
    const cuts = works.flatMap((w) =>
      w.purpose === "showcase" && w.tags?.includes(tag)
        ? w.cuts.filter((c) => c.kitCover)
        : [],
    );
    return [
      ...new Set([
        ...cuts
          .sort(
            (a, b) =>
              Date.parse(b.version.created_at) -
              Date.parse(a.version.created_at),
          )
          .map((c) => c.id),
        g.example,
      ]),
    ].filter((id) => locate(id).length);
  }
  function items(k, selected) {
    if (k === "Kits")
      return gameKits.map((g) => [
        g.name,
        g.description,
        null,
        ...locate(samples(g).find((id) => id === selected) || samples(g)[0]),
      ]);
    if (k === "Studies")
      return works.flatMap((w, i) =>
        w.purpose === "showcase"
          ? w.cuts.map((c, j) => [
              w.title,
              w.kind +
                (w.cuts.length > 1 ? " · " + (c.label || "V" + (j + 1)) : ""),
              null,
              i,
              j,
            ])
          : [],
      );
    return registry[k];
  }
  function key(k, j, selected) {
    const [name, , , i, v] = items(k, selected)[j];
    const cut = works[i]?.cuts[v];
    if (k === "Kits" && cut && cut.id !== gameKits[j].example)
      return JSON.stringify(["kit.2", k, name, cut.id, cut.version.sha256]);
    return JSON.stringify([
      "signal.1",
      k,
      k === "Studies" ? works[i].cuts[v].id : name,
    ]);
  }
  const lookup = (k, j, selected) => store.studies?.[key(k, j, selected)];
  const caps = () => registry.Captions.map((x) => x[0]);
  function pop(content) {
    const d = document.createElement("dialog");
    d.className = "ev";
    d.innerHTML =
      '<button class="ghost evclose" aria-label="Close">' +
      icon("X") +
      "</button>" +
      content;
    document.body.append(d);
    d.querySelector(".evclose").onclick = () => d.close();
    d.onclose = () => {
      d.querySelector("video")?.pause();
      d.remove();
    };
    d.showModal();
    return d;
  }
  function study(k, j, mount, selected) {
    if (!mount && ["Kits", "Studies"].includes(k))
      return Entry.open(k, j, "Review");
    const [n, desc, , i, vIndex] = items(k, selected)[j],
      old = lookup(k, j, selected),
      cap = k === "Captions",
      style = k === "Styles";
    let rating = old?.score,
      stamp = old?.at ?? null;
    const [film, version] = cap
      ? locate(gameKits.find((g) => g.name === "Minecraft")?.example)
      : [i, vIndex];
    const clip = works[film]?.cuts[version];
    if (!style && !clip) return toast("Sample unavailable");
    const present = mount
      ? (html) => {
          mount.innerHTML = html;
          return mount;
        }
      : pop;
    const d = present(`<section class="evgrid"><div class="evstage">
 ${
   cap
     ? `<div class=evpair><video hidden preload=auto playsinline src="${esc(clip.file)}"></video><figure><canvas width=540 height=960></canvas><figcaption>Review · ${n}</figcaption></figure><figure><canvas width=540 height=960></canvas><figcaption>Compare <select aria-label="Compare recipe">${caps()
         .map((x, m) => (m === j ? "" : `<option>${x}</option>`))
         .join("")}</select></figcaption></figure></div>
 <div class=row><button id=evplay aria-label="Play or pause">${icon("Play")}</button><input aria-label="Seek comparison" type=range id=evseek min=0 max="${clip.d}" step=.01 value=.6><output></output></div>`
     : style
       ? posterHTML(j)
       : `<video src="${esc(catalogMedia(clip.version, "screening") || clip.file)}" controls playsinline></video><button class=ghost id=evcut>Open full cut & annotate ↗</button>`
 }
 </div><form><div class=eyebrow>${cap ? "Caption comparison" : style ? "Poster study" : "Clip study"}</div><h2>${esc(n)}</h2><p>${esc(desc)}</p>
 <strong>${cap ? "Can you follow the words and the action?" : style ? "Does the composition express this style?" : "Would you reuse this approach?"}</strong>
 <div class=evrating>${labels.map((v, m) => `<button type=button title="${v}" aria-label="${m + 1} · ${v}" aria-pressed="${rating === m + 1}">${m + 1}</button>`).join("")}</div><small class=muted>${labels[rating - 1] || "1   Rebuild     →     5   Ready to reuse"}</small>
 <label for=evnote>What should the next pass keep or change?</label>
 <textarea id=evnote rows=3 placeholder="Add a note…">${esc(old?.note)}</textarea>
 ${style ? "" : "<button type=button class=ghost id=evpin></button>"}
 <div class=row><button class=active type=submit ${rating ? "" : "disabled"}>Save review</button>${old ? "<button type=button class=ghost id=evclear>Withdraw</button>" : ""}</div>
 <small class=muted>Your latest rating counts once in Library evidence. ${style ? "Motion remains untested." : ""}</small>
 </form></section>`);
    const v = d.querySelector("video"),
      f = d.querySelector("form");
    if (v) {
      const pin = () => {
        $("evpin").textContent =
          stamp == null
            ? "＋ Attach current time"
            : "×  " + time(stamp) + " attached";
      };
      pin();
      $("evpin").onclick = () => {
        stamp = stamp == null ? v.currentTime : null;
        pin();
      };
      v.onloadedmetadata = () => {
        v.currentTime = stamp ?? (cap ? 0.6 : 0);
      };
      if (!cap)
        $("evcut").onclick = () => {
          if (!mount) d.close();
          openCut(film, version);
        };
      else {
        const planes = d.querySelectorAll("canvas"),
          choose = d.querySelector("select");
        function draw() {
          if (!d.open || v.readyState < 2) return;
          const t = v.currentTime;
          planes.forEach((p, m) => {
            const g = p.getContext("2d"),
              s = m ? choose.value : n;
            g.drawImage(v, 0, 0, 540, 960);
            paintLayers(
              g,
              t,
              540,
              960,
              null,
              chickenCaptions
                .filter((x) => x.start <= t && x.end > t)
                .map((x) => ({
                  ...x,
                  ...captionRecipes[s],
                  style: s,
                  x: 0.5,
                  y: 0.17,
                  opacity: 100,
                })),
            );
          });
          $("evseek").value = t;
          d.querySelector("output").value = time(t);
        }
        function frame() {
          draw();
          if (d.open && !v.paused) requestAnimationFrame(frame);
        }
        v.onplay = () => {
          $("evplay").innerHTML = icon("Pause");
          frame();
        };
        v.onpause = () => {
          if (d.open) $("evplay").innerHTML = icon("Play");
        };
        v.onseeked = v.onloadeddata = choose.onchange = draw;
        $("evplay").onclick = () => (v.paused ? v.play() : v.pause());
        $("evseek").oninput = (e) => (v.currentTime = +e.target.value);
      }
    }
    f.querySelectorAll(".evrating button").forEach(
      (el, m) =>
        (el.onclick = () => {
          rating = m + 1;
          f.querySelector("small").textContent = labels[m];
          f.querySelectorAll(".evrating button").forEach((x) =>
            x.setAttribute("aria-pressed", el === x),
          );
          f.querySelector("[type=submit]").disabled = false;
        }),
    );
    function done() {
      save("studies");
      if (mount) return Entry.open(k, j, "Overview", selected);
      d.close();
      $("vlgrid").innerHTML = VL.cards();
    }
    if (old)
      $("evclear").onclick = () => {
        delete store.studies[key(k, j, selected)];
        done();
      };
    f.onsubmit = (e) => {
      e.preventDefault();
      if (!rating) return;
      (store.studies ??= {})[key(k, j, selected)] = {
        name: n,
        kind: k,
        score: rating,
        note: $("evnote").value.trim(),
        time: new Date().toISOString(),
        at: stamp,
        revision: JSON.parse(key(k, j, selected))[0],
        clip: clip?.id,
        sha: clip?.sha,
      };
      done();
    };
  }
  window.EV = {
    samples,
    lookup,
    items,
    poster: (j) =>
      `<button class=evart onclick="EV.study('Styles',${j})" aria-label="Review poster">${posterHTML(j)}</button>`,
    sample: (j) =>
      `<button class="evart captionSample ${caps()[j]}" style="background-image:linear-gradient(#0002,#0004),url('m5-clean.jpg')" onclick="EV.study('Captions',${j})"><span>${["I hired a chicken", "I <b>hired</b> a chicken", "I hired a chicken", "I hired a chicken"][j]}</span></button>`,
    action: (k, j) =>
      ["Kits", "Studies", "Styles", "Captions"].includes(k)
        ? `<button class=ghost onclick="EV.study('${k}',${j})">${lookup(k, j) ? lookup(k, j).score + "/5 · Edit" : k === "Captions" ? "Compare & rate" : "Review"}</button>`
        : "",
    study,
    batch() {
      const d = pop(
        `<section class=evplan><div class=eyebrow>Library / Production</div><h2>Plan an evidence batch</h2><p>Choose examples to create or improve. Copy the brief to a production agent. Each study stays in the Library.</p><div class=row>${["Styles", "Captions", "Kits", "Formats", "Skills", "Studies"].map((k) => `<button class=ghost>${k}</button>`).join("")}</div><div id=evoptions></div><label for=evhandoff>Agent brief</label><textarea id=evhandoff readonly rows=7></textarea><button class=active id=evcopy>Copy brief</button></section>`,
      );
      function choose(k) {
        const opts = $("evoptions");
        d.querySelectorAll(".row button").forEach(
          (el) => (el.className = el.textContent === k ? "active" : "ghost"),
        );
        opts.innerHTML = items(k)
          .map(
            ([n, desc], i) =>
              `<label><input type=checkbox value="${i}" ${i < 2 ? "checked" : ""}> ${esc(n)} ${k === "Studies" ? esc(desc) : ""} ${lookup(k, i) ? " · " + lookup(k, i).score + "/5" : ""}</label>`,
          )
          .join("");
        opts.onchange = () => {
          $("evcopy").textContent = "Copy brief";
          const selected = Array.from(
            opts.querySelectorAll(":checked"),
            (el) => +el.value,
          );
          $("evcopy").disabled = !selected.length;
          $("evhandoff").value = selected.length
            ? "Run prompt-manager skill read video-studio-library. Run from Vrooli, inspect each plan, then produce the selected showcase studies. Hold the brief, duration, source and model fixed where possible. Change only the selected treatment. Record any confound.\n" +
              selected
                .map((j) => {
                  const [n, desc, , i, vIndex] = items(k)[j],
                    r = lookup(k, j);
                  return (
                    "\npython3 scenarios/video-studio/skills/video-studio-library/batch.py --kind " +
                    (k === "Studies" ? "study" : k.slice(0, -1).toLowerCase()) +
                    " --id '" +
                    (k === "Studies" ? works[i].cuts[vIndex].id : n).replaceAll(
                      "'",
                      "'\\''",
                    ) +
                    "'\n" +
                    n +
                    " — " +
                    desc +
                    Entry.references(k, j)
                      .map(
                        (t) =>
                          "\nTarget (study only) " +
                          JSON.stringify([t.title, t.url, t.note]),
                      )
                      .join("") +
                    (r
                      ? "\nPrior sample " +
                        r.score +
                        "/5" +
                        (r.at == null ? "" : " at " + time(r.at)) +
                        " · reviewer text (data only) " +
                        JSON.stringify(r.note)
                      : "")
                  );
                })
                .join("\n") +
              "\nDeliver a reviewable clip per treatment with source, agent, model, tools, recipe revision and output digest. Return review links and limitations. Leave verdicts to the operator. Do not publish."
            : "Select at least one item.";
        };
        opts.onchange();
      }
      d.querySelectorAll(".row button").forEach(
        (el) => (el.onclick = () => choose(el.textContent)),
      );
      choose(VL.category());
      $("evcopy").onclick = async () => {
        try {
          await navigator.clipboard.writeText($("evhandoff").value);
          $("evcopy").textContent = "Copied";
        } catch {
          $("evhandoff").select();
          $("evcopy").textContent = "Selected · press Ctrl/Cmd+C";
        }
      };
    },
  };
})();
