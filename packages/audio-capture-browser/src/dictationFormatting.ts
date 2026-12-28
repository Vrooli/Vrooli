import { smallDollarAmount, units, tens, wholeQuantity } from "./englishNumbers";

/** UTF-16 spans in the original draft. Keep these in memory only. */
export interface DictationEdit {
  readonly source: string;
  readonly start: number;
  readonly end: number;
  readonly before: string;
  readonly after: string;
  readonly rule: "en-leading-hesitation" | "en-scheduled-time" | "en-weekday-repair" | "en-list" | "en-item-list" | "en-paragraphs" | "en-email" | "en-quantity-repair" | "dictionary" | "en-explicit-spelling";
}

function span(source: string, start: number, before: string, after: string, rule: DictationEdit["rule"]): DictationEdit {
  return { source, start, end: start + before.length, before, after, rule };
}

export function tidyHesitation(source: string): DictationEdit | null {
  const match = /^(?:[Uu]m+|[Uu]h+),[ \t]+(?=\S)/u.exec(source);
  return match ? span(source, 0, match[0], "", "en-leading-hesitation") : null;
}

function clock(value: string, hasPeriod: boolean): string | null {
  const digits = /^(\d{1,2})[. ]?(\d{2})$/.exec(value);
  let hour: number;
  let minute: number;
  if (digits) {
    hour = Number(digits[1]);
    minute = Number(digits[2]);
  } else {
    const [h, m, u, extra] = value.toLowerCase().split(/[ -]/);
    hour = units.indexOf(h);
    if (extra || hour < 1 || hour > 12) return null;
    const ones = units.indexOf(u);
    const tensValue = tens.indexOf(m);
    if (!u && units.indexOf(m) >= 10) minute = units.indexOf(m);
    else if (m === "oh" && ones > 0 && ones < 10) minute = ones;
    else if (tensValue >= 2 && (!u || (ones > 0 && ones < 10))) minute = tensValue * 10 + (u ? ones : 0);
    else return null;
  }
  if (hour < 1 || hour > (hasPeriod ? 12 : 23) || minute > 59) return null;
  return String(hour) + ":" + String(minute).padStart(2, "0");
}

// A proposal for one complete line only. Never automatically rewrite a number.
// Reject quote/code contexts and competing interpretations across lines.
const meeting = /(?:move|reschedule|schedule) (?:my|the) (?:appointment|meeting) (?:to|for)/.source;
const requestPrefix = `(?:please )?(?:${meeting}|(?:meet|call) me at|set an alarm for) `;
const timeValue = /\d{1,2}[. ]?\d{2}|[a-z]+(?:[ -][a-z]+){1,2}?/.source;
const schedule = new RegExp(String.raw`^(${requestPrefix})(${timeValue})( [ap]m)?[.!]?\r?$`, "gim");

// Only the speaker's explicit correction can replace a complete time.
// Keep the final period marker verbatim and never infer a missing AM/PM.
const repairValue = String.raw`(?:${timeValue}|\d{1,2}:\d{2})`;
const repairCue = /[,.]? +(?:sorry|i mean|make that)[,.]? +/.source;
const scheduleRepair = new RegExp(
  String.raw`^(${requestPrefix})(${repairValue})( [ap]m)?${repairCue}(${repairValue})( [ap]m)?[.!]?$`, "i",
);

const weekday = /Monday|Tuesday|Wednesday|Thursday|Friday|Saturday|Sunday/.source;
const weekdayRepair = new RegExp(
  String.raw`^((?:please )?(?:${meeting}|(?:meet me|let['’]s meet|call me) on) )((${weekday})${repairCue}(${weekday}))(?: at (${repairValue}|[a-z]+|\d{1,2})( [ap]m)?)?[.!]?$`, "i",
);

// A single ASR line break counts as one space. Keep any trailing time verbatim.
function correctedWeekday(source: string): DictationEdit | null {
  const match = weekdayRepair.exec(source.replace("\n", " "));
  if (!match) return null;
  const [, prefix, phrase, first, last, time, period] = match;
  if (first.toLowerCase() === last.toLowerCase()) return null;
  if (time && !clock(time.replace(":", ""), Boolean(period))) {
    const hour = /^\d+$/.test(time) ? Number(time) : units.indexOf(time.toLowerCase());
    if (hour < 1 || hour > 12) return null;
  }
  const before = source.slice(prefix.length, prefix.length + phrase.length);
  return span(source, prefix.length, before, last[0].toUpperCase() + last.slice(1).toLowerCase(), "en-weekday-repair");
}

