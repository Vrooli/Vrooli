import type { DoorShape, PictureModel, PlanetKind } from "./picture";

// The design's picture in space: planets on a fixed ring around the star, each
// door placed against its planet, and the camera that turns to what you pressed.
//
// This is the pure half of the 3D scene, so the sky can be read and tested
// without a renderer. The scene is laid out once from the PictureModel and never
// invented: "A planet never moves. It gets a place when the agent joins and keeps
// it." The renderer (CSS 3D here; three.js or another is a drop-in for the same
// model) only draws what this returns.

export type Vec3 = { x: number; y: number; z: number };
export type SceneDoor = { name: string; shape: DoorShape; rings: boolean; position: Vec3 };
export type ScenePlanet = { id: string; name: string; kind: PlanetKind; position: Vec3; colour: string; asking: number; doors: SceneDoor[] };
export type Scene = { star: { position: Vec3; doors: SceneDoor[] }; planets: ScenePlanet[] };

export const RING_RADIUS = 3;

// The design's one job per colour: an agent's colour is its planet and its marks;
// orange-red is "someone needs you"; the star is yours.
export const ORANGE_RED = "#e8590c";
const AGENT_COLOURS = ["#6aa9ff", "#8ee0b0", "#d7a021", "#c58cff", "#5fc9d0", "#ff9d7a"];

function hashString(value: string): number {
  let hash = 2166136261;
  for (const char of value) {
    hash ^= char.charCodeAt(0);
    hash = Math.imul(hash, 16777619);
  }
  return hash >>> 0;
}

// An agent keeps one colour, the same as its planet and its marks.
export function colourFor(id: string): string {
  return AGENT_COLOURS[hashString(id) % AGENT_COLOURS.length] ?? "#6aa9ff";
}

// A planet's place on the ring is fixed by who it is, never by the order it
// happens to appear in, so the sky does not shuffle between renders.
export function planetAngle(id: string): number {
  return ((hashString(id) % 3600) / 3600) * Math.PI * 2;
}

// Build the scene from the plain picture. Nothing is added that the picture did
// not already hold.
export function sceneFromPicture(model: PictureModel): Scene {
  const planets: ScenePlanet[] = model.planets.map((planet) => {
    const angle = planetAngle(planet.id);
    const position: Vec3 = { x: Math.cos(angle) * RING_RADIUS, y: 0, z: Math.sin(angle) * RING_RADIUS };
    const doors: SceneDoor[] = planet.doors.map((door, index) => {
      const spread = (index - (planet.doors.length - 1) / 2) * 0.24;
      const doorAngle = angle + spread;
      return { name: door.name, shape: door.shape, rings: door.rings, position: { x: Math.cos(doorAngle) * RING_RADIUS, y: 0.6, z: Math.sin(doorAngle) * RING_RADIUS } };
    });
    return { id: planet.id, name: planet.name, kind: planet.kind, position, colour: colourFor(planet.id), asking: planet.asking, doors };
  });
  return { star: { position: { x: 0, y: 0, z: 0 }, doors: [] }, planets };
}

// The camera turns the ring so the thing you pressed faces you, in degrees, for
// a scene rendered with a Y rotation. No target looks straight down the ring.
export function cameraAngleFor(scene: Scene, targetId: string | null): number {
  if (!targetId) return 0;
  const planet = scene.planets.find((candidate) => candidate.id === targetId);
  if (!planet) return 0;
  const degrees = (angle: number) => (angle * 180) / Math.PI;
  return 90 - degrees(Math.atan2(planet.position.z, planet.position.x));
}
