import { type DictationEdit, span, quoted } from "./dictationEdit";
import { type TranscriptTarget, validTranscriptTarget } from "./transcriptBuffer";

const spellingArrow = /->|→/u;

function spellingPhrase(value: string): boolean {
  return value.split(" ").every(word => /^\p{L}[\p{L}\p{M}’'-]*\p{L}$/u.test(word));
}

// Only explicit, reviewed pairs may introduce a technical token. Keep the
// spoken side word-based except for a matching letter in "C plus plus", etc.
function spellingPair(heard: string, preferred: string): boolean {
  if (spellingPhrase(heard)) {
    return spellingPhrase(preferred) || (preferred.length > 1 &&
      /^(?:[a-zA-Z][a-zA-Z0-9]*(?:[._-][a-zA-Z0-9]+)*|\.[A-Z]{2,}|[a-zA-Z](?:\+\+|#))$/.test(preferred));
  }
  const symbol = /^([a-z]) (sharp|plus plus)$/i.exec(heard);
  return !!symbol && preferred === symbol[1].toUpperCase() + (symbol[2].toLowerCase() === "sharp" ? "#" : "++");
}

// ASCII case folding preserves UTF-16 offsets for selection and approval.
function fold(text: string): string {
  return text.replace(/[A-Z]/g, letter => letter.toLowerCase());
}

function* phraseStarts(source: string, key: string) {
  for (let i = source.indexOf(key); i >= 0; i = source.indexOf(key, i + 1)) {
    if ((!i || /\s/.test(source[i - 1])) && /^(?:[.,!?;:]?(?:\s|$))/.test(source.slice(i + key.length))) yield i;
  }
}

const dictionaryPath = /^(?:[a-z0-9]+(?:[-_][a-z0-9]+)*\/)+[a-z0-9]+(?:[-_.][a-z0-9]+)*\.[a-z0-9]+$/i;

/** Spelling pairs belong to review. Spoken hints are only for paths where
 * the editor can ask which spelling was intended. Preserve the original
 * dictionary for every other entry and for oversized expansions. */
export function dictionaryPrompt(terms: readonly string[], reviewPaths = false): string | undefined {
  const hints = terms.filter(term => !spellingArrow.test(term));
  if (!hints.length) return undefined;
  const original = hints.join(", ") + ".";
  if (!reviewPaths) return original;
  const expanded = hints.map(term => dictionaryPath.test(term) && competingPaths(term, hints).size > 1
    ? term.replace(/\//g, " slash ").replace(/_/g, " underscore ").replace(/-/g, " dash ").replace(/\./g, " dot ")
    : term).join(", ") + ".";
  return expanded.length <= 512 ? expanded : original;
}

/** Never infer files from ambient text. Only preview a unique listed spelling. */
export function suggestDictionaryEdit(source: string, terms: readonly string[]): DictationEdit | null {
  if (source.length > 4096 || quoted.test(source)) return null;
  const normalized = source.normalize();
  const edit = matchDictionary(normalized, terms);
  if (!edit || normalized === source) return edit;

  // A composed letter can occupy several UTF-16 units in the textarea.
  // Map only the selected span back, leaving every other character intact.
  const start = originalOffset(source, normalized.slice(0, edit.start));
  const end = originalOffset(source, normalized.slice(0, edit.end));
  const before = source.slice(start, end);
  if (before.normalize() !== edit.before) return null;
  return span(source, start, before, edit.after, "dictionary");
}

function originalOffset(source: string, prefix: string): number {
  // Canonical decomposition has the same length in either representation.
  let remaining = prefix.normalize("NFD").length;
  let offset = 0;
  for (const point of source) {
    if (!remaining) break;
    remaining -= point.normalize("NFD").length;
    offset += point.length;
  }
  return offset;
}

// Common English file vocabulary with indistinguishable spoken spellings.
// This list can veto automatic edits, never introduce a dictionary entry.
const pathHomophones = [
  ["cache", "cash"], ["write", "right"], ["site", "sight", "cite"], ["queue", "cue"],
  ["byte", "bite"], ["pair", "pear", "pare"], ["sync", "sink"], ["serial", "cereal"],
  ["plain", "plane"], ["root", "route"],
];

const fileVerb = "(?:open|read|check|edit|show)";
const fileRequest = new RegExp(`^(?:please +)?${fileVerb}(?: +(?:the +)?file)? +(.+?)[.!?]?$`, "i");
const joinedRequest = new RegExp(`^(${fileVerb})(-?)([a-z0-9][a-z0-9._ -]*[a-z0-9])([.!?]?)$`, "i");

// Keep the number of variants bounded even for deeply nested paths.
function* pathSpellings(term: string) {
  const path = term.replace(/\//g, " slash ");
  const extension = path.slice(path.lastIndexOf(".") + 1);
  const stem = path.slice(0, path.lastIndexOf("."));
  const spoken = stem.replace(/_/g, " underscore ").replace(/\./g, " dot ");
  for (const form of new Set([stem, spoken.replace(/-/g, " dash "), spoken.replace(/-/g, " hyphen ")])) {
    yield form + "." + extension;
    yield form + " dot " + extension;
    if (/^[a-z]{2,4}$/i.test(extension)) {
      yield form + " dot " + extension.split("").join(" ");
    }
  }
}

// A recognizer can join the verb to a directory or flatten the request
// into what could itself be a filename. Offer the whole alternative only
// in a destination that can review it. Never promote it to a direct path.
export function reviewFileRequest(source: string, terms: readonly string[], target: TranscriptTarget): DictationEdit | null {
  if (!terms.length || source.length > 512) return null;
  const match = joinedRequest.exec(source);
  if (!match || !validTranscriptTarget(target)) return null;
  const { value, start, end } = target;
  if ((start && !/\s/.test(value[start - 1])) || (end < value.length && !/[\s.,!?]/.test(value[end]))) return null;

  const [, verb, separator, body, stop] = match;
  const spoken = / slash /i.test(body);
  // In "open-source slash ..." the entire hyphenated directory may be literal.
  if (spoken && separator) return null;
  if (!spoken && !(separator && body.includes("-"))) return null;
  const full = fold(verb + separator + body);
  const wanted = fold(body);
  let path: string | undefined;
  for (const term of terms) {
    const key = fold(term);
    if (key === full || key === wanted) return null;
    if (!dictionaryPath.test(term)) continue;
    const forms = spoken ? pathSpellings(key) : [key.replace(/[\/_]/g, "-")];
    for (const form of forms) {
      if (form === full) return null;
      if (form !== wanted) continue;
      if (path && path !== term) return null;
      path = term;
    }
  }
  if (!path || competingPaths(path, terms).size > 1) return null;
  const initial = !start || /[.!?]\s+$/.test(value.slice(Math.max(0, start - 512), start));
  const action = initial ? verb[0].toUpperCase() + verb.slice(1) : verb;
  return span(source, 0, source, action + " " + path + stop, "en-file-request");
}

/** Flattened filenames can name another file. Only explicit spoken separators
 * in a standalone path or a direct request qualify for automatic formatting. */
function directPath(edit: DictationEdit): boolean {
  if (edit.rule !== "dictionary" || !edit.after.includes("/") || !/ slash /i.test(edit.before)) return false;
  const text = edit.source.trim();
  return text.replace(/[.!?]$/, "") === edit.before || fileRequest.exec(text)?.[1] === edit.before;
}

function competingPaths(path: string, terms: readonly string[]) {
  const file = path.slice(path.lastIndexOf("/") + 1);
  const directory = path.slice(0, -file.length);
  const parts = fold(file).split(/([-_.])/);
  const choices = new Set([path]);
  for (const term of terms) {
    if (!term.startsWith(directory) || term === path) continue;
    const name = term.slice(directory.length);
    if (!/^[a-z0-9]+(?:[-_.][a-z0-9]+)*$/i.test(name)) continue;
    const other = fold(name).split(/([-_.])/);
    if (other.length !== parts.length || other[other.length - 1] !== parts[parts.length - 1]) continue;
    const i = parts.findIndex((part, index) => part !== other[index]);
    if (i < 0 || i % 2 !== 0 || parts.some((part, j) => j !== i && part !== other[j])) continue;
    const similar = parts[i].length >= 2 && parts[i].slice(0, 2) === other[i].slice(0, 2);
    if (similar || pathHomophones.some(group => group.includes(parts[i]) && group.includes(other[i]))) choices.add(term);
  }
  return choices;
}

/** Return full drafts so a writer can see exactly what each choice inserts. */
export function dictatedPathChoices(edit: DictationEdit, terms: readonly string[]): string[] {
  if (edit.rule === "en-file-request") {
    // A hyphen after the verb leaves the following filename ambiguous.
    // Offer its original separators alongside the listed directory spelling.
    const request = joinedRequest.exec(edit.before);
    const path = fileRequest.exec(edit.after)?.[1];
    if (!request?.[2] || !path || !terms.includes(path)) return [];
    return [edit.after.replace(path, request[3]), edit.after];
  }
  if (!directPath(edit) || !terms.includes(edit.after)) return [];
  const choices = competingPaths(edit.after, terms);
  if (choices.size === 1) return [];
  return [...choices].sort().map(path => edit.source.slice(0, edit.start) + path + edit.source.slice(edit.end));
}

export function isDirectDictatedPath(edit: DictationEdit, terms: readonly string[]): boolean {
  return directPath(edit) && terms.includes(edit.after) &&
    !fold(edit.after).split(/[^a-z0-9]+/).some(word => pathHomophones.some(group => group.includes(word))) &&
    !dictatedPathChoices(edit, terms).length;
}

// Review only full letter runs. A short entry must not consume the tail
// of a longer spelling, a spoken filename, or a literal spelling example.
function* spelledTerms(source: string) {
  const runs = /(?:^|\s)([a-z](?:(?:[ -]|\. ?)[a-z]){2,}|[a-z] [a-z]{2,})(?=[.,!?;:]?(?:\s|$))/g;
  for (const match of source.matchAll(runs)) {
    const spoken = match[1];
    const splitPrefix = /^[a-z] [a-z]{2,}$/.test(spoken);
    if (!splitPrefix && !/^[a-z]([ -]|\. ?)[a-z](?:\1[a-z])+$/.test(spoken)) continue;
    const end = match.index! + match[0].length;
    const prefix = source.slice(0, end - spoken.length);
    if (/(?:^|\s)(?:[a-z]\.?|dot|slash|dash|underscore|hyphen)\s+$/.test(prefix) ||
        /^\.?\s+(?:[a-z]\b|dot\b|slash\b|dash\b|underscore\b|hyphen\b)/.test(source.slice(end))) continue;
    yield { spoken, splitPrefix, key: spoken.replace(/[ .-]/g, "") };
  }
}

// A missing doubled letter can also be a real word. Only propose it for
// review beside a different, explicitly listed word in the same list.
function* listSpellings(text: string, terms: readonly string[]) {
  const words = new Set(terms.filter(t => /^[a-z]{4,40}$/i.test(t)).map(fold));
  const candidates = new Set<string>();
  const pairs = /(?:^|\s)([a-z]+)(?=(?:,\s+(?:and\s+)?|\s+and\s+)([a-z]+)(?:[.,!?;:]?(?:\s|$)))/g;
  for (const [, left, right] of text.matchAll(pairs)) {
    if (words.has(left)) candidates.add(right);
    if (words.has(right)) candidates.add(left);
  }
  if (!candidates.size) return;
  for (const term of terms) {
    if (!/^[a-z]{5,40}$/i.test(term)) continue;
    const key = fold(term);
    for (const match of key.matchAll(/([a-z])\1/g)) {
      const short = key.slice(0, match.index) + key.slice(match.index! + 1);
      if (!candidates.has(short) || words.has(short) || !phraseStarts(text, key).next().done) continue;
      yield { short, term };
    }
  }
}

function matchDictionary(source: string, terms: readonly string[]): DictationEdit | null {
  const folded = fold(source);
  const matches: DictationEdit[] = [];
  const keys = new Map<string, string | null>();
  const literalWords = new Set<string>();
  const aliases = new Map<string, string>();
  const destinations = new Set<string>();
  function register(spoken: string, term: string) {
    const key = fold(spoken);
    keys.set(key, keys.has(key) && keys.get(key) !== term ? null : term);
  }
  // A decoder can flatten distinct separators into hyphens. This is a
  // review candidate only for explicit file requests, never ordinary prose.
  const file = fileRequest.exec(source.trim())?.[1];
  const flattened = file && /^[a-z0-9.-]+$/i.test(file) ? file : undefined;
  const reserved = flattened && terms.some(term => fold(term) === fold(flattened));
  const spellings = new Map<string, string | null>();
  for (const raw of terms) {
    const term = raw.normalize();
    // A saved dotted or hyphenated spelling can veto a compact form.
    // Only an unambiguous, letter-only entry can supply the replacement.
    if (/^[a-z](?:[ .-]?[a-z]){2,}\.?$/i.test(term)) {
      const key = fold(term.replace(/[ .-]/g, ""));
      spellings.set(key, spellings.has(key) && spellings.get(key) !== term ? null : term);
    }
    if (spellingArrow.test(term)) {
      const pair = term.split(spellingArrow).map(word => word.trim());
      if (pair.length !== 2) continue;
      const [heard, preferred] = pair;
      if (!spellingPair(heard, preferred)) {
        // Split prefixes such as I OS require the same surrounding-word
        // checks as bare entries. Never accept an ordinary “a message”.
        if (!/^[a-z][A-Z]{2,}$/.test(preferred) || !/^[a-z] [a-z]{2,}$/i.test(heard) ||
            fold(heard.replace(" ", "")) !== fold(preferred)) continue;
        const runs = [...spelledTerms(folded)].filter(run => run.spoken === fold(heard));
        if (runs.length !== 1 || [...phraseStarts(folded, fold(heard))].length !== 1) continue;
      }
      if (heard === preferred) continue;
      register(heard, preferred);
      const key = fold(heard);
      if (aliases.has(key) && aliases.get(key) !== heard) keys.set(key, null);
      aliases.set(key, heard);
      if (key !== fold(preferred)) destinations.add(fold(preferred));
      continue;
    }
    if (dictionaryPath.test(term)) {
      if (flattened && !reserved && term.includes("_") &&
          fold(term.replace(/[\/_]/g, "-")) === fold(flattened)) register(flattened, term);
      for (const form of pathSpellings(term)) register(form, term);
    } else if (/^[a-z0-9]+(?: [a-z0-9]+)+$/i.test(term)) {
      register(term, term);
    } else if (/^[a-z0-9]+$/i.test(term)) {
      // A bare acronym such as REST can also be an ordinary word. Only
      // internal capitals license a preview, but other entries can conflict.
      if (/[a-z][A-Z]/.test(term)) {
        register(term, term);
        const parts = term.split(/(?<=[a-z])(?=[A-Z])/);
        if (parts.every(part => part.length >= 2)) register(parts.join(" "), term);
      } else {
        literalWords.add(term.toLowerCase());
      }
    }
  }
  for (const { short, term } of listSpellings(folded, terms)) {
    if (!aliases.has(short)) register(short, term);
  }
  for (const { spoken, splitPrefix, key } of spelledTerms(folded)) {
    const term = spellings.get(key);
    // A separated prefix is valid for gRPC and iOS, never "a message".
    if (!term || fold(term) !== key || (splitPrefix && !/^[a-z][A-Z]{2,}$/.test(term))) continue;
    register(spoken, term);
  }
  // Protect actual preferred phrases, without reserving each of their
  // component words everywhere else in the draft.
  const protectedText = new Map<string, number[]>();
  for (const key of destinations) {
    protectedText.set(key, [...phraseStarts(folded, key)]);
  }
  for (const [key, term] of keys) {
    for (const start of phraseStarts(folded, key)) {
      const end = start + key.length;
      // A rule may itself shorten a name to part of the original.
      let protectedMatch = false;
      for (const [preferred, offsets] of protectedText) {
        if (term && preferred === fold(term) && preferred.length < key.length) continue;
        if (offsets.some(pos => pos < end && pos + preferred.length > start)) {
          protectedMatch = true;
          break;
        }
      }
      if (protectedMatch) continue;
      if (!term || literalWords.has(key)) return null;
      // A listed path can be a fragment of a longer spoken path or extension.
      if (term.includes("/") && (/(?:^|\s)(?:slash|dot|dash|hyphen|underscore)\s+$/.test(folded.slice(0, start)) ||
          /^\s+(?:slash|dot|dash|hyphen|underscore|[a-z0-9])\b/.test(folded.slice(end)))) return null;
      const before = source.slice(start, end);
      const heard = aliases.get(key);
      // A case mismatch still participates in overlap detection.
      matches.push(span(source, start, before, heard && heard !== before ? before : term, "dictionary"));
    }
  }
  // Keep already-correct phrases in the overlap check. A shorter spelling
  // must never rewrite part of a listed phrase that the speaker got right.
  matches.sort((a, b) => a.start - b.start);
  const corrections = new Set<string>();
  let first: DictationEdit | null = null;
  for (const [i, match] of matches.entries()) {
    if (i && match.start < matches[i - 1].end) return null;
    if (match.before === match.after) continue;
    if (corrections.has(match.after)) return null;
    corrections.add(match.after);
    first ??= match;
  }
  if (!first) return null;
  // Spoken paths still need manual review in a literal sentence.
  if (!dictionaryPath.test(first.after) && /\b(?:literal(?:ly)?|spell(?:ed|ing)?|letter by letter)\b/.test(folded)) return null;
  if (!dictionaryPath.test(first.after) && /\b(?:(?:upper|lower)[ -]?case|all[ -]caps|capitali[sz](?:e[ds]?|ing|ation))\b/.test(folded)) return null;
  // Check the proposed text in context. Adjacent words can turn a safe
  // replacement into the start or end of a different dictionary rule.
  const next = source.slice(0, first.start) + first.after + source.slice(first.end);
  const nextFolded = fold(next);
  const limit = first.start + first.after.length;
  for (const [key, term] of keys) {
    for (const start of phraseStarts(nextFolded, key)) {
      const end = start + key.length;
      if (end <= first.start || start >= limit) continue;
      if (term !== next.slice(start, end)) return null;
    }
  }
  return first;
}
