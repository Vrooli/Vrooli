import { describe, expect, it } from "vitest";
import { transcriptWebVtt } from "./captions";

function span(word: string, startSeconds: number, endSeconds: number) {
  return { word, startSeconds, endSeconds };
}

describe("caption export", () => {
  it("records unavailable attribution outside cue text and timing", () => {
    const words = [span("Timed", 1, 1.5), span(" speech.", 1.5, 2)];
    const track = transcriptWebVtt("Timed speech.", words, 2, true);
    expect(track).toContain("WEBVTT\n\nNOTE Speaker attribution unavailable\n\n");
    expect(track?.replace("NOTE Speaker attribution unavailable\n\n", ""))
      .toBe(transcriptWebVtt("Timed speech.", words, 2));
    expect(transcriptWebVtt("Timed speech.", [], 2, true)).toBeNull();
  });

  it("splits caption cues at speaker changes and preserves overlapping speaker labels", () => {
    const words = [
      { ...span("Hello", 0, 0.4), speakerId: "speaker_1" },
      { ...span(" there.", 0.3, 0.8), speakerId: "speaker_2" },
    ];
    const track = transcriptWebVtt("Hello there.", words, 1, false, true);
    expect(track).toContain("00:00:00.000 --> 00:00:00.400\n<v Speaker 1>Hello");
    expect(track).toContain("00:00:00.300 --> 00:00:00.800\n<v Speaker 2>there.");
  });

  it("marks captions when only some words have speaker attribution", () => {
    const words = [span("Hello", 0, .5), span(" there.", .5, 1)];
    expect(transcriptWebVtt("Hello there.", words, 1, false, true, true)).toContain("NOTE Speaker attribution is incomplete\n\n");
  });

  it("exports the transcript's spelling, spaces, and punctuation rather than provider tokens", () => {
    const timings = [span(" first", 0.5, 0.9), span(" cross", 1, 1.4), span("wind", 1.4, 1.8), span(" then", 4, 4.4), span(" home", 4.4, 5)];
    expect(transcriptWebVtt("First cross wind! Then ‘home’.", timings, 5)).toBe(
      "WEBVTT\n\n00:00:00.500 --> 00:00:01.800\nFirst cross wind!\n\n00:00:04.000 --> 00:00:05.000\nThen ‘home’.\n",
    );
  });

  it("keeps unspaced display text and does not split a displayed grapheme", () => {
    expect(transcriptWebVtt("你好，世界！", [span("你", 0, 0.5), span("好", 0.5, 1), span(" 世", 1, 1.5), span("界", 1.5, 2)], 2))
      .toBe("WEBVTT\n\n00:00:00.000 --> 00:00:02.000\n你好，世界！\n");
    expect(transcriptWebVtt("ﬃ Café!", [span("f", 0, 0.5), span("fi", 2.5, 3), span(" CAFE", 3, 3.5), span("\u0301", 3.5, 3.5)], 4))
      .toBe("WEBVTT\n\n00:00:00.000 --> 00:00:03.500\nﬃ Café!\n");
  });

  it("keeps provider cue offsets through gaps and beyond an hour", () => {
    expect(transcriptWebVtt("First entry. Second entry.", [
      span("First", 1.2, 1.6), span("entry.", 1.6, 2),
      span("Second", 3661.5, 3662), span("entry.", 3662, 3662.3),
    ], 3663)).toBe(
      "WEBVTT\n\n00:00:01.200 --> 00:00:02.000\nFirst entry.\n\n01:01:01.500 --> 01:01:02.300\nSecond entry.\n",
    );
  });

  it("keeps zero-length continuation tokens with nearby timed words", () => {
    expect(transcriptWebVtt("A cross wind blew.", [
      span(" A", 60, 60), span(" cross", 60, 60.45),
      span("wind", 60.45, 60.8), span(" blew", 60.8, 61.2), span(".", 61.2, 61.2),
    ], 70)).toContain("00:01:00.000 --> 00:01:01.200\nA cross wind blew.");
    expect(transcriptWebVtt("We returned.", [
      span("We", 111, 111), span(" returned.", 112.21, 112.23),
    ], 138)).toContain("00:01:51.000 --> 00:01:52.230\nWe returned.");
    expect(transcriptWebVtt("The green cart waited.", [
      span("The", 20, 20), span(" green", 20, 20), span(" cart", 20, 20.07),
      span(" waited.", 21.22, 23.47),
    ], 138)).toContain("00:00:20.000 --> 00:00:23.470\nThe green cart waited.");
  });

  it("rejects missing, incomplete, backward and out-of-range timings", () => {
    expect(transcriptWebVtt("Two words", [], 4)).toBeNull();
    expect(transcriptWebVtt("Two words", [span("Two", 1, 2)], 4)).toBeNull();
    expect(transcriptWebVtt("Two words", [span("Two", 2, 3), span("words", 1, 2)], 4)).toBeNull();
    expect(transcriptWebVtt("Two words", [span("Two", 2, 3), span("words", 3, 5)], 4)).toBeNull();
    expect(transcriptWebVtt("Two words", [span("Two", 1, 1), span("words", 3, 4)], 4)).toBeNull();
    expect(transcriptWebVtt("Two words", [span("Two", 1, 1), span("words", 1, 1)], 4)).toBeNull();
  });

  it("keeps checkpoint boundaries for spaced subwords and bare word tokens", () => {
    for (const suffix of [" phrase", "phrase"]) {
      expect(transcriptWebVtt("First phrase\nSecond phrase", [
        span("First", 1, 2), span(suffix, 2, 3),
        span("\nSecond", 61, 62), span(suffix, 62, 63),
      ], 82)).toBe(
        "WEBVTT\n\n00:00:01.000 --> 00:00:03.000\nFirst phrase\n\n00:01:01.000 --> 00:01:03.000\nSecond phrase\n",
      );
    }
  });

  it("normalizes equivalent Unicode forms while preserving lexical marks", () => {
    expect(transcriptWebVtt("Café", [span("CAFE\u0301", 1, 2)], 3)).toContain("Café");
    expect(transcriptWebVtt("Width 12", [span("Ｗｉｄｔｈ １２", 1, 2)], 3)).not.toBeNull();
    expect(transcriptWebVtt("कि", [span("कु", 1, 2)], 3)).toBeNull();
  });

  it("escapes subtitle markup and coalesces overlapping timing ranges", () => {
    expect(transcriptWebVtt("Use <value> & check.", [
      span("Use", 1, 2.1), span(" <value>", 1.9, 2.4),
      span(" &", 2.4, 2.4), span(" check.", 2.4, 3),
    ], 4)).toContain("00:00:01.000 --> 00:00:03.000\nUse &lt;value&gt; &amp; check.");
  });
});
