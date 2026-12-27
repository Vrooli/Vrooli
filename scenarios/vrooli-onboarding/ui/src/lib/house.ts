import type { HouseSpec, KindId, JobId, PartSpec, RoomSpec, WorldChoice } from "@vrooli/house-world";
import { type GetHouseResponse, Light, type World } from "@vrooli/proto-types/vrooli-onboarding/v1/house/house_pb";
import { type App, type GetOverviewResponse, Mode, type Part, PartState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { API_BASE } from "../api/base";
import { lightOf } from "./apps";

export type LightName = WorldChoice["light"];

const LIGHTS: Record<LightName, Light> = { night: Light.NIGHT, dusk: Light.DUSK, day: Light.DAY };
const FIRST: WorldChoice = { house: "town", place: "hills", light: "night" };

/** What the picture gets from an answer. The picture falls back by itself on a name it does not know. */
export function worldChoice(world: World | undefined): WorldChoice {
  if (!world) return FIRST;
  const light = (Object.keys(LIGHTS) as LightName[]).find((name) => LIGHTS[name] === world.light) ?? FIRST.light;
  return { house: world.house as WorldChoice["house"], place: world.place as WorldChoice["place"], light };
}

export const lightValue = (name: LightName): Light => LIGHTS[name];

export const iconUrl = (app: App): string | undefined =>
  app.iconPath ? `${API_BASE.replace(/\/$/, "")}/${app.iconPath.replace(/^\//, "")}` : undefined;

export function roomSpec(app: App): RoomSpec {
  return {
    id: app.id,
    name: app.name,
    kind: (app.room?.kind || "study") as KindId,
    glow: lightOf(app.state),
    column: app.room?.column,
    floor: app.room?.floor,
    iconUrl: iconUrl(app),
  };
}

function partSpec(part: Part): PartSpec {
  const glow: PartSpec["glow"] =
    part.state === PartState.AWAKE || part.state === PartState.SLOW ? "awake"
      : part.state === PartState.OFF ? "off"
        : part.state === PartState.TROUBLE ? "trouble" : "asleep";
  return {
    id: part.id,
    name: part.name,
    job: part.job as JobId,
    glow,
    users: part.neededBy.map((link) => link.id),
    needs: part.neededBy.filter((link) => link.required).map((link) => link.id),
  };
}

export const isInstalled = (part: Part): boolean => part.state !== PartState.NOT_INSTALLED;

/** One app that sleeps when nobody uses it. It gets a cabin. */
export const aloneIn = ({ rooms }: GetOverviewResponse): App | undefined => (rooms.length === 1 && rooms[0]?.mode === Mode.WHEN_NEEDED ? rooms[0] : undefined);

export function houseSpec(overview: GetOverviewResponse, house: GetHouseResponse | undefined, world: WorldChoice): HouseSpec {
  return {
    shape: aloneIn(overview) ? "cabin" : "house",
    world,
    rooms: overview.rooms.map(roomSpec),
    parts: overview.parts.filter(isInstalled).map(partSpec),
    size: house && house.columns > 0 && house.floors > 0 ? { columns: house.columns, floors: house.floors } : undefined,
  };
}

/** What a card carries while it is dragged to the house. */
export const DRAGGED = "application/x-vrooli-app";

/** By day the sky is light everywhere but here, so words on it stay white. */
export const hasDarkSky = ({ place, light }: WorldChoice): boolean => light !== "day" || place === "moon";
