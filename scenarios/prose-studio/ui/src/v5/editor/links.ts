export type DraftLink = {
  title: string;
  host: string;
  url: string;
  href: string;
};

type WebLink = Omit<DraftLink, "title">;

const paired: Record<string, string> = { ")": "(", "]": "[", "}": "{" };

function withoutFencedCode(text: string) {
  const lines = text.split(/\r?\n/);
  let fence: { char: string; length: number } | null = null;
  return lines
    .map((line) => {
      if (fence) {
        const marker = fence.char === "`" ? "`" : "~";
        const close = new RegExp(
          `^ {0,3}${marker}{${fence.length},}[ \\t]*$`,
        );
        if (close.test(line)) fence = null;
        return "";
      }
      const open = /^ {0,3}(`{3,}|~{3,})(.*)$/.exec(line);
      if (open) {
        const opening = open[1] ?? "";
        const trailing = open[2] ?? "";
        if (opening && !(opening.startsWith("`") && trailing.includes("`"))) {
          fence = { char: opening.charAt(0), length: opening.length };
          return "";
        }
      }
      return line;
    })
    .join("\n");
}

function webLink(value: string): WebLink | null {
  const url = value.trim();
  if (!url || /[\s\\]/u.test(url)) return null;
  for (let index = 0; index < url.length; index++) {
    const code = url.charCodeAt(index);
    if (code <= 0x1f || code === 0x7f) return null;
  }
  if (/^https?:\/\/[^/?#]*@/i.test(url)) return null;
  try {
    const parsed = new URL(url);
    if (!/^https?:$/.test(parsed.protocol)) return null;
    if (parsed.username || parsed.password) return null;
    if (!parsed.hostname) return null;
    return { url, href: parsed.href, host: parsed.host };
  } catch {
    // A source may be a local record or an incomplete address.
    return null;
  }
}

function trimUrl(value: string) {
  let url = value;
  for (;;) {
    const before = url;
    url = url.replace(/[.,;:!?。、，；：！？…،؛؟]+$/u, "");
    url = url.replace(/["'”’»]+$/u, "");
    const last = url.at(-1);
    if (last) {
      const open = paired[last];
      if (open) {
        const opens = url.split(open).length - 1;
        const closes = url.split(last).length - 1;
        if (closes > opens) url = url.slice(0, -1);
      }
    }
    if (url === before) break;
  }
  return url;
}

function titleFromUrl(value: URL) {
  const segment = value.pathname.split("/").filter(Boolean).at(-1) ?? "";
  let name = segment;
  try {
    name = decodeURIComponent(name);
  } catch {
    // Keep an undecodable path segment as written.
  }
  name = name
    .replace(
      /\.(?:html?|php|aspx?|jpe?g|png|gif|webp|svg|pdf|json|xml|txt|md)$/i,
      "",
    )
    .replace(/[-_]+/g, " ")
    .replace(/\s+/g, " ")
    .trim();
  if (!name) return value.hostname.replace(/^www\./, "");
  return name.charAt(0).toUpperCase() + name.slice(1);
}

function cleanLabel(label: string) {
  return label
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/[`*_~]/g, "")
    .replace(/\s+/g, " ")
    .trim();
}

type MarkdownLink = {
  dest: string;
  label: string;
  title?: string;
  end: number;
};

function markdownLinkAt(text: string, bracket: number): MarkdownLink | null {
  let j = bracket + 1;
  let depth = 0;
  while (j < text.length) {
    const c = text[j];
    if (c === "\\") {
      j += 2;
      continue;
    }
    if (c === "\n" && text[j + 1] === "\n") return null;
    if (c === "[") depth++;
    else if (c === "]") {
      if (depth === 0) break;
      depth--;
    }
    j++;
  }
  if (text[j] !== "]" || text[j + 1] !== "(") return null;
  const label = text.slice(bracket + 1, j);
  let k = j + 2;
  while (k < text.length && /\s/.test(text.charAt(k))) k++;
  let dest = "";
  if (text[k] === "<") {
    const close = text.indexOf(">", k + 1);
    if (close < 0 || text.slice(k + 1, close).includes("\n")) return null;
    dest = text.slice(k + 1, close);
    k = close + 1;
  } else {
    const start = k;
    let parens = 0;
    while (k < text.length) {
      const c = text.charAt(k);
      if (c === "\\" && k + 1 < text.length) {
        k += 2;
        continue;
      }
      if (/\s/.test(c) && parens === 0) break;
      if (c === "(") parens++;
      else if (c === ")") {
        if (parens === 0) break;
        parens--;
      }
      k++;
    }
    dest = text.slice(start, k);
  }
  let title: string | undefined;
  const spaced = k;
  while (k < text.length && /\s/.test(text.charAt(k))) k++;
  if (k > spaced && (text[k] === '"' || text[k] === "'" || text[k] === "(")) {
    const opener = text.charAt(k);
    const closer = opener === "(" ? ")" : opener;
    k++;
    let value = "";
    let escaped = false;
    let closed = false;
    while (k < text.length) {
      const c = text.charAt(k);
      if (escaped) {
        value += c;
        escaped = false;
        k++;
        continue;
      }
      if (c === "\\") {
        escaped = true;
        k++;
        continue;
      }
      if (c === closer) {
        closed = true;
        k++;
        break;
      }
      value += c;
      k++;
    }
    if (!closed) return null;
    title = value.trim();
    while (k < text.length && /\s/.test(text.charAt(k))) k++;
  }
  if (text[k] !== ")") return null;
  return {
    dest: dest.replace(/\\([!-/:-@[-`{-~])/g, "$1"),
    label,
    title,
    end: k + 1,
  };
}

function closingTicks(text: string, start: number, length: number) {
  let i = start;
  while (i < text.length) {
    if (text[i] !== "`") {
      i++;
      continue;
    }
    let run = 1;
    while (text[i + run] === "`") run++;
    if (run === length) return i;
    i += run;
  }
  return -1;
}

export function draftLinks(text: string): DraftLink[] {
  const source = withoutFencedCode(text);
  const found = new Map<string, DraftLink & { explicit: boolean }>();
  function add(link: WebLink, label?: string, explicit = false) {
    const existing = found.get(link.href);
    if (existing) {
      if (explicit && !existing.explicit && label) {
        existing.title = label;
        existing.explicit = true;
      }
      return;
    }
    const parsed = new URL(link.url);
    const title =
      (label && cleanLabel(label)) || titleFromUrl(parsed);
    found.set(link.href, { ...link, title, explicit: !!label });
  }
  let i = 0;
  while (i < source.length) {
    const ch = source.charAt(i);
    if (ch === "`") {
      let run = 1;
      while (source[i + run] === "`") run++;
      const close = closingTicks(source, i + run, run);
      i = close >= 0 ? close + run : i + run;
      continue;
    }
    if (ch === "!" && source[i + 1] === "[") {
      const image = markdownLinkAt(source, i + 1);
      if (image) {
        i = image.end;
        continue;
      }
    }
    if (ch === "[") {
      const md = markdownLinkAt(source, i);
      if (md) {
        const web = webLink(md.dest);
        if (web) {
          const label = cleanLabel(md.label);
          const useful =
            label && !/^https?:\/\//i.test(label)
              ? label
              : md.title || undefined;
          add(web, useful, !!useful);
        }
        i = md.end;
        continue;
      }
    }
    if (ch === "<") {
      const auto = /^<(https?:\/\/[^\s<>]+)>/i.exec(source.slice(i));
      if (auto) {
        const autoUrl = auto[1];
        const web = autoUrl ? webLink(trimUrl(autoUrl)) : null;
        if (web) add(web);
        i += auto[0].length;
        continue;
      }
    }
    if (
      (ch === "h" || ch === "H") &&
      /^https?:\/\//i.test(source.slice(i, i + 8))
    ) {
      if (i > 0 && /[A-Za-z0-9_]/u.test(source.charAt(i - 1))) {
        i++;
        continue;
      }
      const bare = /^https?:\/\/[^\s<>"'`]+/i.exec(source.slice(i));
      if (bare) {
        const web = webLink(trimUrl(bare[0]));
        if (web) add(web);
        i += bare[0].length;
        continue;
      }
    }
    i++;
  }
  return [...found.values()].map((link) => ({
    title: link.title,
    host: link.host,
    url: link.url,
    href: link.href,
  }));
}
