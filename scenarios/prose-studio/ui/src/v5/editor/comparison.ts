import type { TFunction } from "i18next";
import { strings } from "../../consts/strings";
import type { Piece } from "../desk";
import { sentences } from "./reading";
import type { Finding } from "./findings";

const names =
  "zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty".split(
    " ",
  );
const amount = "(?:[0-9]{1,4}|" + names.join("|") + ")";
const age = new RegExp(
  "\\b(I|[A-Z][a-z]+) (?:was|is|am) (" +
    amount +
    ")\\b(?= years? old| when|[.!?,;]|$)",
  "g",
);
const count = new RegExp(
  "(?<![\\p{L}\\p{N}:.,-])(" +
    amount +
    ") (people|children|men|women|[a-z]{3,}s)\\b",
  "giu",
);
const time = /(?<![\d:])([01]?\d|2[0-3]):([0-5]\d)(?![\d:])(?: *([ap])m\b)?/gi;
const labels = {
  time: strings.studioEditor.differentTimes,
  count: strings.studioEditor.differentCounts,
  age: strings.studioEditor.differentAges,
};
type Signal = {
  kind: keyof typeof labels;
  subject: string;
  value: number;
  offset: number;
  quote: string;
  before: string;
  after: string;
  occurrence: number;
};
export type Comparison = {
  local: Signal;
  other: Signal;
  peer?: Piece;
  note: string;
};
function numeric(token: string) {
  return Number.isNaN(Number(token))
    ? names.indexOf(token.toLowerCase())
    : Number(token);
}

function signals(text: string) {
  const output: Signal[] = [];
  for (const line of sentences(text)) {
    function add(
      kind: Signal["kind"],
      subject: string,
      value: number,
      pos: number,
      quote: string,
    ) {
      const end = pos + quote.length;
      output.push({
        occurrence: 1,
        kind,
        subject,
        value,
        quote,
        offset: line.start + pos,
        before: line.text.slice(Math.max(0, pos - 90), pos),
        after: line.text.slice(end, end + 90),
      });
    }
    for (const m of line.text.matchAll(time)) {
      const [, h, min, period] = m;
      const hour = period
        ? (Number(h) % 12) + (period.toLowerCase() === "p" ? 12 : 0)
        : Number(h);
      add("time", "", hour * 60 + Number(min), m.index, m[0]);
    }
    for (const m of line.text.matchAll(age)) {
      const [, who = "", years = ""] = m;
      add(
        "age",
        who,
        numeric(years),
        m.index + m[0].length - years.length,
        years,
      );
    }
    for (const m of line.text.matchAll(count)) {
      const [, n = "", noun = ""] = m;
      if (/^(years?|was|has|his|its|this|does|is|as|us)$/i.test(noun)) continue;
      add("count", noun.toLowerCase(), numeric(n), m.index, m[0]);
    }
  }
  // A sentence may move when an earlier paragraph changes. Keep the decision
  // with that excerpt and distinguish repeated identical sentences.
  const seen = new Map<string, number>();
  for (const signal of output) {
    const key = excerpt(signal);
    signal.occurrence = (seen.get(key) ?? 0) + 1;
    seen.set(key, signal.occurrence);
  }
  return output;
}

function excerpt(s: Signal) {
  return s.before + "〈" + s.quote + "〉" + s.after;
}

// Keep private words out of URLs. Offsets locate the occurrence, the checksum
// lets us reject a stale link after a same-length edit to either excerpt.
function locator(s: Signal) {
  let hash = 0;
  for (const c of excerpt(s))
    hash = (Math.imul(hash, 31) + (c.codePointAt(0) ?? 0)) | 0;
  return String(s.offset) + "." + hash.toString(36);
}
function compare(
  p: Piece,
  local: Signal[],
  other: Signal[],
  t: TFunction,
  peer?: Piece,
): Finding[] {
  const bySubject = new Map<string, Signal[]>();
  for (const item of other) {
    const key = item.kind + item.subject;
    const examples = bySubject.get(key) ?? [];
    if (examples.length < 12) examples.push(item);
    bySubject.set(key, examples);
  }
  const result: Finding[] = [];
  const seen = new Map<string, number>();
  for (const a of local) {
    const key = a.kind + a.subject;
    const occurrence = seen.get(key) ?? 0;
    seen.set(key, occurrence + 1);
    if (occurrence >= 12) continue;
    for (const b of bySubject.get(key) ?? []) {
      if (a.value === b.value) continue;
      const [first, second] =
        peer && p.id > peer.id ? ([b, a] as const) : ([a, b] as const);
      const note = [first, second]
        .map(
          (s) =>
            excerpt(s) + (s.occurrence > 1 ? " ×" + String(s.occurrence) : ""),
        )
        .join("\n↔\n");
      const ids = peer ? [p.id, peer.id].sort().join(".") : "source";
      result.push({
        id: [ids, locator(first), locator(second)].join("/"),
        offset: a.offset,
        quote: a.quote,
        label: t(labels[a.kind]),
        detail: t(strings.studioEditor.compareContext),
        comparison: { local: a, other: b, peer, note },
      });
    }
  }
  return result;
}

export function continuity(p: Piece, pages: Piece[], t: TFunction) {
  const local = signals(p.text);
  if (p.cut || !local.length) return [];
  return pages
    .filter(
      (peer) => !peer.cut && peer.id !== p.id && peer.projectId === p.projectId,
    )
    .flatMap((peer) => compare(p, local, signals(peer.text), t, peer));
}

export function sourceComparisons(p: Piece, t: TFunction) {
  return p.source ? compare(p, signals(p.text), signals(p.source), t) : [];
}

export function decision(p: Piece, c: Comparison) {
  return p.notes.find(
    (n) =>
      n.text === c.note &&
      (n.peerId === p.id ? n.pieceId : n.peerId || undefined) === c.peer?.id,
  );
}
