import assert from "node:assert/strict";
import test from "node:test";

import { assertConsumerParityProof, expectedViewport, PARITY_STYLE_KEYS } from "./consumer-parity-contract.mjs";

function side(theme, device, context) {
  const adapted = context !== "preview-base";
  const computed = Object.fromEntries(PARITY_STYLE_KEYS.map((key) => [key,
    key === "backgroundColor" ? (theme === "day" ? "rgb(235, 229, 216)" : "rgb(41, 38, 58)")
      : key === "color" ? (theme === "day" ? "rgb(25, 38, 34)" : "rgb(245, 238, 223)")
        : key === "borderColor" ? (theme === "day" ? "rgb(216, 208, 193)" : "rgb(68, 64, 84)")
          : key === "borderRadius" ? (adapted ? "10px" : "9999px")
            : key === "fontSize" ? (adapted ? "17.6px" : "14px")
              : key === "fontFamily" ? (adapted ? "Georgia, serif" : "Arial")
                : key === "fontWeight" ? "600"
                  : key === "minHeight" ? (adapted ? "51.2px" : "40px")
                    : key === "paddingBlockStart" ? (adapted ? "10.4px" : "0px") : "12px",
  ]));
  const tokens = { "--color-background": theme, "--color-primary": theme === "day" ? "#9a3f24" : "#f2b75a" };
  const consumerContext = adapted ? "personal-planner-task-actions" : null;
  const route = context === "planner"
    ? { appearance: theme }
    : { consumer: "personal-planner", kit: "none", theme: theme === "day" ? "light" : "dark", context: adapted ? "personal-planner-task-actions" : "base" };
  return {
    route,
    button: {
      variant: "secondary", shape: "pill", className: adapted ? "quiet-action" : "", consumerContext,
      layoutClass: device === "phone" ? "mobile-next-step-bar" : "next-card",
      computed, tokens,
      focusOutline: theme === "day" ? "rgb(154, 63, 36) solid 2px" : "rgb(242, 183, 90) solid 2px",
      box: { width: 120, height: 51.2 },
    },
    interaction: { keyboardFocused: true, keyboardActivated: true, clickCount: 1, mutationRequests: 0, dialogOpened: context === "planner" },
    pageErrors: [],
    resources: [{ url: `${context}.js`, sha256: "a".repeat(64) }],
  };
}

function validProof() {
  return {
    schema: "rcl-consumer-token-parity/v1",
    consumer: "personal-planner",
    component: "react-component-library:Button@2.2.17",
    variant: "secondary",
    consumerContext: { id: "personal-planner-task-actions", selector: ".task-actions button", className: "quiet-action", ownerOverrides: [{ selector: ".task-actions button", declarations: ["min-height: 3.2rem"] }], source: "scenarios/personal-planner/ui/src/styles.css" },
    interactionScope: { claim: "style-and-token-parity-with-separate-interaction-observations", fullInteractionParity: false, rclPreview: "style preview", personalPlannerConsumer: "dialog observation" },
    generatedAt: "2026-12-08T13:00:00.000Z",
    servedBuilds: { reactComponentLibrary: { identity: `sha256:${"a".repeat(64)}` }, personalPlanner: { identity: `sha256:${"b".repeat(64)}` } },
    sourceHashes: { rcl: "a".repeat(64), planner: "b".repeat(64), tokens: "c".repeat(64), story: "d".repeat(64) },
    consumerCssBundles: [{ path: "dist/assets/index.css", sha256: "e".repeat(64) }],
    cases: ["day", "night"].flatMap((scheme) => ["phone", "tablet", "desktop"].map((device) => ({
      scheme,
      device,
      viewport: expectedViewport(device),
      previewBase: side(scheme, device, "preview-base"),
      preview: side(scheme, device, "preview-paired"),
      planner: side(scheme, device, "planner"),
    }))),
  };
}

test("accepts style/token parity with separate interaction observations", () => {
  assert.doesNotThrow(() => assertConsumerParityProof(validProof()));
});

test("rejects a style drift between RCL preview and Planner consumer", () => {
  const proof = validProof();
  proof.cases[0].planner.button.computed.backgroundColor = "rgb(0, 0, 0)";
  assert.throws(() => assertConsumerParityProof(proof), /computed backgroundColor differs/);

  const tokenDrift = validProof();
  tokenDrift.cases[0].planner.button.tokens["--color-primary"] = "#000000";
  assert.throws(() => assertConsumerParityProof(tokenDrift), /owner tokens differ/);
});

test("rejects a missing keyboard activation or unpinned consumer bundle", () => {
  const noActivation = validProof();
  noActivation.cases[1].planner.interaction.keyboardActivated = false;
  assert.throws(() => assertConsumerParityProof(noActivation), /keyboard activation was not observed/);

  const noBundle = validProof();
  noBundle.consumerCssBundles = [];
  assert.throws(() => assertConsumerParityProof(noBundle), /consumer CSS bundle hashes/);
});

test("rejects unpinned served build identities", () => {
  const proof = validProof();
  proof.servedBuilds.reactComponentLibrary.identity = "unknown";
  assert.throws(() => assertConsumerParityProof(proof), /served RCL build identity/);
});

test("keeps the Button story and consumer business interaction outcomes separate", () => {
  const proof = validProof();
  proof.interactionScope.fullInteractionParity = true;
  assert.throws(() => assertConsumerParityProof(proof), /must not be reported as parity/);

  const wrongPreviewState = validProof();
  wrongPreviewState.cases[0].preview.interaction.dialogOpened = true;
  assert.throws(() => assertConsumerParityProof(wrongPreviewState), /RCL Button story must not claim Planner dialog behavior/);
});

test("rejects missing viewport cases and page errors", () => {
  const incomplete = validProof();
  incomplete.cases.pop();
  assert.throws(() => assertConsumerParityProof(incomplete), /cover day\/night at phone, tablet, and desktop/);

  const errored = validProof();
  errored.cases[2].preview.pageErrors.push("Uncaught error");
  assert.throws(() => assertConsumerParityProof(errored), /RCL preview has page errors/);
});
