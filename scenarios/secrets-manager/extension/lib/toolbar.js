// The design's toolbar button, as a pure decision.
//
// final/SPEC.md: the button has seven looks, and "if several are true, the
// first of these wins: not the real site, can't reach, locked, agent in this
// tab, waiting, login here, nothing." That order is the whole of this module.
// Nothing here reads the browser; the background worker hands in the facts and
// draws whatever this returns, so the order can be tested without a browser.

// First wins.
export const TOOLBAR_ORDER = [
  "lookalike",
  "unreachable",
  "locked",
  "agent_driving",
  "waiting",
  "login_here",
  "nothing"
];

// What each state looks like. `color` is the badge and dot colour; `urgent`
// states carry a red number; `dashed` is the outline the design uses when the
// local program cannot be reached.
export const TOOLBAR_LOOK = {
  lookalike:     { label: "Not the real site",  color: "#c0392b", urgent: true },
  unreachable:   { label: "Can't reach the vault", color: "#5b6472", dashed: true },
  locked:        { label: "Locked",             color: "#2b2f3a" },
  agent_driving: { label: "Agent in this tab",  color: "#d7a021" },
  waiting:       { label: "Waiting",            color: "#e8590c", urgent: true },
  login_here:    { label: "Login here",         color: "#e8590c" },
  nothing:       { label: "Nothing here",       color: "#8b93a1" }
};

const WHEN = {
  lookalike: (facts) => facts.looksLikeKnownSite === true,
  unreachable: (facts) => facts.unreachable === true,
  locked: (facts) => facts.locked === true,
  agent_driving: (facts) => facts.agentDriving === true,
  waiting: (facts) => Number(facts.waitingCount) > 0,
  login_here: (facts) => facts.loginFits === true
};

// facts: { looksLikeKnownSite, unreachable, locked, agentDriving, waitingCount,
//          loginFits }. "nothing" is the floor and needs no fact.
export function toolbarState(facts = {}) {
  const key = TOOLBAR_ORDER.find((state) => state === "nothing" || WHEN[state](facts)) || "nothing";
  const look = TOOLBAR_LOOK[key];
  return {
    key,
    label: look.label,
    color: look.color,
    urgent: look.urgent === true,
    dashed: look.dashed === true,
    badge: key === "waiting" ? String(Number(facts.waitingCount) || 0) : ""
  };
}
