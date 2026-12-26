/* global $, active, briefEngine, btn, cur, design, drafts:writable, draw, esc, get, inputs, opt, pairs, popup, request:writable, resolve, tag, trails, go */
/* exported changeIdentity, confirmSave, explainMotion, focusGuide, identityControl, mapArt, motionBar, mountMotion, profileHTML, setMotion, toggleMap, togglePlayback */
// All animation is progressive enhancement over a complete still frame.
const prefersStill = matchMedia("(prefers-reduced-motion: reduce)");
let playback = null;
const motionDefinition = inputs.groups
  .flatMap((g) => g.fields)
  .find((f) => f.id === "motionPolicy");
function plan(d, honorSystem = true) {
  const { motionPolicy, deliveryMedium } = briefEngine.resolve(request).values;
  const automatic =
    deliveryMedium === "publication"
      ? "still"
      : deliveryMedium === "tool"
        ? "quiet"
        : design.movement.auto[d.choices.flow.id];
  const selected = motionPolicy === "auto" ? automatic : motionPolicy;
  const mode = honorSystem && prefersStill.matches ? "still" : selected;
  const policy = design.movement[mode],
    byId = (k) => d.choices[k].id,
    value = (k) => get(d, k)[2];
  const duration = Math.min(
    policy.limit,
    parseInt(value("speed")) * (mode === "immersive" ? 1.75 : 1),
  );
  const transition =
    duration === 0 || byId("motion") === "none"
      ? "none"
      : policy.travel
        ? byId("motion")
        : "fade";
  return {
    requested: motionPolicy,
    mode,
    transition,
    duration: transition === "none" ? 0 : duration,
    delay: policy.travel ? value("rhythm") : 0,
    easing: value("curve"),
    save: policy.feedback ? byId("celebrate") : "instant",
    atmosphere:
      policy.atmosphere &&
      byId("ambience") !== "off" &&
      byId("art") === "litho",
    playback: mode === "still" ? 0 : value("pace"),
    reduced: "Instant updates. Seek by tap, drag or keyboard.",
  };
}
function motionBar(d) {
  const p = plan(d);
  return (
    '<div class="field"><label for="policy">Motion preference</label><select id="policy" data-change="policy">' +
    motionDefinition.options
      .map((o) => opt(o.id, o.label, p.requested))
      .join("") +
    '</select><div class="transport"><button data-action="explainMotion" id="motionInfo">' +
    (prefersStill.matches
      ? "Reduced motion"
      : p.mode + " · " + p.duration + " ms") +
    ' ↗</button><button data-action="replay" ' +
    (p.mode === "still" ? "disabled" : "") +
    ' id="replay">↻ Replay</button></div></div>'
  );
}
function explainMotion() {
  const p = plan(active());
  popup(
    tag("Motion decisions") +
      "<h2>What moves and why</h2><p>" +
      esc(motionDefinition.options.find((x) => x.id === p.requested).value) +
      "</p>" +
      pairs([
        [
          "This preview",
          prefersStill.matches
            ? "Your system has reduced motion enabled. The preview stays still in all modes."
            : "For this task, the preview applies " +
              p.mode +
              " motion. The choices are authored here. The generation brief leaves automatic decisions to the next designer.",
        ],
        [
          "Trail selection",
          p.duration
            ? p.transition +
              " · " +
              p.duration +
              " ms. Keep the masthead and controls stable while the landscape changes. A new selection cancels the last."
            : "Update the entire route immediately.",
        ],
        [
          "Save",
          p.save === "instant"
            ? "Change the label and bookmark immediately."
            : "Change the label immediately, then animate only the bookmark. Never restart the landscape.",
        ],
        [
          "Elevation",
          p.playback
            ? "A visitor can start a " +
              p.playback +
              " s route study, pause it, or tap anywhere on the profile."
            : "Tap the profile or use the arrows to explore elevation without playback.",
        ],
        [
          "Atmosphere",
          p.atmosphere
            ? "A single short landscape effect on entry. No perpetual loop."
            : "No decorative effects.",
        ],
        [
          "Why the default changes",
          "The field guide gets a short reveal, the frequently scanned route index gets a quiet update and the atlas gets a longer sequence. A printed or reading-first brief defaults to still.",
        ],
      ]) +
      btn("Adjust the request", "configure"),
  );
}
function setMotion(id) {
  request = { ...request, pins: { ...request.pins, motionPolicy: id } };
  draw();

  replay(cur);
}
function focusGuide() {
  document.body.classList.toggle("atlas");
  go("edit");
}
function mountMotion() {
  if ($(".expand"))
    $(".expand").textContent = document.body.classList.contains("atlas")
      ? "Exit focus"
      : "Focus view";
  document
    .querySelectorAll(".spec")
    .forEach((node) => setupProfile(node, Number(node.id.slice(1))));
}
function playOn(el, frames, options) {
  if (!el || !el.animate || prefersStill.matches) return;
  return el.animate(frames, { fill: "backwards", ...options });
}
function clearEffects(node) {
  node.querySelectorAll(".outgoing,.weather").forEach((x) => x.remove());
  node.getAnimations?.({ subtree: true }).forEach((a) => a.cancel());
}
function replay(idx) {
  const node = $("#s" + idx);
  if (!node) return;
  clearEffects(node);
  enter(node, idx);
}
function enter(node, idx, outgoing) {
  const p = plan(drafts[idx]),
    land = node.querySelector(".landscape");
  if (!p.duration || !land.animate) return;
  const { duration, easing, delay } = p;
  if (outgoing) {
    clearEffects(outgoing);
    outgoing.setAttribute("aria-hidden", "true");
    outgoing.classList.add("outgoing");
    outgoing.querySelector(".map-toggle")?.remove();
    land.append(outgoing);
    const animation = playOn(outgoing, [{ opacity: 1 }, { opacity: 0 }], {
      duration,
      easing,
    });
    animation.onfinish = animation.oncancel = () => outgoing.remove();
  }
  const reveal = {
    wipe: [{ clipPath: "inset(0 100% 0 0)" }, { clipPath: "inset(0 0% 0 0)" }],
    rise: [
      { opacity: 0, transform: "translateY(9px)" },
      { opacity: 1, transform: "translateY(0)" },
    ],
    fade: [{ opacity: 0 }, { opacity: 1 }],
  };
  playOn(land.firstElementChild, reveal[p.transition], { duration, easing });
  const offset = p.mode === "quiet" ? 0 : p.mode === "immersive" ? 22 : 9;
  node.querySelectorAll(".byline,.title,.desc,.facts").forEach((el, i) =>
    playOn(
      el,
      [
        { opacity: 0.1, transform: "translateY(" + offset + "px)" },
        { opacity: 1, transform: "translateY(0)" },
      ],
      { duration: duration * 0.8, delay: i * delay, easing },
    ),
  );
  const line = node.querySelector(".profile-line");
  if (line && p.mode !== "quiet")
    playOn(line, [{ strokeDashoffset: 1 }, { strokeDashoffset: 0 }], {
      duration: duration * 1.9,
      delay: delay * 2,
      easing,
    });
  if (p.atmosphere) landscapeEffect(land, Number(land.dataset.trail), p);
}
function landscapeEffect(land, i, p) {
  // Deliberately finite. The original artwork never gets scaled, warped or morphed in motion.
  const layer = document.createElement("div");
  layer.className = "weather";
  layer.setAttribute("aria-hidden", "true");
  land.append(layer);
  const total = p.mode === "immersive" ? 3600 : 1900;
  function drawBird(n) {
    const bird = document.createElement("div");
    bird.className = "bird";
    bird.style.top = 26 + n * 5 + "%";
    bird.innerHTML =
      '<svg viewBox="0 0 40 14"><path d="M1 1Q12 2 20 10Q30 1 39 2Q27 4 20 14Q13 6 1 1" fill="#142629"/></svg>';
    layer.append(bird);
    playOn(
      bird,
      [
        { opacity: 0, transform: "translate(0,0)" },
        { opacity: 0.88, offset: 0.19 },
        { opacity: 0.7, offset: 0.75 },
        { opacity: 0, transform: "translate(20cqw,-6cqw)" },
      ],
      { delay: n * 175, duration: total - 400, easing: "linear" },
    );
    playOn(
      bird.firstChild,
      [
        { transform: "scaleY(1)" },
        { transform: "scaleY(.23)" },
        { transform: "scaleY(1)" },
      ],
      { duration: 560 + n * 80, iterations: Math.floor(total / 560) },
    );
  }
  if (i === 0) {
    for (let n = 0; n < 3; n++) drawBird(n);
  } else
    for (let n = 0; n < 18; n++) {
      const spark = document.createElement("span");
      const x = ((n * 47) % 83) + 7,
        y = i === 1 ? 72 + ((n * 7) % 25) : 4 + ((n * 19) % 32);
      spark.className = i === 1 ? "ripple" : "star";
      spark.style.left = x + "%";
      spark.style.top = y + "%";
      layer.append(spark);
      playOn(
        spark,
        [
          { opacity: 0, transform: "scale(.2)" },
          { opacity: 0.95, offset: 0.45, transform: "scale(1)" },
          {
            opacity: 0,
            transform: i === 1 ? "translateX(14px) scaleX(1.6)" : "scale(.4)",
          },
        ],
        { duration: total * 0.37, delay: (((n * 7) % 19) / 19) * total * 0.61 },
      );
    }
  const clock = playOn(layer, [{ opacity: 1 }, { opacity: 1 }], {
    duration: total,
  });
  clock.onfinish = clock.oncancel = () => layer.remove();
}
function confirmSave(button, d, adding) {
  const p = plan(d);
  button.getAnimations({ subtree: true }).forEach((a) => a.cancel());
  if (p.save === "instant") return;
  const target = button.querySelector("svg") || button;
  const frames =
    adding && p.save === "stamp" && p.mode !== "quiet"
      ? ["scale(.72) rotate(-16deg)", "scale(1.18) rotate(4deg)", "scale(1)"]
      : ["scale(1)", "scale(.88)", "scale(1)"];
  playOn(
    target,
    frames.map((transform) => ({ transform })),
    { duration: p.mode === "quiet" ? 125 : 260, easing: p.easing },
  );
}
function profileHTML(d, i, idx) {
  const { elevations: e, places } = design.profiles[i],
    max = Math.max(...e);
  const pts = e.map((v, k) => [
    (k / (e.length - 1)) * 600,
    57 - (48 * v) / max,
  ]);
  const path =
    "M" + pts.map(([x, y]) => x.toFixed(1) + " " + y.toFixed(1)).join(" L");
  const p = plan(d);
  return (
    '<section class="profile" aria-label="Trail elevation"><div class="profile-head"><b>' +
    places[0] +
    '</b><span class="reading"></span>' +
    (p.playback
      ? '<button class="run" data-action="togglePlayback ' +
        idx +
        '">▶ Follow trail</button>'
      : "<span>Tap to explore</span>") +
    "</div>" +
    '<div class="track"><svg viewBox="0 0 600 66" preserveAspectRatio="none" aria-hidden="true"><path fill="currentColor" opacity=".12" d="' +
    path +
    ' V64 H0Z"/><path class="profile-line" pathLength="1" stroke-dasharray="1" fill="none" stroke="currentColor" stroke-width="2" d="' +
    path +
    '"/></svg><div class="cursor"></div><input type="range" aria-label="Explore ' +
    trails[i][0] +
    ' by distance" min="0" max="100" step="1" value="0"></div></section>'
  );
}
function setupProfile(node, idx) {
  const i = Number(node.querySelector(".landscape").dataset.trail);
  const track = node.querySelector(".track input");
  const map = node.querySelector(".relief");
  const route = map.querySelector(".distance");
  const len = route.getTotalLength();
  const marker = map.querySelector(".locator");
  const d = drafts[idx];
  const { elevations: e, places, base } = design.profiles[i];
  d.positions ??= [0, 0, 0];
  function paint(t) {
    d.positions[i] = t;
    const at = route.getPointAtLength(t * len);
    marker.setAttribute("transform", "translate(" + at.x + "," + at.y + ")");
    route.style.strokeDashoffset = 1 - t;
    const f = t * (e.length - 1),
      k = Math.floor(f);
    const rel = e[k] + ((e[k + 1] ?? e[k]) - e[k]) * (f - k);
    const text =
      (trails[i][1] * t).toFixed(1) + " km · " + Math.round(base + rel) + " m";
    const place = places[Math.min(3, Math.floor(t * 3.2))];
    track.value = String(Math.round(t * 100));
    track.setAttribute("aria-valuetext", place + ", " + text);
    node.querySelector(".profile-head b").textContent = place;
    node.querySelector(".profile .reading").textContent = text;
    const cursor = node.querySelector(".cursor");
    cursor.style.left = t * 100 + "%";
    cursor.style.top = ((57 - (48 * rel) / Math.max(...e)) / 66) * 100 + "%";
  }
  track.oninput = () => {
    stopPlayback();
    mapState(node, true);
    paint(track.valueAsNumber / 100);
  };
  track.onpointerdown = () => {
    stopPlayback();
    mapState(node, true);
  };
  node.seek = paint;
  paint(d.positions[i]);
}
function stopPlayback() {
  if (!playback) return;
  cancelAnimationFrame(playback.frame);
  playback.button.textContent = "▶ Follow trail";
  playback = null;
}
function togglePlayback(idx) {
  const node = $("#s" + idx),
    button = node.querySelector(".run");
  const already = playback?.button === button;
  stopPlayback();
  const p = plan(drafts[idx]);
  if (already || !p.playback) return;
  const i = Number(node.querySelector(".landscape").dataset.trail);
  let initial = drafts[idx].positions[i];
  if (initial >= 1) initial = 0;
  mapState(node, true);
  const start = performance.now();
  button.textContent = "Ⅱ Pause";
  playback = { button };
  function tick(time) {
    const t = Math.min(
      1,
      initial + Math.max(0, time - start) / (1000 * p.playback),
    );
    node.seek(t);
    if (t >= 1) {
      stopPlayback();
      button.textContent = "↻ Replay trail";
    } else playback.frame = requestAnimationFrame(tick);
  }
  playback.frame = requestAnimationFrame(tick);
}
prefersStill.addEventListener("change", () => {
  stopPlayback();
  draw();
});
document.addEventListener("visibilitychange", () => {
  if (document.hidden) stopPlayback();
});

