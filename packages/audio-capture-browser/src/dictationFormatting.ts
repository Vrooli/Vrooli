import { smallDollarAmount, units, tens, wholeQuantity } from "./englishNumbers";
import { localizedProse } from "./dictationLocale";
import { contextualProse } from "./dictationContext";
import type { TranscriptTarget } from "./transcriptBuffer";
import { type DictationEdit, span, quoted } from "./dictationEdit";
import { suggestDictionaryEdit, reviewFileRequest } from "./dictationDictionary";

export type { DictationEdit } from "./dictationEdit";
export { dictionaryPrompt, dictatedPathChoices, isDirectDictatedPath, suggestDictionaryEdit } from "./dictationDictionary";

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
const requestPrefix = `(?:please )?(?:${meeting}|(?:meet|call) me at|set an alarm for|let['’]s (?:meet|(?:do|have|get|grab) (?:coffee|lunch|dinner|breakfast)) at) `;
const timeValue = /\d{1,2}[. ]?\d{2}|[a-z]+(?:[ -][a-z]+){1,2}?/.source;
const schedule = new RegExp(String.raw`^(${requestPrefix})(${timeValue})( [ap]m)?[.!]?\r?$`, "gim");

// Only the speaker's explicit correction can replace a complete time.
// Keep the final period marker verbatim and never infer a missing AM/PM.
const repairValue = String.raw`(?:${timeValue}|\d{1,2}:\d{2})`;
const repairWords = /(?:sorry|i mean|make that|actually|scratch that|never mind)/.source;
const repairCue = String.raw`[,.]? +${repairWords}[,.]? +`;
const repairPattern = new RegExp(String.raw`(?<=\S)${repairCue}`, "gi");
const competingCorrection = new RegExp(String.raw`\b${repairWords}\b`, "i");

// Whisper can split a correction immediately before or after its cue.
// Keep UTF-16 offsets identical, including CRLF and any indentation, so
// approval and undo always use the original transcript.
function repairLine(source: string): string {
  const at = source.search(/[\r\n]/);
  if (at < 0) return source;
  const line = source.replace(/\r?\n[ \t]*/, gap => " ".repeat(gap.length));
  if (/[\r\n]/.test(line)) return "";
  const [cue] = line.matchAll(repairPattern);
  return cue && at >= cue.index! && at < cue.index! + cue[0].length ? line : "";
}

const timeOrHour = String.raw`(?:${repairValue}|[a-z]+|\d{1,2})`;
const scheduleRepair = new RegExp(
  String.raw`^(${requestPrefix})(${timeOrHour})( [ap]m)?${repairCue}(${timeOrHour})( [ap]m)?[.!]?$`, "i",
);

function hourOnly(text: string) {
  const value = /^\d{1,2}$/.test(text) ? Number(text) : units.indexOf(text.toLowerCase());
  return value >= 1 && value <= 12 ? value : null;
}

const weekday = /Monday|Tuesday|Wednesday|Thursday|Friday|Saturday|Sunday/.source;
const weekdayRepair = new RegExp(
  String.raw`^((?:please )?(?:${meeting}|(?:meet me|let['’]s meet|call me) on) )((${weekday})${repairCue}(${weekday}))(?: at (${timeOrHour})( [ap]m)?)?[.!]?$`, "i",
);

// Keep any trailing time verbatim.
function correctedWeekday(source: string): DictationEdit | null {
  const match = weekdayRepair.exec(repairLine(source));
  if (!match) return null;
  const [, prefix, phrase, first, last, time, period] = match;
  if (first.toLowerCase() === last.toLowerCase()) return null;
  if (time && !clock(time.replace(":", ""), Boolean(period)) && !hourOnly(time) &&
      (period || !/^(?:noon|midnight)$/i.test(time))) return null;
  const before = source.slice(prefix.length, prefix.length + phrase.length);
  return span(source, prefix.length, before, last[0].toUpperCase() + last.slice(1).toLowerCase(), "en-weekday-repair");
}

