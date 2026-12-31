"use strict";
// Coalesce redraws into one private alert. Notification Hub owns channel
// selection and delivery. A failed attempt remains visible in Activity.
let alertTimer,
  alertAttempt = "",
  alertError = "";
function alertWeek(date = new Date()) {
  const monday = new Date(date);
  monday.setDate(date.getDate() - ((date.getDay() + 6) % 7));
  monday.setHours(0, 0, 0, 0);
  return monday;
}
function scheduleBrandAlerts() {
  clearTimeout(alertTimer);
  if (!SV.n_hub) {
    alertError = "";
    alertAttempt = "";
    return;
  }
  alertTimer = setTimeout(async () => {
    const queue = pendingActivity();
    const week = alertWeek().toISOString();
    const weekly = SV.n_week && SV.lastAlertWeek !== week;
    const round = SV.n_done ? ACT.done.find((row) => row[3] === "round") : null;
    const state = String(
      hash(
        JSON.stringify([
          queue.map((item) => [item.k, item.id, item.d]).sort(),
          round?.[1],
          SV.n_week ? week : null,
        ]),
      ),
    );
    if ((!weekly && state === SV.lastAlertState) || state === alertAttempt)
      return;
    alertAttempt = state;
    try {
      if (queue.length || weekly || (round && round[1] !== SV.lastRoundAlert)) {
        await flushWorkspace();
        if (!SV.n_hub) return;
        await api("/alerts", {
          method: "POST",
          body: {
            pending: queue.length,
            weekly: !!weekly,
            round: !!(round && round[1] !== SV.lastRoundAlert),
            state,
          },
        });
      }
      SV.lastAlertState = state;
      if (weekly) SV.lastAlertWeek = week;
      if (round) SV.lastRoundAlert = round[1];
      alertError = "";
      scheduleSave();
    } catch (e) {
      alertError = e.message;
      say("Alert unavailable. " + e.message);
    }
  }, 650);
}
A.retryAlert = () => {
  alertAttempt = "";
  alertError = "";
  draw(1);
};
