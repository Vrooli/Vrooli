// Product styles are written for a whole page. A piece is a small page of its own inside a shadow root:
// html, :root, body and #root all mean `.piece-page`, and width queries read the space the piece has.
export function splitFonts(css) {
  const fonts = [];
  const rest = css.replace(/@font-face\s*\{[^}]*\}/g, block => { fonts.push(block); return ""; });
  return { fonts: fonts.join("\n"), rest };
}

const PAGE = /(^|[\s>+~,(])(?:html|:root|body|#root|:host)(?=$|[\s>+~:.[,)])/g;

function scopeOne(selector) {
  let s = selector.trim().replace(PAGE, "$1.piece-page");
  // `html.dark body` and `body #root` are one element here.
  for (let previous; previous !== s;) { previous = s; s = s.replace(/(\.piece-page(?:\[[^\]]*\]|\.[\w-]+|:not\([^)]*\)|:is\([^)]*\)|:where\([^)]*\))*)\s*>?\s*\.piece-page/g, "$1"); }
  return s;
}

function splitList(list) {
  const parts = []; let depth = 0, from = 0;
  for (let i = 0; i < list.length; i++) {
    const c = list[i];
    if (c === "(" || c === "[") depth++; else if (c === ")" || c === "]") depth--;
    else if (c === "," && !depth) { parts.push(list.slice(from, i)); from = i + 1; }
  }
  return [...parts, list.slice(from)];
}

export function scopeSelectors(css) {
  return css.replace(/\/\*[\s\S]*?\*\//g, "")
    .replace(/([^{}@;]+)\{/g, (whole, list) => /^\s*(from|to|[\d.]+%)\s*(,|$)/.test(list) ? whole : splitList(list).map(scopeOne).join(",") + "{")
    .replace(/@media([^{]+)\{/g, (whole, query) => {
      const q = query.trim();
      // Only pure width queries change meaning. Motion, pointer and mixed queries still describe the device.
      return /^(?:(?:only )?screen and )?\((?:min-|max-)?width\s*[:<>=][^()]*\)(?:\s*and\s*\((?:min-|max-)?width\s*[:<>=][^()]*\))*$/.test(q) || /^\((?:width\s*[<>]=?|[\d.]+\w*\s*[<>]=?\s*width)[^()]*\)$/.test(q)
        ? `@container piece ${q.replace(/^(?:only )?screen and /, "")}{` : whole;
    });
}
