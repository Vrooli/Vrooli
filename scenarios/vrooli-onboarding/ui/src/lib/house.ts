import type { Want } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import type { HousePackage } from "../hooks/usePicture";
import { t } from "../i18n";
import { houses, jobs, kinds, places, type HouseSpec, type KindId, type PartSpec, type RoomSpec, type WorldChoice } from "@vrooli/house-world";
import { isRecord } from "./values";
import { type GetHouseResponse, Light, type World } from "@vrooli/proto-types/vrooli-onboarding/v1/house/house_pb";
import { type App, type GetOverviewResponse, Mode, type Part, PartState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { API_BASE } from "../api/base";
import { lightOf } from "./apps";

export type LightName = WorldChoice["light"];

const LIGHTS: Record<LightName, Light> = { night: Light.NIGHT, dusk: Light.DUSK, day: Light.DAY };
const FIRST: WorldChoice = { house: "town", place: "hills", light: "night" };

const isLight = (value: unknown): value is LightName => typeof value === "string" && Object.hasOwn(LIGHTS, value);
export const roomKind = (kind?: string): KindId => kinds.find((item) => item.id === kind)?.id ?? "study";

export function chosenWorld(value: unknown): WorldChoice | undefined {
  if (!isRecord(value)) return undefined;
  const house = houses.find(({ id }) => id === value.house)?.id;
  const place = places.find(({ id }) => id === value.place)?.id;
  return house && place && isLight(value.light) ? { house, place, light: value.light } : undefined;
}

/** A newer catalog may contain choices the installed renderer cannot draw. */
export function worldChoice(world: World | undefined): WorldChoice {
  if (!world) return FIRST;
  const light = Object.keys(LIGHTS).filter(isLight).find((name) => LIGHTS[name] === world.light) ?? FIRST.light;
  return {
    house: houses.find(({ id }) => id === world.house)?.id ?? FIRST.house,
    place: places.find(({ id }) => id === world.place)?.id ?? FIRST.place,
    light,
  };
}

export const lightValue = (name: LightName): Light => LIGHTS[name];

export const iconUrl = (app: App): string | undefined =>
  app.iconPath ? `${API_BASE.replace(/\/$/, "")}/${app.iconPath.replace(/^\//, "")}` : undefined;

export function roomSpec(app: App): RoomSpec {
  return {
    id: app.id,
    name: app.name,
    kind: roomKind(app.room?.kind),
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
    job: jobs.find(({ id }) => id === part.job)?.id ?? "whole",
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

export function droppedApp(raw: string): { id: string; name: string } | undefined {
  try {
    const value: unknown = JSON.parse(raw);
    if (isRecord(value) && typeof value.id === "string" && value.id.trim() && typeof value.name === "string") {
      return { id: value.id, name: value.name };
    }
  } catch {
    // A drag can come from another page.
  }
  return undefined;
}

/** By day the sky is light everywhere but here, so words on it stay white. */
export const hasDarkSky = ({ place, light }: WorldChoice): boolean => light !== "day" || place === "moon";

/** "Castle, rolling hills" */
export const worldName = ({ houses, places }: HousePackage, world: WorldChoice): string => t("world.named", {
  house: houses.find((one) => one.id === world.house)?.name ?? "",
  place: (places.find((one) => one.id === world.place)?.name ?? "").toLowerCase(),
});

/** The building sizes itself: something that works while nobody looks makes it a house. */
export const houseOf = (picked: Want[]): Pick<HouseSpec, "shape" | "rooms"> => ({
  shape: picked.length && !picked.some((want) => want.needsToStayOn) ? "cabin" : "house",
  rooms: picked.map((want) => ({ id: want.appId, name: want.appName, kind: roomKind(want.room?.kind), glow: "on" })),
});