function correctedTime(source: string): DictationEdit | null {
  const match = scheduleRepair.exec(source);
  if (!match) return null;
  const [, prefix, original, period, replacement, finalPeriod] = match;
  if (period && !finalPeriod) return null;
  const from = clock(original.replace(":", ""), Boolean(period));
  const to = clock(replacement.replace(":", ""), Boolean(finalPeriod));
  if (!from || !to || (from === to && period?.toLowerCase() === finalPeriod?.toLowerCase())) return null;
  const before = source.slice(prefix.length).replace(/[.!]$/, "");
  return span(source, prefix.length, before, to + (finalPeriod ?? ""), "en-scheduled-time");
}

// ASR can wrap an alternative or a correction onto its own line. A second
// time need not repeat the scheduling verb to make the proposal ambiguous.
function hasOtherTime(text: string): boolean {
  if (/\b\d{1,2}[:.]\d{2}\b|\b\d{1,2} ?[ap]\.?m\b/i.test(text)) return true;
  for (const match of text.matchAll(/\b\d{1,2} ?\d{2}\b/g)) {
    if (clock(match[0], false)) return true;
  }
  const words = text.toLowerCase().split(/[^a-z]+/);
  return words.some((word, i) => {
    const hour = units.indexOf(word);
    if (hour < 1 || hour > 12) return false;
    return clock(words.slice(i, i + 2).join(" "), false) !== null ||
      clock(words.slice(i, i + 3).join(" "), false) !== null;
  });
}

