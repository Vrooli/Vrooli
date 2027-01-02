const WORD = /[\p{L}\p{N}\p{M}_]/u;
const ELLIPSIS = "…";
const CONTEXT_LIMIT = 55;

function isHigh(code: number) {
  return code >= 0xd800 && code <= 0xdbff;
}
function isLow(code: number) {
  return code >= 0xdc00 && code <= 0xdfff;
}
function stepBack(text: string, i: number) {
  if (i <= 0) return 0;
  const prev = i - 1;
  if (isLow(text.charCodeAt(prev)) && prev > 0) {
    const before = prev - 1;
    if (isHigh(text.charCodeAt(before))) return before;
  }
  return prev;
}
function stepForward(text: string, i: number) {
  if (i >= text.length) return text.length;
  if (isHigh(text.charCodeAt(i)) && i + 1 < text.length) {
    if (isLow(text.charCodeAt(i + 1))) return i + 2;
  }
  return i + 1;
}
function snapBoundary(text: string, i: number) {
  if (i > 0 && i < text.length && isLow(text.charCodeAt(i))) {
    if (isHigh(text.charCodeAt(i - 1))) return i - 1;
  }
  return i;
}
function takeBack(text: string, end: number, limit: number) {
  let i = end;
  let count = 0;
  while (i > 0 && count < limit) {
    i = stepBack(text, i);
    count++;
  }
  return i;
}
function takeForward(text: string, start: number, limit: number) {
  let i = start;
  let count = 0;
  while (i < text.length && count < limit) {
    i = stepForward(text, i);
    count++;
  }
  return i;
}
function isWordAt(text: string, i: number) {
  if (i < 0 || i >= text.length) return false;
  const code = text.codePointAt(i);
  return code !== undefined && WORD.test(String.fromCodePoint(code));
}
function insideWord(text: string, i: number) {
  return (
    i > 0 &&
    i < text.length &&
    isWordAt(text, stepBack(text, i)) &&
    isWordAt(text, i)
  );
}
function beforeContext(text: string, end: number, limit: number) {
  if (end <= 0) return "";
  const limitStart = takeBack(text, end, limit);
  if (limitStart <= 0) return text.slice(0, end);
  let start = limitStart;
  while (start < end && insideWord(text, start)) {
    start = stepForward(text, start);
  }
  if (start >= end) start = limitStart;
  const context = text.slice(start, end).trimStart();
  return context ? ELLIPSIS + context : "";
}
function afterContext(text: string, start: number, limit: number) {
  if (start >= text.length) return "";
  const limitEnd = takeForward(text, start, limit);
  if (limitEnd >= text.length) return text.slice(start);
  let end = limitEnd;
  while (end > start && insideWord(text, end)) {
    end = stepBack(text, end);
  }
  if (end <= start) end = limitEnd;
  const context = text.slice(start, end).trimEnd();
  return context ? context + ELLIPSIS : "";
}
export function findingContext(
  text: string,
  offset: number,
  quote: string,
  limit = CONTEXT_LIMIT,
) {
  const start = snapBoundary(
    text,
    Math.max(0, Math.min(text.length, offset)),
  );
  const rawEnd = Math.max(0, Math.min(text.length, offset + quote.length));
  let end = snapBoundary(text, rawEnd);
  if (rawEnd < text.length && isLow(text.charCodeAt(rawEnd))) end = rawEnd + 1;
  return {
    before: beforeContext(text, start, limit),
    after: afterContext(text, end, limit),
  };
}
