import { describe, expect, it } from "vitest";
import { cleanDictationText } from "./dictationText";

describe("dictation filler cleanup", () => {
  it.each([
    ["Um, I think, uh, the speed is better.", "I think the speed is better."],
    ["UM I THINK UH THE SPEED", "I THINK THE SPEED"],
    ["Um. Uh, this was useful. Erm, let's continue.", "This was useful. Let's continue."],
    ["It works, um.", "It works."],
    ["It works, um. another thing works.", "It works. Another thing works."],
    ["Um, uh, erm!", ""],
    ["We can, um, keep going.\nUh, try again.", "We can keep going.\nTry again."],
    ["I am well. You know I like to hum.", "I am well. You know I like to hum."],
    ["I heard a hum from the umbrella.", "I heard a hum from the umbrella."],
    ['She wrote "um, uh and erm" by hand.', 'She wrote "um, uh and erm" by hand.'],
    ["She quoted ‘well, um, okay’ exactly.", "She quoted ‘well, um, okay’ exactly."],
    ["It's 'well, um, okay' when quoted.", "It's 'well, um, okay' when quoted."],
    ["Leave a gap of 10 um here.", "Leave a gap of 10 um here."],
    ["Buy gum and book an ER visit.", "Buy gum and book an ER visit."],
  ])("cleans %j to %j", (input, expected) => {
    expect(cleanDictationText(input, true, "en-US")).toBe(expected);
  });

  it("passes through opt-outs and non-English dictation", () => {
    expect(cleanDictationText("Um, keep the pause.", false, "en")).toBe("Um, keep the pause.");
    expect(cleanDictationText("Um minuto.", true, "pt-BR")).toBe("Um minuto.");
  });
});
