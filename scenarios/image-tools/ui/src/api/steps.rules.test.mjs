import { describe, expect, it } from "vitest";

import { choose, may, remake, states, sweep, todo } from "../../../core/steps.mjs";
import vectors from "../../../core/vectors.json";

describe("Studio playback follows the checked rules", () => {
  for (const change of vectors.changes) {
    it(change.name, () => {
      const prior = remake(1, change.before);
      const edited = change.after.map(({step, from}) => ({
        ...step, made: from == null ? null : prior[from]?.made ?? null,
      }));
      expect(states(1, edited)).toEqual(change.states);
      const missing = change.states.flatMap((state, i) =>
        state === "old" || state === "waiting" ? [i] : [],
      );
      expect(todo(1, edited)).toEqual(missing);
      expect(todo(1, remake(1, edited))).toEqual([]);
    });
  }
  for (const example of vectors.makers) {
    it(example.name, () => {
      expect(example.makers.map(maker => may(example.ask, maker))).toEqual(example.why);
      expect(choose(example.ask, example.makers)?.id ?? null).toEqual(example.chosen);
    });
  }
  for (const example of vectors.sweeps) {
    it(`frees ${example.need} units while protecting kept results`, () => {
      expect(sweep(example.need, example.results).map(result => result.id)).toEqual(example.left);
    });
  }
});
