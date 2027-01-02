import { describe, expect, it } from "vitest";
import type { PictureModel } from "./picture";
import { RING_RADIUS, cameraAngleFor, colourFor, planetAngle, sceneFromPicture } from "./scene";

function model(overrides: Partial<PictureModel> = {}): PictureModel {
  return {
    star: { doors: [{ name: "GitHub", shape: "arched", rings: false }] },
    train: [],
    planets: [
      { id: "echo", name: "Echo", status: "named", kind: "planet", where: "", doors: [{ name: "GitHub", shape: "arched", rings: false }], asking: 2 },
      { id: "nova", name: "Nova", status: "named", kind: "planet", where: "", doors: [], asking: 0 }
    ],
    asking: [],
    ...overrides
  };
}

describe("the scene", () => {
  // [REQ:SEC-PICTURE-002]
  it("gives a planet a fixed place that does not move between renders", () => {
    const first = sceneFromPicture(model());
    const second = sceneFromPicture(model());
    expect(first.planets.map((planet) => planet.position)).toEqual(second.planets.map((planet) => planet.position));
    expect(planetAngle("echo")).toBe(planetAngle("echo"));
  });

  // [REQ:SEC-PICTURE-002]
  it("puts every planet on the ring and each door against its planet", () => {
    const scene = sceneFromPicture(model());
    for (const planet of scene.planets) {
      expect(Math.hypot(planet.position.x, planet.position.z)).toBeCloseTo(RING_RADIUS, 5);
    }
    expect(scene.planets[0]?.doors.map((door) => door.name)).toEqual(["GitHub"]);
  });

  // [REQ:SEC-PICTURE-002]
  it("carries the asking count and gives each agent one colour", () => {
    const scene = sceneFromPicture(model());
    expect(scene.planets.find((planet) => planet.id === "echo")?.asking).toBe(2);
    expect(scene.planets.find((planet) => planet.id === "echo")?.colour).toBe(colourFor("echo"));
    expect(colourFor("echo")).toBe(colourFor("echo"));
  });

  // [REQ:SEC-PICTURE-002]
  it("keeps the star at the middle", () => {
    expect(sceneFromPicture(model()).star.position).toEqual({ x: 0, y: 0, z: 0 });
  });

  // [REQ:SEC-PICTURE-002]
  it("turns the camera to what you pressed, and looks straight down the ring with nothing pressed", () => {
    const scene = sceneFromPicture(model());
    expect(cameraAngleFor(scene, null)).toBe(0);
    expect(cameraAngleFor(scene, "nope")).toBe(0);
    expect(Number.isFinite(cameraAngleFor(scene, "echo"))).toBe(true);
    expect(cameraAngleFor(scene, "echo")).toBe(cameraAngleFor(sceneFromPicture(model()), "echo"));
    expect(cameraAngleFor(scene, "echo")).not.toBe(cameraAngleFor(scene, "nova"));
  });
});
