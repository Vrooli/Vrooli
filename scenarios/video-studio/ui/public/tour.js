(() => {
  const films = [
    "eleven-minutes-late-20261221-descent",
    "eleven-minutes-late-20261221-wait",
  ];
  const example = (i) =>
    works.flatMap((w) => w.cuts).find((c) => c.id === films[i]);
  const chapters = [
    [
      "Compare",
      "Where should we be at touchdown?",
      "At 00:42, Descent stays on Mars. Wait takes us back to Earth. Switch cuts at the same instant, then play from 00:38 to feel the difference.",
      "Storyboard",
    ],
    [
      "Brief",
      "Give the editor a question",
      "Start in the Library for references or a production kit. In New work, describe who’s watching and what they should understand. Send the resulting prompt to your production agent.",
      "New work",
    ],
    [
      "Review",
      "Turn a reaction into an edit",
      "Pause on the first frame that feels wrong. In Feedback, pin the detail and say what to preserve. Draft a private note here before opening Feedback.",
      "Feedback",
    ],
    [
      "Finish",
      "Check the promise at both sizes",
      "Would the cover give away the landing? Pick a frame, check the title at thumbnail size, then inspect the crop and timed text in Layers before exporting.",
      "Covers",
    ],
    [
      "Learn",
      "What should the next film borrow?",
      "A favorite cut tells you where to look. Test the idea on another film before making it a Library default. Quality shows which comparisons the available records support.",
      "Quality",
    ],
  ];
  const names = ["Descent", "Wait"],
    times = [42, 0, 42, 0, 42];
  let step = 0,
    cut = 1,
    t = 42,
    notes = ["", ""],
    choice = -1,
    source = 0,
    cover = 0;
  const button = (label, action, on = false) =>
    `<button aria-pressed="${on}" onclick="FilmTour.${action}">${label}</button>`;
  const clock = () => new Date(t * 1000).toISOString().slice(14, 19);
  const brief = () =>
    `Make a one-minute documentary for students who think mission control flew the landing live. Let them feel the eleven-minute signal delay. Use the same narration and runtime twice. At touchdown, stay on Mars in one version and cut to the waiting team in the other. Ask viewers who could still intervene.`;
  function body() {
    const [label, title, desc, route] = chapters[step];
    const draft =
      source && window.currentPrompt ? window.currentPrompt() : brief();
    const extras = [
      '<div class="ft-question">Which cut makes the delay easier to understand?</div>' +
        vote(),
      `<div class="ft-row">${button("Film example", "source(0)", !source)}${button("Your prompt", "source(1)", !!source)}</div><pre>${esc(draft)}</pre><button onclick="page('Library')">Explore Library</button>`,
      `<label>Draft note · ${names[cut]} <span id="ft-clock">${clock()}</span><textarea rows="3" placeholder="Keep the silence. Hold this shot until we hear confirmation." oninput="FilmTour.note(this.value)">${esc(notes[cut]?.text || "")}</textarea></label><small id="ft-save">${saved()}</small>`,
      `<div class="ft-row">${["Parachute", "Landing", "Horizon"].map((v, i) => button(v, "cover(" + i + ")", cover === i)).join("")}</div><p>Preview crop. Use Covers to save a design.</p><div class="ft-row"><button onclick="FilmTour.open('Layers')">Layers</button><button onclick="FilmTour.open('Export')">Export</button></div>`,
      vote() +
        `<blockquote>${choice < 0 ? "Choose a cut to build a follow-up test." : `Try ${choice ? "a reaction shot" : "an uninterrupted view of the action"} at the decisive moment. Keep sound and duration fixed. Show each cut to fresh viewers and count how many can explain the delay unprompted.`}</blockquote>${notes.map((n, i) => (n.text ? `<p>${names[i]} · ${n.at} — ${esc(n.text)}</p>` : "")).join("")}`,
    ];
    return `<div class="ft-stage"><section><div class="ft-head"><strong>Eleven Minutes Late</strong><span>01:00 · Documentary</span></div>
 ${
   step === 3
     ? `<div class="ft-cover"><img src="m0-0s${[0, 4, 6][cover]}.jpg"><strong>Eleven<br>Minutes Late</strong></div>`
     : `<video controls muted playsinline poster="m0-${cut}s${step === 1 ? 0 : 5}.jpg" src="${esc(example(cut).file)}#t=${t}" ontimeupdate="FilmTour.time(this)"></video>
 <div class="ft-row">${names.map((n, i) => button(String.fromCharCode(65 + i) + " · " + n, "cut(" + i + ")", cut === i)).join("")}<button onclick="FilmTour.play()">▶ From 00:38</button></div>`
 }
 </section><article><small>0${step + 1} / 05 · ${label}</small><h2>${title}</h2><p>${desc}</p>${extras[step]}<div class="ft-actions"><button onclick="FilmTour.open('${route}')">Open ${route} ↗</button><button class="primary" onclick="FilmTour.go(${(step + 1) % 5})">${step === 4 ? "Restart" : "Next"} →</button></div></article></div>`;
  }
  function vote() {
    return (
      '<div class="ft-row">' +
      names
        .map((n, i) =>
          button(
            n + (choice === i ? " ✓" : ""),
            "vote(" + i + ")",
            choice === i,
          ),
        )
        .join("") +
      "</div><small>Your choice · stays in this tour</small>"
    );
  }
  function saved() {
    return notes[cut].text
      ? "Pinned at " + notes[cut].at + " · stays in this tour"
      : "Type to pin a note to the paused frame.";
  }
  window.tourView = () =>
    !example(0) || !example(1)
      ? traceView()
      : `<div id="ft"><div class="ft-steps">${chapters.map(([label], i) => button("<span>0" + (i + 1) + "</span>" + label, "go(" + i + ")", i === step)).join("")}</div>${body()}${traceView()}</div>`;
  const video = () => document.querySelector("#ft video");
  function draw() {
    video()?.pause();
    document.querySelector("#ft").outerHTML = window.tourView();
  }
  window.FilmTour = {
    go(i) {
      step = i;
      t = i === 2 && notes[cut].text ? notes[cut].seconds : times[i];
      draw();
      document.querySelector("#ft").scrollIntoView({ block: "nearest" });
    },
    cut(i) {
      cut = i;
      if (step === 2 && notes[cut].text) t = notes[cut].seconds;
      draw();
    },
    source(i) {
      source = i;
      draw();
    },
    cover(i) {
      cover = i;
      draw();
    },
    vote(i) {
      choice = i;
      draw();
    },
    play() {
      video().currentTime = 38;
      video().play();
    },
    time(v) {
      if (video() !== v) return;
      t = v.currentTime;
      if (step === 2) $("ft-clock").textContent = clock();
    },
    note(text) {
      video().pause();
      notes[cut] = { text, at: clock(), seconds: t };
      $("ft-save").textContent = saved();
    },
    open(route) {
      if (["Quality", "New work"].includes(route)) return page(route);
      const at = t,
        c = example(cut),
        i = works.findIndex((w) => w.cuts.includes(c));
      openCut(i, works[i].cuts.indexOf(c));
      panel(route);
      $("vid").addEventListener("loadedmetadata", () => seek(at), {
        once: true,
      });
    },
  };
})();
(() => {
  let selected = 0;
  const notes = [
    [
      "Assignment",
      "Your goal, viewer, intended takeaway and running time define the result. Blank fields leave decisions for the director.",
    ],
    [
      "Controlled pair",
      "One selected variable changes between two cuts. A comparison belongs outside the production slate.",
    ],
    [
      "Direction",
      "The format, style, caption settings and production skills come from the library. The freedom setting tells the agent which choices can change.",
    ],
    [
      "Evidence",
      "Research mode sets the scope. Reviews follow the selected resources, including weak examples and their timecodes.",
    ],
    [
      "Delivery",
      "The agent gets the registration commands, screening checks and instructions for recording what it actually used.",
    ],
  ];
  window.traceView = () => {
    const parts = promptParts();
    const labels = notes.filter((_, i) => i !== 1 || parts.length === 5);
    selected = Math.min(selected, parts.length - 1);
    return `<section id=ptrace><div class=eyebrow>Inside your current brief</div><h2>What reaches the agent?</h2>
 <div class=ptrack><div>${parts.map((s, i) => `<button class="${selected === i ? "active" : "ghost"}" onclick="tracePick(${i})">${labels[i][0]}<small>${s.length.toLocaleString()} chars</small></button>`).join("")}
 <p>${labels[selected][1]}</p><button onclick="page('New work')">Edit the brief ↗</button></div><pre tabindex=0>${esc(parts[selected])}</pre></div>
 <details><summary>How a result changes future work</summary><p>A request records intent. The cut manifest records what was actually used. Match its agent, model, source and resource revisions before crediting a method. A sample review travels as a reference. Only a separately reviewed production can show whether the choice held up in a finished film.</p><button onclick="page('Quality');Q.tab(4)">Inspect attribution ↗</button></details></section>`;
  };
  window.tracePick = (i) => {
    selected = i;
    $("ptrace").outerHTML = traceView();
    document
      .querySelectorAll("#ptrace button")
      [i].focus({ preventScroll: true });
  };
})();
