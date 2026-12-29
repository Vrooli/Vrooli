import { describe, expect, it } from "vitest";
import { TranscriptBuffer, insertTranscript, joinTranscriptText } from "./transcriptBuffer";

describe("TranscriptBuffer", () => {
  it("checks a provider's review text against settled speech once and clears the evidence on reset", () => {
    const buffer = new TranscriptBuffer();
    buffer.segmentFinal("Do not", 0);
    buffer.segmentFinal("send 16.", 1);
    buffer.partial("Send 60.");
    expect(buffer.finishForReview("", "Send 60.")).toEqual({
      text: "Send 60.", revision: { changedNegation: true, changedNumber: true },
    });
    expect(buffer.finishForReview("Late.")).toBeNull();
    buffer.reset();
    buffer.partial("Do not send 16.");
    expect(buffer.finishForReview("Send 60.")).toEqual({ text: "Send 60.", revision: null });
  });

  it("replaces partial revisions instead of appending them", () => {
    const buffer = new TranscriptBuffer();

    expect(buffer.partial("hello wor").interimText).toBe("hello wor");
    expect(buffer.partial("hello world").interimText).toBe("hello world");
    expect(buffer.partial("hello").interimText).toBe("hello");
    expect(buffer.snapshot().committedText).toBe("");
  });

  it("absorbs a segment-final prefix and preserves the uncovered tail", () => {
    const buffer = new TranscriptBuffer();
    buffer.partial("hello world");

    const state = buffer.segmentFinal("hello", 0);

    expect(state.committedText).toBe("hello");
    expect(state.interimText).toBe("world");
  });

  it("clears a shortened partial when the final contains it", () => {
    const buffer = new TranscriptBuffer();
    buffer.partial("hello wor");

    const state = buffer.segmentFinal("hello world", 0);

    expect(state.committedText).toBe("hello world");
    expect(state.interimText).toBe("");
  });

  it("retires a disagreeing legacy preview on commit", () => {
    const buffer = new TranscriptBuffer();
    buffer.partial("weather");

    const state = buffer.segmentFinal("whether", 0);

    expect(state.committedText).toBe("whether");
    expect(state.interimText).toBe("");
  });

  it("retains recognizable legacy suffix words when a final adds case and punctuation", () => {
    const buffer = new TranscriptBuffer();
    buffer.partial("hello world and welcome");

    expect(buffer.segmentFinal("Hello world.", 0).interimText).toBe("and welcome");
  });

  it("keeps intentional repetition within a new segment and clears its preview on commit", () => {
    const buffer = new TranscriptBuffer();
    buffer.segmentFinal("hello", 0);
    expect(buffer.partial("hello guess", true).interimText).toBe("hello guess");

    expect(buffer.segmentFinal("hello", 0).interimText).toBe("hello guess");
    expect(buffer.segmentFinal("hello", 1)).toMatchObject({ committedText: "hello hello", interimText: "" });
  });

  it("drops a stale partial when the server final confirms the committed text", () => {
    const buffer = new TranscriptBuffer();
    buffer.partial("THE QUICK BROWN FOX");
    buffer.segmentFinal("The quick brown, fox jumps.", 0);

    expect(buffer.result("The quick brown, fox jumps.")).toBeNull();
    expect(buffer.snapshot().committedText).toBe("The quick brown, fox jumps.");
    expect(buffer.snapshot().interimText).toBe("");
  });

  it("starts and remains empty when a strategy emits no partials", () => {
    const buffer = new TranscriptBuffer();

    expect(buffer.snapshot().interimText).toBe("");
    expect(buffer.reset().interimText).toBe("");
    expect(buffer.snapshot().committedText).toBe("");
  });

  it("ignores a duplicate segment-final without a second delivery", () => {
    const buffer = new TranscriptBuffer();

    expect(buffer.segmentFinal("hello", 3).accepted).toBe(true);
    expect(buffer.segmentFinal("hello", 3).accepted).toBe(false);
    expect(buffer.snapshot().committedText).toBe("hello");
  });

  it.each([
    ["go", "good morning"],
    ["we", "we're ready"],
    ["step", "step-by-step"],
    ["one", "one_two"],
    ["cafe", "cafe\u0301 opens"],
    ["part 1", "part 12"],
  ])("preserves an independent tail starting with %s inside a word", (commit, tail) => {
    const buffer = new TranscriptBuffer();
    buffer.segmentFinal(commit, 0);
    expect(buffer.partial(tail).interimText).toBe(tail);
    expect(buffer.result(tail)).toBe(tail);
    expect(buffer.snapshot().committedText).toBe(commit + " " + tail);
  });

  it("retains the incremental part of a continuous Chinese hypothesis", () => {
    const buffer = new TranscriptBuffer();
    buffer.segmentFinal("你好", 0);
    expect(buffer.partial("你好世界").interimText).toBe("世界");
    expect(buffer.result("你好世界")).toBe("世界");
  });

  it("does not deliver the whole turn twice when the server spaces a punctuation segment", () => {
    const buffer = new TranscriptBuffer();
    buffer.segmentFinal("Wait", 0);
    buffer.segmentFinal(", please", 1);
    expect(buffer.partial("Wait , please, stay").interimText).toBe(", stay");
    expect(buffer.result("Wait , please, stay")).toBe(", stay");
    expect(buffer.snapshot().committedText).toBe("Wait, please, stay");
  });

  it("settles once across both delivery modes until a fresh turn starts", () => {
    const buffer = new TranscriptBuffer();
    buffer.partial("provisional");
    expect(buffer.finishTurn("")).toBe("");
    expect(buffer.result("late")).toBeNull();
    expect(buffer.segmentFinal("late", 0).accepted).toBe(false);
    expect(buffer.partial("late", true)).toMatchObject({ accepted: false, interimText: "" });
    buffer.reset();
    expect(buffer.segmentFinal("next", 0).accepted).toBe(true);
    expect(buffer.result("next turn")).toBe("turn");
    expect(buffer.finishTurn("rewrite")).toBeNull();
    expect(buffer.snapshot().committedText).toBe("next turn");
  });

  it("accepts a provider final as either a full hypothesis or a pure tail", () => {
    const full = new TranscriptBuffer();
    full.segmentFinal("hello", 0);
    expect(full.result("hello world")).toBe("world");

    const tail = new TranscriptBuffer();
    tail.segmentFinal("hello", 0);
    expect(tail.result("world")).toBe("world");
  });
});