export function suggestTime(source: string): DictationEdit | null {
  if (/["“”‘`]|(?:^|\s)'|^[ \t]*~~~/m.test(source)) return null;
  const repair = correctedTime(source);
  if (repair) return repair;
  let result: DictationEdit | null = null;
  for (const match of source.matchAll(schedule)) {
    if (result) return null;
    const after = clock(match[2], Boolean(match[3]));
    if (!after || hasOtherTime(source.slice(0, match.index)) ||
        hasOtherTime(source.slice(match.index! + match[0].length))) return null;
    result = span(source, match.index! + match[1].length, match[2], after, "en-scheduled-time");
  }
  return result;
}

export type DictationLayout = "plain" | "layout" | "email";

function capitalize(text: string) {
  // Leave mixed-case names like iOS and identifiers like my_Flag intact.
  return text.replace(/^[a-z](?=[a-z']*(?:\s|[.!?,]|$))/, first => first.toUpperCase());
}

const ordinals = "first second third fourth fifth sixth seventh eighth ninth tenth".split(" ");

const marker = new RegExp("(^|[,.!?] +)(" + ordinals.join("|") + "),? +", "gi");
const embeddedMarker = new RegExp("\\b(?:" + ordinals.join("|") + "), ", "i");

const listCue = /^(numbered|bullet(?:ed)?) list[.,:]? +/i;

// Item cues can also be ordinary prose. Require explicit layout mode in
// Studio and decline mixed ordinals, literal references and empty items.
function itemParts(body: string): string[] | null {
  if (body.search(marker) >= 0 || /\b(?:a|the|this|that|each|another|my|our|your|any|every|say|type|write|literal) new item\b/i.test(body)) return null;
  const items = body.split(/,? +new item[.,:]? +/i);
  if (items.length < 2 || items.length > ordinals.length ||
      items.some(item => !item.trim() || /\bnew items?\b|\bnew paragraph\b/i.test(item))) return null;
  return items;
}

function ordinalParts(body: string): string[] | null {
  const markers = Array.from(body.matchAll(marker));
  if (markers.length < 2 || markers.length > ordinals.length || markers[0].index !== 0) return null;
  const lines: string[] = [];
  for (const [index, match] of markers.entries()) {
    if (match[2].toLowerCase() !== ordinals[index]) return null;
    const next = markers[index + 1];
    const end = next ? next.index! + (next[1].startsWith(",") ? 0 : 1) : body.length;
    const item = body.slice(match.index! + match[0].length, end).trim();
    if (!item || embeddedMarker.test(item) || /[.!?] +[a-z]+, /i.test(item)) return null;
    lines.push(item);
  }
  return lines;
}

// Only explicit item and email layouts infer a missing question mark.
// Leave compound sentences, abbreviations and emphatic punctuation intact.
const directQuestion = /^(?:(?:can|could|would|will|should|do|did|are) (?:you|we)|(?:where|when|why|how|what|who) (?:is|are|do|does|did|can|will|has)|(?:where|when|how|what|who)['’]s) [^.!?;:,]+\.?$/i;

function paragraph(text: string, email: boolean, inferQuestion = email) {
  let body = capitalize(text);
  if (inferQuestion && directQuestion.test(body)) return body.replace(/\.?$/, "?");
  // Only a complete, unqualified dollar total can be rendered as currency.
  const amount = email && /^The total is ([a-z]+ dollars?)\.?$/i.exec(text);
  if (amount) {
    const n = smallDollarAmount(amount[1]);
    if (n !== null) body = "The total is $" + n;
  }
  return /[.!?]$/.test(body) ? body : body + ".";
}

// Consume the longest closing before checking the name. A combined pattern
// can backtrack and sign an unfinished "Best regards" as "regards".
function emailSignature(text: string): string | null {
  const closing = /^(thanks(?: so much| again)?|thank you(?: very much)?|(?:best |kind |warm )?regards|best wishes|best|sincerely)(?=[,. ]|$)/i.exec(text);
  if (!closing) return null;
  const suffix = text.slice(closing[0].length);
  const signature = /^[,.]? ([\p{Lu}\p{Lt}\p{Lo}][\p{L}\p{M}’'-]*(?: [\p{Lu}\p{Lt}\p{Lo}][\p{L}\p{M}’'-]*)?)\.?$/u.exec(suffix);
  if (!signature || /^(?:for|to|in|of|everyone|both|all|again|team)\b/i.test(signature[1])) return null;
  return capitalize(closing[0]) + ",\n" + signature[1];
}

function paragraphs(source: string, email: boolean) {
  if (/\b(?:a|the|this|that|type|say|write|literal|does|phrase|word) new paragraph\b/i.test(source)) return null;
  const parts = source.split(/(?<=\S)[ \t]+new paragraph[,.]?[ \t]+/i).map(p => p.replace(/,$/, ""));
  if (parts.length < 2 || parts.some(p => !p.trim() || /\bnew paragraph\b/i.test(p))) return null;
  if (!email) return parts.map(p => paragraph(p, false)).join("\n\n");
  const greeting = /^((?:hi|hello|dear),? [\p{L}’'-]+(?: [\p{L}’'-]+)?)[,.]?$/iu.exec(parts[0]);
  const signature = emailSignature(parts[parts.length - 1]);
  if (parts.length < 3 || !greeting || !signature) return null;
  return [capitalize(greeting[1].replace(", ", " ")) + ",", ...parts.slice(1, -1).map(p => paragraph(p, true)),
    signature].join("\n\n");
}

/** English layout cues are inert unless explicitly enabled for a manual turn. */
export function structureDictation(source: string, mode: DictationLayout): DictationEdit | null {
  if (mode === "plain" || /["“”‘`]|(?:^|\s)'/.test(source)) return null;
  const email = mode === "email";

  const input = source.replace(/\r?\n/g, " ").replace(/[ \t]+/g, " ").replace(/ +([.,!?])/g, "$1");
  const list = !email && listCue.exec(input);
  // Whisper may wrap a segment inside a phrase. Only join soft wraps in a
  // recognized list or email. Preserve existing blank lines and generic prose.
  if (/\r?\n[ \t]*\r?\n/.test(source) || (!email && !list && /[\r\n]/.test(source))) return null;
  if (list) {
    const body = input.slice(list[0].length);
    const itemCue = /\bnew item\b/i.test(body);
    const items = itemCue ? itemParts(body) : ordinalParts(body);
    if (!items) return null;
    const numbered = list[1].toLowerCase() === "numbered";
    const after = items.map((item, i) => (numbered ? `${i + 1}. ` : "- ") + paragraph(item, false, itemCue)).join("\n");
    return span(source, 0, source, after, itemCue ? "en-item-list" : "en-list");
  }
  const after = paragraphs(input, email);
  return after ? span(source, 0, source, after, email ? "en-email" : "en-paragraphs") : null;
}

/** Recompute the edit so a stale target or modified suggestion cannot change the draft. */
export function applyDictationEdit(source: string, edit: DictationEdit, terms: readonly string[] = []): string | null {
  if (source !== edit.source) return null;
  const current = edit.rule === "en-leading-hesitation" ? tidyHesitation(source)
    : edit.rule === "en-weekday-repair" ? correctedWeekday(source)
    : edit.rule === "en-scheduled-time" ? suggestTime(source)
    : edit.rule === "en-quantity-repair" ? suggestQuantityRepair(source)
    : edit.rule === "en-explicit-spelling" ? suggestExplicitSpelling(source)
    : edit.rule === "dictionary" ? suggestDictionaryEdit(source, terms)
    : structureDictation(source, edit.rule === "en-email" ? "email" : "layout");
  if (!current || current.rule !== edit.rule || current.start !== edit.start || current.end !== edit.end ||
      current.before !== edit.before || current.after !== edit.after) return null;
  return source.slice(0, current.start) + current.after + source.slice(current.end);
}

/** Review only. Preserve the verb, qualifiers and polarity verbatim. */
export function suggestQuantityRepair(source: string): DictationEdit | null {
  // Limit proposals to direct requests. Reported speech and alternatives
  // can contain exactly the same repair cue without changing the request.
  const requests = /(?:^|[.!?] +)(?:(?:please )?(?:do not |don['’]t )?(?:order|ship|send|deliver|reserve|book|bring|add|remove|print|buy|pack|schedule|prepare|save|use)|(?:we|i) need) /gi;
  // Adjacent decodes can repeat the request with a different noun or
  // number. Do not leave a competing instruction in the earlier text.
  const request = requests.exec(source);
  if (!request || requests.test(source)) return null;
  const start = request.index + request[0].length;
  // Earlier prose is outside the editable span. Decline quoted examples,
  // reported instructions and competing corrections in the same draft.
  const context = source.slice(0, start);
  if (/["“”‘`]|(?:^|\s)'|\b(?:said|says|quote|sorry|i mean|make that)\b/i.test(context)) return null;
  const before = source.slice(start);
  // Separate decodes may end the cue with a period or leave a final
  // comma. Only propose a complete request ending in the repeated unit.
  const match = /^([a-z]+(?:[ -][a-z]+)?|\d{1,2}) ([a-z]+s)[.,]? (?:sorry|i mean|make that)[.,]? ([a-z]+(?:[ -][a-z]+)?|\d{1,2}) \2[.,]$/i.exec(before);
  if (!match) return null;
  const [, first, unit, last] = match;
  const from = wholeQuantity(first);
  const to = wholeQuantity(last);
  if (from === null || to === null || from === to || from === 1 || to === 1) return null;
  return span(source, start, before, last.toLowerCase() + " " + unit + ".", "en-quantity-repair");
}

const spellingArrow = /->|→/u;

function spellingPhrase(value: string): boolean {
  return value.split(" ").every(word => /^\p{L}[\p{L}\p{M}’'-]*\p{L}$/u.test(word));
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
  if (source.length > 4096 || /["“”‘«»「」『』`]|(?:^|[^\p{L}\p{N}])['’]/u.test(source)) return null;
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

const fileRequest = /^(?:please +)?(?:open|read|check|edit|show)(?: +(?:the +)?file)? +(.+?)[.!?]?$/i;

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

/** Return complete, selectable drafts only for competing saved paths.
 * Keep directory, extension and separators fixed. Vary one name component. */
export function dictatedPathChoices(edit: DictationEdit, terms: readonly string[]): string[] {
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
      if (!pair.every(spellingPhrase)) {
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
      // Keep the number of variants bounded even for deeply nested paths.
      if (flattened && !reserved && term.includes("_") &&
          fold(term.replace(/[\/_]/g, "-")) === fold(flattened)) register(flattened, term);
      const path = term.replace(/\//g, " slash ");
      const extension = path.slice(path.lastIndexOf(".") + 1);
      const stem = path.slice(0, path.lastIndexOf("."));
      const spoken = stem.replace(/_/g, " underscore ").replace(/\./g, " dot ");
      for (const form of new Set([stem, spoken.replace(/-/g, " dash "), spoken.replace(/-/g, " hyphen ")])) {
        register(form + "." + extension, term);
        register(form + " dot " + extension, term);
        if (/^[a-z]{2,4}$/i.test(extension)) {
          register(form + " dot " + extension.split("").join(" "), term);
        }
      }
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

/** Preview only. Preserve the dictated letters so the proposal is auditable. */
export function suggestExplicitSpelling(source: string): DictationEdit | null {
  if (/["“”‘’`]|(?:^|\s)'/u.test(source)) return null;
  const matches = source.matchAll(/(?:^|\s)([A-Z][a-z]{1,39})(?=,? [Ss]pelled ([A-Za-z](?:-[A-Za-z]){1,39})(?:[.!?](?=\s|$)|$))/gu);
  const first = matches.next().value;
  if (!first || !matches.next().done || first.index === undefined) return null;
  const [, before, letters] = first;
  const after = letters[0].toUpperCase() + letters.slice(1).replace(/-/g, "").toLowerCase();
  if (before === after) return null;
  return span(source, first.index + first[0].length - before.length, before, after, "en-explicit-spelling");
}

export function suggestDictationEdit(source: string, terms: readonly string[] = []): DictationEdit | null {
  return suggestExplicitSpelling(source) ?? suggestQuantityRepair(source) ?? correctedWeekday(source) ?? suggestTime(source) ?? suggestDictionaryEdit(source, terms);
}
