// The design's "Fun, with limits": ten passers-by, one at a time, about once a
// minute, on Home and behind everything. Press one and it says what it is.
//
// They may never look like an agent, a door or a saucer, wear yellow or
// orange-red, cover a label, make a sound, or appear with less movement set.
// This module is those rules, so they can be tested without the sky.

export type PasserShape = "kite" | "leaf" | "paper-plane" | "jellyfish" | "acorn" | "snowflake" | "feather" | "umbrella" | "anchor" | "lantern";

export type PasserBy = { id: string; name: string; says: string; shape: PasserShape; colour: string };

// What an agent, a door and a saucer look like. A passer-by may never wear one
// of these shapes.
export const AGENT_SHAPES = ["planet", "door", "saucer"];

// The colours the design reserves: yellow is "someone is inside", orange-red is
// "someone needs you", and teal is the button that moves things on. A passer-by
// may never wear one.
export const FORBIDDEN_COLOURS = ["#ffd23f", "#e8590c", "#17596b"];

// The ten, each a plain thing that says plainly what it is. Their colours are
// cool and quiet, never the reserved ones.
export const PASSERS_BY: PasserBy[] = [
  { id: "kite", name: "a kite", says: "A kite. Just passing through.", shape: "kite", colour: "#8fb9c9" },
  { id: "leaf", name: "a leaf", says: "A leaf, on the wind. Nothing to do with your logins.", shape: "leaf", colour: "#8fb79a" },
  { id: "paper-plane", name: "a paper plane", says: "A paper plane, folded and flung.", shape: "paper-plane", colour: "#b9c2cc" },
  { id: "jellyfish", name: "a jellyfish", says: "A jellyfish, drifting by.", shape: "jellyfish", colour: "#b7a5d8" },
  { id: "acorn", name: "an acorn", says: "An acorn, fallen from somewhere.", shape: "acorn", colour: "#b6a488" },
  { id: "snowflake", name: "a snowflake", says: "A snowflake. It will not last.", shape: "snowflake", colour: "#a9c6d8" },
  { id: "feather", name: "a feather", says: "A feather. Nothing is wrong.", shape: "feather", colour: "#c4c0b4" },
  { id: "umbrella", name: "an umbrella", says: "An umbrella, blown along.", shape: "umbrella", colour: "#a3aebf" },
  { id: "anchor", name: "an anchor", says: "An anchor. Nowhere near water.", shape: "anchor", colour: "#9aa7b4" },
  { id: "lantern", name: "a lantern", says: "A lantern, unlit and harmless.", shape: "lantern", colour: "#c0b48f" }
];

// About once a minute.
export const CADENCE_MS = 60_000;

export function mayPass(input: { enabled: boolean; reducedMotion: boolean }): boolean {
  return input.enabled && !input.reducedMotion;
}

// One at a time, about once a minute. The ones you have not met come first, so
// the ten do not repeat until you have seen them all; once you have, they start
// again.
export function nextPasserBy(input: { since: number; now: number; seen: string[]; turn: number }): { passer: PasserBy | null; dueInMs: number } {
  const elapsed = input.now - input.since;
  if (elapsed < CADENCE_MS) return { passer: null, dueInMs: CADENCE_MS - elapsed };
  const unseen = PASSERS_BY.filter((passer) => !input.seen.includes(passer.id));
  const pool = unseen.length > 0 ? unseen : PASSERS_BY;
  const passer = pool[Math.abs(Math.trunc(input.turn)) % pool.length] ?? null;
  return { passer, dueInMs: CADENCE_MS };
}