describe("insertTranscript", () => {
  it.each([
    ["before after", 6, 6, "inside", "before inside after", 13],
    ["before after", 7, 7, "inside", "before inside after", 13],
    ["before old.", 7, 10, "new.", "before new.", 10],
    ["A\n  B", 4, 4, "hello", "A\n  hello B", 9],
    ["red blue", 0, 0, "green", "green red blue", 5],
    ["hello", 5, 5, ", world", "hello, world", 12],
    ["(old)", 1, 4, "new", "(new)", 4],
    ["👋 hi", 3, 5, "done", "👋 done", 7],
  ] as const)("places speech in %s at %i", (value, start, end, text, expected, caret) => {
    expect(insertTranscript({ value, start, end }, value, text)).toEqual({ value: expected, caret });
  });

  it("refuses stale documents, invalid boundaries and blank speech", () => {
    const target = { value: "👋 hi", start: 0, end: 2 };
    expect(insertTranscript(target, "changed", "x")).toBeNull();
    expect(insertTranscript(target, target.value, "  ")).toBeNull();
    for (const [start, end] of [[-1, 2], [0, 6], [1, 2], [2, 1], [2.1, 3]]) {
      expect(insertTranscript({ ...target, start, end }, target.value, "x")).toBeNull();
    }
  });
});

it("preserves reviewed whitespace and supplies only missing boundary spaces", () => {
  const target = { value: "AB", start: 1, end: 1 };
  expect(insertTranscript(target, "AB", "\n  title", "review")?.value).toBe("A\n  title B");
  expect(insertTranscript(target, "AB", "title\n", "review")?.value).toBe("A title\nB");
  expect(insertTranscript(target, "AB", "  ", "review")).toBeNull();
});

it.each([
  ["你好", "世界。", "你好世界。"],
  ["明日、", "東京へ", "明日、東京へ"],
  ["新しい", "メモ", "新しいメモ"],
  ["很好", "！", "很好！"],
  ["摘要\n1. Build", "2. Deploy", "摘要\n1. Build\n2. Deploy"],
  ["- Call", "- Ship", "- Call\n- Ship"],
  ["Version", "2. Next", "Version 2. Next"],
  ["한국어", "문장", "한국어 문장"],
])("joins partials and segments consistently after %s", (left, right, expected) => {
  const buffer = new TranscriptBuffer();
  buffer.segmentFinal(left, 0);
  const preview = buffer.partial(right, true);
  expect(joinTranscriptText(preview.committedText, preview.interimText)).toBe(expected);
  expect(buffer.segmentFinal(right, 1).committedText).toBe(expected);
  expect(buffer.finishTurn("")).toBe(expected);
});

it("inserts between adjacent Han characters and consumes one existing full-width stop", () => {
  expect(insertTranscript({ value: "你好。", start: 1, end: 2 }, "你好。", "们好。"))
    .toEqual({ value: "你们好。", caret: 3 });
});