// A schematic map uses the same normalized distance as the elevation profile.
const ridgelines = [
  "M54 188C129 201 122 141 196 151S224 196 286 157S244 91 310 84S397 134 443 98S504 37 590 53",
  "M55 169C125 199 161 139 202 162S318 210 375 157S314 91 392 88S439 146 502 107S500 23 590 56",
  "M54 188C160 181 141 121 203 129S287 207 335 158L303 127L420 137L375 94L503 108L448 62L590 41",
];
function mapArt(i) {
  const water =
    i === 1
      ? '<path fill="#8fbcc0" stroke="#447d83" stroke-width="2" d="M-3 74 Q112 146 220 82T316 114Q287 158 181 117T-3 170Z"/>'
      : "";
  const contours = Array.from({ length: 30 }, (_, j) => {
    const y = j * 12 - 50;
    const pts = Array.from({ length: 112 }, (_, k) => {
      const x = k * 6;
      const h =
        16 * Math.sin(0.037 * x + i + y * 0.017) +
        30 * Math.cos(0.014 * x + y * 0.023) +
        3 * Math.cos(x * 0.11 + y * 0.07);
      return x + "," + (y + h).toFixed(1);
    });
    return (
      '<path d="M' +
      pts.join("L") +
      '" fill="none" stroke="#617e6e" opacity="' +
      (j % 5 ? 0.28 : 0.58) +
      '" stroke-width="' +
      (j % 5 ? 0.85 : 1.4) +
      '"/>'
    );
  }).join("");
  return (
    '<div class="relief" hidden><svg viewBox="0 0 644 224" role="img" aria-label="Schematic route from ' +
    design.profiles[i].places[0] +
    " to " +
    trails[i][0] +
    '">' +
    contours +
    water +
    '<path d="' +
    ridgelines[i] +
    '" stroke="#f6f1df" fill="none" stroke-width="10"/><path d="' +
    ridgelines[i] +
    '" fill="none" stroke="#1c413b" stroke-width="3" stroke-dasharray="6 5"/>' +
    '<path class="distance" d="' +
    ridgelines[i] +
    '" pathLength="1" fill="none" stroke="#ca3e12" stroke-width="5" stroke-linecap="round" stroke-dasharray="1" stroke-dashoffset="1"/>' +
    '<g class="locator"><circle fill="#fd5b21" opacity=".23" r="19"/><circle fill="#fff9ec" stroke="#bc3d14" stroke-width="5" r="8"/></g>' +
    '<g transform="translate(38 43)" fill="#123228"><path d="M0-15L-6 5 0 1 6 5Z"/><text y="23" text-anchor="middle" font-size="15">N</text></g></svg><small>Illustrative route</small></div>'
  );
}
function mapState(node, open) {
  const map = node.querySelector(".relief"),
    button = node.querySelector(".map-toggle");
  if (open === !map.hidden) return;
  map.hidden = !open;
  button.setAttribute("aria-pressed", open);
  button.textContent = open ? "View art" : "Route map";
  const p = plan(drafts[Number(node.id.slice(1))]);
  if (open && p.duration)
    playOn(map, [{ opacity: 0 }, { opacity: 1 }], {
      duration: Math.min(340, p.duration),
    });
}
function toggleMap(idx) {
  const node = $("#s" + idx);
  mapState(node, node.querySelector(".relief").hidden);
}

