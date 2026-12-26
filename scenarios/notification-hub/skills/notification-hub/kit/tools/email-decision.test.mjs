import { test } from "node:test";
import assert from "node:assert/strict";
import { loadSample, loadSchema, loadTemplate, render, validate } from "./kit.mjs";

test("email decision requires the exact message, verification and follow-up", () => {
  const schema = loadSchema("email-decision");
  const sample = loadSample("email-decision");
  assert.deepEqual(validate(schema, sample), []);
  for (const field of ["sender", "recipients", "body", "verification", "reviewFiles", "attachments", "followUp", "revision"]) {
    const broken = structuredClone(sample); delete broken[field];
    assert.ok(validate(schema, broken).some((e) => e.includes(field)), field);
  }
  const altered = structuredClone(sample); altered.revision = "not-a-digest";
  assert.ok(validate(schema, altered).some((e) => e.includes("revision")));
  const noDate = structuredClone(sample); delete noDate.verification.checkedAt;
  assert.ok(validate(schema, noDate).some((e) => e.includes("verification")));
  noDate.verification.status = "unverified";
  assert.deepEqual(validate(schema, noDate), []);
});

test("email content cannot escape the inert data slot", () => {
  const sample = loadSample("email-decision");
  sample.body = "</script><script>alert(1)</script>";
  const page = render(loadTemplate("email-decision"), sample);
  assert.ok(!page.includes(sample.body));
  assert.ok(page.includes("\\u003c/script\\u003e"));
});
