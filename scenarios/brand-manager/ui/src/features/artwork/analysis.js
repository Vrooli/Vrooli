"use strict";
// An analysis result belongs to the model and layer the operator selected.
// This check must happen before pushing undo or writing through cur.
let latestBenchEdit;
function benchSelection() {
  const edit = (latestBenchEdit = Symbol());
  const view = R,
    { tab, mode, lay, ly, pc, vw } = R,
    brand = cur,
    model = cur.m,
    layer = lyr();
  // Sliders update fields in place. Compare shallow snapshots so a newly
  // added offset (including a first drag) also invalidates a pending edit.
  const fields = [model, model.bg, layer].filter(Boolean).map((source) => {
    const entries = Object.entries(source);
    return () =>
      Object.keys(source).length === entries.length &&
      entries.every(([key, value]) => Object.is(source[key], value));
  });
  return () =>
    latestBenchEdit === edit &&
    R === view &&
    R.pc === pc &&
    R.vw === vw &&
    R.ly === ly &&
    R.tab === tab &&
    R.mode === mode &&
    R.lay === lay &&
    cur === brand &&
    cur.m === model &&
    lyr() === layer &&
    fields.every((unchanged) => unchanged());
}

// Keep each command's busy state on its own button. A newer tap supersedes
// both successful results and error messages from the previous selection.
async function readForEdit(action, pending, read, apply) {
  const button = $(`[data-a="${action}"]`);
  if (button?.disabled) return;
  const selected = benchSelection();
  const current = () => (!button || button.isConnected) && selected();
  const label = button?.lastChild,
    text = label?.textContent;
  if (button) {
    button.disabled = true;
    button.setAttribute("aria-busy", "true");
    if (label) label.textContent = pending;
  }
  let result;
  try {
    result = await read();
  } catch (error) {
    if (current())
      say("Could not read the artwork. " + (error?.message || "Try again."));
    return;
  } finally {
    if (button) {
      button.disabled = false;
      button.removeAttribute("aria-busy");
      if (label) label.textContent = text;
    }
  }
  if (current()) apply(result);
}

A.cen = (k) =>
  readForEdit(
    "cen:" + k,
    "Centring…",
    () => Engine.getSym(cur.m),
    (y) => {
      const m = cur.m,
        [bx, b_, bw, bh] = y.box,
        s = (m.size / Math.max(bw, bh)) * 0.55;
      push("m");
      m.x = k == "box" ? 0 : +(-(y.mass[0] - bx - bw / 2) * s).toFixed(3);
      m.y = k == "box" ? 0 : +(-(y.mass[1] - b_ - bh / 2) * s).toFixed(3);
      live();
      measure();
      say(
        k == "box"
          ? "Centred by its edges."
          : "Centred by weight, the way an eye reads it.",
      );
    },
  );
const bgWords = (g) => (g.kind == "solid" ? g.a : `${g.a} to ${g.b}`);
A.bgorig = () =>
  readForEdit(
    "bgorig",
    "Reading…",
    () => Engine.getSplit({ src: cur.m.src }),
    (s) => {
      if (!s.bg)
        return say("The original has no background. It was already clear.");
      push("m");
      cur.m.bg = { ...s.bg };
      draw(1);
      say(`Read from the picture: ${bgWords(s.bg)}.`);
    },
  );
A.splitIt = (stay) =>
  readForEdit(
    "splitIt",
    "Finding layers…",
    async () => {
      const next = { m: await wholeModel(cur.m) };
      await findLayers(next, true);
      return next.m;
    },
    (model) => {
      push("m");
      cur.m = model;
      R.vw = stay === "stay" ? "whole" : "apart";
      draw(1);
      if (!stay)
        say(
          model.bg.kind !== "none"
            ? `Split into ${pl((model.layers?.length || 1) + 1, "layer")}. The background is ${bgWords(model.bg)}.`
            : "It was already on a clear background.",
        );
    },
  );
