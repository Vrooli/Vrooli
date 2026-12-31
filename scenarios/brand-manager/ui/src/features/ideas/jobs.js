"use strict";

function validCandidate(item) {
  if (
    typeof item?.id !== "string" ||
    !item.id.trim() ||
    typeof item.assetId !== "string" ||
    !item.assetId.trim()
  )
    throw Error("The new idea has no image.");
  return item;
}

function candidateIdea(item, source, text) {
  validCandidate(item);
  return {
    i: item.id,
    k: item.id,
    assetId: item.assetId,
    src: "api/v1/workspace/assets/" + encodeURIComponent(item.assetId),
    mediaType: item.mediaType,
    v: item.mediaType === "image/svg+xml",
    c: item.concept || text || source?.c,
    s: "N",
    parent: source?.k,
    t: item.createdAt?.slice(0, 10),
    createdAt: item.createdAt,
    origin: item.origin?.replace(/^CANDIDATE_ORIGIN_/, ""),
    prompt: item.prompt,
    model: item.model,
    seed: item.seed,
    role: item.role,
    note: item.note,
  };
}

// ExploreCandidates continues server-side when a client disconnects.
// Match its two-hour processing budget and stop only between batches.
const imageJobTimeout = 2 * 60 * 60 * 1000 + 30000;

function updateDrawingStatus() {
  const status = $("#drawingStatus");
  if (!status) return;
  const jobs = ACT.run.filter((job) => job.id === R.id);
  status.hidden = !jobs.length;
  status.className = jobs.length ? "note" : "";
  status.textContent = jobs
    .map((job) => job.c + (job.w ? " · " + job.w + "%" : ""))
    .join(" · ");
}

function refreshDrawingActivity() {
  if (R.p === "activity") draw(1);
  else if (R.p === "brand") updateDrawingStatus();
}

function startDrawingJob(brand, title, kind) {
  const job = {
    id: brand.id,
    t: brand.name + " · " + title,
    c: "Preparing",
    w: 0,
    ...kind,
  };
  ACT.run.unshift(job);
  refreshDrawingActivity();
  return job;
}

function finishDrawingJob(job, summary, failure) {
  ACT.run = ACT.run.filter((item) => item !== job);
  ACT.done.unshift([
    [summary, failure].filter(Boolean).join(" · "),
    new Date().toLocaleString(),
    job.id,
    failure ? "incomplete" : "round",
  ]);
  refreshDrawingActivity();
  if (SV.n_hub && !failure) scheduleBrandAlerts();
}

A.stopRound = (id) => {
  const job = ACT.run.find((item) => item.id === id && item.canStop);
  if (!job) return;
  job.stopped = true;
  job.canStop = false;
  job.c = "Stopping after this batch";
  refreshDrawingActivity();
};
