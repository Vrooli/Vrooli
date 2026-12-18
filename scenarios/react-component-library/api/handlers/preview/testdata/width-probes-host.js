// The host side of the width-readings browser test: the role of the harness
// page. It takes the natural reading of each case, asks readAtWidths for the
// rest and reports what came back to the test page.
// The probe page is a data URL (a file frame loads slower than headless
// virtual time runs); FRAME_SOURCE is its text. Parameters travel in the fragment.
const frameBlob = "data:text/html;charset=utf-8," + encodeURIComponent(window.FRAME_SOURCE);
const results = [];
const probeCalls = { count: 0 };

for (const name of ["spills", "squeezes", "adapts", "fixedPanel", "narrow", "silent", "slow"]) {
  // The natural subject of the case, as the harness measured it at this viewport.
  const naturalWidth = name === "narrow" ? 120 : innerWidth;
  probeCalls.count = 0;
  const readings = await readAtWidths(window, {
    widths: parseReadingWidths("320, 390,390,50,abc,9999"),
    subject: { width: naturalWidth, height: 40 },
    environment: readEnvironment(document),
    ...(name === "slow" ? {} : { timeoutMs: name === "silent" ? 1500 : 12000 }),
    probeURL: (width) => {
      probeCalls.count += 1;
      return `${frameBlob}#case=${name}&viewportWidth=${width}`;
    },
  });
  results.push({
    name,
    probeCalls: probeCalls.count,
    framesLeft: document.querySelectorAll("[data-rcl-width-probe]").length,
    readings: readings.map((reading) => ({
      reading: reading.reading,
      width: reading.environment.width,
      environment: reading.environment,
      subjectWidth: reading.subject.width,
      checks: Object.fromEntries(reading.checks.map((check) => [check.id, `${check.verdict}${check.reason ? ":" + check.reason : ""}`])),
      checkIds: reading.checks.map((check) => check.id),
    })),
  });
}
// The visit opens its frames first and collects them last (startWidthReadings): the
// frames exist at once, answer while the visit does other work, and read as
// readAtWidths reads; a visit that never mounts takes them back.
const spillsFrame = (width) => `${frameBlob}#case=spills&viewportWidth=${width}`;
const started = startWidthReadings(window, { widths: [320, 390], probeURL: spillsFrame, timeoutMs: 12000 });
const framesAfterStart = document.querySelectorAll("[data-rcl-width-probe]").length;
await new Promise((resolve) => setTimeout(resolve, 1500));
const collected = await started.readings({ width: innerWidth, height: 40 }, readEnvironment(document));
const abandoned = startWidthReadings(window, { widths: [320, 390], probeURL: spillsFrame, timeoutMs: 12000 });
abandoned.cancel();
const framesAfterCancel = document.querySelectorAll("[data-rcl-width-probe]").length;
const afterCancel = await abandoned.readings({ width: innerWidth, height: 40 }, readEnvironment(document));
const early = {
  framesAfterStart,
  framesAfterCancel,
  framesLeft: document.querySelectorAll("[data-rcl-width-probe]").length,
  collected: collected.map((reading) => ({ width: reading.environment.width, contain: reading.checks.find((check) => check.id === "contain").verdict })),
  afterCancel: afterCancel.map((reading) => reading.checks.map((check) => `${check.verdict}:${check.reason}`).join(",")),
};
parent.postMessage({ type: "width-probes-done", viewport: innerWidth, results, early }, "*");
