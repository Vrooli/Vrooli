import { describe, expect, it } from "vitest";
import { AnswerInteraction } from "./answerInteraction";

describe("answer interaction estimate", () => {
  it("counts short intervals after an edit and excludes idle gaps", () => {
    const interaction = new AnswerInteraction();
    interaction.edit(2_000);
    interaction.edit(5_000);
    interaction.edit(51_000);
    expect(interaction.estimateAtSubmit(55_000)).toBe(7_000);
  });

  it("ignores time before interaction and time spanning a blur", () => {
    const interaction = new AnswerInteraction();
    expect(interaction.estimateAtSubmit(5_000)).toBe(0);
    interaction.edit(8_000);
    interaction.edit(9_000);
    interaction.interrupt();
    interaction.edit(11_000);
    expect(interaction.estimateAtSubmit(12_000)).toBe(2_000);
  });
});