function identityControl(d) {
  if (d.base !== 0) return "";
  const id = briefEngine.resolve(request).values.identity;
  const definition = briefEngine.fields.find((f) => f.id === "identity");
  const inherited = Object.keys(design.bindings[id]).map((k) => get(d, k)[1]);
  return (
    '<div class="locks"><label>Existing design<select aria-label="Existing design" data-change="identity">' +
    definition.options.map((o) => opt(o.id, o.label, id)).join("") +
    "</select></label><p>" +
    (inherited.length
      ? "From Fieldwork · " + inherited.join(" · ")
      : "No inherited locks. Your pins still apply.") +
    "</p></div>"
  );
}
function updateBrief(next) {
  const old = request;
  request = next;
  try {
    const replacement = structuredClone(drafts);
    replacement.forEach((draft) => resolve(draft));
    drafts = replacement;
    return true;
  } catch (e) {
    request = old;
    const message =
      "Your pinned choices conflict with this identity. Release the pin or choose a more flexible identity. " +
      e.message;
    if ($("dialog").open) {
      let notice = $("#notice");
      if (!notice) {
        notice = document.createElement("p");
        notice.id = "notice";
        notice.role = "alert";
        $("#request").before(notice);
      }
      notice.textContent = message;
      notice.scrollIntoView();
    } else popup("<h2>Keep your pins</h2><p>" + esc(message) + "</p>");
    return false;
  }
}
function changeIdentity(identity) {
  updateBrief({ ...request, pins: { ...request.pins, identity } });
  draw();
}
