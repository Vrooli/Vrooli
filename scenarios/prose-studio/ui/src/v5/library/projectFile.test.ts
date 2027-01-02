import { describe, expect, it } from "vitest";
import {
  maxProjectFileBytes,
  parseProjectFile,
  serializeProjectFile,
  type ProjectFile,
} from "./projectFile";

const valid: ProjectFile = {
  schema: "prose-studio/project-v1",
  title: "Notebook",
  format: "book",
  artwork: "book:1:paper",
  pieces: [
    {
      title: "Opening",
      format: "chapter",
      text: "  First line.\n\nSecond paragraph — 日本語\r\n\tEnd.  ",
      brief: "Start here",
      source: "plain.txt",
    },
  ],
};

function parseJson(value: unknown) {
  return parseProjectFile(JSON.stringify(value));
}

describe("projectFile", () => {
  it("round-trips verbatim Unicode and whitespace", () => {
    const parsed = parseProjectFile(serializeProjectFile(valid));
    expect(parsed).toEqual(valid);
    expect(parsed.pieces[0]?.text).toBe(
      "  First line.\n\nSecond paragraph — 日本語\r\n\tEnd.  ",
    );
  });

  it("accepts optional fields omitted and a UTF-8 BOM", () => {
    const minimal = {
      schema: "prose-studio/project-v1",
      title: "Minimal",
      format: "article",
      pieces: [{ title: "One", format: "article", text: "" }],
    };
    const parsed = parseProjectFile("\uFEFF" + JSON.stringify(minimal));
    expect(parsed).toEqual(minimal);
  });

  it("rejects malformed or non-object JSON", () => {
    expect(() => parseProjectFile("")).toThrow(Error);
    expect(() => parseProjectFile("[1]")).toThrow(Error);
    expect(() => parseProjectFile("null")).toThrow(Error);
    expect(() => parseProjectFile("{")).toThrow(Error);
  });

  it("rejects wrong schema and unknown fields including run identifiers", () => {
    expect(() => parseJson({ ...valid, schema: "other" })).toThrow(Error);
    expect(() => parseJson({ ...valid, runId: "forged" })).toThrow(Error);
    expect(() => parseJson({ ...valid, reviewed: true })).toThrow(Error);
    const piece = { ...valid.pieces[0], runId: "forged", version: 2 };
    expect(() => parseJson({ ...valid, pieces: [piece] })).toThrow(Error);
  });

  it("rejects duplicate JSON keys at any depth including escaped names", () => {
    const raw = JSON.stringify(valid).replace(
      '"title":"Notebook"',
      '"title":"Notebook","tit\\u006ce":"Other"',
    );
    expect(() => parseProjectFile(raw)).toThrow(Error);
    const extra = '{"schema":"prose-studio/project-v1","title":"A","title":"B","format":"article","pieces":[{"title":"P","format":"article","text":"x"}]}';
    expect(() => parseProjectFile(extra)).toThrow(Error);
  });

  it("rejects empty collections, missing fields and blank titles", () => {
    expect(() => parseJson({ ...valid, pieces: [] })).toThrow(Error);
    const { artwork: _artwork, ...noArtwork } = valid;
    expect(parseJson({ ...noArtwork, pieces: minimalPiece() })).toBeTruthy();
    expect(() => parseJson({ ...withPiece(), title: "   " })).toThrow(Error);
    expect(() =>
      parseJson({ ...withPiece(), pieces: [{ ...valid.pieces[0], format: "" }] }),
    ).toThrow(Error);
    expect(() => parseJson({ ...withPiece(), pieces: [{ title: "A" }] })).toThrow(
      Error,
    );
  });

  it("rejects wrong field types and null optionals", () => {
    expect(() => parseJson({ ...withPiece(), artwork: null })).toThrow(Error);
    expect(() => parseJson({ ...withPiece(), title: 3 })).toThrow(Error);
    expect(() =>
      parseJson({ ...withPiece(), pieces: [{ ...valid.pieces[0], text: 3 }] }),
    ).toThrow(Error);
    expect(() =>
      parseJson({ ...withPiece(), pieces: [{ ...valid.pieces[0], brief: false }] }),
    ).toThrow(Error);
  });

  it("rejects excessive piece counts and byte sizes", () => {
    const pieces = Array.from({ length: 1001 }, (_, i) => ({
      title: `P${i}`,
      format: "article",
      text: "x",
    }));
    expect(() => parseJson({ ...valid, pieces })).toThrow(Error);

    const big = {
      ...valid,
      pieces: [{ title: "Big", format: "article", text: "a".repeat(maxProjectFileBytes) }],
    };
    expect(() => parseJson(big)).toThrow(Error);
    expect(() => parseProjectFile(" ".repeat(maxProjectFileBytes + 1))).toThrow(
      Error,
    );
    // Multibyte characters count by UTF-8 bytes, not UTF-16 code units.
    const unicodePieces = [{ title: "字", format: "article", text: "字" }];
    const raw = JSON.stringify({ ...valid, pieces: unicodePieces });
    const padding = maxProjectFileBytes - new TextEncoder().encode(raw).length;
    const padded = raw + " ".repeat(padding);
    expect(() => parseProjectFile(padded)).not.toThrow();
    expect(() => parseProjectFile(padded + " ")).toThrow(Error);
  });

  it("caps files at 1 MiB and pieces at 1000", () => {
    expect(maxProjectFileBytes).toBe(1 << 20);
    const pieces = Array.from({ length: 1000 }, (_, i) => ({
      title: `P${i}`,
      format: "article",
      text: "",
    }));
    expect(parseJson({ ...valid, pieces }).pieces).toHaveLength(1000);
    expect(() =>
      parseJson({
        ...valid,
        pieces: [...pieces, { title: "Over", format: "article", text: "" }],
      }),
    ).toThrow(Error);
  });

  it("rejects unpaired surrogates in raw input, escapes and serialization", () => {
    const raw = serializeProjectFile(valid).replace(
      '"title":"Notebook"',
      '"title":"Note\\ud800book"',
    );
    expect(() => parseProjectFile(raw)).toThrow(Error);
    const lone = serializeProjectFile(valid).replace(
      '"title":"Notebook"',
      '"title":"Note\ud800book"',
    );
    expect(() => parseProjectFile(lone)).toThrow(Error);
    const low = serializeProjectFile(valid).replace(
      '"title":"Notebook"',
      '"title":"Note\\udc00book"',
    );
    expect(() => parseProjectFile(low)).toThrow(Error);
    expect(() =>
      serializeProjectFile({ ...valid, title: "Bad\ud800" }),
    ).toThrow(Error);
    const emoji = { ...valid, title: "Note \ud83d\ude00" };
    expect(parseProjectFile(serializeProjectFile(emoji)).title).toBe(
      "Note \ud83d\ude00",
    );
    const escaped = serializeProjectFile(valid).replace(
      '"title":"Notebook"',
      '"title":"Note \\ud83d\\ude00"',
    );
    expect(parseProjectFile(escaped).title).toBe("Note \ud83d\ude00");
  });

  it("rejects deeply nested JSON without crashing", () => {
    const deep = "[".repeat(10000) + "]".repeat(10000);
    expect(() => parseProjectFile(deep)).toThrow(Error);
    const nested = "{\"a\":".repeat(5000) + "1" + "}".repeat(5000);
    expect(() => parseProjectFile(nested)).toThrow(Error);
    const shallow = " ".repeat(5) + JSON.stringify(valid);
    expect(parseProjectFile(shallow)).toEqual(valid);
  });

  it("rejects duplicate keys and malformed escapes", () => {
    expect(() => parseProjectFile('{"a":1,"a":2}')).toThrow(Error);
    expect(() => parseProjectFile('{"a":"\\x"}')).toThrow(Error);
    expect(() => parseProjectFile('{"a":01}')).toThrow(Error);
    expect(() => parseProjectFile('{"a":1,}')).toThrow(Error);
    expect(() => parseProjectFile('{"a":"x"} trailing')).toThrow(Error);
  });

  it("validates on serialize and rejects unknown runtime fields", () => {
    expect(() => serializeProjectFile({ ...valid, pieces: [] })).toThrow(Error);
    expect(() =>
      serializeProjectFile({ ...valid, extra: true } as ProjectFile),
    ).toThrow(Error);
    expect(serializeProjectFile(valid)).toBeTypeOf("string");
  });
});

function minimalPiece() {
  return [{ title: "One", format: "article", text: "Text" }];
}

function withPiece() {
  return {
    schema: "prose-studio/project-v1",
    title: "Notebook",
    format: "book",
    pieces: [{ title: "One", format: "article", text: "Text" }],
  };
}
