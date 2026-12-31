"use strict";

// Compare gradient magnitudes on a small raster. Ignoring the absolute hue and
// the outer edge catches recoloured marks without matching every rounded tile.
const symbolSignatures = new Map();
async function signature(model) {
  const key = model.src || JSON.stringify(model);
  if (symbolSignatures.has(key)) return symbolSignatures.get(key);
  const n = 32,
    canvas = Engine.mk(n);
  if (model.src) {
    const img = await Engine.load(model.src);
    canvas.getContext("2d").drawImage(img, 0, 0, n, n);
  } else house(canvas, model);
  const data = canvas.getContext("2d").getImageData(0, 0, n, n).data;
  const values = [];
  let total = 0;
  for (let y = 3; y < n - 3; y++)
    for (let x = 3; x < n - 3; x++) {
      const i = (y * n + x) * 4;
      const value = [0, 1, 2, 3].reduce(
        (sum, k) =>
          sum +
          Math.abs(data[i + k + 4] - data[i + k - 4]) +
          Math.abs(data[i + k + n * 4] - data[i + k - n * 4]),
        0,
      );
      total += value * value;
      values.push(value);
    }
  const normalized = values.map((v) => v / Math.sqrt(total || 1));
  if (symbolSignatures.size >= 160)
    symbolSignatures.delete(symbolSignatures.keys().next().value);
  symbolSignatures.set(key, normalized);
  return normalized;
}
async function similarIdeas(b, c) {
  const target = await signature({ src: c.src });
  const matches = [];
  for (const other of B) {
    if (other === b || !look(other) || other.st === "none") continue;
    const ref = await signature(look(other)).catch(() => null);
    if (!ref) {
      c.comparisonIncomplete = true;
      continue;
    }
    const similarity = ref.reduce((sum, x, i) => sum + x * target[i], 0);
    if (similarity > 0.88) matches.push(other.name);
  }
  return matches;
}

async function prepareIdea(brand, idea) {
  if (SV.clean) {
    const original = brand.m;
    try {
      const model = await wholeModel({ src: idea.src });
      model.layers = await Engine.layersFor(model);
      idea.modelEdit = model;
      if (
        idea.s === "P" &&
        brand.m === original &&
        original?.whole &&
        original.src === idea.src
      )
        brand.m = structuredClone(model);
    } catch {
      idea.splitFailed = true;
    }
  }
  if (SV.alike) {
    try {
      idea.similar = await similarIdeas(brand, idea);
    } catch {
      idea.comparisonIncomplete = true;
    }
  }
}
