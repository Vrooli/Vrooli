import assert from "node:assert/strict";

export const PARITY_STYLE_KEYS = [
  "backgroundColor",
  "color",
  "borderColor",
  "borderRadius",
  "fontSize",
  "fontFamily",
  "fontWeight",
  "minHeight",
  "paddingBlockStart",
  "paddingInlineStart",
];

export function assertConsumerParityProof(proof) {
  assert.equal(proof.schema, "rcl-consumer-token-parity/v1");
  assert.equal(proof.consumer, "personal-planner");
  assert.equal(proof.component, "react-component-library:Button@2.2.17");
  assert.equal(proof.variant, "secondary");
  assert.ok(proof.generatedAt, "proof needs a capture timestamp");
  assert.ok(Object.keys(proof.sourceHashes ?? {}).length >= 4, "proof must pin RCL and consumer source files");
  assert.match(proof.servedBuilds?.reactComponentLibrary?.identity ?? "", /^sha256:[a-f0-9]{64}$/, "proof must pin the served RCL build identity");
  assert.match(proof.servedBuilds?.personalPlanner?.identity ?? "", /^sha256:[a-f0-9]{64}$/, "proof must pin the served Planner build identity");
  assert.ok(proof.consumerCssBundles?.length > 0, "proof must pin served consumer CSS bundle hashes");
  assert.equal(proof.consumerContext?.selector, ".task-actions button");
  assert.equal(proof.consumerContext?.className, "quiet-action");
  assert.equal(proof.interactionScope?.claim, "style-and-token-parity-with-separate-interaction-observations");
  assert.equal(proof.interactionScope?.fullInteractionParity, false, "Button story and Planner business interactions must not be reported as parity");
  assert.equal(proof.cases?.length, 6, "proof must cover day/night at phone, tablet, and desktop");

  const expectedCases = new Set([
    "day:phone", "day:tablet", "day:desktop",
    "night:phone", "night:tablet", "night:desktop",
  ]);
  for (const entry of proof.cases) {
    const caseId = `${entry.scheme}:${entry.device}`;
    assert.ok(expectedCases.delete(caseId), `unexpected or repeated case ${caseId}`);
    assert.deepEqual(entry.viewport, expectedViewport(entry.device));
    assert.equal(entry.preview.route.consumer, "personal-planner");
    assert.equal(entry.preview.route.kit, "none");
    assert.equal(entry.preview.route.theme, entry.scheme === "day" ? "light" : "dark");
    assert.equal(entry.preview.route.context, "personal-planner-task-actions");
    assert.equal(entry.planner.route.appearance, entry.scheme);
    assert.equal(entry.preview.button.variant, "secondary");
    assert.equal(entry.planner.button.variant, "secondary");
    assert.equal(entry.preview.button.shape, "pill");
    assert.equal(entry.planner.button.shape, "pill");
    assert.ok(entry.preview.button.className.includes("quiet-action"));
    assert.equal(entry.preview.button.consumerContext, "personal-planner-task-actions");
    assert.equal(entry.planner.button.consumerContext, "personal-planner-task-actions");
    const expectedLayoutClass = entry.device === "phone" ? "mobile-next-step-bar" : "next-card";
    assert.equal(entry.preview.button.layoutClass, expectedLayoutClass);
    assert.equal(entry.planner.button.layoutClass, expectedLayoutClass);
    assert.equal(entry.previewBase.route.context, "base");
    assert.equal(entry.previewBase.button.variant, "secondary");
    assert.equal(entry.preview.pageErrors.length, 0, `${caseId} RCL preview has page errors`);
    assert.equal(entry.planner.pageErrors.length, 0, `${caseId} Planner has page errors`);
    assert.equal(entry.preview.interaction.keyboardFocused, true);
    assert.equal(entry.planner.interaction.keyboardFocused, true);
    assert.equal(entry.preview.interaction.keyboardActivated, true, `${caseId} preview keyboard activation was not observed`);
    assert.equal(entry.planner.interaction.keyboardActivated, true, `${caseId} planner keyboard activation was not observed`);
    assert.equal(entry.preview.interaction.dialogOpened, false, `${caseId} RCL Button story must not claim Planner dialog behavior`);
    assert.equal(entry.preview.interaction.clickCount, 1);
    assert.equal(entry.planner.interaction.clickCount, 1);
    assert.equal(entry.planner.interaction.mutationRequests, 0, "consumer activation must not persist live data");
    assert.equal(entry.planner.interaction.dialogOpened, true, "consumer activation should expose its supported dialog state");
    for (const key of PARITY_STYLE_KEYS) {
      assert.equal(entry.preview.button.computed[key], entry.planner.button.computed[key], `${caseId} computed ${key} differs`);
    }
    assert.deepEqual(entry.preview.button.tokens, entry.planner.button.tokens, `${caseId} owner tokens differ`);
    assert.equal(entry.preview.button.focusOutline, entry.planner.button.focusOutline, `${caseId} keyboard focus ring differs`);
    assert.notDeepEqual(entry.previewBase.button.computed, entry.preview.button.computed, `${caseId} should retain the unadapted RCL baseline for scope`);
    assert.ok(entry.preview.button.box.width > 0 && entry.preview.button.box.height > 0);
    assert.ok(entry.planner.button.box.width > 0 && entry.planner.button.box.height > 0);
    assert.ok(entry.preview.resources.some((resource) => resource.sha256));
    assert.ok(entry.planner.resources.some((resource) => resource.sha256));
  }
  assert.equal(expectedCases.size, 0, `missing cases: ${[...expectedCases].join(", ")}`);
}

export function expectedViewport(device) {
  return {
    desktop: { width: 1180, height: 780 },
    tablet: { width: 834, height: 900 },
    phone: { width: 390, height: 844 },
  }[device];
}
