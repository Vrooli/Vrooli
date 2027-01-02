import { expect, test } from "vitest";
import "../src/commission/report.js";

const prompt = (overrides) =>
  globalThis.report(
    { goal: "Find an appointment", output: "prototype", ...overrides },
    [],
    { id: "ab" },
  );

test("an open brief needs no references and honors local and disabled research", () => {
  const local = prompt({ research: "Local references only" });
  expect(local).not.toContain("VISUAL SOURCES");
  expect(local).toContain("--research local");
  expect(local).toContain("Do not browse online");
  expect(prompt({ research: "No research" })).toContain("--research off");
});

test("selected revisions carry evidence, separate plans from use and protect operator ratings", () => {
  const result = prompt({
    strategy: "Explore new resources",
    resources: [
      { kind: "style", title: "Ink", id: "ink", revision: "v2", recommendation: "3 works" },
      { kind: "tool", title: "Brush", id: "brush", revision: "v4" },
    ],
  });
  expect(result).toContain("ink @ v2");
  expect(result).toContain("3 works");
  expect(result).toContain("brush @ v4");
  expect(result).toContain("unfamiliar candidate");
  expect(result).toContain("showcase votes do not establish task performance");
  expect(result).toMatch(/--plan FILE.*inputs confirm "\$folder" concept-ab --uses FILE.*works sync.*evidence rate/s);
  expect(result).toContain('source "ai"');
  expect(prompt({ strategy: "Prefer proven resources" })).toContain("repeated success");
});

test("HTML briefs separate presentation controls from the proposal", () => {
  for (const region of ["topbar", "sidebar", "stage"]) {
    expect(prompt()).toContain(`data-ws-region='${region}'`);
  }
  expect(prompt()).toContain("one horizontally scrollable line");
  expect(prompt({ format: "image" })).not.toContain("data-ws-region");
});
