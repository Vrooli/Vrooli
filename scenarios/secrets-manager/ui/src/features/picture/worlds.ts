import { crews } from "../agents/crews";
import type { PicturePlanet } from "./picture";
import { colourFor } from "./scene";
export type World = { slot: number; planet: PicturePlanet; x: number; y: number; r: number; color: string };
// Keep inhabited positions stable as the system grows. Unoccupied sites
// belong exclusively to the renderer and never enter the access model.
export const orbits = [25, 34, 42] as const;
const sites = [
  [1, 47],
  [2, 148],
  [1, 233],
  [2, 320],
  [0, 184],
  [0, 350],
  [2, 86],
  [2, 271],
  [2, 17],
  [0, 125],
  [1, 202],
  [1, 296],
] as const;
const order = sites.map((_, i) => i);
function position(slot: number) {
  const [orbit, degrees] = sites[slot] ?? sites[0];
  const angle = (degrees * Math.PI) / 180;
  const distance = orbits[orbit];
  return { slot, x: 50 + distance * Math.cos(angle), y: 50 + distance * Math.sin(angle) };
}

export function wilderness(worlds: World[]) {
  const occupied = new Set(worlds.filter((w) => w.planet.kind !== "rocket").map((w) => w.slot));
  return order.filter((slot) => slot < 7 && !occupied.has(slot)).map(position);
}

export function layout(planets: PicturePlanet[], slots: Map<string, number>): World[] {
  const groups: PicturePlanet[] =
    planets.length <= 12
      ? planets
      : crews(planets).map((crew, i) => {
          return {
            where: "",
            status: "named",
            id: "crew-" + i,
            name: "Crew " + (i + 1),
            kind: "planet",
            doors: crew.flatMap((p) => p.doors),
            asking: crew.reduce((sum, p) => sum + p.asking, 0),
          };
        });
  for (const id of slots.keys()) if (!groups.some((g) => g.id === id)) slots.delete(id);
  return groups.map((planet) => {
    const slot = slots.get(planet.id) ?? order.find((n) => ![...slots.values()].includes(n)) ?? 0;
    slots.set(planet.id, slot);
    return {
      planet,
      ...position(slot),
      r: groups.length > 7 ? 4.6 : 5.9,
      color: planet.kind === "stopped" ? "#8495a3" : colourFor(planet.id),
    };
  });
}
