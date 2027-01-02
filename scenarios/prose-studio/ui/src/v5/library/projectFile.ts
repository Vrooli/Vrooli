import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";

const projectSchema = "prose-studio/project-v1";
const encoder = new TextEncoder();
const topFields = ["schema", "title", "format", "artwork", "pieces"] as const;
const pieceFields = ["title", "format", "text", "brief", "source"] as const;
const maxPieces = 1000;
const maxJsonDepth = 32;

export type ProjectFilePiece = {
  title: string;
  format: string;
  text: string;
  brief?: string;
  source?: string;
};

export type ProjectFile = {
  schema: "prose-studio/project-v1";
  title: string;
  format: string;
  artwork?: string;
  pieces: ProjectFilePiece[];
};

export const maxProjectFileBytes = 1 << 20;

function invalid(): never {
  throw new Error(i18n.t(strings.studioShelf.projectFileInvalid));
}

function tooLarge(): never {
  throw new Error(i18n.t(strings.studioShelf.projectFileTooLarge));
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function rejectExtraFields(
  value: Record<string, unknown>,
  allowed: readonly string[],
) {
  for (const key of Object.keys(value)) {
    if (!allowed.includes(key)) invalid();
  }
}

function isHighSurrogate(code: number): boolean {
  return code >= 0xd800 && code <= 0xdbff;
}

function isLowSurrogate(code: number): boolean {
  return code >= 0xdc00 && code <= 0xdfff;
}

function hasUnpairedSurrogate(value: string): boolean {
  let index = 0;
  while (index < value.length) {
    const code = value.charCodeAt(index);
    if (isHighSurrogate(code)) {
      if (!isLowSurrogate(value.charCodeAt(index + 1))) return true;
      index += 2;
    } else if (isLowSurrogate(code)) {
      return true;
    } else {
      index += 1;
    }
  }
  return false;
}

function checkSurrogates(value: string) {
  if (hasUnpairedSurrogate(value)) invalid();
}

function requiredText(value: unknown): string {
  if (typeof value !== "string" || !value.trim()) invalid();
  checkSurrogates(value);
  return value;
}

function verbatimText(value: unknown): string {
  if (typeof value !== "string") invalid();
  checkSurrogates(value);
  return value;
}

function optionalText(value: unknown): string | undefined {
  if (value === undefined) return undefined;
  if (typeof value !== "string") invalid();
  checkSurrogates(value);
  return value;
}

function validatePieces(value: unknown): ProjectFilePiece[] {
  if (!Array.isArray(value) || !value.length || value.length > maxPieces) {
    invalid();
  }
  const pieces: ProjectFilePiece[] = [];
  for (const item of value as unknown[]) {
    pieces.push(validatePiece(item));
  }
  return pieces;
}

function validatePiece(value: unknown): ProjectFilePiece {
  if (!isRecord(value)) invalid();
  rejectExtraFields(value, pieceFields);
  const piece: ProjectFilePiece = {
    title: requiredText(value.title),
    format: requiredText(value.format),
    text: verbatimText(value.text),
  };
  const brief = optionalText(value.brief);
  if (brief !== undefined) piece.brief = brief;
  const source = optionalText(value.source);
  if (source !== undefined) piece.source = source;
  return piece;
}

function validateProjectFile(value: unknown): ProjectFile {
  if (!isRecord(value)) invalid();
  rejectExtraFields(value, topFields);
  if (value.schema !== projectSchema) invalid();
  const artwork = optionalText(value.artwork);
  return {
    schema: projectSchema,
    title: requiredText(value.title),
    format: requiredText(value.format),
    ...(artwork === undefined ? {} : { artwork }),
    pieces: validatePieces(value.pieces),
  };
}

function checkSize(raw: string) {
  if (encoder.encode(raw).byteLength > maxProjectFileBytes) tooLarge();
}

const escapeChars: Record<string, string> = {
  '"': '"',
  "\\": "\\",
  "/": "/",
  b: "\b",
  f: "\f",
  n: "\n",
  r: "\r",
  t: "\t",
};

type ParserState = {
  content: string;
  index: number;
};

function readHexEscape(state: ParserState): string {
  const hex = state.content.slice(state.index, state.index + 4);
  if (!/^[0-9a-fA-F]{4}$/.test(hex)) invalid();
  state.index += 4;
  return String.fromCharCode(Number.parseInt(hex, 16));
}

function readEscape(state: ParserState): string {
  const ch = state.content.charAt(state.index);
  state.index += 1;
  if (ch === "u") return readHexEscape(state);
  const mapped = escapeChars[ch];
  if (mapped === undefined) invalid();
  return mapped;
}

function parseString(state: ParserState): string {
  if (state.content.charAt(state.index) !== '"') invalid();
  state.index += 1;
  const chars: string[] = [];
  while (state.index < state.content.length) {
    const ch = state.content.charAt(state.index);
    state.index += 1;
    if (ch === '"') return finishString(chars);
    if (ch === "\\") {
      chars.push(readEscape(state));
    } else {
      if (ch.charCodeAt(0) < 0x20) invalid();
      chars.push(ch);
    }
  }
  return invalid();
}

function finishString(chars: string[]): string {
  const value = chars.join("");
  checkSurrogates(value);
  return value;
}

function skipWhitespace(state: ParserState) {
  while (state.index < state.content.length) {
    if (!" \t\n\r".includes(state.content.charAt(state.index))) return;
    state.index += 1;
  }
}

function expectChar(state: ParserState, ch: string) {
  skipWhitespace(state);
  if (state.content.charAt(state.index) !== ch) invalid();
  state.index += 1;
}

function parseNumber(state: ParserState): number {
  const match = /^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?/.exec(
    state.content.slice(state.index),
  );
  if (!match) invalid();
  const token = match[0];
  state.index += token.length;
  return Number(token);
}

function parseKeyword(state: ParserState): unknown {
  const rest = state.content.slice(state.index);
  if (rest.startsWith("true")) {
    state.index += 4;
    return true;
  }
  if (rest.startsWith("false")) {
    state.index += 5;
    return false;
  }
  if (rest.startsWith("null")) {
    state.index += 4;
    return null;
  }
  return invalid();
}

function parseValue(state: ParserState, depth: number): unknown {
  if (depth > maxJsonDepth) invalid();
  skipWhitespace(state);
  const ch = state.content.charAt(state.index);
  if (ch === "{") return parseObject(state, depth);
  if (ch === "[") return parseArray(state, depth);
  if (ch === '"') return parseString(state);
  if (ch === "-" || (ch >= "0" && ch <= "9")) return parseNumber(state);
  return parseKeyword(state);
}

function parseObject(state: ParserState, depth: number): Record<string, unknown> {
  state.index += 1;
  const result: Record<string, unknown> = {};
  const seen = new Set<string>();
  skipWhitespace(state);
  if (state.content.charAt(state.index) === "}") {
    state.index += 1;
    return result;
  }
  for (;;) {
    skipWhitespace(state);
    const key = parseString(state);
    if (seen.has(key)) invalid();
    seen.add(key);
    expectChar(state, ":");
    const value = parseValue(state, depth + 1);
    Object.defineProperty(result, key, {
      value,
      enumerable: true,
      configurable: true,
      writable: true,
    });
    skipWhitespace(state);
    const next = state.content.charAt(state.index);
    state.index += 1;
    if (next === "}") return result;
    if (next !== ",") invalid();
  }
}

function parseArray(state: ParserState, depth: number): unknown[] {
  state.index += 1;
  const result: unknown[] = [];
  skipWhitespace(state);
  if (state.content.charAt(state.index) === "]") {
    state.index += 1;
    return result;
  }
  for (;;) {
    result.push(parseValue(state, depth + 1));
    skipWhitespace(state);
    const next = state.content.charAt(state.index);
    state.index += 1;
    if (next === "]") return result;
    if (next !== ",") invalid();
  }
}

function parseJson(content: string): unknown {
  const state: ParserState = { content, index: 0 };
  const value = parseValue(state, 0);
  skipWhitespace(state);
  if (state.index !== content.length) invalid();
  return value;
}

export function parseProjectFile(raw: string): ProjectFile {
  checkSize(raw);
  const content = raw.charCodeAt(0) === 0xfeff ? raw.slice(1) : raw;
  return validateProjectFile(parseJson(content));
}

export function serializeProjectFile(file: ProjectFile): string {
  const raw = JSON.stringify(validateProjectFile(file));
  checkSize(raw);
  return raw;
}
