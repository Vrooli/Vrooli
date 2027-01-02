"use strict";

// Serialize notifications. Redraws during a send request one fresh evaluation,
// so a slow response cannot replace a newer receipt.
let alertTimer,
  alertSending = false,
  alertQueued = false,
  alertFailure;
function alertWeek(date = new Date()) {
  const monday = new Date(date);
  monday.setDate(date.getDate() - ((date.getDay() + 6) % 7));
  monday.setHours(0, 0, 0, 0);
  return monday;
}

function alertStatus() {
  if (!SV.n_hub) return "";
  if (alertSending) return '<div class="note">Sending alert…</div>';
  if (!alertFailure) return "";
  return `<div class="note w"><span class="g">${esc(alertFailure.message)}</span><button class="btn" data-a="retryAlert">Retry alert</button></div>`;
}

function updateAlertStatus() {
  const panel = $("#alert-status");
  if (panel) panel.innerHTML = alertStatus();
}

function scheduleBrandAlerts() {
  clearTimeout(alertTimer);
  if (!SV.n_hub) {
    alertQueued = false;
    alertFailure = undefined;
    return;
  }
  if (alertSending) {
    alertQueued = true;
    return;
  }
  alertTimer = setTimeout(sendBrandAlert, 650);
}

function alertSnapshot() {
  const queue = pendingActivity();
  const week = SV.n_week ? alertWeek().toISOString() : null;
  const round = SV.n_done
    ? ACT.done.find((row) => row[3] === "round")?.[1]
    : undefined;
  const state = String(
    hash(
      JSON.stringify([
        queue.map((item) => [item.k, item.id, item.d]).sort(),
        round,
        week,
      ]),
    ),
  );
  return { week, round, state, pending: queue.length };
}

async function sendBrandAlert() {
  if (alertSending || !SV.n_hub) return;
  const { week, round, state, pending } = alertSnapshot();
  const weekly = !!week && week !== SV.lastAlertWeek;
  const roundReady = !!round && round !== SV.lastRoundAlert;
  if (alertFailure?.state === state) return;
  alertFailure = undefined;
  if (!weekly && !roundReady && state === SV.lastAlertState) {
    updateAlertStatus();
    return;
  }
  try {
    if (pending || weekly || roundReady) {
      alertSending = true;
      updateAlertStatus();
      await flushWorkspace();
      if (!SV.n_hub) return;
      if (alertSnapshot().state !== state) {
        alertQueued = true;
        return;
      }
      const receipt = await api("/alerts", {
        method: "POST",
        body: { pending, weekly, round: roundReady, state },
      });
      if (receipt?.accepted !== true)
        throw Error("Notification Hub did not confirm receipt.");
    }
    SV.lastAlertState = state;
    if (weekly) SV.lastAlertWeek = week;
    if (roundReady) SV.lastRoundAlert = round;
    scheduleSave();
  } catch (e) {
    if (SV.n_hub) {
      alertFailure = { state, message: "Alert unavailable. " + e.message };
      say(alertFailure.message);
    }
  } finally {
    alertSending = false;
    updateAlertStatus();
    if (alertQueued) {
      alertQueued = false;
      scheduleBrandAlerts();
    }
  }
}

A.retryAlert = () => {
  clearTimeout(alertTimer);
  alertFailure = undefined;
  return sendBrandAlert();
};
