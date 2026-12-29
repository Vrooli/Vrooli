import { validTranscriptTarget, type TranscriptTarget } from "./transcriptBuffer";

// Never send these fragments to recognition, or retain them as vocabulary.
// Discard the outermost token if the window might have cut through it.
const limit = 512;
function surroundings({ value, start, end }: TranscriptTarget) {
  const left = value.slice(Math.max(0, start - limit), start);
  const right = value.slice(end, end + limit);
  return {
    left: start > limit ? left.replace(/^\S+/, "") : left,
    right: end + limit < value.length ? right.replace(/\S+$/, "") : right,
    selected: value.slice(start, end),
  };
}

// An isolated symbol or the complete object of a direct request. Never
// collapse an arbitrary phrase inside prose, or infer filenames and paths.
const requestObject = /^(?:(?:please )?(?:call|rename|import|return|set|pass|use|check|update|remove|ask|email|message|tell|contact) (?:the )?(?:(?:function|method|variable|class|field|parameter|constant) )?)?([a-z]+(?: [a-z]+){0,9})[.!?]?$/i;
const address = /^(?:please )?(?:ask|call|email|message|tell|contact) [a-z]+[.!?]?$/i;
const symbol = /[a-z][A-Z]|[A-Z][A-Z][a-z]|_/;
const parts = /_|(?<=[a-z])(?=[A-Z])|(?<=[A-Z])(?=[A-Z][a-z])/;
const title = /^[A-Z][a-z]+$/;

function localSpelling(source: string, nearby: string, saved: string[]) {
  const heard = requestObject.exec(source)?.[1];
  if (!heard) return source;
  const key = heard.toLowerCase();
  const name = address.test(source);
  const matches = new Set<string>();
  // Require whole bare tokens or inline code, excluding URLs, email,
  // member access, paths and fragments of longer identifiers.
  for (const match of nearby.matchAll(/(?:^|\s)(`?)([a-zA-Z]{2,}(?:_[a-zA-Z]{2,})*)\1(?:\(\))?(?=[.!?,;:]?(?:\s|$))/g)) {
    const word = match[2];
    if (word.length > 64) continue;
    if (title.test(word) && name && /\w$/.test(nearby.slice(0, match.index).trimEnd()) && word.toLowerCase() === key) {
      matches.add(word);
    }
    if (!symbol.test(word)) continue;
    const words = word.split(parts).map(part => part.toLowerCase());
    if (words.join(" ") === key || word.toLowerCase() === key ||
        (word.includes("_") && word.toLowerCase().replace(/_/g, " underscore ") === key)) {
      matches.add(word);
    }
  }
  if (matches.size !== 1) return source;
  const [word] = matches;
  const compact = (value: string) => value.toLowerCase().replace(/[ _]/g, "");
  if (saved.some(entry => compact(entry) === compact(heard) || compact(entry) === compact(word))) return source;
  const offset = source.lastIndexOf(heard);
  return source.slice(0, offset) + word + source.slice(offset + heard.length);
}

// Unknown title-case starts can be names. Only common grammatical starts
// get lowercased without an explicitly lowercase selection.
const continuation = /^(?:A|An|The|And|But|Or|So|That|This|These|Those|To|In|At|On|For|With|From|We|They|You|It|Is|Are|Was|Were|Have|Has|Had|Can|Could|Should|Would|Will|Please)$/;

/** One local proposal for a short plain English turn. The selected words
 * guide casing and punctuation but cannot supply their own replacement. */
export function contextualProse(source: string, target: TranscriptTarget, terms: readonly string[]): string | null {
  if (!target.value || target.end - target.start > limit || !validTranscriptTarget(target) ||
      source.length > limit || !/^[\p{L}][\p{L}\p{M} ’',-]*[\p{L}\p{M}][.!?]?$/u.test(source) ||
      /\b(?:literal(?:ly)?|spell(?:ed|ing)?|capitalized?|lowercase|uppercase|scratch that)\b/i.test(source)) return null;

  const { left, selected, right } = surroundings(target);
  if (selected && (!selected.trim() || /[\r\n/@`]/.test(selected) || symbol.test(selected))) return null;
  if (/[\p{L}\p{M}\p{N}_]$/u.test(left) && /^[\p{L}\p{M}\p{N}_]/u.test(selected || right)) return null;
  if (selected && /[\p{L}\p{M}\p{N}_]$/u.test(selected) && /^[\p{L}\p{M}\p{N}_]/u.test(right)) return null;
  const line = left.slice(left.lastIndexOf("\n") + 1).trimEnd();
  const following = right.split("\n", 1)[0].trimStart();
  const replacement = selected.trim();
  const nearby = left + "\n" + right;
  const saved = terms.flatMap(term => term.split(/->|→/).map(word => word.trim()));
  let text = localSpelling(source, nearby, saved);

  const first = /^[a-z]+(?=[ ,.!?]|$)/i.exec(text)?.[0];
  if (first && !saved.some(word => word.toLowerCase().split(" ").includes(first.toLowerCase()))) {
    const start = replacement ? /^[A-Z][a-z]/.test(replacement) : !line || /[.!?“]$/.test(line);
    const middle = replacement ? /^[a-z]/.test(replacement) : !start && !/@\S+$/.test(line);
    if (start && /^[a-z]+$/.test(first)) text = first[0].toUpperCase() + text.slice(1);
    if (middle && title.test(first) && (replacement || continuation.test(first)) &&
        !nearby.split(/[^\p{L}]+/u).includes(first)) text = first[0].toLowerCase() + text.slice(1);
  }
  const continues = replacement ? /[a-z]$/.test(replacement) : /^[a-z,;:]/.test(following);
  if (continues) text = text.replace(/[.!?]$/, "");
  return selected.slice(0, selected.length - selected.trimStart().length) + text + selected.slice(selected.trimEnd().length);
}
