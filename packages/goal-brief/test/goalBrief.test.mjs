import assert from "node:assert/strict";
import test from "node:test";
import { buildGoalBrief, pinnedStanceError, validateGoalBrief } from "../src/goalBrief.mjs";

test("builds a ≤600-character kernel while preserving the full stance and charter", () => {
  const stance = "we should be pointing a large amount of this two helping us increase our odds";
  const draft = buildGoalBrief({
    destination: "Complete the verified local outcome",
    stance,
    charterPath: "/workspace/repo/CHARTER.md",
  });
  assert.deepEqual(validateGoalBrief(draft), []);
  assert.ok(Array.from(draft.kernel).length <= 600);
  assert.ok(draft.stanceMessage.includes(stance));
  assert.ok(draft.kernel.includes("/workspace/repo/CHARTER.md"));
});

test("uses Unicode code points and refuses changed stance or an overlong kernel", () => {
  const stance = "retain this exact line";
  const draft = buildGoalBrief({
    destination: "😀".repeat(700),
    stance,
    charterPath: "/workspace/repo/CHARTER.md",
  });
  assert.ok(validateGoalBrief(draft).includes("Kernel is longer than 600 characters."));
  assert.ok(validateGoalBrief({ ...draft, stanceMessage: "changed" }).includes("The stance message changed the exact stance."));
});

test("checks exact pin payload against UTF-8 bytes and line rules", () => {
  assert.equal(pinnedStanceError("Keep the exact line.", 4096), null);
  assert.match(pinnedStanceError("\nKeep the exact line.", 4096) ?? "", /one line/);
  assert.match(pinnedStanceError("😀".repeat(1025), 4096) ?? "", /4096-byte/);
});
