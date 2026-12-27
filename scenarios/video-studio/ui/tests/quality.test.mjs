import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

test("Quality opens with reviews and includes cuts added after startup", () => {
  const works = [];
  const section = {};
  const studio = vm.createContext({
    works,
    levels: {},
    nameOf: (work) => work.title,
    cutLabel: (_, cut) => cut.label,
    rec: (cut) => cut,
    icon: () => "",
    esc: String,
    time: String,
    $: () => section,
  });
  studio.window = studio;
  vm.runInContext(
    readFileSync(new URL("../public/quality.js", import.meta.url), "utf8"),
    studio,
  );

  const initial = studio.qualityView();
  assert.match(
    initial,
    /aria-pressed="true"[^>]*>Reviews<\/button>\s*<button[^>]*>Attribution</,
  );
  assert.match(initial, /No cuts match/);
  works.push({
    title: "Late arrival",
    cuts: [
      {
        id: "cut-a",
        label: "Revision",
        feedback: [{ scores: { Overall: 8 } }, { scores: { Overall: 4 } }],
      },
      { id: "cut-b", label: "Original" },
      { id: "cut-b", label: "Also in a collection" },
    ],
  });

  const reviews = studio.qualityView();
  assert.match(reviews, /Late arrival/);
  assert.match(reviews, /1 \/ 2 with overall/);
  assert.match(reviews, /Ove<strong>8<\/strong>/);
  studio.Q.tab(4);
  assert.match(section.outerHTML, /No editor model recorded/);
  studio.Q.tab(0);
  assert.match(section.outerHTML, /No frame scan/);
  studio.Q.tab(1);
  assert.match(section.outerHTML, /No reading/);
});