function correctedTime(source: string): DictationEdit | null {
  const match = scheduleRepair.exec(source);
  if (!match) return null;
  const [, prefix, original, period, replacement, finalPeriod] = match;
  if (period && !finalPeriod) return null;
  const from = clock(original.replace(":", ""), Boolean(period)) ?? hourOnly(original);
  const to = clock(replacement.replace(":", ""), Boolean(finalPeriod)) ?? hourOnly(replacement);
  if (typeof from !== typeof to) return null;
  if (!from || !to || (from === to && period?.toLowerCase() === finalPeriod?.toLowerCase())) return null;
  const before = source.slice(prefix.length).replace(/[.!]$/, "");
  return span(source, prefix.length, before, (typeof to === "number" ? replacement : to) + (finalPeriod ?? ""), "en-scheduled-time");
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
  if (competingCorrection.test(source)) return null;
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

export type DictationLayout = "plain" | "layout" | "email" | "message";

function capitalize(text: string) {
  // Leave mixed-case names like iOS and identifiers like my_Flag intact.
  return text.replace(/^[a-z](?=[a-z']*[.!?,;:]?(?:\s|$))/, first => first.toUpperCase());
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

const marks = new Map([
  ["comma", ","], ["period", "."], ["full stop", "."], ["colon", ":"], ["semicolon", ";"],
  ["question mark", "?"], ["exclamation mark", "!"], ["exclamation point", "!"],
  ["em dash", " —"], ["new line", "\n"], ["new paragraph", "\n\n"],
]);

const markCue = new RegExp(`(?:^|(?<=\\S)[ \\t]+)(${[...marks.keys()].join("|")})[.!?,]?(?=[ \\t]|$)`, "gi");

// Message mode only proposes a draft. A comma or sentence boundary may
// change the meaning even when the writer asked for spoken punctuation.
function message(source: string): string | null {
  if (/[\r\n]/.test(source) || source.trim() !== source) return null;
  let text = "";
  let end = 0;
  for (const match of source.matchAll(markCue)) {
    if (match.index === 0) return null;
    const part = source.slice(end, match.index);
    const mark = marks.get(match[1].toLowerCase())!;
    end = match.index! + match[0].length;
    if (/\b(?:a|the|this|that|type|say|write|literal|word|phrase|trial|time|grace|probation)\s*$/i.test(part) ||
        (/\d$/.test(part) && /^\s+\d/.test(source.slice(end)))) return null;
    if (mark.startsWith("\n")) {
      if ((!text && !part.trim()) || end === source.length) return null;
    } else if (!part.trim() || /[.!?,;:]$/.test(part)) return null;
    text += part + mark;
  }
  text += source.slice(end);
  // No forced period on chat fragments. Preserve mixed-case names, amounts
  // and technical tokens. Only a simple direct question gets an inferred mark.
  return text.split(/(\n+|(?<=[.!?]) +)/).map(part => {
    const line = capitalize(part.trimStart());
    return directQuestion.test(line) ? line.replace(/\.?$/, "?") : line || part;
  }).join("");
}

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
  if (mode === "plain" || quoted.test(source)) return null;
  if (mode === "message") {
    const after = message(source);
    return after && after !== source ? span(source, 0, source, after, "en-message") : null;
  }
  const email = mode === "email";
  // Removing spaces around punctuation must not silently join two values.
  if (/\d\s+[.,]\d/.test(source)) return null;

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
export function applyDictationEdit(source: string, edit: DictationEdit, terms: readonly string[] = [], locale = "en", target?: TranscriptTarget): string | null {
  if (source !== edit.source) return null;
  const current = edit.rule === "locale" || edit.rule === "context" || edit.rule === "en-file-request"
    ? suggestDictationEdit(source, terms, locale, target)
    : edit.rule === "en-leading-hesitation" ? tidyHesitation(source)
    : edit.rule === "en-restart" ? correctedRestart(source)
    : edit.rule === "en-weekday-repair" ? correctedWeekday(source)
    : edit.rule === "en-scheduled-time" ? suggestTime(source)
    : edit.rule === "en-quantity-repair" ? suggestQuantityRepair(source)
    : edit.rule === "en-explicit-spelling" ? suggestExplicitSpelling(source)
    : edit.rule === "dictionary" ? suggestDictionaryEdit(source, terms)
    : structureDictation(source, edit.rule === "en-email" ? "email" : edit.rule === "en-message" ? "message" : "layout");
  if (!current || current.rule !== edit.rule || current.start !== edit.start || current.end !== edit.end ||
      current.before !== edit.before || current.after !== edit.after) return null;
  return source.slice(0, current.start) + current.after + source.slice(current.end);
}

// A repeated clause gives both sides of a correction. Require one changed
// word after the same opening, with no other cue or change in polarity.
// Never apply a restart automatically, even with automatic layout enabled.
function correctedRestart(source: string): DictationEdit | null {
  if (source.length > 4096 || quoted.test(source) ||
      /\b(?:if|unless|or|either|might|maybe|possibly|whether|said|says|quote|literal|spell)\b/i.test(source)) return null;
  const [cue, extra] = repairLine(source).matchAll(repairPattern);
  if (!cue || extra) return null;
  const earlier = source.slice(0, cue.index);
  const first = /(?:^|[.!?] +)([\p{L}’'-]+(?: [\p{L}’'-]+){2,31})$/u.exec(earlier)?.[1];
  const last = source.slice(cue.index! + cue[0].length);
  if (!first || !/^[\p{L}’'-]+(?: [\p{L}’'-]+){2,31}[.!]?$/u.test(last)) return null;
  const words = first.split(" ");
  const next = last.replace(/[.!]$/, "").split(" ");
  if (words.length !== next.length || words[0].toLowerCase() !== next[0].toLowerCase()) return null;
  const changed = words.findIndex((word, i) => i > 0 && word !== next[i]);
  if (changed < 0 || words.slice(changed + 1).join(" ") !== next.slice(changed + 1).join(" ")) return null;
  const protectedWord = /^(?:no|not|never|without|only|can|cannot|could|must|should|would|may|will|do|did|don't|won't|can't)$/i;
  if ([words[changed], next[changed]].some(word => !/^(?:\p{Lu}\p{Ll}+|\p{Ll}{2,})$/u.test(word) || protectedWord.test(word))) return null;
  const start = earlier.length - first.length;
  return span(source, start, source.slice(start), words[0] + last.slice(next[0].length), "en-restart");
}

const quantity = /(?:[a-z]+(?:[ -][a-z]+)?|\d{1,2})/.source;
const quantityRepair = new RegExp(String.raw`^(${quantity}) ([a-z]+s)${repairCue}(${quantity}) \2[.,]$`, "i");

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
  if (quoted.test(context) || /\b(?:said|says|quote)\b/i.test(context) || competingCorrection.test(context)) return null;
  const before = source.slice(start);
  // Separate decodes may end the cue with a period or leave a final
  // comma. Only propose a complete request ending in the repeated unit.
  const match = quantityRepair.exec(repairLine(before));
  if (!match) return null;
  const [, first, unit, last] = match;
  const from = wholeQuantity(first);
  const to = wholeQuantity(last);
  if (from === null || to === null || from === to || from === 1 || to === 1) return null;
  return span(source, start, before, last.toLowerCase() + " " + unit + ".", "en-quantity-repair");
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

export function suggestDictationEdit(source: string, terms: readonly string[] = [], locale = "en", target?: TranscriptTarget): DictationEdit | null {
  const english = locale === "en" || locale.startsWith("en-");
  if (english) {
    const edit = suggestExplicitSpelling(source) ?? correctedRestart(source) ?? suggestQuantityRepair(source) ?? correctedWeekday(source) ?? suggestTime(source);
    if (edit) return edit;
  }
  const dictionary = suggestDictionaryEdit(source, terms);
  if (dictionary) return dictionary;
  if (english && target) {
    const request = reviewFileRequest(source, terms, target);
    if (request) return request;
  }
  const after = locale !== "en" && localizedProse(source, locale, terms);
  if (after && after !== source) return span(source, 0, source, after, "locale");
  // A leading hesitation has its own reversible cleanup in the editor.
  const local = english && target && !quoted.test(source) && !tidyHesitation(source) && contextualProse(source, target, terms);
  return local && local !== source ? span(source, 0, source, local, "context") : null;
}
