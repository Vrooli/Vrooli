import { colourFor, planetAngle } from "../picture/scene";
import type { ReplayStep } from "./replay";

// The design's Timeline picture: "the sky at that hour". Every agent that moved
// that night keeps a planet on the ring — its place fixed by who it is, as ever
// — and the agent in the current step is the one lit: its ship on the way on the
// first beat, at the door on the second, and turned away on a refusal. Like the
// rest of the picture, it holds nothing the night's real steps did not.

export type SkyPlanet = { id: string; angle: number; colour: string; active: boolean };

export type Sky = {
  planets: SkyPlanet[];
  actor: string;
  place: string;
  phase: "fly" | "door";
  refused: boolean;
  joined: number;
};

export function skyForStep(steps: ReplayStep[], index: number, beat: "fly" | "door"): Sky | null {
  const step = steps[index];
  if (!step) return null;
  const actors = Array.from(new Set(steps.map((entry) => entry.actor)));
  const planets: SkyPlanet[] = actors.map((id) => ({
    id,
    angle: planetAngle(id),
    colour: colourFor(id),
    active: id === step.actor
  }));
  return { planets, actor: step.actor, place: step.place, phase: beat, refused: step.refused, joined: step.joined };
}
