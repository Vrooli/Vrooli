// The host side of the environment-bridge browser test: posts environment
// messages to a real frame and records what comes back.
const frame = document.getElementById("frame");
const received = [];
window.addEventListener("message", (event) => received.push(event.data));
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

async function waitFor(type) {
  for (let attempt = 0; attempt < 500; attempt += 1) {
    const found = received.find((message) => message && message.type === type);
    if (found) return found;
    await sleep(10);
  }
  throw new Error(`no ${type} message arrived`);
}

async function post(message) {
  received.length = 0;
  frame.contentWindow.postMessage(message, "*");
}

const steps = [
  { name: "enlarge text, flip direction and reduce motion", send: { textScale: 2, dir: "rtl", motion: "reduce" } },
  { name: "return the text size only", send: { textScale: 1 } },
  { name: "unsupported values change nothing", send: { dir: "sideways", motion: "fast", textScale: 3 } },
];
const results = [];
await waitFor("frame-ready");
for (const step of steps) {
  await post({ type: "rcl-preview-environment", ...step.send });
  const applied = await waitFor("rcl-preview-environment-applied");
  const measured = await waitFor("rcl-story-measure");
  results.push({
    name: step.name,
    applied: applied.environment,
    identity: { id: applied.id, story: applied.story, version: applied.version },
    measured: measured.fixtureChecks.environment,
    schema: measured.fixtureChecks.schema,
    reading: measured.fixtureChecks.reading,
    clip: measured.fixtureChecks.checks.find((check) => check.id === "clip").verdict,
  });
}
// The theme bridge and the text scale share the same inline custom properties:
// neither may clobber the other. The scale is 1.5 here, so a stylesheet token
// of 14px reads 21px.
const bodySize = async (message) => {
  await post(message);
  return (await waitFor("rcl-theme-applied")).bodySize;
};
await post({ type: "rcl-preview-environment", textScale: 1.5 });
await waitFor("rcl-story-measure");
const themeSteps = {
  scaledStylesheet: (await (async () => { await post({ type: "rcl-theme-apply", themeId: "none", tokens: {} }); return (await waitFor("rcl-theme-applied")).bodySize; })()),
  themedToken: await bodySize({ type: "rcl-theme-apply", themeId: "big", tokens: { "--text-body-size": "20px" } }),
  themeRemoved: await bodySize({ type: "rcl-theme-apply", themeId: "none", tokens: {} }),
};
results.push({ name: "theme tokens and text scale", ...themeSteps });
await post({ type: "rcl-preview-environment", textScale: 1 });
await waitFor("rcl-story-measure");
results.push({ name: "scale cleared after a theme", unscaled: await bodySize({ type: "rcl-theme-apply", themeId: "none", tokens: {} }) });

// A frame other than the host's own cannot change the environment.
const stranger = document.getElementById("stranger");
received.length = 0;
stranger.contentWindow.eval(`window.top.document.getElementById("frame").contentWindow.postMessage({ type: "rcl-preview-environment", textScale: 2 }, "*")`);
await sleep(150);
results.push({ name: "messages from another frame are ignored", replies: received.filter((m) => m.type === "rcl-preview-environment-applied").length });

// A message targeting another story is not for this frame.
await post({ type: "rcl-preview-environment", story: "some-other-story", textScale: 2 });
await sleep(150);
results.push({ name: "messages targeting another story are ignored", replies: received.filter((m) => m.type === "rcl-preview-environment-applied").length });

// A message of any other type is not an environment change.
await post({ type: "rcl-preview-environment-ish" });
await sleep(150);
results.push({ name: "other messages are ignored", replies: received.filter((m) => m.type !== "frame-ready").length });

document.getElementById("out").textContent = JSON.stringify(results);
document.documentElement.dataset.done = "true";
