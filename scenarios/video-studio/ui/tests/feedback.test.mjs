import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";

const source = readFileSync(
  new URL("../public/feedback.js", import.meta.url),
  "utf8",
);
const cut = { id: "cut-1" };
const base = "/api/v1/quality/findings";
const version = "/api/v1/versions/cut-1";
const marks = [
  { kind: "Range", t: 1, end: 5, color: "#ccfa70" },
  {
    kind: "Arrow",
    t: 3,
    color: "#ff676f",
    pts: [
      [0, 0],
      [1, 1],
    ],
  },
  { kind: "Pin", t: 2, color: "#ff676f", pts: [[0.25, 0.5]] },
];
const json = (value) => JSON.parse(JSON.stringify(value));

test("a failed rating leaves only the rating to retry, and reloaded evidence can be resolved", async () => {
  const state = {};
  const reviews = [];
  let finding,
    failRating = true;
  async function fetch(url, { method, body }) {
    const data = body && JSON.parse(body);
    if (url === base && method === "POST") {
      assert.equal(finding, undefined);
      assert.equal(data.version_id, cut.id);
      assert.equal(data.scope.end_seconds, 5);
      finding = { ...data, id: "f", status: "open" };
      return Response.json({ finding });
    }
    if (url === version + "/reviews" && method === "POST") {
      if (failRating)
        return Response.json(
          { error: { message: "Unavailable" } },
          { status: 503 },
        );
      reviews.push({ ...data, id: "r" });
      return Response.json(reviews[0]);
    }
    if (url === base + "/f" && method === "PATCH")
      return Response.json({ ...finding, ...data });
    if (url === version) return Response.json({ reviews });
    if (url === base + "?version_id=cut-1")
      return Response.json({ findings: [finding] });
    assert.fail(url);
  }
  const api = runInNewContext(source + "\nfeedbackAPI", {
    fetch,
    rec: () => state,
    c: null,
    save() {},
    toast: assert.fail,
  });
  const draft = { text: "Trim this", scores: { Overall: 8, Motion: 6 }, marks };
  await assert.rejects(api.submit(cut, draft), /Unavailable/);
  assert.deepEqual(json(draft), {
    text: "",
    scores: { Overall: 8 },
    marks: [],
  });
  failRating = false;
  await api.submit(cut, draft);
  assert.equal(reviews[0].rating, 8);
  await api.load(cut);
  const note = state.feedback.find((item) => item.type === "finding");
  assert.deepEqual(json(note.marks), marks);
  assert.equal(note.scores.Motion, 6);
  assert.equal(note.text, "Trim this");
  assert.equal(JSON.stringify(state), "{}");
  await api.resolve(cut, note);
  assert.ok(state.feedback.every((item) => item.done));
});

test("automatic and stale reviews cannot change the current preference",async()=>{
  const state={status:"Preferred"};
  const c1={id:"cut-1",reviews:[
    {reviewer:"auto",decision:"preferred",rating:10,scale:10},
    {reviewer:"operator",decision:"hold",current_operator_review:true},
    {reviewer:"operator",decision:"preferred",rating:4,scale:5},
  ]};
  const api=runInNewContext(source+"\nfeedbackAPI",{
    fetch:async()=>Response.json({findings:[]}),works:[{cuts:[c1]}],rec:()=>state,c:null,toast:assert.fail
  });
  await api.loadAll();
  assert.equal(state.status,"On hold");
  assert.equal(state.feedback.length,3);
  c1.reviews[1]={reviewer:"operator",rating:4,scale:5,current_operator_review:true};
  await api.loadAll();
  assert.equal(state.status,"Needs review");
});
